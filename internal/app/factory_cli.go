package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const factoryHelp = `wh factory · local pilot
  plan [--cwd ROOT]                 inspect resolved source settings and policy fingerprints
  migrate [--cwd ROOT] [--apply]    preview or install reviewed config.next.yaml and rebind trusted jobs
  init [--cwd ROOT]                 trust reviewed workspace config and baseline selectors
  preview [--cwd ROOT]              preview CEL selection without scheduling
  start [--manual-only] [--max-agents N] [--poll SECONDS]   foreground scheduler for initialized roots
  stop                              stop scheduler, leave live Codex turns attached
  status [--json] [--workspace ID] [--group ID] [--project ID]                   durable machine queue
  inspect KEY [--project ID]        read ticket state only
  workflows [--cwd ROOT]            list Markdown workflow names
  enqueue KEY --workflow NAME [--project ID] [--fresh] [--model ID] [--effort LEVEL] [--mr IID --sha SHA]
  authorize-check TASK MR SOURCE_SHA TARGET_SHA    owner approval for the displayed candidate
  pause|resume|boost|cancel TASK    request scheduler action using full task key
  resume TASK --fresh               use replacement thread after manual inspection
  reconcile TASK [GO_NOTE_ID] [--apply]         inspect or rebind idle GitLab jobs after upgrading policy
  cleanup --dry-run|--apply          inspect or remove eligible merged checkouts
  explain --project ID (--mr IID | --issue IID) --comment TEXT [--author-id N]  read-only event preview
  version`

func (q queue) discover() routes {
	rs := routes{}
	for _, item := range workspaces(".").Items {
		if item["status"] != "ok" {
			continue
		}
		root := item["root"].(string)
		if !exists(filepath.Join(root, ".factory", "config.yaml")) {
			continue
		}
		rr, e := factoryRoutes(root)
		if e != nil {
			fmt.Fprintln(os.Stderr, root, e)
			continue
		}
		for _, r := range rr {
			if q.get("trust:"+r.key()) != r.digest() {
				fmt.Fprintln(os.Stderr, "Uninitialized or changed policy:", r.ID)
				continue
			}
			rs[r.key()] = r
		}
	}
	areas := map[string]bool{}
	for _, r := range rs {
		if r.Board != nil && !r.validBoard(areas) {
			fmt.Fprintln(os.Stderr, "Conflicting GitHub board routes, disabling GitHub dispatch")
			for key, x := range rs {
				if x.Board != nil {
					delete(rs, key)
				}
			}
			break
		}
	}
	return rs
}
func factoryCLI(args []string) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "help" {
		fmt.Println(factoryHelp)
		return nil
	}
	cmd := args[0]
	if cmd == "version" {
		fmt.Println(pilotVersion)
		return nil
	}
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		return errors.New("Factory pilot supports macOS and Linux")
	}
	opts := map[string]string{}
	var pos []string
	for i := 1; i < len(args); i++ {
		k := args[i]
		switch k {
		case "--workspace", "--group", "--author-id", "--issue", "--model", "--effort", "--sha", "--mr", "--comment", "--workflow", "--project", "--max-agents", "--poll", "--cwd":
			i++
			if i >= len(args) || strings.HasPrefix(args[i], "--") {
				return fmt.Errorf("missing %s", k)
			}
			if _, exists := opts[k]; exists {
				return fmt.Errorf("duplicate %s", k)
			}
			opts[k] = args[i]
		case "--manual-only", "--json", "--dry-run", "--apply", "--fresh":
			opts[k] = "yes"
		default:
			if strings.HasPrefix(k, "-") {
				return errors.New(factoryHelp)
			}
			pos = append(pos, k)
		}
	}
	if cmd != "explain" && (opts["--issue"] != "" || opts["--author-id"] != "") {
		return errors.New("--issue and --author-id require explain")
	}
	if cmd != "status" && (opts["--workspace"] != "" || opts["--group"] != "") {
		return errors.New("workspace/group filters require status")
	}
	choice, err := parseSelection(cmd, opts)
	if err != nil {
		return err
	}
	if opts["--dry-run"] != "" && cmd != "cleanup" {
		return errors.New("use preview for tracker dry runs")
	}
	q, e := openQueue()
	if e != nil {
		return e
	}
	defer q.Close()
	ctx := context.Background()
	switch cmd {
	case "migrate", "init", "preview", "workflows", "plan":
		cwd := opts["--cwd"]
		if cwd == "" {
			cwd = "."
		}
		s, e := openSession(cwd)
		if e != nil {
			return e
		}
		if cmd == "migrate" {
			if len(pos) > 0 {
				return errors.New(factoryHelp)
			}
			return q.migrateSelectors(ctx, s.Root, opts["--apply"] != "")
		}
		if cmd == "workflows" {
			names, err := workflowNames(s.Root)
			if err != nil {
				return err
			}
			for _, n := range names {
				fmt.Println(n)
			}
			return nil
		}
		rr, e := factoryRoutes(s.Root)
		if e != nil {
			return e
		}
		if len(rr) == 0 {
			return errors.New("no configured projects")
		}
		if cmd == "plan" {
			var plans []obj
			for _, r := range rr {
				plans = append(plans, obj{"id": r.ID, "workspace": r.Workspace, "policy": r.digest(), "sources": r.Sources, "ci_handoff": r.CI, "trusted": r.digest() == q.get("trust:"+r.key())})
			}
			fmt.Println(ticketData(plans))
			return nil
		}
		if cmd == "init" {
			unlock, e := inputLock(factoryDir(), "scheduler")
			if e != nil {
				return errors.New("stop before init")
			}
			defer unlock()
		}
		for _, r := range rr {
			if cmd == "preview" && (r.Text["delivery"] != "" || r.Text["implement"] != "") && r.Tracker != "fixture" {
				path, err := r.checkout(&factoryJob{Flow: "delivery", Branch: "feat/wh-factory-preflight"}, false, false)
				if err != nil {
					return err
				}
				fmt.Println("worktree preview", path)
			}
			if e := q.baseline(ctx, r, cmd); e != nil {
				return e
			}
			if cmd == "init" {
				q.set("trust:"+r.key(), r.digest())
			}
		}
		return nil
	case "stop":
		q.set("stop", "1")
		fmt.Println("Stop requested. Existing Codex turns remain visible in codex agents.")
		return nil
	case "authorize-check":
		if len(pos) != 4 || len(opts) != 0 {
			return errors.New(factoryHelp)
		}
		for _, j := range q.list() {
			if j.Key == pos[0] && j.CI != nil && j.CI.Phase == "approval" && j.State == "waiting_input" && j.Action == "" && j.approval() == strings.Join(pos[1:], " ") {
				return q.action(j.Key, "authorize "+j.approval())
			}
		}
		return errors.New("no matching pending candidate")
	case "pause", "resume", "cancel", "boost":
		if len(pos) != 1 {
			return errors.New(factoryHelp)
		}
		if cmd == "resume" && opts["--fresh"] != "" {
			cmd = "fresh"
		}
		return q.action(pos[0], cmd)
	}
	rs := q.discover()
	if cmd == "status" {
		filter := opts["--workspace"] != "" || opts["--group"] != "" || opts["--project"] != ""
		for k, r := range rs {
			if !r.matchScope(opts) {
				delete(rs, k)
			}
		}
		q.statusScope(rs, opts["--json"] != "", filter)
		return nil
	}
	if len(rs) == 0 {
		return errors.New("no initialized Factory config")
	}
	switch cmd {
	case "explain":
		if (opts["--mr"] == "") == (opts["--issue"] == "") {
			return errors.New("choose --mr or --issue")
		}
		n, err := strconv.Atoi(opts["--mr"] + opts["--issue"])
		if err != nil || n < 1 {
			return errors.New("expected positive IID")
		}
		var hits []route
		for _, r := range rs {
			if r.ID == opts["--project"] {
				hits = append(hits, r)
			}
		}
		if len(hits) != 1 {
			return errors.New("expected one project")
		}
		r := hits[0]
		if err = r.identity(ctx); err != nil {
			return err
		}
		providerName := r.codeProvider()
		if opts["--issue"] != "" {
			providerName = r.Tracker
		}
		if providerName != "gitlab" && providerName != "github" {
			return errors.New("source does not support comment preview")
		}
		a := activity{Provider: providerName, Author: r.Owner, Kind: "comment.created", MR: n, Body: opts["--comment"]}
		if opts["--issue"] != "" {
			a.Kind = "comment.created"
			a.Issue = strconv.Itoa(n)
			a.MR = 0
		}
		if raw := opts["--author-id"]; raw != "" {
			id, e := strconv.Atoi(raw)
			if e != nil || id <= 0 {
				return errors.New("expected author ID")
			}
			if id != r.Owner.ID {
				if providerName != "gitlab" {
					return errors.New("author lookup requires GitLab")
				}
				var author actor
				if e = provider(ctx, r.Repo, &author, "glab", "api", "--hostname", r.Host, fmt.Sprintf("users/%d", id)); e != nil {
					return e
				}
				if author.ID != id || author.Username == "" {
					return errors.New("author identity mismatch")
				}
				a.Author = author
			}
		}
		run, _, err := r.selectAction(a)
		if err != nil {
			return err
		}
		if run == nil {
			return errors.New("no matching rule")
		}
		return q.consume(ctx, r, a, true)
	case "start":
		cap, secs := 4, 60
		if s := opts["--max-agents"]; s != "" {
			cap, _ = strconv.Atoi(s)
		}
		if s := opts["--poll"]; s != "" {
			secs, _ = strconv.Atoi(s)
		}
		if cap < 1 || cap > 32 || secs < 5 || secs > 86400 || len(pos) > 0 {
			return errors.New("expected 1..32 agents, 5..86400 seconds")
		}
		c, e := connectCodex(ctx)
		if e != nil {
			return e
		}
		c.Close()
		if opts["--manual-only"] != "" {
			secs = 0
		}
		return q.serve(ctx, rs, cap, secs)
	case "reconcile":
		if len(pos) == 1 {
			pos = append(pos, "")
		}
		if len(pos) != 2 || len(opts) > 0 && (len(opts) != 1 || opts["--apply"] == "") {
			return errors.New(factoryHelp)
		}
		return q.reconcileLoop(ctx, rs, pos[0], pos[1], opts["--apply"] != "")
	case "inspect", "enqueue":
		if len(pos) != 1 || cmd == "enqueue" && opts["--workflow"] == "" {
			return errors.New(factoryHelp)
		}
		id := strings.TrimPrefix(pos[0], "#")
		var matches []route
		for _, r := range rs {
			if o := opts["--project"]; o != "" && o != r.ID {
				continue
			}
			if r.Tracker == "jira" && !strings.HasPrefix(id, r.Prefix+"-") {
				continue
			}
			if r.Tracker == "gitlab" && strings.Contains(id, "-") {
				continue
			}
			matches = append(matches, r)
		}
		if len(matches) != 1 {
			return errors.New("specify exactly one configured --project")
		}
		r := matches[0]
		t, e := r.ticket(ctx, id)
		if e != nil {
			return e
		}
		if cmd == "inspect" {
			fmt.Printf("%s %s %s %q\n", r.ID, id, t.State, t.Status)
			for _, j := range q.list() {
				if j.Route == r.key() && j.Issue == id {
					fmt.Println(j.Key, j.State, j.settings(), j.trace(), j.Reason)
				}
			}
			return nil
		}
		if t.State != "opened" {
			return errors.New("issue closed")
		}
		if opts["--fresh"] != "" {
			if choice.CandidateMR != 0 || opts["--workflow"] != "triage" || r.Tracker != "gitlab" || !r.gate(t, "triage") {
				return errors.New("expected an open GitLab triage")
			}
			unlock, err := inputLock(factoryDir(), "scheduler")
			if err != nil {
				return errors.New("stop before replacing a triage thread")
			}
			defer unlock()
			if err = q.replaceTriage(ctx, r, id); err != nil {
				return err
			}
		}
		k, e := q.enqueueWith(r, id, opts["--workflow"], false, choice)
		if e == nil {
			for _, j := range q.list() {
				if j.Key == k {
					fmt.Println(k, j.State, j.settings(), "· running =", q.active())
					break
				}
			}
		}
		return e
	case "cleanup":
		if (opts["--dry-run"] == "") == (opts["--apply"] == "") {
			return errors.New("choose --dry-run or --apply")
		}
		unlock, e := inputLock(factoryDir(), "scheduler")
		if e != nil {
			return errors.New("stop before cleanup")
		}
		defer unlock()
		for _, j := range q.list() {
			r, ok := rs[j.Route]
			if !ok || j.State != "completed" || j.MR < 1 || j.Cleaned || j.Action != "" || r.digest() != j.Policy {
				continue
			}
			m, e := r.mr(ctx, j.MR)
			if e != nil {
				return e
			}
			at, e := time.Parse(time.RFC3339, m.MergedAt)
			if e != nil || m.State != "merged" || m.Source != j.Branch || m.Target != r.Target || m.SHA == "" || m.SHA != git(j.Path, "rev-parse", "HEAD") {
				fmt.Println(j.Key, "preserved: merge not verified")
				continue
			}
			j.Merged = at.Unix()
			if !cleanable(j, r, time.Now()) {
				fmt.Println(j.Key, "retention period")
				continue
			}
			apply := opts["--apply"] != ""
			if _, e = r.checkout(&j, true, apply); e != nil {
				fmt.Println(j.Key, e)
				continue
			}
			if apply {
				j.Cleaned = true
				q.save(j)
			}
			fmt.Println(j.Key, j.Path, "removed =", apply)
		}
		return nil
	}
	return errors.New(factoryHelp)
}

// Preserve the original record and thread when deliberately repeating
// an unfinished triage under a different workflow.
func (q queue) replaceTriage(ctx context.Context, r route, id string) error {
	for _, old := range q.list() {
		if old.Route != r.key() || old.Issue != id || old.Flow != "triage" {
			continue
		}
		if old.Action != "" || old.State != "waiting_input" || old.Thread == "" || old.Turn != "" || old.NoteID != 0 {
			return errors.New("expected an idle, unpublished triage")
		}
		c, e := connectCodex(ctx)
		if e != nil {
			return e
		}
		defer c.Close()
		thread, e := c.read(old.Thread, false)
		if e != nil || thread.Status.Type == "active" {
			return errors.New("cannot confirm idle Codex thread")
		}
		tx, e := q.Begin()
		if e != nil {
			return e
		}
		defer tx.Rollback()
		if _, e = tx.Exec("INSERT INTO meta(id,value) SELECT ?,data FROM jobs WHERE id=?", "history:"+old.Thread, old.Key); e != nil {
			return e
		}
		res, e := tx.Exec("DELETE FROM jobs WHERE id=? AND action=''", old.Key)
		if e != nil {
			return e
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return errors.New("task changed")
		}
		return tx.Commit()
	}
	return errors.New("no existing triage")
}

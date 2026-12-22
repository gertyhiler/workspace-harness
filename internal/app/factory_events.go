package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os/exec"

	"slices"
	"strconv"
	"strings"
	"time"
)

type gitNote struct {
	ID               int
	Body, Type       string
	System, Imported bool
	Author           actor
	Kind             string `json:"noteable_type"`
	IID              int    `json:"noteable_iid"`
}
type feedItem struct {
	ID       int
	Action   string `json:"action_name"`
	Kind     string `json:"target_type"`
	IID      int    `json:"target_iid"`
	Author   actor
	Imported bool
	Note     gitNote
}

func (f feedItem) event() activity {
	a := activity{Provider: "gitlab", ID: f.ID, Author: f.Author, Imported: f.Imported}
	n := f.Note
	switch {
	case f.Action == "commented on" && n.ID > 0 && !n.System && !n.Imported && n.Author.ID == f.Author.ID:
		a.Body = n.Body
		a.Note = n.ID
		if n.Kind == "MergeRequest" {
			a.Kind = "gitlab.mr.comment.created"
			a.MR = n.IID
			a.Diff = n.Type == "DiffNote"
		} else if n.Kind == "Issue" {
			a.Kind = "gitlab.issue.comment.created"
			a.Issue = strconv.Itoa(n.IID)
		}
	case f.Kind == "MergeRequest" && (f.Action == "merged" || f.Action == "closed" || f.Action == "opened" || f.Action == "created" || f.Action == "reopened"):
		a.MR = f.IID
		a.Status = f.Action
		if a.Status == "created" || a.Status == "reopened" {
			a.Status = "opened"
		}
		a.Kind = "change." + a.Status
	case f.Kind == "Issue" && (f.Action == "closed" || f.Action == "reopened"):
		a.Issue = strconv.Itoa(f.IID)
		a.Status = f.Action
		a.Kind = "issue.closed"
		if f.Action == "reopened" {
			a.Kind = "issue.status.changed"
			a.Status = "opened"
		}
	case f.Kind == "MergeRequest" && f.Action == "approved":
		a.Kind = "gitlab.mr.approved"
		a.Decision = "approved"
		a.MR = f.IID
	case f.Kind == "Issue" && (f.Action == "opened" || f.Action == "created"):
		a.Kind = "gitlab.issue.opened"
		a.Status = "opened"
		a.Issue = strconv.Itoa(f.IID)
	}
	return a
}

func (r route) readFeed(ctx context.Context, after int) ([]activity, int, error) {
	high := after
	var all []activity
	for page := 1; page <= 30; page++ {
		var items []feedItem
		if e := r.api(ctx, fmt.Sprintf("/events?sort=desc&per_page=100&page=%d", page), &items); e != nil {
			return nil, after, e
		}
		done := false
		for _, item := range items {
			high = max(high, item.ID)
			if item.ID <= after {
				done = true
				continue
			}
			if a := item.event(); a.Kind != "" && !a.Imported {
				all = append(all, a)
			}
		}
		if done || len(items) < 100 || after < 0 {
			slices.SortFunc(all, func(x, y activity) int { return x.ID - y.ID })
			return all, high, nil
		}
	}
	return nil, after, errors.New("GitLab activity gap exceeds pagination limit")
}

func (r route) identity(ctx context.Context) error {
	if e := r.checkOrigin(); e != nil {
		return e
	}
	if r.codeProvider() == "github" {
		return r.githubIdentity(ctx)
	}
	var me actor
	if e := provider(ctx, r.Repo, &me, "glab", "api", "--hostname", r.Host, "user"); e != nil {
		return e
	}
	if me != r.Owner {
		return errors.New("GitLab account differs from configured owner")
	}
	return nil
}

// Published diff notes are grouped by reviewer and MR in one poll. Only a
// recorded reviewer state can turn a batch into a change request.
func (r route) reviews(ctx context.Context, in []activity) ([]activity, error) {
	groups := map[[2]int][]activity{}
	for _, a := range in {
		if a.Diff && (a.Author.ID == r.Owner.ID || slices.Contains(r.Trusted, a.Author.ID)) {
			k := [2]int{a.MR, a.Author.ID}
			groups[k] = append(groups[k], a)
		}
	}
	for k, batch := range groups {
		var states []struct {
			User  actor
			State string
		}
		if e := r.api(ctx, fmt.Sprintf("/merge_requests/%d/reviewers", k[0]), &states); e != nil {
			return nil, e
		}
		a := batch[len(batch)-1]
		a.Kind = "gitlab.mr.review.submitted"
		a.Decision = "comment"
		a.Note = 0
		for _, state := range states {
			if state.User.ID == k[1] {
				a.Decision = state.State
			}
		}
		var body strings.Builder
		for _, n := range batch {
			fmt.Fprintf(&body, "Note %d: %s\n", n.Note, n.Body)
		}
		a.Body = body.String()
		in = append(in, a)
	}
	return in, nil
}

func (q queue) events(ctx context.Context, r route, mode string) error {
	if len(r.Rules) == 0 {
		return nil
	}
	if e := r.identity(ctx); e != nil {
		return e
	}
	key := "events:" + r.key()
	cursor, err := strconv.Atoi(q.get(key))
	if mode == "init" || mode == "preview" && err != nil {
		cursor = -1
	} else if err != nil {
		return errors.New("missing activity baseline")
	}
	list, high, e := r.readFeed(ctx, cursor)
	if e != nil {
		return e
	}
	if mode == "poll" {
		list, e = r.reviews(ctx, list)
		if e != nil {
			return e
		}
		for _, a := range list {
			if a.MR == 0 && r.Tracker == "jira" || len(r.Sources) > 0 && !r.acceptsEvent(a) {
				continue
			}
			if a.Kind == "gitlab.mr.approved" && a.Author.ID == r.Owner.ID {
				q.set(fmt.Sprintf("approval:%s:%d", r.key(), a.MR), ticketData(a))
			}
			// The feed cursor advances by batch. A later transport failure must
			// not turn a terminal rejection into a second attempt.
			receipt := fmt.Sprintf("declined:%s:%s:%d", r.key(), a.Kind, a.ID)
			if q.get(receipt) != "" {
				continue
			}
			if e := q.consume(ctx, r, a, false); e != nil {
				// Permanent routing errors stay visible without blocking the feed.
				var blocked rejected
				if !errors.As(e, &blocked) {
					return e
				}
				reason := fmt.Sprintf("event %d, MR !%d, note %d: %s", a.ID, a.MR, a.Note, e)
				q.set(receipt, reason)
				if r.commandReaction(a) && r.confirmNote(ctx, a) == nil {
					if err := r.react(ctx, a, "x"); err != nil {
						reason += "; rejection reaction failed"
					}
				}
				q.set("rejected:"+r.key(), reason)
			}
		}
	} else {
		fmt.Println(r.ID, "GitLab activity cursor", high)
	}
	if mode != "preview" {
		q.set(key, strconv.Itoa(high))
	}

	return nil
}

type rejected struct{ error }

func reject(msg string) error { return rejected{errors.New(msg)} }

func (q queue) jql(ctx context.Context, r route, name string, rule eventRule, mode string) error {
	items, e := jiraSearch(ctx, rule.JQL)
	if e != nil {
		return e
	}
	key := "query:" + r.key() + ":" + name
	last := map[string]bool{}
	if mode == "poll" && json.Unmarshal([]byte(q.get(key)), &last) != nil {
		return errors.New("missing JQL baseline")
	}
	now := map[string]bool{}
	for _, t := range items {
		if !strings.HasPrefix(t.Key, r.Prefix+"-") {
			continue
		}
		a := activity{Kind: "jira.entered", Provider: "jira", Issue: t.Key, Status: t.Status}
		ok, e := r.matches(rule, a)
		if e != nil {
			return e
		}
		if !ok {
			continue
		}
		now[t.Key] = true
		if mode == "poll" && !last[t.Key] {
			if rule.Action.Workflow == "" {
				return errors.New("JQL requires workflow")
			}
			if _, e = q.enqueue(r, t.Key, rule.Action.Workflow, false); e != nil {
				return e
			}
		}
	}
	if mode != "preview" {
		q.set(key, ticketData(now))
	}
	if mode != "poll" {
		fmt.Println(r.ID, name, "JQL matches", len(now))
	}
	return nil
}

func (r route) notePath(a activity) string {
	if a.MR > 0 {
		return fmt.Sprintf("/merge_requests/%d/notes/%d", a.MR, a.Note)
	}
	return fmt.Sprintf("/issues/%s/notes/%d", a.Issue, a.Note)
}
func (r route) confirmNote(ctx context.Context, a activity) error {
	if a.Note == 0 {
		return nil
	}
	if a.Provider == "github" {
		return r.githubNote(ctx, a)
	}
	var n gitNote
	if e := r.api(ctx, r.notePath(a), &n); e != nil {
		return e
	}
	if n.ID != a.Note || n.Author != a.Author || n.System || n.Imported || n.Body != a.Body {
		return reject("comment changed or identity mismatch")
	}
	return nil
}
func (r route) react(ctx context.Context, a activity, emoji string) error {
	if a.Provider == "github" {
		return r.githubReaction(ctx, a, emoji)
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "glab", "api", "--hostname", r.Host, "projects/"+url.PathEscape(r.Repository)+r.notePath(a)+"/award_emoji", "--method", "POST", "--raw-field", "name="+emoji)
	cmd.Dir = r.Repo
	if cmd.Run() != nil {
		return errors.New("reaction failed")
	}
	return nil
}

func (q queue) consume(ctx context.Context, r route, a activity, preview bool) error {
	run, flow, e := r.selectAction(a)
	if e != nil {
		return rejected{e}
	}
	if run == nil {
		if !preview && a.ID > 0 && (a.Author.ID == r.Owner.ID || slices.Contains(r.Trusted, a.Author.ID)) {
			q.set("skipped:"+r.key(), fmt.Sprintf("event %d %s: no matching rule", a.ID, a.Kind))
		}
		return nil
	}
	if a.ID <= 0 && !preview {
		return reject("missing event ID")
	}
	if normalized(a.Kind) == "issue.created" && flow != "" && !preview && !run.RequireApproval && !r.Rules[run.Rule].Action.RequireOwnerMR {
		_, e = q.enqueue(r, a.Issue, flow, false)
		return e
	}
	if a.MR == 0 && r.Tracker == "jira" {
		return reject("expected a linked GitLab MR")
	}
	if flow == "" {
		flow = "command"
	}
	key := fmt.Sprintf("%s/%s/event/%s/%d", r.Workspace, r.ID, a.Kind, a.ID)
	if !preview {
		if q.get("consumed:"+key) != "" {
			return nil
		}
		var existing int
		if e = q.QueryRow("SELECT count(*) FROM jobs WHERE id=?", key).Scan(&existing); e != nil {
			return e
		}
		if existing != 0 {
			return nil
		}
		if e = r.confirmNote(ctx, a); e != nil {
			return e
		}
	}
	j := factoryJob{Key: key, Event: run, Flow: flow, Issue: a.Issue, MR: a.MR, Route: r.key(), Policy: r.digest(), Created: time.Now().Unix(), Boost: run.Interrupt}
	if flow == "command" {
		j.selectPolicy(r.policy)
	} else {
		j.selectPolicy(r.Flows[flow])
	}
	var replace string
	// Issue workflow commands must take the same path as label intake.
	// A plain event turn has neither checkout provisioning nor a handoff check.
	if a.MR == 0 && normalized(a.Kind) == "comment.created" && (j.implementation() || flow == "triage") {
		if run.RequireApproval || r.Rules[run.Rule].Action.RequireOwnerMR {
			return reject("workflow command requires an MR")
		}
		t, err := r.ticket(ctx, a.Issue)
		if err != nil {
			return err
		}
		if t.State != "opened" || flow == "triage" && !singleLabel(t, "needs-triage") {
			return reject("issue unavailable for workflow")
		}
		j.Key = r.Workspace + "/" + r.ID + "/" + a.Issue + "/" + flow
		for _, old := range q.list() {
			if old.Key == j.Key {
				if old.Request != nil && old.Request.Source.ID == a.ID {
					return nil
				}
				if flow == "triage" && old.Route == j.Route && old.State == "completed" && old.Action == "" && old.Turn == "" {
					replace = ticketData(old)
					break
				}
				return reject("workflow already exists; inspect or resume " + old.Key)
			}
		}
		j.Request, j.Event = run, nil
	} else if e = q.bind(ctx, r, &j); e != nil {
		return e
	}
	if preview {
		fmt.Printf("matched=%s workflow=%s issue=%s MR=%d SHA=%s checkout=%s resume=%t reaction=%s %s (preview only)\n", run.Rule, flow, j.Issue, j.MR, j.Base, j.Path, j.Thread != "", run.Reaction, j.settings())
		return nil
	}
	// A reviewer can publish a summary and inline notes together. The
	// running job reads all current discussions. Never collapse owner commands.
	if r.Rules[run.Rule].Action.RequireOwnerMR && a.Author.ID != r.Owner.ID {
		for _, old := range q.list() {
			if old.Route != j.Route || old.MR != j.MR || old.Base != j.Base || old.State != "queued" || old.Policy != j.Policy {
				continue
			}
			if old.Event != nil && old.Event.Source.Author == a.Author && r.Rules[old.Event.Rule].Action.RequireOwnerMR && old.Event.Source.Kind != "gitlab.mr.approved" && a.Kind != "gitlab.mr.approved" {
				q.set("consumed:"+key, old.Key)
				q.set("skipped:"+r.key(), fmt.Sprintf("event %d grouped with %s", a.ID, old.Key))
				return nil
			}
		}
	}
	j.state("queued", a.Provider+" "+run.Rule)
	res, e := q.Exec(`INSERT INTO jobs(id,data) VALUES (?,?)
 ON CONFLICT(id) DO UPDATE SET data=excluded.data WHERE jobs.action='' AND jobs.data=?`, j.Key, ticketData(j), replace)
	if e != nil {
		return e
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return reject("task changed while scheduling " + j.Key)
	}
	if j.Request != nil {
		q.set("consumed:"+key, j.Key)
	}
	if run.Interrupt {
		for _, old := range q.list() {
			if old.Route == j.Route && old.Issue == j.Issue && old.slot() {
				if e = q.action(old.Key, "pause"); e != nil {
					return e
				}
			}
		}
	}
	if run.Reaction == "eyes" && a.Note > 0 {
		if e = r.react(ctx, a, "eyes"); e != nil {
			q.set("rejected:"+r.key(), fmt.Sprintf("event %d queued, but %s", a.ID, e))
		}
	}
	return nil
}

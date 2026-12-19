package app

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gertyhiler/workspace-harness/internal/model"
)

// Only a local operator can enroll primary checkouts. Maps never grant write access.
type mainPolicy struct {
	Repos  map[string]string `json:"repositories"`
	Config string            `json:"fetch_config_sha256,omitempty"`
}
type mainStamp struct {
	At                   time.Time
	Origin, Ref, Failure string
}

func mainState(p string) string { return filepath.Join(location("state"), "main", key(p)+".json") }
func mainFile() string          { return filepath.Join(location("config"), "main.json") }
func fetchConfig() string       { return filepath.Join(location("config"), "main.gitconfig") }
func configHash() string {
	b, e := os.ReadFile(fetchConfig())
	if os.IsNotExist(e) {
		return ""
	}
	if e != nil {
		return "invalid"
	}
	return hash(b)
}
func primaryDir(p string) string {
	if info, e := os.Lstat(filepath.Join(p, ".git")); e != nil || info.Mode()&os.ModeSymlink != 0 {
		return ""
	}
	if directory(filepath.Join(p, ".git")) {
		return filepath.Join(p, ".git")
	}
	if !exists(filepath.Join(p, ".git")) {
		return ""
	}
	d := git(p, "rev-parse", "--absolute-git-dir")
	if d == "" || d != git(p, "rev-parse", "--path-format=absolute", "--git-common-dir") {
		return ""
	}
	return filepath.FromSlash(d)
}
func originPin(p string) string {
	real, e := canon(p)
	if e != nil || real != p || primaryDir(p) == "" || git(p, "rev-parse", "--show-toplevel") != filepath.ToSlash(p) {
		return ""
	}
	url := git(p, "remote", "get-url", "--all", "origin")
	if url == "" || strings.ContainsAny(url, "\r\n") {
		return ""
	}
	return hash([]byte(url))
}
func mainCommand(o Options) Result {
	a := o.Args
	bad := fail(2, errors.New("main [all|pin PATH...|install|remove] [--apply]"))
	receipt := filepath.Join(location("state"), "schedules", "main.json")
	if len(a) == 2 && a[1] == "remove" {
		return scheduleJob(o, "wh-main", home(), "main-none", receipt)
	}
	if len(a) > 2 && a[1] == "pin" {
		c := mainPolicy{map[string]string{}, configHash()}
		if c.Config == "invalid" {
			return fail(2, errors.New("cannot read fetch configuration"))
		}
		r := ok()
		for _, dir := range a[2:] {
			p, e := canon(dir)
			pin := originPin(p)
			if e != nil || pin == "" {
				return fail(2, errors.New("expected primary checkout with one origin: "+dir))
			}
			c.Repos[p] = pin
			r.Items = append(r.Items, Item{"path": p, "origin_sha256": pin})
		}
		if o.Apply {
			unlock, e := lock("wh-main")
			if e != nil {
				return fail(5, e)
			}
			defer unlock()
			if exists(receipt) {
				return fail(5, errors.New("remove the main schedule before replacing policy"))
			}
			if e = save(mainFile(), c); e != nil {
				return fail(1, e)
			}
		}
		return r
	}
	var c mainPolicy
	b, err := os.ReadFile(mainFile())
	if err != nil || json.Unmarshal(b, &c) != nil || len(c.Repos) == 0 || configHash() != c.Config {
		return fail(5, errors.New("main policy missing or changed; review wh main pin PATH..."))
	}

	token := "main-" + key(string(b))
	if len(a) == 2 && a[1] == "install" {
		return scheduleJob(o, "wh-main", home(), token, receipt)
	}
	if a[0] == "maintenance" {
		var rec scheduleRecord
		if read(receipt, &rec) != nil || token != rec.Token || token != a[1] {
			return fail(5, errors.New("invalid main schedule"))
		}
		o.Apply = true
		a = []string{"main", "all"}
	}
	if len(a) > 2 || len(a) == 2 && a[1] != "all" {
		return bad
	}
	if o.Apply {
		unlock, e := lock("wh-main")
		if e != nil {
			return fail(5, e)
		}
		defer unlock()
	}
	cwd, e := canon(o.Cwd)
	if e != nil {
		return fail(2, e)
	}
	common := git(cwd, "rev-parse", "--path-format=absolute", "--git-common-dir")
	var paths []string
	for p := range c.Repos {
		if len(a) == 2 || common == "" && model.Inside(cwd, p) || common != "" && same(common, primaryDir(p)) {
			paths = append(paths, p)
		}
	}
	if len(paths) == 0 {
		return result("outside", 3)
	}
	slices.Sort(paths)
	r := ok()
	r.Items = make([]Item, len(paths))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for i, p := range paths {
		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			r.Items[i] = inspectMain(p, c.Repos[p], c.Config, o.Apply)
		}()
	}
	wg.Wait()
	for _, v := range r.Items {
		if v["status"] != "current" {
			r.Status = "warning"
		}
	}
	return r
}
func readyMain(p, pin string) string {
	if pin == "" || originPin(p) != pin {
		return "identity-changed"
	}
	if git(p, "symbolic-ref", "-q", "HEAD") != "refs/heads/main" {
		return "wrong-branch"
	}
	dir := primaryDir(p)
	if dir == "" {
		return "identity-changed"
	}
	for _, f := range []string{"MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD", "rebase-apply", "rebase-merge", "sequencer", "BISECT_LOG", "index.lock", "HEAD.lock", "refs/heads/main.lock"} {
		if exists(filepath.Join(dir, f)) {
			return "busy"
		}
	}
	status, e := gitResult(p, "status", "--porcelain=v1", "--untracked-files=all", "--ignore-submodules=none")
	if e != nil {
		return "unavailable"
	}
	if status != "" {
		return "dirty"
	}
	return ""
}
func relation(p, head, ref string) string {
	if head == "" || ref == "" {
		return "unknown"
	}
	if head == ref {
		return "current"
	}
	counts := strings.Fields(git(p, "rev-list", "--left-right", "--count", head+"..."+ref))
	if len(counts) != 2 {
		return "unknown"
	}
	if counts[0] == "0" {
		return "behind"
	}
	if counts[1] == "0" {
		return "ahead"
	}
	return "diverged"
}
func mainRef(p string) string {
	return git(p, "rev-parse", "--verify", "refs/remotes/origin/main^{commit}")
}
func (s mainStamp) freshness(pin, ref string) string {
	if s.Failure != "" {
		return s.Failure
	}
	if s.Origin != pin || ref == "" || ref != s.Ref || s.At.IsZero() {
		return "unverified"
	}
	if age := time.Since(s.At); age < 0 || age > 25*time.Hour {
		return "stale"
	}
	return ""
}
func inspectMain(p, pin, config string, apply bool) Item {
	v := Item{"path": p}
	var stamp mainStamp
	_ = read(mainState(p), &stamp)
	status := readyMain(p, pin)
	if status == "identity-changed" {
		v["status"] = status
		return v
	}
	head := git(p, "rev-parse", "--verify", "HEAD")
	v["head"] = head
	if status == "" && head == "" {
		status = "unborn"
	}
	if status == "" && apply {
		args := []string{"-c", "protocol.allow=never", "-c", "protocol.https.allow=always", "-c", "protocol.ssh.allow=always"}
		if config != "" {
			args = append(args, "-c", "include.path="+fetchConfig())
		}
		args = append(args, "fetch", "--no-tags", "--no-recurse-submodules", "--no-write-fetch-head", "--no-auto-maintenance", "--refmap=", "origin", "refs/heads/main:refs/remotes/origin/main")
		if transport(p, args...) != nil {
			status = "fetch-failed"
			stamp.Failure = status
		} else {
			stamp = mainStamp{At: time.Now().UTC(), Origin: pin, Ref: mainRef(p)}
			status = readyMain(p, pin)
			if git(p, "rev-parse", "--verify", "HEAD") != head {
				status = "head-changed"
			}
		}
		if save(mainState(p), stamp) != nil {
			status = "state-error"
		}
	}
	ref := mainRef(p)
	v["origin_main"] = ref
	v["checked"] = stamp.At
	if status == "" {
		status = relation(p, head, ref)
	}
	if status == "behind" && apply && ref != stamp.Ref {
		status = "ref-changed"
	}
	if status == "behind" && apply && ref == stamp.Ref {
		// Resolve the target by object ID and repeat the guards immediately before merge.
		if blocker := readyMain(p, pin); blocker != "" {
			status = blocker
		} else if git(p, "rev-parse", "--verify", "HEAD") != head {
			status = "head-changed"
		}
	}
	if status == "behind" && apply && ref == stamp.Ref {
		if gitTransfer(p, false, "-c", "merge.autoStash=false", "merge", "--ff-only", "--no-autostash", "--no-overwrite-ignore", ref) != nil {
			status = "ff-blocked"
		} else {
			v["before"] = head
			v["head"] = git(p, "rev-parse", "--verify", "HEAD")
			status = readyMain(p, pin)
			if status == "" {
				status = relation(p, v["head"].(string), ref)
			}
		}
	}
	if f := stamp.freshness(pin, ref); f != "" {
		v["freshness"] = f
		if status == "current" {
			status = f
		}
	}
	v["status"] = status
	return v
}
func (s *Session) mainWarnings(p model.Project) []string {
	var c mainPolicy
	if p.ID == "" || !exists(mainFile()) {
		return nil
	}
	if read(mainFile(), &c) != nil || configHash() != c.Config {
		return []string{"policy-unreadable"}
	}
	var warnings []string
	for _, id := range append([]string{p.ID}, p.Dependencies...) {
		dep := s.M.Find(id)
		if dep.Remote() {
			continue
		}
		path := s.path(dep)
		pin, ok := c.Repos[path]
		if !ok || !s.allowed(path) {
			continue
		}
		var stamp mainStamp
		_ = read(mainState(path), &stamp)
		ref := mainRef(path)
		state := relation(path, git(path, "rev-parse", "--verify", "HEAD"), ref)
		if originPin(path) != pin {
			state = "identity-changed"
		} else if git(path, "symbolic-ref", "-q", "HEAD") != "refs/heads/main" {
			state = "wrong-branch"
		} else if state == "current" {
			state = stamp.freshness(pin, ref)
		} else if stamp.Failure != "" {
			state += "/" + stamp.Failure
		}
		if state != "" {
			warnings = append(warnings, id+"="+state)
		}
	}
	return warnings
}

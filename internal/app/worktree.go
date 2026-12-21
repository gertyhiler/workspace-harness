package app

import (
	"context"
	"crypto/rand"
	"errors"
	"github.com/gertyhiler/workspace-harness/internal/model"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

func (s *Session) worktree(o Options, bad Result) Result {
	a := o.Args[1:]
	if len(a) == 1 && a[0] == "report" {
		return s.treeReport()
	}
	if len(a) > 0 && slices.Contains([]string{"checkpoint", "enroll", "pin", "unpin", "sweep", "watch", "unwatch", "tick"}, a[0]) {
		return s.sweepWorktrees(o, bad)
	}
	if len(a) == 1 && a[0] == "trust" {
		if o.Apply {
			unlock, e := lock(key(s.inputDir()))
			if e != nil {
				return fail(5, e)
			}
			defer unlock()
			if !exists(s.inputTrust()) {
				if e = save(s.inputTrust(), rand.Text()); e != nil {
					return fail(5, e)
				}
			}
		}
		return ok(Item{"trust": s.Root, "map": s.Dir, "trusted": exists(s.inputTrust())})
	}
	if len(a) < 2 {
		return bad
	}
	p := s.M.Find(a[1])
	if p.ID == "" || p.Remote() {
		return fail(3, errors.New("expected local project ID"))
	}
	root := s.path(p)
	if s.verifiedTree(p, root) == "" {
		return fail(5, errors.New("unverified primary checkout or unsupported platform"))
	}
	if len(a) == 2 {
		switch a[0] {
		case "install", "uninstall":
			return s.inputHook(p, a[0], o.Apply)
		case "post-checkout":
			cwd, e := canon(".")
			if e != nil || s.verifiedTree(p, cwd) == "" || o.Dry {
				return ok()
			}
			return s.prepareOne(p, cwd)
		}
	}
	if len(a) != 3 || a[0] != "add" && a[0] != "remove" {
		return bad
	}
	branch := a[2]
	if !model.InputPath(branch) || strings.HasPrefix(branch, "-") || git(root, "check-ref-format", "--branch", branch) != branch {
		return fail(2, errors.New("invalid branch"))
	}
	worktrees, err := s.M.WorktreeRoot(p)
	if err != nil || !model.InputPath(worktrees) {
		return fail(5, errors.New("configure worktrees in workspace.yaml"))
	}
	dest, e := model.Resolve(s.Root, worktrees+"/"+p.ID+"/"+branch)
	if e != nil || !s.allowed(dest) || s.crossesBinding(dest) {
		return fail(5, errors.New("unsafe worktree destination"))
	}
	for _, other := range s.M.Projects {
		if overlapsInput(s.path(other), dest) {
			return fail(5, errors.New("worktree overlaps project"))
		}
	}
	for d := filepath.Dir(dest); d != s.Root; d = filepath.Dir(d) {
		if exists(filepath.Join(d, ".git")) {
			return fail(5, errors.New("nested worktree destination"))
		}
	}
	item := Item{"id": p.ID, "checkout": dest, "branch": branch}
	if a[0] == "remove" {
		return s.removeTree(p, dest, branch, item, o.Apply)
	}
	if exists(dest) || git(root, "show-ref", "--verify", "--hash", "refs/heads/"+branch) != "" {
		return fail(5, errors.New("destination or branch already exists"))
	}
	base := p.WorktreeBase
	if base == "" {
		base = s.M.WorktreeBase
	}
	if base == "" || git(root, "check-ref-format", "--branch", base) != base {
		return fail(5, errors.New("configure worktree_base as a local branch"))
	}
	ref := "refs/heads/" + base
	rev := git(root, "rev-parse", "--verify", ref+"^{commit}")
	if rev == "" {
		return fail(5, errors.New("missing local base branch"))
	}
	upstream := git(root, "for-each-ref", "--format=%(upstream)", ref)
	if upstream == "" && git(root, "remote") != "" {
		return fail(5, errors.New("base has no unambiguous upstream"))
	}
	if upstream != "" && git(root, "rev-parse", "--verify", upstream) != rev {
		return fail(5, errors.New("base differs from tracking ref or upstream missing; refresh first"))
	}
	item["base"] = ref
	item["revision"] = rev
	item["remote_freshness"] = "unknown"
	item["preparation"] = "planned"
	r := ok(item)
	if o.Dry {
		return r
	}
	if e = os.MkdirAll(filepath.Dir(dest), 0700); e != nil {
		return fail(5, e)
	}
	if !worktreeGit(root, "add", "-b", branch, dest, rev) {
		item["preparation"] = "failed"
		issue(&r, "Git add or hook failed; inspect git worktree list and retry wh sync")
		return r
	}
	item["preparation"] = "ready"
	if s.verifiedTree(p, dest) == "" || git(dest, "rev-parse", "HEAD") != rev {
		issue(&r, "checkout verification failed")
	} else {
		combine(&r, s.prepareOne(p, dest))
	}
	if r.Code != 0 {
		item["preparation"] = "failed"
		r.Warnings = append(r.Warnings, "checkout preserved; retry wh sync")
	}
	return r
}

// Worktree checkout may run normal Git hooks and exceed the short query timeout.
func worktreeGit(root string, args ...string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", root, "worktree"}, args...)...)
	cmd.Env = slices.DeleteFunc(os.Environ(), func(x string) bool { return strings.HasPrefix(x, "GIT_") })
	return cmd.Run() == nil
}
func (s *Session) prepareOne(p model.Project, path string) Result {
	want, e := s.M.EffectiveInputs(p)
	if e != nil {
		return fail(5, e)
	}
	if len(want) == 0 && !exists(filepath.Join(s.inputDir(), p.ID)) {
		return ok()
	}
	return s.prepare(p, path, want, Options{}, false)
}

func (s *Session) removeTree(p model.Project, path, branch string, item Item, apply bool) Result {
	id := s.verifiedTree(p, path)
	actual, err := canon(".")
	if err != nil || model.Inside(model.Fold(path), model.Fold(actual)) || id == "" || path == s.path(p) || git(path, "symbolic-ref", "HEAD") != "refs/heads/"+branch || model.Inside(path, s.Cwd) {
		return fail(5, errors.New("expected inactive linked worktree on requested branch"))
	}
	if apply {
		unlock, e := inputLock(s.inputDir(), id)
		if e != nil {
			return fail(5, e)
		}
		defer unlock()
	}
	file := filepath.Join(s.inputDir(), p.ID, id+".json")
	j := inputJournal{}
	root, e := os.OpenRoot(path)
	if e != nil {
		return fail(5, e)
	}
	defer root.Close()
	c := preparation{s, p, path, id, "", root}
	if exists(file) && (read(file, &j) != nil || j.Checkout != id || j.Pending != "" || read(s.inputTrust(), &c.secret) != nil) {
		return fail(5, errors.New("cannot verify ownership"))
	}
	blocked := fail(5, errors.New("preserve worktree: dirty, hidden, unmanaged or modified paths"))
	admin := git(path, "rev-parse", "--absolute-git-dir")
	if admin == "" {
		return blocked
	}
	for _, marker := range []string{"MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD", "BISECT_START", "rebase-merge", "rebase-apply", "sequencer", "index.lock", "locked"} {
		if exists(filepath.Join(admin, marker)) {
			return blocked
		}
	}
	status, e := gitResult(path, "status", "--porcelain", "--untracked-files=all", "--ignore-submodules=none")
	if e != nil || status != "" {
		return blocked
	}
	files, e := gitResult(path, "ls-files", "-v", "-z")
	if e != nil {
		return blocked
	}
	known := map[string]bool{".git": true}
	for _, entry := range strings.Split(files, "\x00") {
		if entry == "" {
			continue
		}
		if !strings.HasPrefix(entry, "H ") {
			return blocked
		}
		name := entry[2:]
		for ; name != "."; name = filepath.Dir(name) {
			known[name] = true
		}
	}
	for name, x := range j.Owned {
		st, e := root.Lstat(name)
		if !c.allowedTarget(x.Input) || e != nil || !c.matches(x, st) {
			return blocked
		}
		known[name] = true
	}
	if filepath.WalkDir(path, func(full string, d fs.DirEntry, e error) error {
		name, err := filepath.Rel(path, full)
		if e != nil || err != nil || name != "." && !known[name] {
			return errors.New("unmanaged path")
		}
		return nil
	}) != nil {
		return blocked
	}
	item["removed"] = false
	item["revision"] = git(path, "rev-parse", "HEAD")
	if apply {
		if expected, auto := item["expected_head"].(string); auto && (item["revision"] != expected || git(path, "rev-parse", "HEAD") != expected || exists(filepath.Join(admin, "codex-archive.config"))) {
			return blocked
		}
		if s.verifiedTree(p, path) != id || git(path, "symbolic-ref", "HEAD") != "refs/heads/"+branch || !worktreeGit(s.path(p), "remove", path) {
			return fail(5, errors.New("Git refused removal; inspect git worktree list"))
		}
		item["removed"] = true
		if exists(file) && os.Remove(file) != nil {
			return fail(5, errors.New("removed checkout; stale receipt"))
		}
	}
	return ok(item)
}

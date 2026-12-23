package app

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

func (r route) checkout(j *factoryJob, remove, apply bool) (string, error) {
	s, e := openSession(r.Root)
	if e != nil {
		return "", e
	}
	p := s.M.Find(r.ID)
	if s.M.WorktreeBase == "" {
		s.M.WorktreeBase = r.Base
	}
	if p.ID == "" || s.path(p) != r.Repo || s.verifiedTree(p, r.Repo) == "" {
		return "", errors.New("unverified repository")
	}
	if e = r.checkOrigin(); e != nil {
		return "", e
	}
	if !r.author(j.Flow) && j.Run == nil {
		return r.Repo, nil
	}
	if j.Path != "" {
		if e = r.reconcileBranch(j); e != nil {
			return "", e
		}
		if s.verifiedTree(p, j.Path) == "" || git(j.Path, "symbolic-ref", "HEAD") != "refs/heads/"+j.Branch {
			return "", errors.New("checkout identity changed")
		}
		if !remove {
			return j.Path, nil
		}
		if j.TreeID != "" {
			item := Item{"id": p.ID, "checkout": j.Path, "branch": j.Branch}
			res := s.removeTree(p, j.Path, j.Branch, item, apply)
			if res.Code != 0 || res.Status != "ok" {
				return "", fmt.Errorf("worktree remove: %s %s", res.Status, strings.Join(res.Warnings, " "))
			}
			return j.Path, nil
		}
	} else if remove {
		return "", errors.New("no checkout")
	}
	op := "add"
	if remove {
		op = "remove"
	}
	args := []string{"worktree", op, p.ID, j.Branch}
	run := func(dry bool) Result {
		return s.worktree(Options{Args: args, Dry: dry, Apply: remove && !dry}, result("bad", 2))
	}
	check := func(res Result) (string, error) {
		if res.Code != 0 || res.Status != "ok" || len(res.Items) == 0 {
			return "", fmt.Errorf("worktree %s: %s %s", op, res.Status, strings.Join(res.Warnings, " "))
		}
		path, _ := res.Items[0]["checkout"].(string)
		if path == "" || !filepath.IsAbs(path) || remove && path != j.Path {
			return "", errors.New("unexpected checkout")
		}
		return path, nil
	}
	if !remove && r.Tracker != "fixture" {
		if git(r.Repo, "branch", "--show-current") != "main" {
			return "", errors.New("primary must be on main")
		}
		res := mainCommand(Options{Args: []string{"main"}, Cwd: r.Repo, Apply: apply})
		if len(res.Items) != 1 || res.Items[0]["status"] != "current" {
			return "", fmt.Errorf("fresh main required: wh main --cwd %s", r.Repo)
		}
		j.Base = git(r.Repo, "rev-parse", "HEAD")
	}
	preview := run(true)
	path, e := check(preview)
	if e != nil {
		return "", e
	}
	if !remove && r.Tracker != "fixture" && (preview.Items[0]["base"] != "refs/heads/main" || preview.Items[0]["revision"] != j.Base) {
		return "", errors.New("expected verified main as base")
	}
	if !apply {
		return path, nil
	}
	path, e = check(run(false))
	if e == nil && j.InitialBranch != "" {
		j.TreeID = s.verifiedTree(p, path)
		if j.TreeID == "" {
			return "", errors.New("unverified implementation worktree")
		}
		if j.Base == "" {
			j.Base = git(path, "rev-parse", "HEAD")
		}
	}
	return path, e
}
func branchName(r route, j factoryJob, t ticket) string {
	if r.Branch == nil {
		return ""
	}
	key := j.Issue
	if r.Branch.Parent && t.Parent != "" && strings.HasPrefix(t.Parent, r.Prefix+"-") {
		key = t.Parent
	}
	name := strings.ReplaceAll(r.Branch.Template, "{key}", key)
	id, e := r.issueFor(mergeRequest{Source: name})
	if e != nil || id != key || strings.HasPrefix(name, "-") || name == r.Target {
		return ""
	}
	return name
}

// Accept one in-place rename, never a checkout of a different branch.
// The worktree path remains tied to the initial name for its whole lifetime.
func (r route) reconcileBranch(j *factoryJob) error {
	if j.InitialBranch == "" || j.Path == "" {
		return nil
	}
	s, e := openSession(r.Root)
	if e != nil {
		return e
	}
	p := s.M.Find(r.ID)
	if j.TreeID == "" || j.Path == r.Repo || s.path(p) != r.Repo || s.verifiedTree(p, j.Path) != j.TreeID {
		return errors.New("implementation worktree identity changed")
	}
	name := git(j.Path, "branch", "--show-current")
	if name == j.Branch {
		return nil
	}
	if j.MR != 0 || j.Branch != j.InitialBranch || name == "" || name == r.Target || name == "main" || git(j.Path, "show-ref", "--verify", "--hash", "refs/heads/"+j.InitialBranch) != "" {
		return errors.New("unexpected implementation branch change")
	}
	log, err := gitResult(j.Path, "reflog", "show", "--format=%gs", "refs/heads/"+name)
	marker := "Branch: renamed refs/heads/" + j.InitialBranch + " to refs/heads/" + name
	if err != nil || !slices.Contains(strings.Split(log, "\n"), marker) || j.Base == "" {
		return errors.New("cannot verify in-place branch rename")
	}
	if _, err = gitResult(j.Path, "merge-base", "--is-ancestor", j.Base, "HEAD"); err != nil {
		return errors.New("implementation base changed")
	}
	j.Branch = name
	return nil
}

func cleanable(j factoryJob, r route, now time.Time) bool {
	return !j.Cleaned && j.State == "completed" && j.MR > 0 && j.Merged > 0 && now.Unix()-j.Merged >= int64(r.RetainHours)*3600
}

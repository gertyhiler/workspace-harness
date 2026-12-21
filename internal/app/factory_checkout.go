package app

import (
	"errors"
	"fmt"
	"path/filepath"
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
	if j.Flow != "delivery" {
		return r.Repo, nil
	}
	if j.Path != "" {
		if s.verifiedTree(p, j.Path) == "" || git(j.Path, "symbolic-ref", "HEAD") != "refs/heads/"+j.Branch {
			return "", errors.New("checkout identity changed")
		}
		if !remove {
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
	return check(run(false))
}
func branchName(r route, j factoryJob, t ticket) string {
	id := "issue-" + j.Issue
	kind := "feat"
	if r.Tracker == "jira" {
		id = j.Issue
		if t.Parent != "" && strings.HasPrefix(t.Parent, r.Prefix+"-") {
			id = t.Parent
		}
	}
	if strings.Contains(strings.ToLower(t.Type), "ошиб") || strings.Contains(strings.ToLower(t.Title), "bug") || strings.Contains(strings.ToLower(t.Title), "исправ") {
		kind = "fix"
	}
	return fmt.Sprintf("%s/%s-factory-task-%d", kind, id, j.Created)
}
func cleanable(j factoryJob, r route, now time.Time) bool {
	return !j.Cleaned && j.State == "completed" && j.MR > 0 && j.Merged > 0 && now.Unix()-j.Merged >= int64(r.RetainHours)*3600
}

package app

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/gertyhiler/workspace-harness/internal/model"
)

func probe(bin string, args ...string) ([]byte, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = home()
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GH_PROMPT_DISABLED=1")
	b, e := cmd.Output()
	return b, e == nil
}

type reviewRecord struct {
	State, SHA string
	Source     string `json:"source_branch"`
	Target     string `json:"target_branch"`
	From       int64  `json:"source_project_id"`
	To         int64  `json:"target_project_id"`
	Head, Base struct {
		Ref, SHA string
		Repo     struct{ ID int64 }
	}
	MergedAt string `json:"merged_at"`
}

func reviewProof(data []byte, github bool, branch, head string) string {
	var rows []reviewRecord
	if json.Unmarshal(data, &rows) != nil || len(rows) >= 100 {
		return "provider-unavailable"
	}
	merged := false
	for _, v := range rows {
		if github {
			v.Source = v.Head.Ref
			v.Target = v.Base.Ref
			v.SHA = v.Head.SHA
			v.From = v.Head.Repo.ID
			v.To = v.Base.Repo.ID
		}
		if v.Source != branch || v.From == 0 || v.From != v.To {
			continue
		}
		if v.State == "open" || v.State == "opened" {
			if v.SHA != head {
				return "open-head-differs"
			}
			return "open"
		}
		if v.Target == "main" && v.SHA == head && v.MergedAt != "" && (v.State == "merged" || github && v.State == "closed") {
			merged = true
		}
	}
	if merged {
		return "merged"
	}
	return "no-matching-review"
}
func lookupReview(root, branch, head string) string {
	u, e := url.Parse(projectOrigin(git(root, "remote", "get-url", "origin")))
	if e != nil || u.Host == "" {
		return "provider-unavailable"
	}
	repo := strings.TrimSuffix(strings.TrimPrefix(u.Path, "/"), ".git")
	owner, _, ok := strings.Cut(repo, "/")
	if !ok {
		return "provider-unavailable"
	}
	github := u.Host == "github.com"
	var data []byte
	if github {
		data, ok = probe("gh", "api", "--hostname", "github.com", "repos/"+repo+"/pulls?state=all&per_page=100&head="+url.QueryEscape(owner+":"+branch))
	} else {
		data, ok = probe("glab", "api", "--hostname", u.Host, "projects/"+url.PathEscape(repo)+"/merge_requests?scope=all&state=all&per_page=100&source_branch="+url.QueryEscape(branch))
	}
	if !ok {
		return "provider-unavailable"
	}
	return reviewProof(data, github, branch, head)
}

func inactiveTree(path string) bool {
	// lsof returns 1 for an empty selection as well as errors. Include the
	// running WH executable as a positive control in the same system snapshot.
	exe, e := os.Executable()
	if e != nil {
		return false
	}
	b, ok := probe("lsof", "-nP", "-Fn")
	if !ok {
		return false
	}
	seen := false
	for _, l := range strings.Split(string(b), "\n") {
		if !strings.HasPrefix(l, "n") {
			continue
		}
		if l[1:] == exe {
			seen = true
		}
		if l[1:] == path || strings.HasPrefix(l[1:], path+"/") {
			return false
		}
	}
	return seen
}
func isolatedTree(root, path string) bool {
	all := trees(root)
	if len(all) < 2 {
		return false
	}
	for _, other := range all {
		if other == path {
			continue
		}
		if model.Inside(path, other) || model.Inside(other, path) {
			return false
		}
		entries, e := os.ReadDir(other)
		if e != nil {
			return false
		}
		for _, f := range entries {
			if f.Type()&os.ModeSymlink == 0 {
				continue
			}
			dest, e := filepath.EvalSymlinks(filepath.Join(other, f.Name()))
			if e != nil || model.Inside(path, dest) {
				return false
			}
		}
	}
	return true
}

type sweepChecks struct {
	review   func(string, string, string) string
	inactive func(string) bool
	refs     func(string, string) (string, error)
}

func currentChecks() sweepChecks {
	return sweepChecks{lookupReview, inactiveTree, func(root, branch string) (string, error) {
		return gitResult(root, "ls-remote", "--heads", "origin", "refs/heads/main", "refs/heads/"+branch)
	}}
}
func (s *Session) disposition(check sweepChecks, p model.Project, path, branch, head, ref, pin string, item Item) string {
	root := s.path(p)
	status := check.review(root, branch, head)
	if status != "merged" {
		return status
	}
	if !model.Inside(s.Root, path) || !model.InputPath(branch) || strings.HasPrefix(branch, "-") {
		return "outside-scope"
	}
	if !isolatedTree(root, path) {
		return "dependency-risk"
	}
	// Only delete when the exact head survived integration. Squash and rebase
	// need a content review. Never use a tracking ref alone as proof.
	if _, e := gitResult(root, "--no-replace-objects", "merge-base", "--is-ancestor", head, ref); e != nil {
		return "verify-integration"
	}
	// Do not drop unreferenced commits reachable only from the checkout reflog.
	log, e := gitResult(path, "reflog", "show", "--format=%H", "HEAD")
	if e != nil {
		return "history-unavailable"
	}
	if log != "" {
		args := append([]string{"--no-replace-objects", "rev-list", "-1"}, strings.Fields(log)...)
		orphan, e := gitResult(path, append(args, "--not", "--all")...)
		if e != nil || orphan != "" {
			return "review-reflog"
		}
	}
	if s.removeTree(p, path, branch, Item{}, false).Code != 0 {
		return "preserve-files"
	}
	if !check.inactive(path) {
		return "active"
	}
	remote, e := check.refs(root, branch)
	if e != nil || !confirmedRefs(remote, ref, branch, head) || originPin(root) != pin {
		return "stale-refs"
	}
	if git(path, "rev-parse", "HEAD") != head || !check.inactive(path) {
		return "active"
	}
	item["expected_head"] = head
	if s.removeTree(p, path, branch, item, true).Code != 0 {
		return "preserved"
	}
	// git branch -d has its own worktree and reachability checks. Never force.
	if git(root, "symbolic-ref", "HEAD") == "refs/heads/main" && git(root, "rev-parse", "--verify", "refs/heads/"+branch) == head {
		_, err := gitResult(root, "branch", "-d", "--", branch)
		item["branch_deleted"] = err == nil
	}
	return "removed"
}
func confirmedRefs(raw, ref, branch, head string) bool {
	found := false
	for _, row := range strings.Split(raw, "\n") {
		switch row {
		case ref + "\trefs/heads/main":
			found = true
		case head + "\trefs/heads/" + branch:
		default:
			return false
		}
	}
	return found
}

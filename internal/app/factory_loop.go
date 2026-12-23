package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

func (q queue) attachMR(ctx context.Context, r route, j *factoryJob) (bool, error) {
	var found mergeRequest
	for page := 1; ; page++ {
		var list []mergeRequest
		if err := r.api(ctx, fmt.Sprintf("/merge_requests?state=opened&per_page=100&page=%d", page), &list); err != nil {
			return false, err
		}
		for _, m := range list {
			key, err := r.issueFor(m)
			if err != nil || key != j.Issue {
				continue
			}
			if found.IID != 0 || m.Author != r.Owner || m.Target != r.Target || m.Project <= 0 || m.Project != m.Destination {
				return false, errors.New("conflicting existing implementation")
			}
			found = m
		}
		if len(list) < 100 {
			break
		}
		if page >= 10 {
			return false, errors.New("incomplete MR inventory")
		}
	}
	if found.IID == 0 && j.Path == "" {
		for _, line := range strings.Split(git(r.Repo, "worktree", "list", "--porcelain"), "\n") {
			if branch, ok := strings.CutPrefix(line, "branch refs/heads/"); ok {
				if id, _ := r.issueFor(mergeRequest{Source: branch}); id == j.Issue && branch != j.Branch {
					return false, errors.New("existing issue checkout without matching MR")
				}
			}
		}
		return false, nil
	}
	if found.IID == 0 {
		return false, nil
	}
	temp := factoryJob{Key: j.Key, Route: j.Route, Policy: j.Policy, Issue: j.Issue, MR: found.IID, Branch: found.Source, Base: found.SHA, Event: &eventRun{Session: "new"}}
	if err := q.bind(ctx, r, &temp); err != nil {
		return false, err
	}
	status, err := gitResult(temp.Path, "status", "--porcelain")
	if err != nil || strings.TrimSpace(status) != "" {
		return false, errors.New("existing MR checkout is not clean")
	}
	if j.Path != "" && !same(j.Path, temp.Path) {
		return false, errors.New("implementation directory mismatch")
	}
	j.Path = temp.Path
	j.MR = temp.MR
	j.Branch = temp.Branch
	j.InitialBranch = ""
	for _, prior := range q.list() {
		if prior.Key == j.Key || prior.Route != j.Route || prior.Issue != j.Issue || !r.author(prior.Flow) {
			continue
		}
		if prior.Policy != j.Policy || prior.Action != "" || prior.State != "completed" || prior.MR != j.MR || prior.Cleaned || !same(prior.Path, j.Path) {
			return false, errors.New("existing delivery held or changed")
		}
		j.Thread = implementerThread(prior)
	}
	if j.Thread == "" {
		return false, errors.New("existing change has no verified writer")
	}
	j.Implementer = j.Thread
	j.Run.Writer = j.Thread
	return true, q.pin(ctx, r, j, temp.Base)
}

var errWriterLease = errors.New("Codex thread still has a writer")

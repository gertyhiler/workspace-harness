package app

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// CI belongs to the implementation job. Only the reviewer gets a fresh thread.
// Persist the intent before polling so recovery never needs to repeat a turn.
type ciSnapshot struct {
	Source, Target, Pipeline, Result, Details string
	Draft, Assigned                           bool
}

var fullCommit = regexp.MustCompile("^[a-f0-9]{40}$")

const receiptPrefix = "WH-CI/1 "

func lastLine(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	return lines[len(lines)-1]
}
func (r route) snapshot(ctx context.Context, j factoryJob) (ciSnapshot, error) {
	if err := r.checkOrigin(); err != nil {
		return ciSnapshot{}, err
	}
	if j.MR <= 0 || j.Branch == "" || j.Branch == r.Target || git(j.Path, "branch", "--show-current") != j.Branch || git(j.Path, "rev-parse", "HEAD") != j.Run.Candidate.Source {
		return ciSnapshot{Result: "identity"}, nil
	}
	if r.codeProvider() == "github" {
		var pr githubPR
		err := provider(ctx, r.Repo, &pr, "gh", "pr", "view", strconv.Itoa(j.MR), "--repo", "github.com/"+r.Repository, "--json", "number,state,headRefName,baseRefName,headRefOid,baseRefOid,isDraft,isCrossRepository,statusCheckRollup,reviewDecision,mergeable")
		if err != nil {
			return ciSnapshot{}, err
		}
		if pr.Number != j.MR || pr.State != "OPEN" || pr.IsCrossRepository || pr.HeadRefName != j.Branch || pr.BaseRefName != r.Target {
			return ciSnapshot{Result: "identity"}, nil
		}
		return pr.snapshot(), nil
	}
	m, err := r.mr(ctx, j.MR)
	if err != nil {
		return ciSnapshot{}, err
	}
	if m.IID != j.MR || m.State != "opened" || m.Source != j.Branch || m.Target != r.Target || m.Project <= 0 || m.Project != m.Destination {
		return ciSnapshot{Result: "identity"}, nil
	}
	key, bindingErr := r.issueFor(m)
	if bindingErr != nil || r.Owner.ID > 0 && m.Author != r.Owner {
		return ciSnapshot{Result: "MR owner or issue mismatch"}, nil
	}
	if key != j.Issue {
		if r.Tracker != "jira" {
			return ciSnapshot{Result: "MR issue mismatch"}, nil
		}
		t, err := r.ticket(ctx, j.Issue)
		if err != nil {
			return ciSnapshot{}, err
		}
		if key != t.Parent {
			return ciSnapshot{Result: "MR parent mismatch"}, nil
		}
	}
	var branch struct{ Commit struct{ ID string } }
	if err = r.api(ctx, "/repository/branches/"+url.PathEscape(r.Target), &branch); err != nil {
		return ciSnapshot{}, err
	}
	s := ciSnapshot{Source: m.SHA, Target: branch.Commit.ID, Draft: m.Draft, Assigned: r.Reviewer == "" || slices.ContainsFunc(m.Reviewers, func(v struct{ Username string }) bool { return v.Username == r.Reviewer })}
	p := m.Pipeline
	if p == nil || p.ID <= 0 || p.SHA != m.SHA {
		s.Result = "missing or stale pipeline"
		return s, nil
	}
	base := "https://" + r.Host + "/" + r.Repository + "/-/"
	s.Pipeline = base + "pipelines/" + strconv.Itoa(p.ID)
	switch p.Status {
	case "created", "waiting_for_resource", "preparing", "pending", "running", "scheduled":
		s.Result = "pending"
	case "success":
		s.Result = "green"
	case "failed":
		var jobs []struct {
			ID     int
			Allow  bool `json:"allow_failure"`
			Status string
		}
		if err := r.api(ctx, fmt.Sprintf("/pipelines/%d/jobs?scope%%5B%%5D=failed&per_page=100", p.ID), &jobs); err != nil {
			return s, err
		}
		for _, job := range jobs {
			if job.Status == "failed" && job.ID > 0 && !job.Allow {
				s.Details += base + "jobs/" + strconv.Itoa(job.ID) + "\n"
			}
		}
		if s.Details == "" {
			s.Result = "missing failed job evidence"
		} else {
			s.Result = "failed"
		}
	default:
		s.Result = "pipeline " + p.Status
	}
	return s, nil
}
func (p githubPR) snapshot() ciSnapshot {
	s := ciSnapshot{Source: p.HeadRefOid, Target: p.BaseRefOid, Draft: p.IsDraft, Result: "green"}
	var ids []string
	pending, blocked := false, false
	for _, job := range p.StatusCheckRollup {
		link := job.DetailsURL
		if link == "" {
			link = job.TargetURL
		}

		if !strings.HasPrefix(link, "https://") {
			blocked = true
		}
		ids = append(ids, link)
		switch {
		case job.State == "FAILURE" || job.Conclusion == "FAILURE":
			s.Details += link + "\n"
		case job.State == "SUCCESS" || job.Status == "COMPLETED" && job.Conclusion == "SUCCESS":
		case job.State == "PENDING" || job.Status == "QUEUED" || job.Status == "IN_PROGRESS" || job.Status == "PENDING" || job.Status == "WAITING":
			pending = true
		default:
			blocked = true
		}
	}
	slices.Sort(ids)
	s.Pipeline = strings.Join(ids, ",")
	switch {
	case len(ids) == 0:
		s.Result = "missing or stale pipeline"
	case blocked:
		s.Result = "cancelled or unsupported check"
	case pending:
		s.Result = "pending"
	case s.Details != "":
		s.Result = "failed"
	case p.Mergeable == "UNKNOWN":
		s.Result = "pending"
	case p.IsDraft || p.Mergeable != "MERGEABLE" || p.ReviewDecision == "CHANGES_REQUESTED":
		s.Result = "PR needs owner attention"
	}
	return s
}

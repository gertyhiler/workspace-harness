package app

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
)

func (r route) deployment(ctx context.Context, j factoryJob) (string, error) {
	p := j.Run
	d := p.Deploy
	bad := errors.New("deployment identity or environment not verified")
	if d == nil || d.ID <= 0 || !fullCommit.MatchString(d.SHA) || d.Ref == "" || d.Ref == r.Target {
		return "", bad
	}
	var remote struct {
		ID               int
		SHA, Ref, Status string
		Project          int `json:"project_id"`
	}
	path := fmt.Sprintf("/pipelines/%d", d.ID)
	if e := r.api(ctx, path, &remote); e != nil {
		return "", e
	}
	m, e := r.mr(ctx, j.MR)
	if e != nil || remote.ID != d.ID || remote.Ref != d.Ref || remote.SHA != d.SHA || remote.Project <= 0 || remote.Project != m.Project || m.SHA != p.Candidate.Source || !m.Draft {
		return "", bad
	}
	var head struct{ Commit struct{ ID string } }
	if r.api(ctx, "/repository/branches/"+url.PathEscape(d.Ref), &head) != nil || head.Commit.ID != d.SHA {
		return "", bad
	}
	if d.SHA != p.Candidate.Source {
		var base struct{ ID string }
		if r.api(ctx, "/repository/merge_base?refs%5B%5D="+d.SHA+"&refs%5B%5D="+p.Candidate.Source, &base) != nil || base.ID != p.Candidate.Source {
			return "", bad
		}
	}
	switch remote.Status {
	case "created", "pending", "scheduled", "preparing", "waiting_for_resource", "running":
		return "pending", nil
	case "failed", "canceled":
		return remote.Status, nil
	case "success":
		var list []struct {
			SHA, Status string
			Environment struct{ Name string }
			Deployable  struct{ Pipeline pipelineRef }
		}
		if e := r.api(ctx, "/deployments?order_by=id&sort=desc&per_page=100&environment="+url.QueryEscape(p.Environment), &list); e != nil {
			return "", e
		}
		if len(list) > 0 && list[0].Environment.Name == p.Environment && list[0].SHA == d.SHA && list[0].Status == "success" && list[0].Deployable.Pipeline.ID == d.ID {
			return "success", nil
		}
	}
	return "", bad
}

func (r route) effect(ctx context.Context, j *factoryJob, step processStep, out stepResult) error {
	p := j.Run
	s, e := r.fresh(ctx, *j, step.Kind != "report")
	if e != nil {
		return e
	}
	if e = r.proofs(ctx, *j); e != nil {
		return e
	}
	if step.Kind == "report" && out.Result == "DONE" {
		return nil
	}
	t, e := r.ticket(ctx, j.Issue)
	if e != nil {
		return e
	}
	switch step.Kind {
	case "handoff":
		if out.Result == "DONE" && !s.Draft && s.Assigned && r.handedOff(t) {
			return nil
		}
	case "deploy":
		if out.Result == "STARTED" && s.Draft && p.Deploy == nil && out.Pipeline != nil && out.Pipeline.Ref == step.Ref && r.guard(step, t) {
			p.Deploy = out.Pipeline
			p.Environment = step.Environment
			_, e = r.deployment(ctx, *j)
			return e
		}
	case "notify":
		if out.Result != "DONE" || !s.Draft || out.Comment <= 0 || t.Assignee != step.Recipient || !r.gate(t, "handoff") || p.DeployState != "success" {
			break
		}
		if state, e := r.deployment(ctx, *j); e != nil || state != "success" {
			break
		}
		var x struct {
			Key    string
			Fields struct {
				Comment struct {
					Comments []struct {
						ID, Body string
						Author   struct{ Name, AccountID string }
					}
				}
			}
		}
		if _, e := jiraCall(ctx, "jira_get_issue", obj{"issueKey": j.Issue, "fields": []string{"comment"}}, &x); e != nil {
			return e
		}
		link := fmt.Sprintf("https://%s/%s/-/pipelines/%d", r.Host, r.Repository, p.Deploy.ID)
		for _, c := range x.Fields.Comment.Comments {
			if x.Key == j.Issue && c.ID == fmt.Sprint(out.Comment) && (c.Author.Name == step.Account || c.Author.AccountID == step.Account) && strings.Contains(c.Body, step.Mention) && exactLink(c.Body, link) && strings.Contains(c.Body, step.Scenario) && strings.Contains(c.Body, p.ID) {
				p.Notified = true
				return nil
			}
		}
	}
	return errors.New("step result or effect readback rejected")
}

func (q queue) verify(ctx context.Context, r route, j *factoryJob) {
	defer func() { q.save(*j) }()
	p := j.Run
	if p != nil && p.Publishing {
		q.recoverReceipt(ctx, r, j)
		return
	}
	if p == nil || p.Wait == nil {
		j.block("unbound wait")
		return
	}
	now := time.Now().Unix()
	w := p.Wait
	status := "timeout"
	details := w.Name
	if now < w.Deadline {
		s, e := r.fresh(ctx, *j, w.Ref == "event.output.deploy_pipeline")
		if e != nil {
			j.block(e.Error())
			return
		}
		if w.Ref == "event.output.deploy_pipeline" {
			status, e = r.deployment(ctx, *j)
			if e != nil {
				j.block(e.Error())
				return
			}
			details = ticketData(p.Deploy)
		} else {
			if p.Candidate.Pipeline == "" {
				p.Candidate.Pipeline = s.Pipeline
			}
			p.Candidate.Result = s.Result
			details = s.Pipeline + " " + s.Details
			switch s.Result {
			case "pending", "missing or stale pipeline":
				status = "pending"
			case "green":
				status = "success"
			case "failed":
				status = "failed"
			case "pipeline canceled", "pipeline cancelled":
				status = "canceled"
			default:
				j.block(s.Result)
				return
			}
		}
		if status == "pending" {
			j.Due = min(now+30, w.Deadline)
			return
		}
	}
	if w.Ref == "event.output.deploy_pipeline" {
		p.DeployState = status
	}
	j.advance(r, processEvent{Kind: "ci.completed", Workflow: p.Step, Wait: w.Name, Status: status, Details: status + " " + details}, now)
}

func exactLink(text, link string) bool {
	return regexp.MustCompile(`(^|[[:space:]<(\[|])` + regexp.QuoteMeta(link) + `($|[[:space:]>\])|])`).MatchString(text)
}

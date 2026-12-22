package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
)

func normalized(k string) string {
	switch k {
	case "gitlab.mr.comment.created", "gitlab.issue.comment.created":
		return "comment.created"
	case "gitlab.issue.opened":
		return "issue.created"
	case "gitlab.mr.review.submitted":
		return "review.submitted"
	case "gitlab.mr.approved":
		return "review.approved"
	case "jira.entered":
		return "issue.entered"
	}
	return k
}
func eventSubject(v eventRule) string {
	if strings.HasPrefix(v.Event, "gitlab.mr.") {
		return "change"
	}
	if strings.HasPrefix(v.Event, "gitlab.issue.") {
		return "issue"
	}
	return v.Subject
}
func (r route) codeProvider() string {
	for _, s := range r.Sources {
		if slices.Contains(s.Resources, "changes") {
			return s.Provider
		}
	}
	if len(r.Sources) == 0 {
		return r.Tracker
	}
	return ""
}
func (r route) validateEvent(v eventRule) error {
	kind := normalized(v.Event)
	if !slices.Contains([]string{"", "issue", "change"}, v.Subject) {
		return errors.New("unsupported subject")
	}
	if v.Action.Busy == "interrupt" && (v.Action.Command == "" || kind != "comment.created") {
		return errors.New("interrupt requires an explicit owner command")
	}
	if (factoryJob{Flow: v.Action.Workflow}).implementation() && !r.supportsImplementation() {
		return errors.New("unsupported implementation source")
	}
	if kind == "issue.entered" {
		if v.Action.RequireApproval || v.Action.RequireOwnerMR || v.Action.Session != "" || v.Action.Reaction != "" || v.Action.Busy != "" || v.Subject == "change" {
			return errors.New("JQL supports a named workflow only")
		}
		if v.JQL == "" || r.Tracker != "jira" || v.Action.Workflow == "" {
			return errors.New("issue.entered requires Jira, JQL and workflow")
		}
		return nil
	}
	if v.JQL != "" {
		return errors.New("JQL requires issue.entered")
	}
	if kind == "ci.completed" && (v.Action.Workflow == "" || v.Action.Busy == "interrupt") {
		return errors.New("CI requires a named, non-interrupting workflow")
	}
	if v.Action.Command != "" && kind != "comment.created" {
		return errors.New("commands require a comment")
	}
	if v.Action.RequireApproval && r.codeProvider() != "gitlab" {
		return errors.New("approval verification requires GitLab")
	}
	if v.Action.Reaction != "" && kind != "comment.created" {
		return errors.New("reactions require comments")
	}
	switch kind {
	case "comment.created", "review.submitted", "review.approved", "issue.created", "issue.closed", "issue.status.changed", "change.opened", "change.closed", "change.merged", "ci.completed", "change.updated", "label.added", "label.removed", "field.changed", "issue.updated", "issue.assignee.changed", "comment.updated":
	default:
		return fmt.Errorf("unsupported event %q", v.Event)
	}
	if kind == "change.closed" || kind == "change.merged" || kind == "issue.closed" {
		if v.Action.Session == "implementer" || v.Action.Workflow == "" || r.Flows[v.Action.Workflow].Sandbox != "read-only" {
			return errors.New("closed events require a new read-only workflow")
		}
	}
	if len(r.Sources) == 0 {
		return nil
	}
	for _, s := range r.Sources {
		for _, res := range s.Resources {
			switch res {
			case "ci":
				if kind == "ci.completed" {
					return nil
				}
			case "changes":
				if (strings.HasPrefix(kind, "change.") && (kind != "change.updated" || s.Provider == "github")) || kind == "review.submitted" || kind == "review.approved" && s.Provider == "gitlab" || kind == "comment.created" && eventSubject(v) != "issue" {
					return nil
				}
			case "issues":
				if s.Provider == "jira" {
					continue
				}
				if kind == "issue.created" || kind == "issue.closed" || kind == "issue.status.changed" || kind == "comment.created" && eventSubject(v) != "change" {
					return nil
				}
				if s.Provider == "github" && slices.Contains([]string{"issue.updated", "issue.assignee.changed", "label.added", "label.removed", "comment.updated"}, kind) {
					return nil
				}
			case "projects":
				continue
			}
		}
	}
	return fmt.Errorf("no configured source offers %s", kind)
}

func (q queue) deliver(ctx context.Context, r route, a activity) error {
	receipt := fmt.Sprintf("declined:%s:%s:%s:%d", r.key(), a.Provider, a.Kind, a.ID)
	if q.get(receipt) != "" {
		return nil
	}
	err := q.consume(ctx, r, a, false)
	var blocked rejected
	if errors.As(err, &blocked) {
		q.set(receipt, err.Error())
		q.set("rejected:"+r.key(), err.Error())
		return nil
	}
	return err
}

// Only observe CI on already bound, same-repository changes. Use the
// provider's pipeline identity and revision, never a mutable branch alone.
func (q queue) candidates(ctx context.Context, r route, s source, mode string) error {
	if !slices.Contains(s.Resources, "ci") {
		return nil
	}
	interested := false
	for _, v := range r.Rules {
		if v.Event == "ci.completed" {
			interested = true
		}
	}
	if !interested {
		return nil
	}
	if e := r.identity(ctx); e != nil {
		return e
	}
	seen := map[int]bool{}
	for _, j := range q.list() {
		if j.Route != r.key() || j.Policy != r.digest() || j.MR < 1 || j.Cleaned || seen[j.MR] {
			continue
		}
		seen[j.MR] = true
		m, e := r.mr(ctx, j.MR)
		if e != nil {
			return e
		}
		if m.State != "opened" || m.IID != j.MR || m.Project == 0 || m.Project != m.Destination || m.Target != r.Target {
			continue
		}
		if s.Provider == "github" {
			m.Pipeline, e = r.ghChecks(ctx, m)
			if e != nil {
				return e
			}
		}
		p := m.Pipeline
		if p == nil || p.ID <= 0 || p.SHA != m.SHA || !slices.Contains([]string{"success", "failed", "canceled"}, p.Status) {
			continue
		}
		k := fmt.Sprintf("ci:%s:%d", r.key(), j.MR)
		sig := fmt.Sprint(p.ID, "/", p.SHA, "/", p.Status)
		if mode == "poll" && q.get(k) != sig {
			if e = q.deliver(ctx, r, activity{Provider: s.Provider, ID: p.ID, MR: j.MR, Kind: "ci.completed", Status: p.Status, SHA: p.SHA}); e != nil {
				return e
			}
		}
		if mode != "preview" {
			q.set(k, sig)
		}
	}
	return nil
}

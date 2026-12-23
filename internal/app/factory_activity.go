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
	if r.author(v.Action.Workflow) && !r.supportsImplementation() {
		return errors.New("unsupported implementation source")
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
	case "comment.created", "review.submitted", "review.approved", "issue.created", "issue.closed", "issue.status.changed", "change.opened", "change.closed", "change.merged", "change.updated", "label.added", "label.removed", "field.changed", "issue.updated", "issue.assignee.changed", "comment.updated":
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

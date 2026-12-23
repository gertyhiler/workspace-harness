package app

import (
	"errors"
	"slices"
	"strings"
)

func (r route) validateStages() error {
	if r.staged() && (r.Text["delivery"] == "" || r.Text["check-release"] == "") {
		return errors.New("ci-review requires registered delivery and check-release workflows")
	}
	return nil
}

// An event can request an assessment without granting write access to the
// branch. A held delivery must not be reopened via a second queue key.
func deliveryAllowed(r route, j factoryJob, t ticket, jobs []factoryJob) bool {
	if t.State != "opened" {
		return false
	}
	if j.Request != nil && j.Request.Prompt != "" && r.Rules[j.Request.Rule].Action.Command != "" {
		return false
	}
	source := j.CI.Source
	if j.Request != nil && j.Request.Source.MR == j.MR && j.Request.Source.SHA != "" {
		// WAIT_CI may point at an authorized repair of the requested revision.
		source = j.Request.Source.SHA
	}
	approved := singleLabel(t, "ready-for-agent") && r.eligible(t) == "delivery"
	for _, old := range jobs {
		if old.Route != j.Route || old.Issue != j.Issue || !old.implementation() {
			continue
		}
		if old.Action == "pause" || old.Action == "cancel" {
			return false
		}
		if old.Key == j.Key {
			continue
		}
		if old.State == "paused" || old.State == "cancelled" {
			return false
		}
		if old.Request != nil && old.Request.Source.MR > 0 && (old.CI == nil || old.CI.AssessmentOnly) {
			continue
		}
		if old.State == "waiting_input" || old.State == "failed" {
			return false
		}
		if old.MR == j.MR && old.Policy == j.Policy && old.State == "completed" && old.CI != nil && old.CI.Phase == "done" && old.CI.Source == source && singleLabel(t, "ready-for-human") {
			approved = true
		}
	}
	return approved
}

// Reuse only a persisted independent review bound to this exact snapshot.
// reviewProof re-reads its GitLab note at dispatch and completion.
func (j *factoryJob) reuseReview(jobs []factoryJob) {
	c := j.CI
	for i := len(jobs) - 1; i >= 0; i-- {
		old := jobs[i]
		p := old.CI
		if p == nil || old.Key == j.Key || old.Route != j.Route || old.Policy != j.Policy || old.Issue != j.Issue || old.MR != j.MR || p.Source != c.Source || p.Target != c.Target || p.Pipeline != c.Pipeline {
			continue
		}
		if p.ReviewNote > 0 && p.Reviewer != "" && p.ReviewBody != "" && p.Phase == "done" {
			c.ReviewNote, c.Reviewer, c.ReviewBody = p.ReviewNote, p.Reviewer, p.ReviewBody
			j.ReviewRounds = old.ReviewRounds
		}
		return
	}
}
func (r route) reviewReturn(j factoryJob) bool {
	ev := j.Event
	if ev == nil || ev.Session != "implementer" || ev.Interrupt || !slices.Contains(r.Trusted, ev.Source.Author.ID) {
		return false
	}
	a := r.Rules[ev.Rule].Action
	if !a.ReturnToDelivery || a.Command != "" || a.Prompt == "" {
		return false
	}
	if ev.Source.Decision == "requested_changes" {
		return normalized(ev.Source.Kind) == "review.submitted"
	}
	// A generic comment prompt must never acquire delivery permissions.
	if normalized(ev.Source.Kind) != "comment.created" || !strings.Contains(ev.Source.Body, "Review: Changes required") || !slices.Contains(strings.Fields(ev.Source.Body), "@"+r.Owner.Username) {
		return false
	}
	return true
}

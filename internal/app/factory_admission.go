package app

import (
	"slices"
	"strings"
)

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
	if r.Feedback == "" || normalized(ev.Source.Kind) != "comment.created" || !strings.Contains(ev.Source.Body, r.Feedback) || !slices.Contains(strings.Fields(ev.Source.Body), "@"+r.Owner.Username) {
		return false
	}
	return true
}

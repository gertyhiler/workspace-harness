package app

import "testing"

func TestStageFeedback(t *testing.T) {
	r := ruleFixture(t)
	r.Owner.Username = "operator"
	r.Trusted = []int{r.Owner.ID}
	r.Rules["return"] = r.Rules["review"]
	var j factoryJob
	j.Event = &eventRun{Rule: "return", Session: "implementer", Source: activity{Kind: "gitlab.mr.comment.created", Body: "@operator Review: Changes required", Author: r.Owner}}
	if r.reviewReturn(j) {
		t.Fatal("generic rule escalated")
	}
	rule := r.Rules["return"]
	rule.Action.ReturnToDelivery = true
	r.Rules["return"] = rule
	if !r.reviewReturn(j) {
		t.Fatal("missing trusted feedback")
	}
	j.Event.Source.Body = "@operator No changes required"
	if r.reviewReturn(j) {
		t.Fatal("unrelated comment escalated")
	}
}

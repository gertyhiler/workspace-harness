package app

import (
	"context"
	"strings"
	"testing"
)

func TestStageAdmission(t *testing.T) {
	r, j, s := loopFixture(t)
	r.Triggers = map[string]trigger{"ready": {When: `"ready-for-agent" in issue.labels`, Workflow: "delivery"}}
	r.Rules["cmd"] = eventRule{Action: ruleAction{Command: "command"}}
	j.Request = &eventRun{Source: activity{Author: r.Owner}, Rule: "cmd"}
	j.CI.Manual = true
	j.CI.Stage = "check-release"
	ready := ticket{State: "opened", Labels: []string{"ready-for-agent"}}
	if !deliveryAllowed(r, j, ready, nil) {
		t.Fatal("approved delivery rejected")
	}
	old := j
	old.Key = "other"
	old.Request = nil
	old.State = "paused"
	if deliveryAllowed(r, j, ready, []factoryJob{old}) || deliveryAllowed(r, j, ticket{State: "opened", Labels: []string{"needs-info"}}, nil) {
		t.Fatal("hold bypassed")
	}
	old.Request = &eventRun{Source: activity{Issue: j.Issue}}
	if deliveryAllowed(r, j, ready, []factoryJob{old}) {
		t.Fatal("paused issue-command delivery bypassed")
	}
	old.State = "completed"
	prior := *j.CI
	old.CI = &prior
	old.CI.Phase = "done"
	old.CI.Source = strings.Repeat("d", 40)
	j.Request.Source.MR = j.MR
	j.Request.Source.SHA = old.CI.Source
	human := ticket{State: "opened", Labels: []string{"ready-for-human"}}
	if !deliveryAllowed(r, j, human, []factoryJob{old}) {
		t.Fatal("lost authorization after repair push")
	}
	j.Request.Source.SHA = strings.Repeat("e", 40)
	if deliveryAllowed(r, j, human, []factoryJob{old}) {
		t.Fatal("foreign revision authorized")
	}
	j.Request.Prompt = "Leave Draft unchanged"
	if deliveryAllowed(r, j, ready, nil) {
		t.Fatal("limited request escalated")
	}
	j.CI.AssessmentOnly = true
	if !strings.Contains(assignment(j, r), j.Request.Prompt) {
		t.Fatal("missing owner restriction")
	}
	n := loopNote(t, r, &j, "checker", "CHANGES", 17)
	n.Body = j.receipt() + "CHANGES\n@operator Review: Changes required\nFix."
	j.advanceCI(r, s, &n)
	if j.CI.Phase != "done" || j.State != "completed" || !strings.Contains(j.Reason, "assessment only") {
		t.Fatal(j.Reason)
	}
}
func TestStageManualProof(t *testing.T) {
	r, j, s := loopFixture(t)
	j.CI.Manual = true
	j.CI.Stage = "check-release"
	n := loopNote(t, r, &j, "checker", "GO", 21)
	s.Draft = false
	s.Assigned = true
	j.advanceCI(r, s, &n)
	if j.State != "waiting_input" {
		t.Fatal("unreviewed manual GO")
	}
}
func TestStageConfigAndPin(t *testing.T) {
	r, _, s := loopFixture(t)
	for _, name := range []string{"delivery", "check-release"} {
		saved := r.Text[name]
		delete(r.Text, name)
		if r.validateStages() == nil {
			t.Fatal(name)
		}
		r.Text[name] = saved
	}
	q, e := openQueue()
	if e != nil {
		t.Fatal(e)
	}
	defer q.Close()
	for _, text := range []string{"Check {mr.url} {mr.sha}", "Assess this candidate"} {
		r.Text["check-release"] = text
		if _, e = q.enqueue(r, "11", "check-release", false); e == nil {
			t.Fatal("unpinned assessment")
		}
		if _, e = q.enqueueWith(r, "11", "check-release", false, selection{CandidateMR: 7, CandidateSHA: s.Source}); e != nil {
			t.Fatal(e)
		}
	}
}
func TestStageFeedback(t *testing.T) {
	r, j, _ := loopFixture(t)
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
func TestLoopCancelledPublication(t *testing.T) {
	r, j, _ := loopFixture(t)
	q, e := openQueue()
	if e != nil {
		t.Fatal(e)
	}
	defer q.Close()
	j.Thread = "checker"
	j.Turn = "active"
	q.save(j)
	q.finish(context.Background(), r, &j, codexTurn{Status: "interrupted"})
	if j.State != "waiting_input" || !strings.Contains(j.Reason, "incomplete") {
		t.Fatal(j.Reason)
	}
}

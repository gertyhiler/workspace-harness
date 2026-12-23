package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func loopFixture(t *testing.T) (route, factoryJob, ciSnapshot) {
	t.Helper()
	r, j, s := ciFixture(t)
	r.Tracker = "gitlab"
	r.Text["ci-review"] = "review {mr.url}"
	r.Text["ci-check-release"] = "release {mr.url}"
	r.Flows["ci-review"] = policy{Model: "reviewer"}
	s.Draft = true
	s.Assigned = false
	j.advanceCI(r, s, nil)
	if j.stage(r) != "ci-review" || j.Thread != "" || j.turnPolicy(r).Model != "reviewer" || j.CI.Stage != "ci-review" {
		t.Fatal(j)
	}
	return r, j, s
}
func loopNote(t *testing.T, r route, j *factoryJob, thread, decision string, id int) gitNote {
	t.Helper()
	j.Thread = thread
	j.Evidence = fmt.Sprintf("%s %d", decision, id)
	j.handoffCI(r)
	if j.CI.Phase != "proof" {
		t.Fatal(j.Reason)
	}
	return gitNote{ID: id, IID: j.MR, Author: r.Owner, Kind: "MergeRequest", Body: j.receipt() + decision + "\nTREE " + git(j.Path, "rev-parse", "HEAD^{tree}") + "\nReviewed exact candidate."}
}
func TestLoopProofAndHandoff(t *testing.T) {
	r, j, s := loopFixture(t)
	n := loopNote(t, r, &j, "reviewer", "GO", 14)
	j.advanceCI(r, s, &n)
	if j.CI.Reviewer != "reviewer" || j.CI.ReviewNote != 14 || j.Thread != "" || j.ReviewRounds != 1 || !strings.Contains(assignment(j, r), "note 14") || j.stage(r) != "ci-check-release" {
		t.Fatal(j)
	}
	n = loopNote(t, r, &j, "checker", "GO", 15)
	for _, bad := range []ciSnapshot{s, {Source: s.Source, Target: s.Target, Pipeline: s.Pipeline, Result: "green", Assigned: true, Draft: true}, {Source: s.Source, Target: s.Target, Pipeline: s.Pipeline, Result: "green"}} {
		x := j
		c := *x.CI
		x.CI = &c
		x.advanceCI(r, bad, &n)
		if x.State != "waiting_input" {
			t.Fatal(x)
		}
	}
	s.Assigned = true
	s.Draft = false
	j.advanceCI(r, s, &n)
	if j.State != "completed" || j.Thread != "author" || j.ReviewThread != "checker" {
		t.Fatal(j)
	}
}
func TestLoopChangesAtEitherStage(t *testing.T) {
	for _, release := range []bool{false, true} {
		r, j, s := loopFixture(t)
		if release {
			n := loopNote(t, r, &j, "reviewer", "GO", 14)
			j.advanceCI(r, s, &n)
		}
		n := loopNote(t, r, &j, "another", "CHANGES", 17)
		n.Body = j.receipt() + "CHANGES\n@operator Review: Changes required\nNO-GO fix test."
		j.advanceCI(r, s, &n)
		if j.Thread != "author" || j.CI.Phase != "repair" || !strings.Contains(assignment(j, r), "fix test") {
			t.Fatal(j)
		}
		j.Evidence = "WAIT_CI 7 " + s.Source
		j.handoffCI(r)
		j.advanceCI(r, s, nil)
		if j.ReviewRounds != 2 || j.stage(r) != "ci-review" || j.CI.Note != 0 || j.CI.ReviewNote != 0 {
			t.Fatal(j)
		}
	}
}
func TestLoopFailClosed(t *testing.T) {
	for _, bad := range []string{"invalid", "blocked", "target", "same thread", "missing"} {
		r, j, s := loopFixture(t)
		decision := "GO"
		if bad == "blocked" {
			decision = "BLOCKED"
		}
		n := loopNote(t, r, &j, "reviewer", decision, 18)
		switch bad {
		case "invalid":
			n.Author.ID++
		case "target":
			s.Target = strings.Repeat("b", 40)
		case "missing":
			n.Body = ""
		}
		j.advanceCI(r, s, &n)
		if bad == "target" {
			if j.State != "waiting_external" || j.CI.ReviewNote != 0 {
				t.Fatal(j)
			}
			continue
		}
		if bad == "same thread" {
			j.Thread = "reviewer"
			j.Evidence = "GO 19"
			j.handoffCI(r)
		}
		if j.State != "waiting_input" {
			t.Fatal(j)
		}
	}
}
func TestLoopManualNeedsReview(t *testing.T) {
	r, j, s := loopFixture(t)
	j.CI.Manual = true
	j.CI.Stage = "check-release"
	j.ReviewRounds = 0
	j.Request = &eventRun{Source: activity{Note: 83}}
	if !strings.Contains(assignment(j, r), "request-83") {
		t.Fatal(assignment(j, r))
	}
	n := loopNote(t, r, &j, "checker", "NEEDS_REVIEW", 21)
	j.advanceCI(r, s, &n)
	j.advanceCI(r, s, nil)
	if j.CI.Manual || j.ReviewRounds != 1 || j.stage(r) != "ci-review" {
		t.Fatal(j)
	}
}

func TestLoopGitLabReadback(t *testing.T) {
	r, j, s := loopFixture(t)
	r.Repository = "example/billing"
	r.Target = "target"
	r.Reviewer = "human"
	r.Host = "gitlab.example.org"
	if _, err := gitResult(r.Repo, "remote", "add", "origin", "https://"+r.Host+"/"+r.Repository); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("PROOFS", dir)
	script := `#!/bin/sh
case "$*" in
 */issues/11) echo '{"iid":11,"state":"opened","labels":["ready-for-human"]}';;
 */notes/16) cat "$PROOFS/16";;
 *" --method POST "*) cat "$PROOFS/16";;
 */notes/14) cat "$PROOFS/14";;
 */notes/15) cat "$PROOFS/15";;
 */notes\?*) printf '%s' "[$(cat "$PROOFS/14")]";;
 */branches/target) echo '{"commit":{"id":"` + s.Target + `"}}';;
 */merge_requests/7) echo '{"iid":7,"author":{"id":7,"username":"operator"},"state":"opened","source_project_id":1,"target_project_id":1,"reviewers":[{"username":"human"}],"source_branch":"` + j.Branch + `","target_branch":"target","sha":"` + s.Source + `","head_pipeline":{"id":9,"sha":"` + s.Source + `","status":"success"}}';;
 *user) echo '{"id":7,"username":"operator"}';;
 *) exit 1;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "glab"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	q, err := openQueue()
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	snap, err := r.snapshot(ctx, j)
	if err != nil {
		t.Fatal(err)
	}
	j.CI.Pipeline = snap.Pipeline
	// An empty feed and lost final report must produce a verified blocker.
	fallback := j
	fc := *j.CI
	fallback.CI = &fc
	fallback.Thread = "checker"
	write(t, filepath.Join(dir, "14"), "")
	notice := gitNote{ID: 16, IID: j.MR, Author: r.Owner, Kind: "MergeRequest", Body: j.receipt() + "BLOCKED\n\n**NO-GO · BLOCKED**\nFactory could not verify a published assessment. Check the evidence before handoff."}
	write(t, filepath.Join(dir, "16"), ticketData(notice))
	if err = r.recoverPublication(ctx, &fallback); err != nil {
		t.Fatal(err)
	}
	fallback.handoffCI(r)
	q.pollCI(ctx, r, &fallback)
	if fallback.State != "waiting_input" || fallback.CI.Note != 16 {
		t.Fatal(fallback.Reason)
	}
	n := loopNote(t, r, &j, "reviewer", "GO", 14)
	write(t, filepath.Join(dir, "14"), ticketData(n))
	j.Evidence = ""
	if err = r.recoverPublication(ctx, &j); err != nil || j.Evidence != "GO 14" {
		t.Fatal(err, j.Evidence)
	}
	q.pollCI(ctx, r, &j)
	j = q.list()[0]
	if j.CI.ReviewNote != 14 || !j.checking() {
		t.Fatal(j.Reason)
	}
	if err := j.confirmDispatch(ctx, r); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "14"), strings.Replace(ticketData(n), "Reviewed", "Updated", 1))
	if err := j.confirmDispatch(ctx, r); err == nil {
		t.Fatal("edited review accepted")
	}
	write(t, filepath.Join(dir, "14"), ticketData(n))
	release := loopNote(t, r, &j, "checker", "GO", 15)
	write(t, filepath.Join(dir, "15"), ticketData(release))
	q.pollCI(ctx, r, &j)
	if j.State != "completed" {
		t.Fatal(j.Reason)
	}
}

func TestLoopPrePushRetry(t *testing.T) {
	r, j, _ := loopFixture(t)
	j.MR = 0
	j.Thread = "author"
	j.CI = &ciRun{Phase: "author", AuthorTurns: 1}
	j.ReviewRounds = 0
	j.Evidence = "unstable hook\nRETRY_VERIFY"
	j.handoffCI(r)
	if j.State != "queued" || j.confirmDispatch(context.Background(), r) != nil {
		t.Fatal(j)
	}
	j.handoffCI(r)
	if j.State != "waiting_input" {
		t.Fatal("repeat loop")
	}
}

func TestRepairRejectedResume(t *testing.T) {
	r, j, s := loopFixture(t)
	j.Thread = "author"
	j.CI.Phase = "repair"
	j.CI.Details = "findings"
	j.state("waiting_input", "Codex thread/resume rejected (-32600)")
	if !j.recoverRejectedResume() || j.State != "queued" {
		t.Fatal(j)
	}
	j.state("waiting_input", "Codex thread/resume rejected (-32600)")
	if j.recoverRejectedResume() {
		t.Fatal("repeat recovery")
	}
	th := codexThread{ID: j.Thread, Cwd: r.Repo, Status: runtimeStatus{Type: "notLoaded"}, Turns: []codexTurn{{Status: "completed", Items: []turnItem{{Type: "agentMessage", Text: "WAIT_CI 7 " + s.Source}}}}}
	if !j.finishedAuthor(th) {
		t.Fatal("expected exact earlier handoff")
	}
	th.Status.Type = "active"
	if j.finishedAuthor(th) {
		t.Fatal("active author")
	}
	th.Status.Type = "idle"
	th.Turns[0].Items[0].Text = "WAIT_CI 8 " + s.Source
	if j.finishedAuthor(th) {
		t.Fatal("unrelated handoff")
	}
}

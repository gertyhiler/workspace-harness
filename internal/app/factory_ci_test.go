package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func ciFixture(t *testing.T) (route, factoryJob, ciSnapshot) {
	t.Helper()
	r := testRoute(t)
	repo(t, r.Repo)
	if _, err := gitResult(r.Repo, "checkout", "-b", "issue-11"); err != nil {
		t.Fatal(err)
	}
	sha := git(r.Repo, "rev-parse", "HEAD")
	r.CI = "check-release"
	r.Owner = actor{7, "operator"}
	r.Trusted = []int{7}
	r.Text["check-release"] = "Check {mr.iid} {mr.sha}"
	r.Flows["check-release"] = policy{Model: "checker"}
	r.Rules = map[string]eventRule{"return": {Event: "comment.created", Subject: "change", When: "event.author.id in trusted_reviewers && owner.username in event.mentions", Action: ruleAction{Prompt: "findings", Session: "implementer"}}}
	j := factoryJob{Key: "work", Route: r.key(), Policy: r.digest(), Flow: "delivery", Issue: "11", Thread: "author", Path: r.Repo, Branch: git(r.Repo, "branch", "--show-current"), Evidence: "done\nWAIT_CI 7 " + sha, CI: &ciRun{Phase: "author", AuthorTurns: 1, AuthorTokens: 18}}
	j.handoffCI(r)
	if j.State != "waiting_external" || j.slot() || j.MR != 7 || j.Implementer != "author" {
		t.Fatal(j)
	}
	return r, j, ciSnapshot{Source: sha, Target: sha, Assigned: true, Pipeline: "https://example.org/jobs/9", Result: "green"}
}
func TestCIWaitRestartAndCapacity(t *testing.T) {
	r, j, s := ciFixture(t)
	q, err := openQueue()
	if err != nil {
		t.Fatal(err)
	}
	j.CI.Since -= 5
	q.save(j)
	q.Close()
	q, err = openQueue()
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	j = q.list()[0]
	other := factoryJob{Key: "next", Issue: "other", State: "queued", Route: j.Route, Policy: j.Policy}
	for _, result := range []string{"missing or stale pipeline", "pending", "cancelled or unsupported check", "pending"} {
		s.Result = result
		j.advanceCI(r, s, nil)
		if j.State != "waiting_external" || j.slot() || j.CI.AuthorTokens != 18 || j.CI.CheckTurns != 0 || j.CI.AuthorTurns != 1 || choose([]factoryJob{j, other}, routes{j.Route: r}, newSlots(), 1, map[string]int64{}, 0) != 1 {
			t.Fatal(j)
		}
	}
	s.Result = "failed"
	s.Details = "https://example.org/jobs/42"
	j.advanceCI(r, s, nil)
	if j.Thread != "author" || j.State != "queued" || j.CI.WaitSeconds < 5 || !strings.Contains(assignment(j, r), s.Details) || !strings.Contains(assignment(j, r), s.Source) {
		t.Fatal(j)
	}
	j.handoffCI(r)
	j.advanceCI(r, s, nil)
	if j.State != "waiting_input" {
		t.Fatal("duplicate failure")
	}
}
func TestCIReleaseReturn(t *testing.T) {
	r, j, s := ciFixture(t)
	j.advanceCI(r, s, nil)
	if j.Thread != "" || implementerThread(j) != "author" || !j.checking() || j.turnPolicy(r).Model != "checker" || strings.Contains(assignment(j, r), "WAIT_CI") {
		t.Fatal(j)
	}
	j.Thread = "check1"
	j.Evidence = "CHANGES 14"
	j.handoffCI(r)
	n := gitNote{Author: r.Owner, ID: 14, IID: 7, Kind: "MergeRequest", Body: j.receipt() + "CHANGES\n@operator Review: Changes required\nFix the boundary test."}
	if err := r.validateReceipt(j, n); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"old", j.receipt() + "CHANGES\n@operator Review: Changes required", strings.Replace(n.Body, "@operator", "@other", 1), strings.Replace(n.Body, "Changes required", "ok", 1)} {
		x := n
		x.Body = bad
		if r.validateReceipt(j, x) == nil {
			t.Fatal(bad)
		}
	}
	x := n
	x.Author.ID = 8
	if r.validateReceipt(j, x) == nil {
		t.Fatal("spoof")
	}
	j.advanceCI(r, s, &n)
	if j.State != "queued" || j.Thread != "author" || !strings.Contains(assignment(j, r), "boundary test") || j.CI.RulePrompt != "findings" {
		t.Fatal(j)
	}
	q, err := openQueue()
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	q.save(j)
	for range 2 {
		if err = q.consume(context.Background(), r, activity{MR: 7, Author: r.Owner, Kind: "gitlab.mr.comment.created", Body: n.Body, ID: 22, Note: 14}, false); err != nil || len(q.list()) != 1 {
			t.Fatal(err)
		}
	}
	j.Evidence = "WAIT_CI 7 " + s.Source
	j.handoffCI(r)
	s.Pipeline += "1"
	j.advanceCI(r, s, nil)
	j.Thread = "check2"
	j.Evidence = "GO 15"
	j.handoffCI(r)
	n.ID = 15
	n.Body = j.receipt() + "GO\nTREE " + git(r.Repo, "rev-parse", "HEAD^{tree}") + "\nVerified tree and gates"
	j.advanceCI(r, s, &n)
	if j.State != "completed" || j.Thread != "author" || j.ReviewThread != "check2" || j.ReviewRounds != 2 {
		t.Fatal(j)
	}
}
func TestCIStaleAndPermission(t *testing.T) {
	r, j, s := ciFixture(t)
	r.CI = "gated"
	j.advanceCI(r, s, nil)
	if j.State != "waiting_input" || j.CI.Phase != "approval" {
		t.Fatal(j)
	}
	q, e := openQueue()
	if e != nil {
		t.Fatal(e)
	}
	defer q.Close()
	j.Action = "authorize " + j.approval()
	q.handle(&j, r)
	if j.CI.Phase != "authorized" {
		t.Fatal(j)
	}
	s.Target = strings.Repeat("a", 40)
	j.advanceCI(r, s, nil)
	if j.State != "waiting_input" || j.ReviewRounds != 0 {
		t.Fatal(j)
	}
	r, j, s = ciFixture(t)
	s.Source = strings.Repeat("c", 40)
	s.Result = "failed"
	j.advanceCI(r, s, nil)
	if j.State != "waiting_input" || j.CI.Phase == "repair" {
		t.Fatal(j)
	}
	r, j, s = ciFixture(t)
	r.CI = "review"
	j.advanceCI(r, s, nil)
	j.Thread = "independent"
	j.Evidence = "PASS " + s.Source
	j.handoffCI(r)
	s.Target = strings.Repeat("e", 40)
	j.advanceCI(r, s, nil)
	if j.State != "waiting_input" {
		t.Fatal(j)
	}
	r, j, s = ciFixture(t)
	j.advanceCI(r, s, nil)
	j.Thread = "author"
	j.Evidence = "GO 72"
	j.handoffCI(r)
	if j.State != "waiting_input" {
		t.Fatal(j)
	}
	r, j, s = ciFixture(t)
	j.advanceCI(r, s, nil)
	j.Thread = "independent"
	j.Evidence = "BLOCKED"
	j.handoffCI(r)
	if j.State != "waiting_input" {
		t.Fatal(j)
	}
	r.CI = ""
	if strings.Contains(assignment(j, r), "WAIT_CI") {
		t.Fatal("unexpected handoff")
	}
}
func TestCIGitLabProof(t *testing.T) {
	r, j, s := ciFixture(t)
	r.Repository = "example/billing"
	r.Target = "target"
	if _, err := gitResult(r.Repo, "remote", "add", "origin", "https://"+r.Host+"/"+r.Repository); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	q, e := openQueue()
	if e != nil {
		t.Fatal(e)
	}
	defer q.Close()
	mr := `{"iid":7,"author":{"id":7,"username":"operator"},"state":"opened","source_project_id":1,"target_project_id":1,"source_branch":"` + j.Branch + `","target_branch":"target","sha":"` + s.Source + `","head_pipeline":{"id":9,"sha":"` + s.Source + `","status":"success"}}`
	script := `#!/bin/sh
case "$*" in
 */issues/11) echo '{"iid":11,"state":"opened","labels":["ready-for-human"]}';;
 */notes/18) cat "$NOTE";;
 */branches/target) echo '{"commit":{"id":"` + s.Target + `"}}';;
 */merge_requests/7) echo '` + mr + `';;
 *user) echo '{"id":7,"username":"operator"}';;
 *) exit 1;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "glab"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NOTE", filepath.Join(dir, "receipt"))
	for _, bad := range []string{strings.Replace(script, `"id":7`, `"id":9`, 1), strings.Replace(script, "issue-11", "issue-12", 1)} {
		if err := os.WriteFile(filepath.Join(dir, "glab"), []byte(bad), 0700); err != nil {
			t.Fatal(err)
		}
		if snap, err := r.snapshot(context.Background(), j); err != nil || snap.Result == "green" {
			t.Fatalf("foreign MR accepted %v %v", snap, err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "glab"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	q.verify(context.Background(), r, &j)
	if !j.checking() || j.CI.Polls != 1 {
		t.Fatal(j)
	}
	if err := j.confirmDispatch(context.Background(), r); err != nil {
		t.Fatal(err)
	}
	j.Thread = "independent"
	j.Evidence = "GO 18"
	j.handoffCI(r)
	b, _ := json.Marshal(map[string]any{"id": 18, "noteable_iid": 7, "noteable_type": "MergeRequest", "author": r.Owner, "body": j.receipt() + "GO\nTREE " + git(r.Repo, "rev-parse", "HEAD^{tree}") + "\nverified evidence"})
	write(t, os.Getenv("NOTE"), string(b))
	q.verify(context.Background(), r, &j)
	if q.list()[0].State != "completed" {
		t.Fatal(j)
	}
}
func TestCIGithubChecks(t *testing.T) {
	for state, want := range map[string]string{"FAILURE": "failed", "CANCELLED": "cancelled or unsupported check", "SUCCESS": "green"} {
		var p githubPR
		if json.Unmarshal([]byte(`{"mergeable":"MERGEABLE","statusCheckRollup":[{"status":"COMPLETED","conclusion":"`+state+`","detailsUrl":"https://example.org/run/4/job/5"}]}`), &p) != nil {
			t.Fatal()
		}
		s := p.snapshot()
		if s.Result != want || !strings.Contains(s.Pipeline, "job/5") {
			t.Fatal(s)
		}
	}
}

func TestCIGatesAndTemplate(t *testing.T) {
	r, j, s := ciFixture(t)
	r.Repository = "example/project"
	r.CI = "gated"
	r.Text["ci-check-release"] = "{issue} {mr.iid} {mr.url} {mr.sha} {branch} {base} {reason}"
	j.Base = "start"
	j.advanceCI(r, s, nil)
	j.CI.Phase = "authorized"
	j.advanceCI(r, s, nil)
	text := assignment(j, r)
	for _, part := range []string{"/-/issues/11", "/-/merge_requests/7", "issue-11", "start", "independent ci-check-release", s.Source} {
		if !strings.Contains(text, part) {
			t.Fatal(text)
		}
	}
	if r.ciHandoffOK(j, s, ticket{State: "opened"}) {
		t.Fatal("missing handoff labels")
	}
	s.Draft = true
	if r.ciHandoffOK(j, s, ticket{State: "opened", Labels: []string{"ready-for-human"}}) {
		t.Fatal("draft")
	}
	r.Tracker = "jira"
	if r.ciHandoffOK(j, s, ticket{}) || !r.ciHandoffOK(j, s, ticket{QAReady: true, QAComment: true, Assigned: true}) {
		t.Fatal("QA evidence")
	}
	j.Flow = "implement"
	if !r.ciHandoffOK(j, s, ticket{}) {
		t.Fatal("draft implementation")
	}
	var p githubPR
	if err := json.Unmarshal([]byte(`{"mergeable":"MERGEABLE","statusCheckRollup":[{"name":"test","status":"COMPLETED","conclusion":"FAILURE"}]}`), &p); err != nil {
		t.Fatal(err)
	}
	if p.snapshot().Result == "failed" {
		t.Fatal("unbound failure")
	}
}
func TestCIConfigIsolation(t *testing.T) {
	r := testRoute(t)
	file := filepath.Join(r.Root, ".factory/config.yaml")
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	write(t, file, string(b)+"\nci_handoff: owner\nrules:\n  overlap:\n    event: ci.completed\n    action: {workflow: delivery}\n")
	if _, err = factoryRoutes(r.Root); err == nil || !strings.Contains(err.Error(), "conflict") {
		t.Fatal(err)
	}
}

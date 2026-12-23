package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Exercise the real assignment, Git worktree lifecycle, durable queue and
// handoff verifier. Only the provider responses and Codex turn are synthetic.
func TestFactoryImplementHandoff(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture")
	}
	r := ruleFixture(t)
	r.Base = "main"
	r.Steps["implement"] = processStep{Kind: "author"}
	r.Text["implement"] = "Implement {issue} on {branch}"
	r.Flows["implement"] = policy{Model: "example", Effort: "medium"}
	r.Triggers["ready"] = trigger{When: `"ready-for-agent" in issue.labels`, Workflow: "implement"}
	r.Reviewer = "reviewer"
	repo(t, r.Repo)
	g(t, r.Repo, "remote", "add", "origin", "git@example.org:demo/web.git")
	q, e := openQueue()
	if e != nil {
		t.Fatal(e)
	}
	defer q.Close()
	ctx := context.Background()
	bin := t.TempDir()
	tool := filepath.Join(bin, "glab")
	write(t, tool, `#!/bin/sh
set -eu
case "$4" in
user) echo '{"id":7,"username":"owner"}';;
*/issues/5/notes*) echo '[{"id":2,"author":{"id":7},"body":"Reviewed"}]';;
*/branches/main) echo "{\"commit\":{\"id\":\"$BASE_SHA\"}}";;
*/merge_requests/1/notes\?*) echo '[]';;
*/merge_requests/1/notes) python3 -c 'import json,sys; v=json.load(sys.stdin);v.update(id=17,author=dict(id=7,username="owner"),noteable_type="MergeRequest",noteable_iid=1);print(json.dumps(v))' > "$DATA/note"; cat "$DATA/note";;
*/merge_requests/1/notes/17) cat "$DATA/note";;
*/issues/5) cat "$DATA/issue";;
*/merge_requests/1) cat "$DATA/mr";;
*/merge_requests\?state=opened\&source_branch=docs%2Fissue-5-guide) echo '[{"iid":1}]';;
*) exit 1;;
esac`)
	if e = os.Chmod(tool, 0700); e != nil {
		t.Fatal(e)
	}
	t.Setenv("DATA", bin)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	issue := func(label string) {
		write(t, filepath.Join(bin, "issue"), fmt.Sprintf(`{"iid":5,"state":"opened","labels":[%q]}`, label))
	}
	rule := r.Rules["review"]
	rule.Action.RequireOwnerMR = true
	r.Rules["review"] = rule
	issue("ready-for-agent")
	triage := factoryJob{Key: "triage", Route: r.key(), Issue: "5", Flow: "triage", BeforeNote: 1, State: "waiting_input", DecisionTurn: "t"}
	q.save(triage)
	q.follow(ctx, r, &triage)
	if triage.State != "completed" || len(q.list()) != 2 {
		t.Fatal(q.list())
	}
	j := q.list()[1]
	if !r.author(j.Flow) || j.Model != "example" || j.Effort != "medium" {
		t.Fatal(j)
	}
	j.Branch = branchName(r, j, ticket{})
	j.InitialBranch = j.Branch
	g(t, r.Repo, "remote", "remove", "origin")
	local := r
	local.Tracker = "fixture"
	j.Path, e = local.checkout(&j, false, true)
	if e != nil {
		t.Fatal(e)
	}
	if j.Branch != "issue-5" || !strings.Contains(assignment(j, r), "git branch -m") {
		t.Fatal(assignment(j, r))
	}
	g(t, r.Repo, "remote", "add", "origin", "git@example.org:demo/web.git")
	j.Thread = "impl"
	q.save(j)
	g(t, j.Path, "branch", "-m", "docs/issue-5-guide")
	g(t, j.Path, "commit", "--allow-empty", "-m", "docs: guide")
	j = q.list()[1]
	if _, e = r.checkout(&j, false, true); e != nil || j.Branch != "docs/issue-5-guide" || strings.Contains(assignment(j, r), "git branch -m") {
		t.Fatal(j, e)
	}
	sha := git(j.Path, "rev-parse", "HEAD")
	setMR := func(status string, id int) {
		write(t, filepath.Join(bin, "mr"), fmt.Sprintf(`{"iid":1,"author":{"id":%d,"username":"owner"},"state":"opened","source_project_id":1,"target_project_id":1,"sha":"%s","source_branch":"docs/issue-5-guide","target_branch":"main","reviewers":[{"username":"reviewer"}],"head_pipeline":{"id":3,"sha":"%s","status":"%s"}}`, id, sha, sha, status))
	}
	t.Setenv("BASE_SHA", git(r.Repo, "rev-parse", "HEAD"))
	r.Steps["audit"] = processStep{Kind: "verdict", Publish: true}
	r.Steps["pass"] = processStep{Kind: "handoff", Requires: []string{"audit"}}
	r.Text["pass"] = "transfer"
	r.Flows["pass"] = policy{Attempts: 1}
	r.Flows["audit"] = policy{Attempts: 2}
	r.Rules["watch"] = eventRule{Event: "workflow.completed", When: `event.result=="PUSHED"`, Action: ruleAction{Wait: "ci", Ref: "event.output.mr_pipeline", Timeout: "1h"}}
	r.Rules["green"] = eventRule{Event: "ci.completed", When: `event.status=="success"`, Action: ruleAction{Workflow: "audit"}}
	r.Rules["accepted"] = eventRule{Event: "workflow.completed", When: `event.result=="GO"`, Action: ruleAction{Workflow: "pass"}}
	r.Rules["transferred"] = eventRule{Event: "workflow.completed", When: `event.result=="DONE"`, Action: ruleAction{Complete: true}}
	if err := r.prepareProcess(); err != nil {
		t.Fatal(err)
	}
	j.Policy = r.digest()
	j.newRun()
	j.Run.Writer = j.Thread
	j.Implementer = j.Thread
	finish := func(thread string, result string) {
		j.Thread = thread
		j.Turn = thread + "-turn"
		j.Run.Intent = j.Turn
		j.Run.Counts[j.step()]++
		q.finish(ctx, r, &j, codexTurn{ID: j.Turn, Status: "completed", Items: []turnItem{{Type: "agentMessage", Text: "Evidence\nWH_RESULT " + result}}})
	}
	draft := func(status string) {
		setMR(status, 7)
		file := filepath.Join(bin, "mr")
		raw, _ := os.ReadFile(file)
		write(t, file, strings.Replace(string(raw), "{", `{"draft":true,`, 1))
	}
	draft("running")
	finish("impl", `{"result":"PUSHED","mr":1,"sha":"`+sha+`"}`)
	if j.State != "waiting_external" || j.slot() {
		t.Fatal(j.Reason)
	}
	q.verify(ctx, r, &j)
	j = q.list()[1]
	if j.State != "waiting_external" {
		t.Fatal(j.Reason)
	}
	draft("success")
	q.verify(ctx, r, &j)
	if j.Thread != "" || j.step() != "audit" {
		t.Fatal(j.Reason)
	}
	finish("observer", `{"result":"GO"}`)
	if j.step() != "pass" || j.Thread != "" || len(j.Run.Proofs) != 1 {
		t.Fatal(j.Reason)
	}
	if e = r.proofs(ctx, j); e != nil {
		t.Fatal(e)
	}
	setMR("success", 7)
	issue("ready-for-human")
	finish("transfer", `{"result":"DONE"}`)
	if j.State != "completed" {
		t.Fatal(j.Reason)
	}
	a := activity{Kind: "gitlab.mr.comment.created", Body: "@owner changes required", Author: actor{8, "reviewer"}, MR: 1, ID: 10}
	setMR("success", 99)
	if q.consume(ctx, r, a, false) == nil {
		t.Fatal("foreign MR accepted")
	}
	setMR("success", 7)
	for range 2 {
		if e = q.consume(ctx, r, a, false); e != nil {
			t.Fatal(e)
		}
	}
	a.ID++
	if e = q.consume(ctx, r, a, false); e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(q.get("skipped:"+r.key()), "grouped") {
		t.Fatal("duplicate review not grouped")
	}
	jobs := q.list()
	if len(jobs) != 3 || jobs[2].Thread != "impl" || jobs[2].Path != j.Path || jobs[2].Branch != j.Branch {
		t.Fatal(jobs)
	}
	g(t, j.Path, "commit", "--allow-empty", "-m", "later")
	if q.bind(ctx, r, &jobs[2]) == nil {
		t.Fatal("local HEAD changed")
	}
	if _, e = r.checkout(&j, true, false); e != nil {
		t.Fatal(e)
	}
	if _, e = r.checkout(&j, true, true); e != nil || exists(j.Path) {
		t.Fatal(e, j.Path)
	}
}

func TestFactoryRejectSwitch(t *testing.T) {
	r := testRoute(t)
	r.Base = "main"
	r.Steps["implement"] = processStep{Kind: "author"}
	r.Tracker = "fixture"
	repo(t, r.Repo)
	j := factoryJob{Issue: "5", Flow: "implement", Branch: "issue-5", InitialBranch: "issue-5"}
	path, err := r.checkout(&j, false, true)
	if err != nil {
		t.Fatal(err)
	}
	j.Path = path
	g(t, path, "switch", "-c", "docs/issue-5-other")
	if r.reconcileBranch(&j) == nil {
		t.Fatal("accepted branch switch")
	}
	r.Tracker = "jira"
	r.Prefix = "DEMO"
	r.Branch = demoBranch()
	j.Issue = "DEMO-6"
	if branchName(r, j, ticket{Parent: "DEMO-2"}) != "DEMO-2" || branchName(r, j, ticket{}) != "DEMO-6" {
		t.Fatal("Jira temporary name")
	}
}

func TestFactoryIssueWorkflowCommand(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture")
	}
	r := ruleFixture(t)
	r.Steps["implement"] = processStep{Kind: "author"}
	repo(t, r.Repo)
	g(t, r.Repo, "remote", "add", "origin", "git@example.org:demo/web.git")
	q, e := openQueue()
	if e != nil {
		t.Fatal(e)
	}
	defer q.Close()
	ctx := context.Background()
	bin := t.TempDir()
	tool := filepath.Join(bin, "glab")
	write(t, tool, `#!/bin/sh
case "$4" in
 */issues/9) echo '{"iid":9,"state":"opened","labels":["needs-triage"]}';;
 */issues/8/notes/2) echo '{"id":2,"author":{"id":7,"username":"owner"},"body":"@owner [RUN] $implement docs only"}';;
 */issues/8) echo '{"iid":8,"state":"opened","labels":[]}';;
 *) exit 1;;
esac`)
	if e = os.Chmod(tool, 0700); e != nil {
		t.Fatal(e)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	r.Text["implement"] = "Implement {issue}"
	r.Flows["implement"] = policy{Model: "example"}
	rule := r.Rules["direct"]
	rule.Event = "gitlab.issue.comment.created"
	rule.Action.Allowed = []string{"implement"}
	rule.Action.Reaction = ""
	a := activity{ID: 12, Kind: rule.Event, Note: 2, Body: "@owner [RUN] $implement docs only", Issue: "8", Author: r.Owner}
	rule.Action.RequireApproval = true
	r.Rules["issue"] = rule
	if q.consume(ctx, r, a, false) == nil || len(q.list()) != 0 {
		t.Fatal("missing approval ignored")
	}
	rule.Action.RequireApproval = false
	r.Rules["issue"] = rule
	for range 2 {
		if e = q.consume(ctx, r, a, false); e != nil {
			t.Fatal(e)
		}
	}
	if _, e = q.enqueue(r, "8", "implement", true); e != nil {
		t.Fatal(e)
	}
	js := q.list()
	if len(js) != 1 || js[0].Request == nil || js[0].Event != nil || js[0].Model != "example" || !strings.Contains(assignment(js[0], r), "docs only") {
		t.Fatal(js)
	}
	rule.Action.Allowed = []string{"triage"}
	r.Rules["issue"] = rule
	a.Body = "@owner [RUN] $triage"
	a.Issue = "9"
	a.Note = 0
	a.ID++
	if e = q.consume(ctx, r, a, false); e != nil {
		t.Fatal(e)
	}
	old := q.list()[1]
	old.state("completed", "verified")
	old.Thread = "old"
	q.save(old)
	a.ID++
	if e = q.consume(ctx, r, a, false); e != nil {
		t.Fatal(e)
	}
	fresh := q.list()[1]
	if fresh.Thread != "" || fresh.Request.Source.ID != a.ID || fresh.State != "queued" {
		t.Fatal(fresh)
	}
	if strings.Contains(ticketData(rule.Action), "RequireOwnerMR") {
		t.Fatal("unused owner gate changed old policy digest")
	}
}

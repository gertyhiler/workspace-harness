package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// All business vocabulary and all edges, including the final action, are
// fixture data. Both providers below are local processes with no network.
const labPolicy = `
projects:
  billing:
    host: example.org
    repository: demo/web
    prefix: EX
    sources:
      - {provider: jira, resources: [issues]}
      - {provider: gitlab, resources: [changes, ci]}
owner: {id: 7, username: owner}
branch: {template: '{key}', pattern: '^(EX-[0-9]+)$', sources: [branch], parent: true}
feedback: Revise
gates:
  handoff: 'issue.status == "Ready"'
workflows:
  construct: {}
  scrutinize: {}
  permit: {}
  install: {max_attempts: 1}
  invite: {max_attempts: 1}
  observe: {sandbox: read-only}
steps:
  construct: {kind: author}
  scrutinize: {kind: verdict, publish: true}
  permit: {kind: verdict, publish: true, requires: [scrutinize]}
  install:
    kind: deploy
    guard: 'issue.parent != "" && "whole" in issue.labels && "lab-approved" in issue.labels'
    environment: lab
    ref: integration
    requires: [scrutinize, permit]
  invite:
    kind: notify
    guard: '"lab-approved" in issue.labels'
    environment: lab
    ref: integration
    recipient: tester
    account: bot
    mention: '[~tester]'
    scenario: 'Try checkout'
    requires: [permit]
  observe: {kind: report}
rules:
  checks:
    event: workflow.completed
    when: 'event.result == "PUSHED"'
    action: {wait: ci, ref: event.output.mr_pipeline, timeout: 5m}
  inspect:
    event: ci.completed
    when: 'event.wait == "checks" && event.status == "success"'
    action: {workflow: scrutinize, session: new}
  assess:
    event: workflow.completed
    when: 'event.workflow == "scrutinize" && event.result == "GO"'
    action: {workflow: permit, session: new}
  correct:
    event: workflow.completed
    when: 'event.result == "NO-GO" && event.output.fixable && event.attempt < 3'
    action: {workflow: construct, session: implementer}
  proceed:
    event: workflow.completed
    when: 'event.workflow == "permit" && event.result == "GO"'
    action: {workflow: install, inputs: {environment: lab}}
  delivery:
    event: workflow.completed
    when: 'event.result == "STARTED"'
    action: {wait: ci, ref: event.output.deploy_pipeline, timeout: 1h}
  delivered:
    event: ci.completed
    when: 'event.wait == "delivery" && event.status == "success"'
    action: {workflow: invite}
  diagnose:
    event: ci.completed
    when: 'event.wait == "delivery" && event.status == "failed"'
    action: {workflow: observe}
  smoke:
    event: workflow.completed
    when: 'event.workflow == "invite" && event.result == "DONE"'
    action: {workflow: observe}
  end:
    event: workflow.completed
    when: 'event.workflow == "observe" && event.result == "DONE"'
    action: {complete: true}
`

func labRoute(t *testing.T) route {
	t.Helper()
	r := testRoute(t)
	for _, name := range strings.Fields("construct scrutinize permit install invite observe") {
		write(t, filepath.Join(r.Root, ".factory/workflows", name+".md"), name)
	}
	rr, e := parseFactoryRoutes(r.Root, []byte(labPolicy))
	if e != nil {
		t.Fatal(e)
	}
	return rr[0]
}
func TestProcessContract(t *testing.T) {
	r := labRoute(t)
	for _, cfg := range []string{
		"ci_handoff: gated\n" + labPolicy,
		strings.Replace(labPolicy, "event.attempt < 3", "event.attempt == true", 1),
		strings.Replace(labPolicy, "event.output.fixable", "event.output.arbitrary", 1),
		strings.Replace(labPolicy, "session: implementer", "session: new", 1),
		strings.Replace(labPolicy, "inputs: {environment: lab}", "inputs: {environment: other}", 1),
	} {
		if _, e := parseFactoryRoutes(r.Root, []byte(cfg)); e == nil {
			t.Fatal("unsafe config")
		}
	}
	rewritten, e := parseFactoryRoutes(r.Root, []byte(strings.ReplaceAll(labPolicy, "observe", "summarize")))
	if e == nil || len(rewritten) > 0 {
		t.Fatal("missing template")
	}
	write(t, filepath.Join(r.Root, ".factory/workflows/summarize.md"), "new action")
	rewritten, e = parseFactoryRoutes(r.Root, []byte(strings.ReplaceAll(labPolicy, "observe", "summarize")))
	if e != nil || rewritten[0].digest() == r.digest() {
		t.Fatal(e)
	}
	j := factoryJob{Flow: "construct"}
	j.newRun()
	j.Run.Step = "invite"
	j.advance(rewritten[0], processEvent{Kind: "workflow.completed", Workflow: "invite", Result: "DONE"}, 1)
	if j.step() != "summarize" {
		t.Fatal(j.Reason)
	}
	if r.guard(r.Steps["install"], ticket{Parent: "EX-1", Labels: []string{"whole"}}) {
		t.Fatal("missing permission")
	}
	for _, x := range []string{"GO", "WH_RESULT {\"result\":\"GO\"}", "report\nWH_RESULT {\"result\":\"GO\",\"unexpected\":true}"} {
		if _, e := parseResult(x); e == nil {
			t.Fatal(x)
		}
	}
	if exactLink("https://example.org/123", "https://example.org/12") {
		t.Fatal("pipeline prefix accepted")
	}
}
func TestProcessDelivery(t *testing.T) {
	r := labRoute(t)
	repo(t, r.Repo)
	g(t, r.Repo, "remote", "add", "origin", "git@example.org:demo/web.git")
	g(t, r.Repo, "switch", "-c", "EX-1")
	sha := git(r.Repo, "rev-parse", "HEAD")
	merged := strings.Repeat("a", 40)
	d := t.TempDir()
	t.Setenv("PATH", d+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("LAB", d)
	t.Setenv("SHA", sha)
	t.Setenv("MERGED", merged)
	t.Setenv("STATE", "success")
	tool := func(name, body string) {
		path := filepath.Join(d, name)
		write(t, path, "#!/bin/sh\nset -eu\n"+body)
		if e := os.Chmod(path, 0700); e != nil {
			t.Fatal(e)
		}
	}
	tool("glab", `case "$4" in
 user) echo '{"id":7,"username":"owner"}';;
 */branches/main|*/merge_base*) echo "{\"commit\":{\"id\":\"$SHA\"},\"id\":\"$SHA\"}";;
 */branches/integration) echo "{\"commit\":{\"id\":\"$MERGED\"}}";;
 */merge_requests/9) cat "$LAB/mr";;
 */pipelines/22) echo "{\"project_id\":3,\"id\":22,\"sha\":\"$MERGED\",\"ref\":\"integration\",\"status\":\"$STATE\"}";;
 */deployments\?*) echo "[{\"environment\":{\"name\":\"lab\"},\"status\":\"success\",\"sha\":\"$MERGED\",\"deployable\":{\"pipeline\":{\"id\":22}}}]";;
 */notes\?*) cat "$LAB/feed";;
 */notes/*) cat "$LAB/${4##*/}";;
 */notes) python3 -c 'import json,os,sys
os.chdir(os.environ["LAB"])
notes=json.load(open("feed"))
n=json.load(sys.stdin)
n.update(id=len(notes)+1,author=dict(id=7,username="owner"),noteable_type="MergeRequest",noteable_iid=9)
json.dump(n,open(str(n["id"]),"w"))
json.dump([n]+notes,open("feed","w"))
print(json.dumps(n))';;
 *) exit 2;;
 esac`)
	write(t, filepath.Join(d, "feed"), "[]")
	write(t, filepath.Join(d, "mr"), fmt.Sprintf(`{"iid":9,"state":"opened","draft":true,"author":{"id":7,"username":"owner"},"source_project_id":3,"target_project_id":3,"source_branch":"EX-1","target_branch":"main","sha":"%s","head_pipeline":{"sha":"%s","id":11,"status":"success"}}`, sha, sha))
	tool("node", `read -r line
 echo '{"id":1,"result":{}}'
 read -r line
 read -r line
 cat "$LAB/response"`)
	config := filepath.Join(location("config"), "jira.json")
	write(t, config, ticketData(jiraConnection{Root: d}))
	if err := os.Chmod(config, 0600); err != nil {
		t.Fatal(err)
	}
	j := factoryJob{Route: r.key(), Policy: r.digest(), Flow: "construct", Key: "job", Issue: "EX-2", Path: r.Repo, Branch: "EX-1", Thread: "writer"}
	j.newRun()
	j.Run.Writer = j.Thread
	write(t, filepath.Join(d, "response"), fmt.Sprintf(`{"id":2,"result":{"structuredContent":{"data":{"key":"EX-2","fields":{"status":{"name":"Ready","statusCategory":{"key":"active"}},"parent":{"key":"EX-1"},"labels":["whole","lab-approved"],"assignee":{"name":"tester"},"comment":{"comments":[{"id":"77","author":{"name":"bot"},"body":"[~tester] Try checkout https://example.org/demo/web/-/pipelines/22 %s"}]}}}}}}`, j.Run.ID))
	q, e := openQueue()
	if e != nil {
		t.Fatal(e)
	}
	defer q.Close()
	ctx := context.Background()
	finish := func(step, thread, result string) {
		t.Helper()
		if j.step() != step {
			t.Fatal(step, j.step(), j.Reason)
		}
		j.Thread = thread
		j.Turn = thread + "-turn"
		j.Run.Intent = j.Turn
		j.Run.Counts[step]++
		j.State = "running"
		q.save(j)
		q.finish(ctx, r, &j, codexTurn{ID: j.Turn, Status: "completed", Items: []turnItem{{Type: "agentMessage", Text: "Evidence\nWH_RESULT " + result}}})
		j = q.list()[0]
	}
	push := `{"result":"PUSHED","mr":9,"sha":"` + sha + `"}`
	finish("construct", "writer", push)
	if j.State != "waiting_external" || j.slot() {
		t.Fatal(j.Reason)
	}
	q.verify(ctx, r, &j)
	// Lose the response after POST and recover through the saved turn.
	j.Thread = "a"
	j.Turn = "a-turn"
	j.Run.Intent = j.Turn
	j.Run.Counts[j.step()]++
	j.Evidence = "Evidence\nWH_RESULT " + `{"result":"NO-GO","fixable":true}`
	j.State = "running"
	q.save(j)
	j.Run.Pending = stepResult{Result: "NO-GO", Fixable: true}
	if _, err := q.publish(ctx, r, &j, "NO-GO"); err != nil {
		t.Fatal(err)
	}
	j = q.list()[0]
	if !j.Run.Publishing || j.Turn != "" || j.Run.Intent != "a-turn" || j.State != "waiting_external" {
		t.Fatal("missing intent")
	}
	q.verify(ctx, r, &j)
	if exists(filepath.Join(d, "2")) {
		t.Fatal("duplicate publication")
	}
	if j.Thread != "writer" || j.Run.History[2].Note != 1 {
		t.Fatal(j.Reason)
	}
	finish("construct", "writer", push)
	q.verify(ctx, r, &j)
	checkpoint := ticketData(j)
	j.Run.Candidate.Target = strings.Repeat("b", 40)
	if _, err := r.fresh(ctx, j, true); err == nil {
		t.Fatal("target drift")
	}
	j.Run.Candidate.Source = strings.Repeat("c", 40)
	if _, err := r.fresh(ctx, j, true); err == nil {
		t.Fatal("source drift")
	}
	j = factoryJob{}
	if e = json.Unmarshal([]byte(checkpoint), &j); e != nil {
		t.Fatal(e)
	}
	finish("scrutinize", "b", `{"result":"GO"}`)
	manual := j
	manual.Key = "standalone"
	manual.Flow = "permit"
	manual.newRun()
	manual.Run.Candidate = j.Run.Candidate
	q.importProofs(ctx, r, &manual)
	if len(manual.Run.Proofs) != 1 {
		t.Fatal("manual admission lost valid review")
	}
	if !strings.Contains(assignment(j, r), "scrutinize") {
		t.Fatal("missing prior evidence")
	}
	finish("permit", "c", `{"result":"GO"}`)
	if e = r.ready(ctx, &j, ticket{Parent: "EX-1", Labels: []string{"whole", "lab-approved"}}); e != nil {
		t.Fatal(e)
	}
	finish("install", "d", `{"result":"STARTED","deploy_pipeline":{"id":22,"sha":"`+merged+`","ref":"integration"}}`)
	if j.State != "waiting_external" || j.slot() || j.Run.Wait.Name != "delivery" {
		t.Fatal(j.Reason)
	}
	snapshot := ticketData(j)
	for state, want := range map[string]string{"running": "install", "failed": "observe", "canceled": "install", "success": "invite"} {
		t.Setenv("STATE", state)
		var clone factoryJob
		if err := json.Unmarshal([]byte(snapshot), &clone); err != nil {
			t.Fatal(err)
		}
		q.verify(ctx, r, &clone)
		if clone.step() != want || state == "canceled" && clone.State != "waiting_input" || state == "running" && clone.State != "waiting_external" {
			t.Fatal(state, clone.Reason)
		}
	}
	t.Setenv("STATE", "success")
	j.Run.Deploy.ID = 23
	q.verify(ctx, r, &j)
	if j.State != "waiting_input" {
		t.Fatal("foreign pipeline")
	}
	j.Run.Deploy.ID = 22
	j.Run.Wait.Deadline = time.Now().Unix() - 1
	q.verify(ctx, r, &j)
	if j.State != "waiting_input" {
		t.Fatal("expired")
	}
	j = factoryJob{}
	if e = json.Unmarshal([]byte(snapshot), &j); e != nil {
		t.Fatal(e)
	}
	q.verify(ctx, r, &j)
	finish("invite", "e", `{"result":"DONE","comment":77}`)
	finish("observe", "f", `{"result":"DONE"}`)
	if !j.Run.Notified || j.State != "completed" {
		t.Fatal(j.Reason)
	}
	// A failed second review supersedes the earlier approval on the same pair.
	again := factoryJob{Key: "another", Policy: r.digest(), Route: r.key(), Issue: j.Issue, MR: j.MR, Flow: "scrutinize", Thread: "reviewer", Turn: "interrupted", State: "running"}
	again.newRun()
	again.Run.Intent = again.Turn
	again.Run.Candidate = j.Run.Candidate
	again.Run.Counts[again.Flow] = 1
	q.save(again)
	q.importProofs(ctx, r, &manual)
	if len(manual.Run.Proofs) != 0 {
		t.Fatal("uncertain verdict retained GO")
	}
	q.finish(ctx, r, &again, codexTurn{ID: again.Turn, Status: "failed"})
	if len(again.Run.History) != 1 || again.Run.History[0].Note <= 0 || again.Run.History[0].Result != "BLOCKED" {
		t.Fatal("missing blocker receipt", again.Reason)
	}
	q.importProofs(ctx, r, &manual)
	if len(manual.Run.Proofs) != 0 {
		t.Fatal("newer BLOCKED retained GO")
	}

}

func TestProcessStopAndFailure(t *testing.T) {
	r := labRoute(t)
	q, err := openQueue()
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	j := factoryJob{Key: "cancel", Flow: "construct", State: "running", Thread: "observer", Turn: "one"}
	j.newRun()
	j.Run.Step = "permit"
	j.Run.Intent = j.Turn
	q.save(j)
	if err = q.action(j.Key, "cancel"); err != nil {
		t.Fatal(err)
	}
	q.finish(context.Background(), r, &j, codexTurn{ID: "one", Status: "completed"})
	if j.State != "paused" || j.Run.Publishing {
		t.Fatal(j.Reason)
	}
	bad := strings.Replace(labPolicy, "workflow: construct, session: implementer", "workflow: install, inputs: {environment: lab}", 1)
	rr, e := parseFactoryRoutes(r.Root, []byte(bad))
	if e != nil {
		t.Fatal(e)
	}
	j.advance(rr[0], processEvent{Kind: "workflow.completed", Workflow: "permit", Result: "NO-GO", Output: stepResult{Fixable: true}}, 0)
	if j.State != "waiting_input" || j.step() == "install" {
		t.Fatal("failure authorized deployment")
	}
	j.Run.Step = "construct"
	j.Run.Returning = true
	j.Auto = true
	gitlab := testRoute(t)
	j.Flow = "delivery"
	if ok, e := gitlab.canDispatch(j, ticket{State: "opened", Labels: []string{"ready-for-human"}}); !ok || e != nil {
		t.Fatal("explicit return blocked", e)
	}
	j.Run.Returning = false
	if ok, _ := gitlab.canDispatch(j, ticket{State: "opened", Labels: []string{"ready-for-human"}}); ok {
		t.Fatal("untrusted return")
	}
}

func TestProcessActivationKeys(t *testing.T) {
	r := labRoute(t)
	q, e := openQueue()
	if e != nil {
		t.Fatal(e)
	}
	defer q.Close()
	request := func() string {
		key, e := q.enqueueWith(r, "EX-2", "permit", false, selection{CandidateMR: 9, CandidateSHA: strings.Repeat("a", 40)})
		if e != nil {
			t.Fatal(e)
		}
		return key
	}
	key := request()
	if request() != key {
		t.Fatal("duplicate active check")
	}
	j := q.list()[0]
	j.State = "waiting_input"
	q.save(j)
	if request() == key {
		t.Fatal("explicit new assessment suppressed")
	}
	base, e := q.enqueue(r, "EX-2", "construct", true)
	if e != nil {
		t.Fatal(e)
	}
	old := q.list()[2]
	old.State = "completed"
	q.save(old)
	returned := old
	returned.Key = "return"
	returned.State = "queued"
	returned.newRun()
	returned.Run.Returning = true
	q.save(returned)
	q.set("seen:"+r.key(), "{}")
	if e = q.observe(r, map[string]string{"EX-2": "construct"}, "poll"); e != nil {
		t.Fatal(e)
	}
	if q.list()[2].Key != base || q.list()[2].Action != "" || !strings.Contains(q.get("seen:"+r.key()), "EX-2") {
		t.Fatal("second writer activation")
	}
}

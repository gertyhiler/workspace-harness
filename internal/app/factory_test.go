package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func testRoute(t *testing.T) route {
	t.Helper()
	root := fixture(t)
	write(t, filepath.Join(root, ".factory/config.yaml"), `
max_agents: 3
steps: {delivery: {kind: author}, triage: {kind: intake}}
branch: {template: 'issue-{key}', pattern: '(?:^|/)issue-([1-9][0-9]*)\b', sources: [branch]}
feedback: 'Review: Changes required'
gates:
  delivery: '("go" in issue.labels || "ready-for-agent" in issue.labels) && !("needs-triage" in issue.labels) && !("ready-for-human" in issue.labels)'
  handoff: '"ready-for-human" in issue.labels && !("ready-for-agent" in issue.labels)'
  triage: '"needs-triage" in issue.labels || "triage" in issue.labels'
  resolved: 'issue.labels.exists(x,x in ["ready-for-agent","ready-for-human","wontfix","needs-info"])'

groups:
  services:
    tracker: gitlab
    host: example.org
    max_agents: 2
    selectors:
      ready: {where: '"ready" in issue.labels', workflow: delivery}
      needs: {where: '"triage" in issue.labels', workflow: triage}
projects:
  billing:
    selectors:
      ready: {where: '"go" in issue.labels && !("ready-for-human" in issue.labels)'}
      needs: {enabled: false}
workflows:
  delivery: {}
  triage: {}
`)
	for _, flow := range []string{"delivery", "triage"} {
		write(t, filepath.Join(root, ".factory/workflows/"+flow+".md"), flow)
	}
	rs, e := factoryRoutes(root)
	if runtime.GOOS == "windows" {
		if e == nil || !strings.Contains(e.Error(), "unsafe .factory/config.yaml") {
			t.Fatalf("expected fail-closed config on Windows: %v", e)
		}
		t.Skip("Factory requires Unix permission checks")
	}
	if e != nil {
		t.Fatal(e)
	}
	for _, r := range rs {
		if r.ID == "billing" {
			return r
		}
	}
	t.Fatal("missing project")
	return route{}
}

func TestFactoryRoute(t *testing.T) {
	r := testRoute(t)
	if len(r.Triggers) != 1 || len(r.Limits) != 3 || r.Flows["triage"].Sandbox != "" {
		t.Fatal(r)
	}
	for _, v := range []struct {
		labels []string
		want   string
	}{
		{[]string{"ready"}, ""}, {[]string{"go"}, "delivery"}, {[]string{"go", "ready-for-human"}, ""}, {[]string{"triage"}, ""},
	} {
		if r.eligible(ticket{State: "opened", Labels: v.labels}) != v.want {
			t.Fatal(v)
		}
	}
	hash := r.digest()
	r.Text["delivery"] = "changed"
	if hash == r.digest() {
		t.Fatal("policy not pinned")
	}
	r.Tracker = "jira"
	r.Prefix = "EX"
	if _, e := r.ticket(context.Background(), "OTHER-2"); e == nil {
		t.Fatal("wrong project")
	}
}
func TestFactoryBaseline(t *testing.T) {
	r := testRoute(t)
	q, e := openQueue()
	if e != nil {
		t.Fatal(e)
	}
	m := map[string]string{"1": "delivery"}
	if q.observe(r, m, "poll") == nil {
		t.Fatal("uninitialized")
	}
	for _, mode := range []string{"init", "preview", "poll"} {
		if e = q.observe(r, m, mode); e != nil {
			t.Fatal(e)
		}
	}
	if len(q.list()) != 0 {
		t.Fatal("backlog imported")
	}
	m["2"] = "delivery"
	for range 3 {
		if e = q.observe(r, m, "poll"); e != nil {
			t.Fatal(e)
		}
	}
	if len(q.list()) != 1 {
		t.Fatal(q.list())
	}
	j := q.list()[0]
	if j.Issue != "2" || !j.Auto {
		t.Fatal(j)
	}
	if e = q.action(j.Key, "pause"); e != nil {
		t.Fatal(e)
	}
	q.save(j)
	q.Close()
	q, e = openQueue()
	if e != nil {
		t.Fatal(e)
	}
	defer q.Close()
	j = q.list()[0]
	q.handle(&j, r)
	if q.list()[0].State != "paused" || q.list()[0].Action != "" {
		t.Fatal(j)
	}
}
func TestFactorySlots(t *testing.T) {
	a := testRoute(t)
	b := a
	b.Root = "other"
	b.Limits = map[string]int{"other": 2}
	rs := routes{"a": a, "b": b}
	jobs := []factoryJob{{Route: "a", Policy: a.digest(), State: "queued", Issue: "1"}, {Route: "a", Policy: a.digest(), State: "queued", Issue: "2", Boost: true}, {Route: "b", Policy: b.digest(), State: "queued", Issue: "3"}}
	s := newSlots()
	if choose(jobs, rs, s, 2, nil, 1) != 1 || choose(jobs, rs, s, 2, map[string]int64{a.Root: 3}, 1) != 2 {
		t.Fatal("priority or fairness")
	}
	j := jobs[0]
	j.State = "waiting_input"
	j.Turn = "live"
	if !j.slot() {
		t.Fatal("live approval must retain slot")
	}
	s.take(j, a)
	if choose(jobs, rs, s, 1, nil, 1) != -1 || choose(jobs, rs, s, 2, nil, 1) != 2 {
		t.Fatal("capacity")
	}
}
func TestFactoryProtocol(t *testing.T) {
	var msg envelope
	if e := json.Unmarshal([]byte(`{"id":"other","params":{"status":"starting"}}`), &msg); e != nil {
		t.Fatal(e)
	}
	if e := json.Unmarshal([]byte(`{"params":{"status":{"type":"active","activeFlags":["waitingOnApproval"]}}}`), &msg); e != nil {
		t.Fatal(e)
	}
	if s, _ := statusNote(msg.Params.Status); s != "waiting_input" {
		t.Fatal(s)
	}
	turn := codexTurn{Status: "completed", Items: []turnItem{{Type: "agentMessage", Text: `{"outcome":"done","next":"review","evidence":"ok","mr":2}`}}}
	if report(turn) == "" {
		t.Fatal(turn)
	}
	turn.Status = "interrupted"
	if report(turn) != "" {
		t.Fatal("interruption accepted")
	}
	j := factoryJob{}
	for range 3 {
		j.retry(policy{}, "outage")
	}
	if j.State != "failed" {
		t.Fatal(j)
	}
	j.State = "completed"
	j.MR = 2
	now := time.Now()
	j.Merged = now.Unix()
	r := route{RetainHours: 24}
	if cleanable(j, r, now) || !cleanable(j, r, now.Add(time.Hour*24)) {
		t.Fatal("retention")
	}
}

func TestFactoryAssignment(t *testing.T) {
	r := testRoute(t)
	r.Repository = "demo/web"
	r.Text["triage"] = "{issue} $triage\n"
	j := factoryJob{Issue: "2", Flow: "triage"}
	if got := assignment(j, r); got != "https://example.org/demo/web/-/issues/2 $triage" {
		t.Fatal(got)
	}
	r.Tracker = "jira"
	j.Issue = "DEMO-2"
	if got := assignment(j, r); got != "DEMO-2 $triage" {
		t.Fatal(got)
	}
	if r.gate(ticket{Labels: []string{"needs-triage", "ready-for-agent"}}, "delivery") {
		t.Fatal("ambiguous state")
	}
}

func TestFactoryVerifiedTriage(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture")
	}
	r := testRoute(t)
	r.Repo = t.TempDir()
	for _, args := range [][]string{{"init", "-b", "main"}, {"remote", "add", "origin", "git@example.org:demo/web.git"}} {
		g(t, r.Repo, args...)
	}
	r.Repository = "demo/web"
	bin := t.TempDir()
	tool := filepath.Join(bin, "glab")
	write(t, tool, `#!/bin/sh
set -eu
test "$#" -eq 4 || exit 1
case "$4" in
 user) echo '{"id":7}';;
 */issues/2/notes*) echo '[{"id":88,"system":true},{"id":9,"author":{"id":4},"body":"other"},{"id":8,"author":{"id":7},"body":"Review"}]';;
 */issues/2) echo '{"iid":2,"state":"opened","labels":["ready-for-agent"]}';;
 *) exit 1;;
esac
`)
	if e := os.Chmod(tool, 0700); e != nil {
		t.Fatal(e)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	q, e := openQueue()
	if e != nil {
		t.Fatal(e)
	}
	defer q.Close()
	r.Triggers["ready"] = trigger{When: `"ready-for-agent" in issue.labels`, Workflow: "delivery"}
	j := factoryJob{Key: "test", Route: r.key(), Issue: "2", State: "waiting_input", Flow: "triage", Policy: r.digest(), BeforeNote: 8, DecisionTurn: "a"}
	q.follow(context.Background(), r, &j)
	if j.State != "waiting_input" || len(q.list()) != 1 {
		t.Fatal(j)
	}
	j.BeforeNote = 7
	q.follow(context.Background(), r, &j)
	if j.State != "completed" || j.NoteID != 8 || len(q.list()) != 2 || q.list()[1].Flow != "delivery" {
		t.Fatal(j, q.list())
	}
}

func TestFactoryManualMarkdown(t *testing.T) {
	r := testRoute(t)
	root := r.Root
	initial := r.digest()
	q, e := openQueue()
	if e != nil {
		t.Fatal(e)
	}
	defer q.Close()
	dir := filepath.Join(root, ".factory", "workflows")
	path := filepath.Join(dir, "audit-log.md")
	write(t, path, "Review {issue} with $audit")
	if runtime.GOOS == "linux" || runtime.GOOS == "darwin" {
		if e = os.Chmod(dir, 0700); e != nil {
			t.Fatal(e)
		}
		if e = os.Chmod(path, 0664); e != nil {
			t.Fatal(e)
		}
	}
	names, e := workflowNames(root)
	if e != nil || len(names) != 3 || names[0] != "audit-log" {
		t.Fatal(names, e)
	}
	if _, e = q.enqueue(r, "17", "audit-log", true); e == nil {
		t.Fatal("unconfigured auto-dispatch")
	}
	if _, e = q.enqueue(r, "17", "audit-log", false); e != nil {
		t.Fatal(e)
	}
	j := q.list()[0]
	effective, e := r.forJob(j)
	effective.Repository = "demo/web"
	if e != nil || effective.Flows[j.Flow].Minutes != 180 || assignment(j, effective) != "Review https://example.org/demo/web/-/issues/17 with $audit" {
		t.Fatal(e, effective)
	}
	if r.digest() != initial || r.Text[j.Flow] != "" {
		t.Fatal("modified active policy")
	}
	routes, e := factoryRoutes(root)
	if e != nil {
		t.Fatal(e)
	}
	for _, other := range routes {
		if other.ID == r.ID && other.digest() != initial {
			t.Fatal("invalidated trust")
		}
	}
	write(t, path, "changed")
	if _, e = r.forJob(j); e == nil {
		t.Fatal("ran changed instructions")
	}
	j.Turn = "live"
	if _, e = r.forJob(j); e != nil {
		t.Fatal(e)
	}
	q.finish(context.Background(), effective, &j, codexTurn{Status: "completed", Items: []turnItem{{Type: "agentMessage", Text: "Report"}}})
	if j.State != "completed" || j.MR != 0 || j.Evidence != "Report" {
		t.Fatal(j)
	}
	write(t, path, "  \n")
	for _, name := range []string{"audit-log", "../other", "missing", "hello.md"} {
		if _, e = q.enqueue(r, "18", name, false); e == nil {
			t.Fatal(name)
		}
	}
	if runtime.GOOS != "windows" {
		if e = os.Symlink(path, filepath.Join(dir, "ref.md")); e != nil {
			t.Fatal(e)
		}
		if _, e = q.enqueue(r, "18", "ref", false); e == nil {
			t.Fatal("accepted symlink")
		}
	}
}

func demoBranch() *branchPolicy {
	return &branchPolicy{Template: "{key}", Parent: true, Pattern: `(?i)\b(DEMO-[1-9][0-9]*)\b`, Sources: []string{"branch", "title", "description"}}
}

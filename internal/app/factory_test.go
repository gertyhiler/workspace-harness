package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func testRoute(t *testing.T) route {
	t.Helper()
	root := fixture(t)
	write(t, filepath.Join(root, ".factory/config.yaml"), `
max_agents: 3
groups:
  services:
    tracker: gitlab
    host: example.org
    max_agents: 2
    triggers:
      ready: {label: ready, workflow: delivery}
      needs: {label: triage, workflow: triage}
projects:
  billing:
    triggers:
      ready: {label: go}
      needs: {enabled: false}
workflows:
  delivery: {}
  triage: {}
`)
	for _, flow := range []string{"delivery", "triage"} {
		write(t, filepath.Join(root, ".factory/workflows/"+flow+".md"), flow)
	}
	rs, e := factoryRoutes(root)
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

func TestFactoryApproval(t *testing.T) {
	proposalTurn := codexTurn{ID: "a", Status: "completed", Items: []turnItem{{Type: "agentMessage", Text: "## ready-for-agent\n\nReviewed proposal\n\n---\nPrivate approval request"}}}
	var reply codexTurn
	if err := json.Unmarshal([]byte(`{"id":"b","status":"completed","items":[{"type":"userMessage","content":[{"type":"text","text":"подтверждаю"}]}]}`), &reply); err != nil {
		t.Fatal(err)
	}
	turns := []codexTurn{proposalTurn, reply}
	for _, bad := range [][]codexTurn{turns[:1], turns[1:], {proposalTurn, reply, reply}} {
		if l, _ := decision(bad, "a", policy{}); l != "" {
			t.Fatal("accepted without immediate approval")
		}
	}
	if l, b := decision(turns, "a", policy{}); l != "ready-for-agent" || b != "Reviewed proposal" {
		t.Fatal(l, b)
	}
	auto := false
	if l, _ := decision(turns[:1], "a", policy{RequireApproval: &auto}); l == "" {
		t.Fatal("explicit automatic mode")
	}
	turns[1].Items[0].Content[0].Text = "не подтверждаю"
	if l, _ := decision(turns, "a", policy{}); l != "" {
		t.Fatal("negation")
	}
	if l, _ := proposal("## ready-for-agent\n/close\n---\nOK?"); l != "" {
		t.Fatal("quick action")
	}
	if singleLabel(ticket{Labels: []string{"needs-triage", "ready-for-agent"}}, "ready-for-agent") {
		t.Fatal("conflicting roles")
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
case "$4" in
 */issues/2/notes) cat >body; echo "post" >>events;echo '{"id":8}';;
 */issues/2/notes/8) echo '{"id":8,"body":"Review"}';;
 */issues/2)
 if test "$#" -gt 4; then cat >labels;echo put >>events;echo '{}'
 elif test -f labels;then echo '{"iid":2,"state":"opened","labels":["ready-for-agent"]}'
 else echo '{"iid":2,"state":"opened","labels":["needs-triage"],"updated_at":"now"}';fi;;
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
	j := factoryJob{Key: "test", Route: r.key(), Issue: "2", Flow: "triage", Policy: r.digest(), Label: "ready-for-agent", Draft: "Review", Snapshot: "old", DecisionTurn: "a"}
	if e = q.publish(context.Background(), r, &j); e == nil || j.Posting {
		t.Fatal("stale approval")
	}
	j.Snapshot = "now"
	q.follow(context.Background(), r, &j)
	if j.State != "completed" || len(q.list()) != 2 {
		t.Fatal(j, q.list())
	}
	if e = q.publish(context.Background(), r, &j); e != nil {
		t.Fatal(e)
	}
	b, _ := os.ReadFile(filepath.Join(r.Repo, "events"))
	if string(b) != "post\nput\n" {
		t.Fatal(string(b))
	}
}

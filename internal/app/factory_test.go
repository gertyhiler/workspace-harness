package app

import (
	"context"
	"encoding/json"
	"path/filepath"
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
	if len(r.Triggers) != 1 || len(r.Limits) != 3 || r.Flows["triage"].Sandbox != "read-only" {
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
	if a, e := parseAnswer(turn); e != nil || a.MR != 2 {
		t.Fatal(a, e)
	}
	turn.Status = "interrupted"
	if _, e := parseAnswer(turn); e == nil {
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

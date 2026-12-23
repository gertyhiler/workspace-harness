package app

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"
)

func TestSourceResolution(t *testing.T) {
	r := testRoute(t)
	write(t, filepath.Join(r.Root, ".factory/config.yaml"), `
poll: 90s
groups:
  services:
    provider: gitlab
    poll: 45s
    host: example.org
projects:
  billing:
    poll: 30s
    prefix: DEMO
    sources:
      - {provider: jira, resources: [issues], poll: 120s}
      - {provider: gitlab, resources: [changes, ci]}
`)
	rr, err := factoryRoutes(r.Root)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, v := range rr {
		if v.ID != "billing" {
			if v.Sources[0].Poll != "45s" {
				t.Fatal("group inheritance")
			}
			continue
		}
		found = true
		subs := subscriptions(routes{v.key(): v}, 60)
		if len(subs) != 2 || subs[0].interval != 2*time.Minute || subs[1].interval != 30*time.Second || subs[0].key() == subs[1].key() || v.Tracker != "jira" || v.codeProvider() != "gitlab" {
			t.Fatal(subs)
		}
		if v.acceptsEvent(activity{Provider: "gitlab", Issue: "1"}) || !v.acceptsEvent(activity{Provider: "gitlab", MR: 1}) {
			t.Fatal("resource leak")
		}
		if !v.matchScope(map[string]string{"--group": "services", "--project": "billing"}) || v.matchScope(map[string]string{"--workspace": "other"}) {
			t.Fatal("scope")
		}
		if len(subscriptions(routes{v.key(): v}, 0)) != 0 {
			t.Fatal("manual-only polled")
		}
	}
	if !found {
		t.Fatal("missing project")
	}
}
func TestRejectUnsupportedSources(t *testing.T) {
	for _, sources := range [][]source{
		{{"gitlab", []string{"issues"}, "1s"}},
		{{"fake", []string{"issues"}, ""}},
		{{"jira", []string{"changes"}, ""}},
		{{"github", []string{"issues"}, ""}, {"gitlab", []string{"issues"}, ""}},
		{{"gitlab", []string{"issues", "ci"}, ""}},
	} {
		r := route{scope: scope{Sources: sources}}
		if r.resolveSources() == nil {
			t.Fatal(sources)
		}
	}
}
func TestCanonicalComment(t *testing.T) {
	r := route{scope: scope{Owner: actor{7, "owner"}}}
	v := eventRule{Event: "comment.created", Subject: "change", When: `event.author.id == owner.id && event.subject.type == "change" && event.body.startsWith("@factory")`}
	a := (feedItem{ID: 4, Action: "commented on", Author: r.Owner, Note: gitNote{ID: 5, Kind: "MergeRequest", IID: 3, Body: "@factory test", Author: r.Owner}}).event()
	var f ghFeedItem
	if err := json.Unmarshal([]byte(`{"id":"5","type":"IssueCommentEvent","payload":{"issue":{"number":3,"pull_request":{}},"action":"created","comment":{"id":11,"body":"@factory test","user":{"id":7,"login":"owner"}}}}`), &f); err != nil {
		t.Fatal(err)
	}
	gh, err := f.activity(r.Owner)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range []activity{a, gh} {
		if ok, e := r.matches(v, a); e != nil || !ok {
			t.Fatal(a, e)
		}
		a.Author.ID = 1
		if ok, _ := r.matches(v, a); ok {
			t.Fatal("untrusted comment")
		}
	}
}
func TestSelectorPolicy(t *testing.T) {
	r := route{scope: scope{Tracker: "gitlab", Triggers: map[string]trigger{"a": {Label: "ready", Workflow: "implement", When: `"ready" in issue.labels && issue.status == "Todo"`}}}}
	x := ticket{Labels: []string{"ready"}, State: "opened", Status: "Todo"}
	if r.eligible(x) != "implement" {
		t.Fatal("selector")
	}
	x.Status = "Blocked"
	if r.eligible(x) != "" {
		t.Fatal("unmatched")
	}
}
func TestJiraEnvelope(t *testing.T) {
	var issue jiraIssue
	for _, data := range []string{`{"structuredContent":{"data":{"key":"ABC-1"}}}`, `{"content":[{"type":"text","text":"{\"data\":{\"key\":\"ABC-1\"}}"}]}`} {
		if decodeJira([]byte(data), &issue) != nil || issue.Key != "ABC-1" {
			t.Fatal(data)
		}
	}
	if decodeJira([]byte(`{"isError":true}`), &issue) == nil {
		t.Fatal("accepted error")
	}
}
func TestIndependentSources(t *testing.T) {
	q, e := openQueueAt(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer q.Close()
	r := route{Root: "sample", ID: "a", scope: scope{Tracker: "gitlab"}, Repo: t.TempDir()}
	bad := subscription{route: r, source: source{Provider: "gitlab"}}
	r.Triggers = map[string]trigger{"sample": {Label: "sample"}}
	bad.route = r
	good := subscription{route: r, source: source{Provider: "fixture"}}
	for _, s := range []subscription{bad, good} {
		if e = q.pollSource(context.Background(), s); e != nil {
			t.Fatal(e)
		}
	}
	if q.get("error:"+bad.key()) == "" || q.get("checked:"+good.key()) == "" {
		t.Fatal("unreported failure or sibling blocked")
	}
}

func TestQueryRecheckAndConflicts(t *testing.T) {
	r := testRoute(t)
	r.Tracker = "jira"
	r.Prefix = "EX"
	rule := trigger{When: `issue.assignee == "user"`, Workflow: "triage"}
	r.Triggers = map[string]trigger{"assigned": rule}
	q, e := openQueueAt(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer q.Close()
	if e = q.observe(r, map[string]string{}, "init"); e != nil {
		t.Fatal(e)
	}
	x := ticket{Key: "EX-1", Assignee: "user", State: "opened"}
	r.Gates = nil
	r.Triggers["other"] = rule
	m := map[string]string{}
	if r.collect(m, x) == nil || len(m) > 0 {
		t.Fatal("ambiguous dispatch")
	}
	delete(r.Triggers, "other")
	for range 2 {
		if r.collect(m, x) != nil || q.observe(r, m, "poll") != nil {
			t.Fatal("poll failed")
		}
	}
	if jobs := q.list(); len(jobs) != 1 || !jobs[0].Auto {
		t.Fatal(jobs)
	}
	x.Assignee = ""
	if r.eligible(x) != "" {
		t.Fatal("revoked assignment dispatched")
	}

}
func TestHandoffAuthority(t *testing.T) {
	r := route{scope: scope{Provider: "jira", Owner: actor{1, "user"}}}
	if r.resolveSources() != nil || r.codeProvider() != "" || r.supportsImplementation() {
		t.Fatal("implicit code access")
	}
	r = route{scope: scope{Provider: "github"}}
	if r.resolveSources() != nil || r.supportsImplementation() {
		t.Fatal("issues-only implementation")
	}
	if r.validateEvent(eventRule{Event: "comment.created", Action: ruleAction{Busy: "interrupt", Prompt: "stop"}}) == nil {
		t.Fatal("implicit interrupt")
	}
	j := factoryJob{Flow: "implement", ReviewSHA: "abc", Thread: "reviewer", Implementer: "author"}
	if implementerThread(j) != "author" {
		t.Fatal("review thread used as writer")
	}
	r.Triggers = map[string]trigger{"review": {When: `"Review" in issue.labels`, Workflow: "review"}}
	j = factoryJob{Flow: "review", CardHead: "abc", Evidence: "PASS abc"}
	x := ticket{State: "opened", Head: "abc", Labels: []string{"Review"}}
	if !r.cardPass(j, x) {
		t.Fatal("valid review")
	}
	x.Head = "def"
	if r.cardPass(j, x) {
		t.Fatal("stale review")
	}
	x.Head = "abc"
	j.Evidence = "NOT PASS abc"
	if r.cardPass(j, x) {
		t.Fatal("unverified report")
	}
}

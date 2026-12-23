package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/cel-go/cel"
)

// Same workflow across three unrelated vocabularies. Only the workspace
// describes how the two facts are extracted and how the branch is named.
func TestPortableLifecycle(t *testing.T) {
	for _, tc := range []struct{ provider, field, first, next, end, branch, feedback, key string }{
		{"gitlab", "", "queue-a", "build-a", "accept-a", "task/", "Rework required", "42"},
		{"github", "F2", "intake", "active", "inspect", "cards/", "Amend", "CARD_7"},
		{"jira", "customfield_3", "A", "B", "C", "feature/", "Please fix", "EX-8"},
	} {
		t.Run(tc.provider, func(t *testing.T) {
			r := testRoute(t)
			source := map[string]string{
				"gitlab": "provider: gitlab\nhost: example.org",
				"jira":   "tracker: jira\nprefix: EX\nhost: example.org",
				"github": "provider: github\nhost: github.com\nboard: {id: board, partition: field, areas: [studio], active: active, result: result, status: status, format: '{state}'}",
			}[tc.provider]
			for _, name := range []string{"implement", "review"} {
				write(t, filepath.Join(r.Root, ".factory/workflows/"+name+".md"), name)
			}
			var fields strings.Builder
			for name, value := range map[string]string{"intake": tc.first, "build": tc.next, "inspect": tc.end} {
				if tc.field == "" {
					fmt.Fprintf(&fields, "  %s: {type: bool, source: {label: %s}}\n", name, value)
				} else {
					fmt.Fprintf(&fields, "  %s: {type: string, source: {field_id: %s}, values: {%s: '%t', %s: '%t', %s: '%t'}}\n", name, tc.field, tc.first, value == tc.first, tc.next, value == tc.next, tc.end, value == tc.end)
				}
			}
			suffix := ""
			if tc.field != "" {
				suffix = ` == "true"`
			}
			cfg := fmt.Sprintf(`
owner: {id: 7, username: owner}
steps: {implement: {kind: author}, review: {kind: verdict, publish: %t}}
fields:
%s
branch: {template: '%s{key}', pattern: '^%s([A-Za-z0-9_-]+)$', sources: [branch]}
feedback: '%s'
selectors:
  in: {where: 'issue.fields.intake%s', workflow: triage}
  work: {where: 'issue.fields.build%s', workflow: implement}
gates:
  resolved: "true"
  triage: 'issue.fields.intake%s'
  delivery: 'issue.fields.build%s'
  handoff: 'issue.fields.inspect%s'
`, tc.provider != "github", fields.String(), tc.branch, tc.branch, tc.feedback, suffix, suffix, suffix, suffix, suffix)
			cfg += "\nworkflows:\n  triage: {sandbox: read-only}\n  review: {sandbox: read-only}\n  implement: {}\nprojects:\n  billing:\n    " + strings.ReplaceAll(source, "\n", "\n    ") + "\n"
			rr, e := parseFactoryRoutes(r.Root, []byte(cfg))
			if e != nil {
				t.Fatal(e)
			}
			r = rr[0]
			q, e := openQueue()
			if e != nil {
				t.Fatal(e)
			}
			defer q.Close()
			if e = q.observe(r, map[string]string{}, "init"); e != nil {
				t.Fatal(e)
			}
			x := ticket{Key: tc.key, State: "opened"}
			for i, val := range []string{tc.first, tc.next, tc.end} {
				x.Labels = []string{val}
				x.Raw = obj{tc.field: val}
				m := map[string]string{}
				if e = r.collect(m, x); e != nil {
					t.Fatal(e)
				}
				for range 2 {
					if e = q.observe(r, m, "poll"); e != nil {
						t.Fatal(e)
					}
				}
				if i == 0 && !r.gate(x, "triage") || i == 1 && !r.gate(x, "delivery") {
					t.Fatal(val)
				}
			}
			jobs := q.list()
			if len(jobs) != 2 || jobs[0].Flow != "triage" || jobs[1].Flow != "implement" || !r.handedOff(x) || branchName(r, jobs[1], x) != tc.branch+tc.key {
				t.Fatal(jobs)
			}
			r.Trusted = []int{9}
			r.Owner = actor{9, "user"}
			r.Rules = map[string]eventRule{"notes": {Action: ruleAction{ReturnToDelivery: true, Prompt: "repair"}}}
			ev := &eventRun{Session: "implementer", Rule: "notes", Source: activity{Kind: "comment.created", Author: r.Owner, Body: "@user " + tc.feedback}}
			if !r.reviewReturn(factoryJob{Event: ev}) {
				t.Fatal("configured feedback rejected")
			}
			ev.Source.Author.ID = 88
			if r.reviewReturn(factoryJob{Event: ev}) {
				t.Fatal("untrusted feedback")
			}
		})
	}
}

func TestSelectorDiagnostics(t *testing.T) {
	r := testRoute(t)
	for _, expr := range []string{"issue.fields.unknown", "issue.key", "issue.key == 3", "event.status == 'x'"} {
		r.Triggers["ready"] = trigger{When: expr}
		if r.prepareSelectors() == nil {
			t.Fatal(expr)
		}
	}
	r.Tracker = "jira"
	var f issueField
	f.Type = "string"
	f.Source.FieldID = "customfield_1"
	r.Fields["lane"] = f
	r.Triggers["ready"] = trigger{When: `issue.fields.lane == "a"`, Workflow: "delivery"}
	if e := r.prepareSelectors(); e != nil {
		t.Fatal(e)
	}
	m := map[string]string{"7": "delivery"}
	if r.collect(m, ticket{Key: "7", State: "opened"}) == nil || m["7"] == "" {
		t.Fatal("missing field lost membership")
	}
	if _, e := parseFactoryRoutes(r.Root, []byte("rules:\n  legacy: {jql: unsafe}\n")); e == nil {
		t.Fatal("accepted old query")
	}
}

func TestOfflineMigration(t *testing.T) {
	r := testRoute(t)
	next := []byte("projects:\n  billing: {provider: gitlab, host: example.org}\nworkflows:\n  delivery: {}\n")
	path := filepath.Join(r.Root, ".factory", "config.yaml")
	write(t, filepath.Join(r.Root, ".factory", "config.next.yaml"), string(next))
	old, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	q, e := openQueue()
	if e != nil {
		t.Fatal(e)
	}
	defer q.Close()
	k := r.key()
	candidate, e := parseFactoryRoutes(r.Root, next)
	if e != nil {
		t.Fatal(e)
	}
	proof, e := candidate[0].priorDigest(old)
	if e != nil {
		t.Fatal(e)
	}
	q.set("trust:"+k, proof)
	q.set("events:"+k, "57")
	q.set("seen:"+k, `{"22":"alpha"}`)
	q.save(factoryJob{Route: k, Key: "preserve", State: "paused", Policy: proof, Thread: "original"})
	q.save(factoryJob{Route: k, Key: "held", State: "waiting_input", Policy: "other"})
	ctx := context.Background()
	nextPath := filepath.Join(r.Root, ".factory", "config.next.yaml")
	write(t, nextPath, strings.Replace(string(next), "example.org", "other.example.org", 1))
	if q.migrateSelectors(ctx, r.Root, true) == nil {
		t.Fatal("authority changed")
	}
	write(t, nextPath, string(next))
	q.save(factoryJob{Key: "pending", Route: k, Policy: proof, State: "waiting_external"})
	if q.migrateSelectors(ctx, r.Root, true) == nil {
		t.Fatal("live wait migrated")
	}
	if _, e = q.Exec("DELETE FROM jobs WHERE id='pending'"); e != nil {
		t.Fatal(e)
	}
	if e = q.migrateSelectors(ctx, r.Root, false); e != nil {
		t.Fatal(e)
	}
	b, _ := os.ReadFile(path)
	if string(b) != string(old) || q.get("trust:"+k) != proof {
		t.Fatal("preview mutated state")
	}
	if e = q.migrateSelectors(ctx, r.Root, true); e != nil {
		t.Fatal(e)
	}
	rr, e := factoryRoutes(r.Root)
	if e != nil {
		t.Fatal(e)
	}
	jobs := q.list()
	if len(jobs) != 2 || jobs[0].Policy != rr[0].digest() || jobs[0].Thread != "original" || jobs[0].State != "paused" || jobs[1].Policy != "other" || q.get("events:"+k) != "57" || q.get("trust:"+k) != rr[0].digest() {
		t.Fatal(jobs)
	}
	files, _ := filepath.Glob(filepath.Join(factoryDir(), "migration-*", "queue.db"))
	if len(files) != 1 {
		t.Fatal(files)
	}
	var m map[string]string
	if json.Unmarshal([]byte(q.get("seen:"+k)), &m) != nil || m["22"] != "alpha" {
		t.Fatal(m)
	}
}

func TestAdmissionOnEveryAttempt(t *testing.T) {
	r := testRoute(t)
	j := factoryJob{Flow: "delivery", Auto: true, Attempts: 3, Thread: "writer"}
	x := ticket{State: "opened", Key: "7", Labels: []string{"go"}}
	if ok, e := r.canDispatch(j, x); e != nil || !ok {
		t.Fatal(e)
	}
	env, e := r.issueEnv()
	if e != nil {
		t.Fatal(e)
	}
	p, e := compileIssue(env, "true")
	if e != nil {
		t.Fatal(e)
	}
	r.compare = map[string]cel.Program{"delivery": p}
	if e = r.collect(map[string]string{}, x); e != nil {
		t.Fatal(e)
	}
	r.Gates["delivery"] = "false"
	if r.collect(map[string]string{}, x) == nil {
		t.Fatal("missed comparison mismatch")
	}
	r.compare = nil
	if ok, e := r.canDispatch(j, x); e != nil || ok {
		t.Fatal("retry bypassed gate", e)
	}
	r.Gates["delivery"] = "true"
	m := map[string]string{}
	for _, state := range []string{"opened", "closed", "opened"} {
		x.State = state
		if e := r.collect(m, x); e != nil || (m[x.Key] != "") != (state == "opened") {
			t.Fatal(state, m, e)
		}
	}
	r.Board = &githubBoard{}
	r.Gates = nil
	for _, expr := range []string{`!("held" in issue.labels)`, `issue.status != "paused"`, `issue.assignees.size()==0`} {
		r.Triggers["ready"] = trigger{When: expr, Workflow: "implement"}
		if r.prepareSelectors() == nil {
			t.Fatal(expr)
		}
	}
}

func TestDeltaMatchesCompleteRead(t *testing.T) {
	r := testRoute(t)
	prior := map[string]string{"1": "delivery", "2": "delivery"}
	current := []ticket{
		{Key: "1", State: "opened", Labels: []string{"go"}},
		{Key: "2", State: "closed", Labels: []string{"go"}},
		{Key: "3", State: "opened", Labels: []string{"go"}},
	}
	full := map[string]string{}
	for i, x := range current {
		if e := r.collect(full, x); e != nil {
			t.Fatal(e)
		}
		if i > 0 {
			if e := r.collect(prior, x); e != nil {
				t.Fatal(e)
			}
		}
	}
	if ticketData(full) != ticketData(prior) || len(full) != 2 {
		t.Fatal(full, prior)
	}
}

func TestJiraNativeFacts(t *testing.T) {
	r := testRoute(t)
	r.Tracker = "jira"
	r.Prefix = "EX"
	r.Gates = map[string]string{"handoff": `issue.comments.exists(c,c.contains(issue.assignee))`}
	r.Triggers = map[string]trigger{"a": {Workflow: "triage", When: `issue.assignee == "staff" && "assigned" in issue.labels`}}
	var x jiraIssue
	if e := json.Unmarshal([]byte(`{"key":"EX-7","fields":{"status":{"name":"Lane","statusCategory":{"key":"new"}},"assignee":{"name":"staff"},"labels":["assigned"],"comment":{"total":1,"comments":[{"body":"staff"}]}}}`), &x); e != nil {
		t.Fatal(e)
	}
	got, e := r.jiraTicket(x)
	if e != nil || r.eligible(got) != "triage" || !r.gate(got, "handoff") {
		t.Fatal(got, e)
	}
	x.Fields.Comment.Comments = nil
	if _, e = r.jiraTicket(x); e == nil {
		t.Fatal("partial comments")
	}
}

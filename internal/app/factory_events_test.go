package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func ruleFixture(t *testing.T) route {
	r := testRoute(t)
	r.Owner = actor{7, "owner"}
	r.Trusted = []int{8}
	r.Repository = "demo/web"
	r.Text["audit"] = "Audit {issue} {mr.sha}"
	r.Rules = map[string]eventRule{
		"direct": {Event: "gitlab.mr.comment.created", When: `event.author.id == owner.id && event.body.startsWith("@"+owner.username+" [RUN] ")`, Action: ruleAction{Command: `^@owner \[RUN\] ([\s\S]*)$`, Allowed: []string{"audit"}, Session: "implementer", Reaction: "eyes"}},
		"review": {Event: "gitlab.mr.comment.created", When: `event.author.id in trusted_reviewers && owner.username in event.mentions && event.body.contains("changes required")`, Action: ruleAction{Prompt: "Review {event.body}", Session: "implementer"}},
	}
	if e := r.prepareRules(); e != nil {
		t.Fatal(e)
	}
	return r
}
func TestFactoryCEL(t *testing.T) {
	r := ruleFixture(t)
	a := activity{Kind: "gitlab.mr.comment.created", Body: "@owner [RUN] $audit\nadditional details", Author: r.Owner, MR: 1}
	run, flow, e := r.selectAction(a)
	if e != nil || run == nil || flow != "audit" || run.Prompt != "additional details" {
		t.Fatal(run, flow, e)
	}
	if text := assignment(factoryJob{Event: run, Issue: "5", Flow: flow}, r); !strings.Contains(text, "additional details") || !strings.Contains(text, "Audit https://example.org/demo/web/-/issues/5") {
		t.Fatal(text)
	}
	for _, id := range []int{8, 77} {
		a.Author.ID = id
		if got, _, _ := r.selectAction(a); got != nil {
			t.Fatal("untrusted command")
		}
	}
	a.Author = actor{8, "reviewer"}
	a.Body = "@owner changes required"
	if got, _, e := r.selectAction(a); e != nil || got == nil || got.Rule != "review" {
		t.Fatal(got, e)
	}
	a.Body = "@owner approved"
	if got, _, _ := r.selectAction(a); got != nil {
		t.Fatal("spurious rework")
	}
	a.Author = r.Owner
	a.Body = "@owner [RUN] $unknown"
	if _, _, e := r.selectAction(a); e == nil {
		t.Fatal("unknown workflow")
	}
	a.Body = "> @owner [RUN] hello"
	if got, _, _ := r.selectAction(a); got != nil {
		t.Fatal("quote")
	}
	if _, e := compileRule(eventRule{When: "1 + 2"}); e == nil {
		t.Fatal("not a predicate")
	}
	if _, e := compileRule(eventRule{When: "shell('test')"}); e == nil {
		t.Fatal("unbound function")
	}
}
func TestFactoryService(t *testing.T) {
	for _, platform := range []string{"darwin", "linux"} {
		j := serviceJob(platform, "/home/test", "/home/test/bin/wh")
		if len(j.Files) != 1 || len(j.Start) == 0 || len(j.Stop) == 0 || !strings.Contains(ticketData(j), "factory") {
			t.Fatal(j)
		}
	}
}

func TestFactoryEventCursor(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture")
	}
	r := ruleFixture(t)
	root := r.Repo
	if e := os.MkdirAll(root, 0700); e != nil {
		t.Fatal(e)
	}
	g(t, r.Repo, "init", "-b", "main")
	g(t, r.Repo, "remote", "add", "origin", "git@example.org:demo/web.git")
	write(t, filepath.Join(r.Repo, "a"), "fixture")
	g(t, r.Repo, "add", "a")
	g(t, r.Repo, "commit", "-m", "test")
	checkout := filepath.Join(r.Root, ".worktrees", "demo")
	g(t, root, "worktree", "add", "-b", "feat/issue-5-test", checkout)
	dir := t.TempDir()
	tool := filepath.Join(dir, "glab")
	write(t, tool, `#!/bin/sh
set -eu
case "$4" in
user) echo '{"id":7,"username":"owner"}';;
*/events*) cat feed;;
*/merge_requests/1) printf '{"iid":1,"state":"opened","source_project_id":1,"target_project_id":1,"sha":"%s","source_branch":"feat/issue-5-test","target_branch":"main"}' "$(git rev-parse HEAD)";;
*/issues/5) echo '{"iid":5,"state":"opened"}';;
*/notes/*/award_emoji) echo "$8" >>reactions;;
*/notes/12) cat rejected;;
*/notes/13) cat fresh;;
*/notes/11) cat note;;
*) exit 1;;
esac`)
	if e := os.Chmod(tool, 0700); e != nil {
		t.Fatal(e)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	note := `{"id":11,"author":{"id":7,"username":"owner"},"body":"@owner [RUN] hello","noteable_iid":1,"noteable_type":"MergeRequest"}`
	write(t, filepath.Join(root, "note"), note)
	feed := filepath.Join(root, "feed")
	write(t, feed, `[{"id":2}]`)
	q, e := openQueue()
	if e != nil {
		t.Fatal(e)
	}
	defer q.Close()
	ctx := context.Background()
	if e = q.events(ctx, r, "init"); e != nil {
		t.Fatal(e)
	}
	if len(q.list()) != 0 {
		t.Fatal("baseline replay")
	}
	write(t, feed, `[{"id":3,"action_name":"commented on","author":{"id":7,"username":"owner"},"note":`+note+`},{"id":2}]`)
	for range 2 {
		q.set("events:"+r.key(), "2")
		if e = q.events(ctx, r, "poll"); e != nil {
			t.Fatal(e)
		}
	}
	js := q.list()
	if len(js) != 1 || js[0].Path != checkout || js[0].Event.Prompt != "hello" {
		t.Fatal(js, q.get("rejected:"+r.key()))
	}
	b, _ := os.ReadFile(filepath.Join(root, "reactions"))
	if string(b) != "name=eyes\n" {
		t.Fatal(string(b))
	}
	var j factoryJob
	if e = json.Unmarshal([]byte(ticketData(js[0])), &j); e != nil || j.Event.Source.Note != 11 {
		t.Fatal(e, j)
	}

	bad := strings.ReplaceAll(strings.ReplaceAll(note, `"id":11`, `"id":12`), "hello", "$not-allowed")
	write(t, filepath.Join(root, "rejected"), bad)
	write(t, feed, `[{"id":4,"action_name":"commented on","author":{"id":7,"username":"owner"},"note":`+bad+`},{"id":3}]`)
	for range 2 {
		q.set("events:"+r.key(), "3")
		if e = q.events(ctx, r, "poll"); e != nil {
			t.Fatal(e)
		}
	}
	if len(q.list()) != 1 || !strings.Contains(q.get("rejected:"+r.key()), "note 12") {
		t.Fatal(q.list())
	}
	fresh := strings.ReplaceAll(note, `"id":11`, `"id":13`)
	write(t, filepath.Join(root, "fresh"), fresh)
	write(t, feed, `[{"id":5,"action_name":"commented on","author":{"id":7,"username":"owner"},"note":`+fresh+`},{"id":4}]`)
	if e = q.events(ctx, r, "poll"); e != nil {
		t.Fatal(e)
	}
	b, _ = os.ReadFile(filepath.Join(root, "reactions"))
	if len(q.list()) != 2 || string(b) != "name=eyes\nname=x\nname=eyes\n" {
		t.Fatal(q.list(), string(b))
	}
}

func TestFactoryIssueBinding(t *testing.T) {
	r := route{scope: scope{Tracker: "jira", Prefix: "DEMO"}}
	for _, v := range []struct{ branch, title, description, key, problem string }{
		{"feat/DEMO-1", "DEMO-2", "DEMO-3", "DEMO-1", ""},
		{"fix/session", "fix: session — DEMO-2", "DEMO-3", "DEMO-2", ""},
		{"fix/session", "session", "[DEMO-3](https://example.org/browse/DEMO-3)", "DEMO-3", ""},
		{"fix/session", "DEMO-3 DEMO-4", "DEMO-3", "", "ambiguous"},
		{"fix/session", "OTHER-1", "XDEMO-1", "", "missing"},
	} {
		got, e := r.issueFor(mergeRequest{Source: v.branch, Title: v.title, Description: v.description})
		if got != v.key || v.problem == "" && e != nil || v.problem != "" && (e == nil || !strings.Contains(e.Error(), v.problem)) {
			t.Fatal(v, got, e)
		}
	}
}

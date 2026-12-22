package app

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestBoardRoute(t *testing.T) {
	r := route{scope: scope{Board: &githubBoard{Areas: []string{"Tools"}}}}
	r.Repository = "example/tools"
	var i boardItem
	i.ID = "item"
	i.Area.Name = "Tools"
	i.Content.Kind = "DraftIssue"
	if !r.accepts(i) {
		t.Fatal("private draft")
	}
	i.Content.Kind = "Issue"
	i.Content.State = "OPEN"
	if r.accepts(i) {
		t.Fatal("foreign issue")
	}
	i.Content.Repository.NameWithOwner = r.Repository
	if !r.accepts(i) {
		t.Fatal("issue")
	}
	i.Content.Kind = "PullRequest"
	i.Factory.Name = "Implement"
	if r.accepts(i) {
		t.Fatal("PR implementation")
	}
	i.Factory.Name = "Review"
	if !r.accepts(i) {
		t.Fatal("PR review")
	}
	i.Area.Name = "Other"
	if r.accepts(i) {
		t.Fatal("wrong area")
	}
	i.Area.Name = "Tools"
	i.Status.Name = "Done"
	if r.accepts(i) {
		t.Fatal("already done")
	}
}
func TestBoardReview(t *testing.T) {
	j := factoryJob{Implementer: "a", ReviewThread: "b", ReviewSHA: "abc"}
	for _, s := range []string{"NOT PASS abc", "PASS def", "PASS abc\\nno", "BYPASS abc"} {
		j.Evidence = s
		if reviewPass(j) {
			t.Fatal(s)
		}
	}
	j.Evidence = "tests passed\nPASS abc"
	if !reviewPass(j) {
		t.Fatal("missing verdict")
	}
	j.ReviewThread = "a"
	if reviewPass(j) {
		t.Fatal("self review")
	}
}
func TestBoardHandoff(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix fixture")
	}
	r := testRoute(t)
	repo(t, r.Repo)
	dir := t.TempDir()
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	sha := git(r.Repo, "rev-parse", "HEAD")
	if sha == "" {
		t.Fatal("missing HEAD")
	}
	r.Tracker = "github"
	r.Target = "main"
	r.Repository = "example/tools"
	j := factoryJob{Path: r.Repo, Branch: "feature", Flow: "implement", Thread: "author"}
	q := queue{}
	for _, state := range []string{"PENDING", "SUCCESS", "SUCCESS"} {
		data := `{"number":4,"state":"OPEN","headRefName":"feature","baseRefName":"main","headRefOid":"` + sha + `","mergeable":"MERGEABLE","statusCheckRollup":[{"state":"` + state + `"}]}`
		if err := os.WriteFile(filepath.Join(dir, "gh"), []byte("#!/bin/sh\necho '"+data+"'\n"), 0700); err != nil {
			t.Fatal(err)
		}
		if j.ReviewSHA != "" {
			j.Thread = "reviewer"
			j.Evidence = "PASS " + sha
			q.finishBoard(context.Background(), r, &j)
			break
		}
		q.checkBoardPR(context.Background(), r, &j)
		if state == "PENDING" && j.State != "waiting_external" || state == "SUCCESS" && (j.State != "queued" || j.Thread != "" || j.ReviewSHA != sha) {
			t.Fatal(j)
		}
	}
	if j.State != "completed" || !strings.Contains(j.Reason, sha) {
		t.Fatal(j)
	}
}

func TestBoardWaitResume(t *testing.T) {
	r := testRoute(t)
	r.Tracker = "github"
	q, e := openQueue()
	if e != nil {
		t.Fatal(e)
	}
	defer q.Close()
	for _, sha := range []string{"", "reviewed"} {
		j := factoryJob{Key: "card", State: "waiting_external", AwaitPR: true, Thread: "author", ReviewSHA: sha, Attempts: 2}
		for _, action := range []string{"pause", "resume"} {
			j.Action = action
			q.handle(&j, r)
		}
		if j.State != "waiting_external" || j.Thread != "author" || j.Attempts != 2 || j.ReviewSHA != sha {
			t.Fatal(j)
		}
	}
}
func TestBoardConfig(t *testing.T) {
	r := testRoute(t)
	r.Host = "github.com"
	r.Board = &githubBoard{ID: "project", Areas: []string{"area"}, Active: "active", Status: "status", Result: "result"}
	r.Triggers = map[string]trigger{}
	for _, f := range []string{"implement", "triage", "review"} {
		r.Triggers[f] = trigger{Label: f, Workflow: f}
		r.Text[f] = "prompt"
		r.Flows[f] = policy{Sandbox: "read-only"}
	}
	areas := map[string]bool{}
	if !r.validBoard(areas) || r.validBoard(areas) {
		t.Fatal("expected unique area")
	}
	r.Board.Areas = []string{" "}
	if r.validBoard(map[string]bool{}) {
		t.Fatal("empty area")
	}
	r.Board.Areas = []string{"area"}
	r.Flows["review"] = policy{Sandbox: "workspace-write"}
	if r.validBoard(map[string]bool{}) {
		t.Fatal("writable review")
	}
	r.Flows["review"] = policy{Sandbox: "read-only"}
	delete(r.Triggers, "review")
	if r.validBoard(map[string]bool{}) {
		t.Fatal("missing review")
	}
}

func TestGitHubReactivation(t *testing.T) {
	r := testRoute(t)
	r.Tracker = "github"
	r.Sources = nil
	q, e := openQueue()
	if e != nil {
		t.Fatal(e)
	}
	defer q.Close()
	j := factoryJob{Key: "issue", Action: "reopen", Flow: "implement", Thread: "author", Implementer: "author", ReviewThread: "reviewer", ReviewSHA: "old", ReviewRounds: 1, MR: 4, AwaitPR: true, Evidence: "PASS old"}
	q.handle(&j, r)
	if j.State != "queued" || j.Thread != "" || j.Implementer != "" || j.ReviewThread != "" || j.ReviewSHA != "" || j.ReviewRounds != 0 || j.MR != 0 || j.AwaitPR || j.Evidence != "" {
		t.Fatal(j)
	}
	r.Board = &githubBoard{}
	for _, a := range []string{"reopen", "fresh"} {
		j = factoryJob{Key: "card", Flow: "review", Action: a, CardHead: "old", Thread: "reviewer"}
		q.handle(&j, r)
		if j.State != "queued" || j.CardHead != "" || j.Thread != "" {
			t.Fatal(j)
		}
	}
	j = factoryJob{Key: "issue2", Flow: "implement", ReviewSHA: "current", Implementer: "author", Thread: "reviewer", Action: "fresh"}
	q.handle(&j, r)
	if j.Thread != "" || implementerThread(j) != "author" || j.ReviewSHA != "current" {
		t.Fatal(j)
	}
}

package app

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestFactorySelectionPersistence(t *testing.T) {
	r := testRoute(t)
	write(t, filepath.Join(r.Root, ".factory/config.yaml"), `
model: workspace
reasoning_effort: low
groups:
  services:
    tracker: fixture
    model: group
    reasoning_effort: high
projects:
  billing:
    tracker: fixture
    model: project
workflows:
  delivery: {model: workflow, max_minutes: 75, sandbox: read-only}
  triage: {reasoning_effort: medium}
`)
	rs, err := factoryRoutes(r.Root)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range rs {
		if v.ID == r.ID {
			r = v
		}
	}
	if r.Flows["triage"].Model != "project" || r.Flows["triage"].Effort != "medium" || r.Flows["delivery"].Effort != "high" {
		t.Fatal(r.Flows)
	}
	write(t, filepath.Join(r.Root, ".factory/workflows/manual.md"), "inspect {issue}")
	digest := r.digest()
	q, err := openQueue()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		flow string
		opts selection
	}{
		{"delivery", selection{Effort: "low"}}, {"triage", selection{Model: "once"}}, {"manual", selection{Model: "ad-hoc", Effort: "medium"}},
	} {
		if _, err = q.enqueueWith(r, "TEST-1", tc.flow, false, tc.opts); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = q.enqueue(r, "TEST-2", "delivery", true); err != nil {
		t.Fatal(err)
	}
	if err = q.Close(); err != nil {
		t.Fatal(err)
	}
	q, err = openQueue()
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	if _, err = q.enqueueWith(r, "TEST-1", "delivery", false, selection{Effort: "high"}); err == nil {
		t.Fatal("overwrote existing selection")
	}
	if _, err = q.enqueue(r, "TEST-1", "delivery", false); err != nil {
		t.Fatal(err)
	}
	jobs := q.list()
	if len(jobs) != 4 {
		t.Fatal(jobs)
	}
	for i, want := range [][2]string{{"workflow", "low"}, {"once", "medium"}, {"ad-hoc", "medium"}, {"workflow", "high"}} {
		j := jobs[i]
		rr, err := r.forJob(j)
		if err != nil {
			t.Fatal(err)
		}
		p := j.executionPolicy(rr.Flows[j.Flow])
		if p.Model != want[0] || p.Effort != want[1] || j.Model != p.Model || j.Effort != p.Effort {
			t.Fatal(j, p)
		}
		if j.Flow == "delivery" && (p.Sandbox != "read-only" || p.Minutes != 75) {
			t.Fatal(p)
		}
	}
	if r.digest() != digest {
		t.Fatal("modified trusted policy")
	}
}

func TestFactorySelectionInput(t *testing.T) {
	for _, o := range []map[string]string{{"--model": ""}, {"--model": "--fresh"}, {"--effort": "fake"}, {"--mr": "1"}, {"--sha": "123"}, {"--mr": "0", "--sha": strings.Repeat("a", 40)}} {
		if _, e := parseSelection("enqueue", o); e == nil {
			t.Fatal(o)
		}
	}
	if _, e := parseSelection("resume", map[string]string{"--model": "new"}); e == nil {
		t.Fatal("resume override")
	}
}

func TestFactoryCandidateHandoff(t *testing.T) {
	r := testRoute(t)
	r.Tracker = "jira"
	r.Prefix = "DEMO"
	r.Branch = demoBranch()
	r.Target = "main"
	r.Text["deliver-to"] = "TEST only {issue} !{mr.iid} {mr.sha}"
	r.Flows["deliver-to"] = policy{Model: "small", Effort: "low"}
	q, e := openQueue()
	if e != nil {
		t.Fatal(e)
	}
	defer q.Close()
	if _, e = q.enqueue(r, "DEMO-2", "deliver-to", false); e == nil {
		t.Fatal("unpinned")
	}
	sha := strings.Repeat("a", 40)
	opts, e := parseSelection("enqueue", map[string]string{"--mr": "42", "--sha": sha, "--model": "once", "--effort": "medium"})
	if e != nil {
		t.Fatal(e)
	}
	for _, s := range []string{sha, sha, strings.Repeat("b", 40)} {
		opts.CandidateSHA = s
		if _, e = q.enqueueWith(r, "DEMO-2", "deliver-to", false, opts); e != nil {
			t.Fatal(e)
		}
	}
	js := q.list()
	if len(js) != 2 {
		t.Fatal(js)
	}
	j := js[0]
	if assignment(j, r) != "TEST only DEMO-2 !42 "+sha || j.Model != "once" || j.Effort != "medium" {
		t.Fatal(j)
	}
	m := mergeRequest{Source: "fix/DEMO-1-title", Target: "main", State: "opened", IID: 42, Project: 7, Destination: 7, SHA: sha}
	if e = j.checkCandidate(r, ticket{Parent: "DEMO-1"}, m); e != nil {
		t.Fatal(e)
	}
	if j.checkCandidate(r, ticket{}, m) == nil {
		t.Fatal("unrelated issue")
	}
	if js[1].checkCandidate(r, ticket{Parent: "DEMO-1"}, m) == nil {
		t.Fatal("changed head")
	}
	m.Project = 1
	if j.checkCandidate(r, ticket{Parent: "DEMO-1"}, m) == nil {
		t.Fatal("fork")
	}
}

func TestFactoryImplementationCheckout(t *testing.T) {
	r := testRoute(t)
	r.Steps["implement"] = processStep{Kind: "author"}
	r.Tracker = "fixture"
	r.Base = "main"
	repo(t, r.Repo)
	j := factoryJob{Flow: "implement", Issue: "TEST-5", Branch: "feat/issue-5"}
	dir, e := r.checkout(&j, false, true)
	if e != nil || dir == r.Repo || git(dir, "branch", "--show-current") != j.Branch {
		t.Fatal(dir, e)
	}
	if git(r.Repo, "branch", "--show-current") != "main" {
		t.Fatal("primary changed")
	}
}

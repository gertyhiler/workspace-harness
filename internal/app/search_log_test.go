package app

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestSearchHistory(t *testing.T) {
	root := fixture(t)
	t.Setenv("WH_QUERY_LOG", "")
	t.Setenv("WH_SESSION_ID", "private-session-label")
	s, _ := openSession(root)
	for i := 0; i < 3; i++ {
		run(t, root, 3, "resolve", "Диспетчер")
		run(t, root, 0, "context", "booking")
	}
	r := run(t, root, 0, "suggestions")
	if len(r.Items) != 1 || r.Items[0]["suggested_target"] != "booking" || r.Items[0]["misses"] != 3 || r.Items[0]["followups"] != 3 {
		t.Fatal(r)
	}
	run(t, root, 3, "resolve", "диспетчер")
	run(t, root, 0, "resolve", "mail")
	r = run(t, root, 0, "suggestions")
	if len(r.Items) != 1 || r.Items[0]["suggested_target"] != nil || r.Items[0]["conflicting_targets"] != 2 {
		t.Fatal(r)
	}
	// A log is evidence only and must not teach the resolver an alias.
	run(t, root, 3, "resolve", "диспетчер")
	for _, q := range []string{"https://example.invalid/private", "sk-sensitive", "secret value", "user@example.invalid", "123456789", "../confidential"} {
		run(t, root, 3, "resolve", q)
	}
	files, err := filepath.Glob(filepath.Join(s.searchDir(), "*.jsonl"))
	if err != nil || len(files) == 0 {
		t.Fatal(err)
	}
	for _, file := range files {
		info, err := os.Stat(file)
		if err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
			t.Fatal(err, info)
		}
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, term := range []string{"private", "sensitive", "secret", "example.invalid", "123456789", "confidential", root} {
			if strings.Contains(string(b), term) {
				t.Fatal("private information in log")
			}
		}
	}
}

func TestSearchSessionBoundaries(t *testing.T) {
	root := fixture(t)
	t.Setenv("WH_QUERY_LOG", "")
	t.Setenv("CODEX_THREAD_ID", "")
	t.Setenv("WH_SESSION_ID", "")
	for i := 0; i < 3; i++ {
		run(t, root, 3, "resolve", "missing")
		run(t, root, 0, "resolve", "web")
		t.Setenv("WH_SESSION_ID", "isolated-a")
		run(t, root, 3, "resolve", "other")
		t.Setenv("WH_SESSION_ID", "isolated-b")
		run(t, root, 0, "resolve", "web")
		t.Setenv("WH_SESSION_ID", "")
	}
	r := run(t, root, 0, "suggestions")
	if len(r.Items) != 2 {
		t.Fatal(r)
	}
	for _, item := range r.Items {
		if item["suggested_target"] != nil || item["followups"] != nil {
			t.Fatal(item)
		}
	}
}

func TestSearchLogState(t *testing.T) {
	root := fixture(t)
	s, _ := openSession(root)
	t.Setenv("WH_QUERY_LOG", "0")
	run(t, root, 3, "resolve", "missing")
	if exists(s.searchDir()) {
		t.Fatal("logging disabled")
	}
	t.Setenv("WH_QUERY_LOG", "1")
	old := filepath.Join(s.searchDir(), "2020-01-01.jsonl")
	write(t, old, "{}")
	keep := filepath.Join(s.searchDir(), "notes.jsonl")
	write(t, keep, "keep")
	run(t, root, 0, "resolve", "web")
	if exists(old) || !exists(keep) {
		t.Fatal("retention")
	}
	if runtime.GOOS != "windows" {
		t.Setenv("WH_HOME", "")
		t.Setenv("XDG_STATE_HOME", t.TempDir())
		if !strings.HasPrefix(s.searchDir(), filepath.Join(os.Getenv("XDG_STATE_HOME"), "workspace-harness", "search")+string(filepath.Separator)) {
			t.Fatal(s.searchDir())
		}
	}
	if expiredSearch("2026-01-02.jsonl", time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)) {
		t.Fatal("removed current window")
	}
}

func TestSearchLogUnavailable(t *testing.T) {
	root := fixture(t)
	t.Setenv("WH_QUERY_LOG", "1")
	s, _ := openSession(root)
	write(t, s.searchDir(), "blocked")
	run(t, root, 0, "resolve", "booking")
}

func TestSuggestionsExpireAfterAliasAdded(t *testing.T) {
	root := fixture(t)
	t.Setenv("WH_QUERY_LOG", "1")
	for i := 0; i < 3; i++ {
		run(t, root, 3, "resolve", "dispatch")
	}
	if len(run(t, root, 0, "suggestions").Items) != 1 {
		t.Fatal("missing repeated miss")
	}
	file := filepath.Join(root, ".workspace-harness", "projects", "billing.yaml")
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	write(t, file, string(b)+"\naliases: [dispatch]\n")
	if r := run(t, root, 0, "suggestions"); len(r.Items) != 0 {
		t.Fatal(r)
	}
}

func TestFeedbackRequiresFreshSelection(t *testing.T) {
	root := fixture(t)
	s, _ := openSession(root)
	now := time.Now().UTC()
	prev := searchEvent{At: now, Active: "web", Groups: []string{"travel"}}
	next := prev
	next.Target = "booking"
	if !s.relatedSearch(prev, next) {
		t.Fatal("expected follow-up")
	}
	next.At = now.Add(6 * time.Minute)
	if s.relatedSearch(prev, next) {
		t.Fatal("stale follow-up")
	}
	next.At = now
	next.Active = "mail"
	if s.relatedSearch(prev, next) {
		t.Fatal("wrong project")
	}
}

func TestSearchRejectsRedirectedState(t *testing.T) {
	root := fixture(t)
	t.Setenv("WH_QUERY_LOG", "1")
	s, _ := openSession(root)
	outside := t.TempDir()
	parent := filepath.Dir(s.searchDir())
	if err := os.MkdirAll(filepath.Dir(parent), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, parent); err != nil {
		t.Skip(err)
	}
	target := filepath.Join(outside, filepath.Base(s.searchDir()))
	old := filepath.Join(target, "2020-01-01.jsonl")
	write(t, old, "preserve")
	run(t, root, 0, "resolve", "web")
	run(t, root, 1, "suggestions")
	if entries, err := os.ReadDir(target); err != nil || len(entries) != 1 || !exists(old) {
		t.Fatal(entries, err)
	}
}

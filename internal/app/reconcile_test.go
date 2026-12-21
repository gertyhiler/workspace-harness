package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestReviewProof(t *testing.T) {
	gh := `{"state":"closed","merged_at":"2026-12-21","head":{"repo":{"id":1},"ref":"feat/a","sha":"abc"},"base":{"repo":{"id":1},"ref":"main"}}`
	gl := `{"state":"merged","merged_at":"2026-12-21","source_project_id":1,"target_project_id":1,"source_branch":"feat/a","target_branch":"main","sha":"abc"}`
	for _, tc := range []struct {
		row    string
		github bool
		want   string
	}{
		{gh, true, "merged"}, {gl, false, "merged"}, {strings.Replace(gh, "abc", "old", 1), true, "no-matching-review"},
		{strings.Replace(gl, "main", "staging", 1), false, "no-matching-review"},
		{strings.Replace(gh, "id\":1", "id\":2", 1), true, "no-matching-review"},
		{strings.Replace(gl, "merged", "closed", 1), false, "no-matching-review"},
		{gh + "," + strings.Replace(gh, "closed", "open", 1), true, "open"},
		{"oops", true, "provider-unavailable"},
	} {
		if got := reviewProof([]byte("["+tc.row+"]"), tc.github, "feat/a", "abc"); got != tc.want {
			t.Fatal(got, tc)
		}
	}
	if !confirmedRefs("base\trefs/heads/main", "base", "feat/a", "abc") || confirmedRefs("base\trefs/heads/main\nnew\trefs/heads/feat/a", "base", "feat/a", "abc") || confirmedRefs("old\trefs/heads/main", "base", "feat/a", "abc") {
		t.Fatal("remote proof")
	}
}

func TestSweepProtection(t *testing.T) {
	r, p, _, _ := inputFixture(t)
	d := filepath.Join(r, ".worktrees/web/feat/a")
	g(t, p, "worktree", "add", "-b", "feat/a", d)
	run(t, r, 5, "worktree", "sweep", "--apply")
	run(t, r, 0, "worktree", "enroll", "--apply")
	check := func(want string) {
		t.Helper()
		run(t, r, 0, "worktree", "sweep", "--apply")
		v := run(t, r, 0, "worktree", "report")
		if len(v.Items) != 1 || v.Items[0]["status"] != want || !exists(d) {
			t.Fatalf("%s: %+v", want, v)
		}
	}
	check("not-enrolled")
	run(t, r, 0, "worktree", "pin", "web", "feat/a", "--apply")
	check("pinned")
	run(t, r, 0, "worktree", "unpin", "web", "feat/a", "--apply")
	g(t, p, "worktree", "lock", d)
	check("locked")
	g(t, p, "worktree", "unlock", d)
	write(t, filepath.Join(d, "notes"), "keep")
	check("dirty")
	sess, _ := openSession(r)
	_, file, _ := sess.sweepPaths()
	var x sweepState
	if read(file, &x) != nil || len(x.Seen) != 1 {
		t.Fatal(x)
	}
	for k, v := range x.Seen {
		v.Since = time.Now().Add(-48 * time.Hour)
		x.Seen[k] = v
	}
	if save(file, x) != nil {
		t.Fatal("state")
	}
	before, _ := os.ReadFile(file)
	preview := run(t, r, 0, "worktree", "sweep")
	after, _ := os.ReadFile(file)
	if string(before) != string(after) || preview.Items[0]["attention"] != true {
		t.Fatal(preview)
	}
	if os.Symlink(d, filepath.Join(p, "node_modules")) != nil || isolatedTree(p, d) {
		t.Fatal("dependent checkout")
	}
	run(t, r, 5, "worktree", "tick", "invalid")
}
func TestWatchJobs(t *testing.T) {
	for _, platform := range []string{"darwin", "linux"} {
		j := renderJob(platform, "wh-trees-test", "/bin/wh", "/work space", "trees-abc", "/home/user")
		var all string
		for _, v := range j.Files {
			all += v
		}
		if !strings.Contains(all, "tick") || !strings.Contains(all, "trees-abc") || strings.Contains(all, "maintenance") {
			t.Fatal(all)
		}
	}
}

func TestRetireExactIntegratedHead(t *testing.T) {
	r, root, _, _ := inputFixture(t)
	g(t, root, "remote", "add", "origin", "https://example.org/example/demo.git")
	d := filepath.Join(r, ".worktrees/web/feat/a")
	g(t, root, "worktree", "add", "-b", "feat/a", d)
	write(t, filepath.Join(d, "feature"), "accepted")
	g(t, d, "add", "feature")
	g(t, d, "commit", "-m", "feature")
	head := git(d, "rev-parse", "HEAD")
	base := git(root, "rev-parse", "HEAD")
	s, e := openSession(r)
	if e != nil {
		t.Fatal(e)
	}
	status := "merged"
	active := false
	remote := head
	ck := sweepChecks{func(string, string, string) string { return status }, func(string) bool { return !active }, func(string, string) (string, error) { return remote + "\trefs/heads/main", nil }}
	check := func(ref, want string) {
		t.Helper()
		got := s.disposition(ck, s.M.Find("web"), d, "feat/a", head, ref, originPin(root), Item{})
		if got != want || exists(d) != (want != "removed") {
			t.Fatalf("%s != %s", got, want)
		}
	}
	check(base, "verify-integration")
	g(t, root, "merge", "--ff-only", "feat/a")
	status = "open"
	check(head, "open")
	status = "merged"
	active = true
	check(head, "active")
	active = false
	remote = base
	check(head, "stale-refs")
	remote = head
	write(t, filepath.Join(d, ".env"), "private")
	check(head, "preserve-files")
	if e := os.Remove(filepath.Join(d, ".env")); e != nil {
		t.Fatal(e)
	}
	check(head, "removed")
	if git(root, "branch", "--list", "feat/a") != "" || !exists(root) {
		t.Fatal("incorrect branch cleanup")
	}
}

func TestIsolatedCheckpoint(t *testing.T) {
	r, root, _, _ := inputFixture(t)
	remote := filepath.Join(r, "remote.git")
	g(t, root, "init", "--bare", remote)
	g(t, root, "remote", "add", "origin", remote)
	g(t, root, "config", "user.name", "Test")
	g(t, root, "config", "user.email", "test@example.org")
	g(t, root, "config", "commit.gpgsign", "false")
	d := filepath.Join(r, ".worktrees/web/feat/a")
	g(t, root, "worktree", "add", "-b", "feat/a", d)
	h := git(d, "rev-parse", "HEAD")
	write(t, filepath.Join(d, ".gitignore"), ".env\n# staged\n")
	g(t, d, "add", ".gitignore")
	write(t, filepath.Join(d, ".gitignore"), ".env\n# changed\n")
	write(t, filepath.Join(d, ".env"), "private")
	write(t, filepath.Join(d, "notes"), "local")
	index := git(d, "write-tree")
	for _, mode := range []string{"local", "separate", "separate"} {
		got := checkpoint(d, "feat/a", h, originPin(root), mode)
		if got != "local" && got != "published" {
			t.Fatal(got)
		}
		if git(d, "write-tree") != index || git(d, "rev-parse", "HEAD") != h || len(trees(root)) != 2 {
			t.Fatal("changed checkout")
		}
	}
	ref := "refs/heads/checkpoint/feat/a"
	if git(remote, "show", ref+":.gitignore") != ".env\n# changed" || git(remote, "ls-tree", ref, "notes", ".env") != "" || git(remote, "rev-list", "--count", ref) != "2" {
		t.Fatal("unexpected snapshot")
	}
}

func TestProtectLongLivedWorktrees(t *testing.T) {
	for _, name := range []string{"dev", "main", "staging", "qa", "trunk", "release/v1", "PROD/one", "checkpoint/topic", "custom/default"} {
		if !protectedWorktree(name, "custom/default") {
			t.Fatal(name)
		}
	}
	if protectedWorktree("fix/issue-42-cart", "main") {
		t.Fatal("task branch blocked")
	}
}

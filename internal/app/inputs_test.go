package app

import (
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const declarations = `
worktree_base: main
inputs:
  - {kind: directory, target: .local, mode: "0700"}
  - {kind: symlink, source: vault/key, target: .local/key}
  - {kind: copy, source: vault/key, target: .env}
  - {kind: symlink, source: vault, target: .vault}
`

func inputFixture(t *testing.T) (string, string, string, string) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("unsupported identity")
	}
	r := fixture(t)
	p := filepath.Join(r, "apps/travel")
	file := filepath.Join(r, ".workspace-harness/projects/web.yaml")
	raw, e := os.ReadFile(file)
	if e != nil {
		t.Fatal(e)
	}
	write(t, file, string(raw)+declarations)
	write(t, filepath.Join(r, "vault/key"), "SYNTHETIC-PRIVATE")
	write(t, filepath.Join(p, ".gitignore"), ".env\n.local\n.vault\n.extra\n")
	repo(t, p)
	return r, p, file, string(raw)
}
func TestInputLifecycle(t *testing.T) {
	r, p, file, raw := inputFixture(t)
	run(t, r, 5, "sync")
	run(t, r, 0, "worktree", "trust", "--apply")
	run(t, r, 0, "sync", "--dry-run")
	dst := filepath.Join(p, ".env")
	if exists(dst) {
		t.Fatal("preview wrote file")
	}
	first := run(t, r, 0, "sync")
	if len(run(t, r, 0, "sync").Items) != 1 {
		t.Fatal("second diff")
	}
	if link, e := os.Readlink(filepath.Join(p, ".local/key")); e != nil || link != filepath.Join(r, "vault/key") {
		t.Fatal(link, e)
	}
	b, _ := json.Marshal(first)
	if strings.Contains(string(b), "SYNTHETIC-PRIVATE") {
		t.Fatal("output leak")
	}
	filepath.WalkDir(location("state"), func(path string, d fs.DirEntry, e error) error {
		if e == nil && !d.IsDir() {
			b, _ := os.ReadFile(path)
			if strings.Contains(string(b), "SYNTHETIC-PRIVATE") {
				t.Fatal("state leak")
			}
		}
		return e
	})
	run(t, r, 0, "sync", "--rollback", first.Items[1]["journal"].(string))
	if exists(dst) || exists(filepath.Join(p, ".local")) {
		t.Fatal("rollback")
	}
	run(t, r, 0, "sync")
	write(t, filepath.Join(r, "vault/key"), "rotated")
	changed := run(t, r, 0, "sync")
	if b, _ := os.ReadFile(dst); string(b) != "rotated" {
		t.Fatal("rotation")
	}
	run(t, r, 5, "sync", "--rollback", changed.Items[1]["journal"].(string))
	write(t, dst, "mine")
	write(t, file, raw)
	run(t, r, 5, "sync")
	if b, _ := os.ReadFile(dst); string(b) != "mine" || exists(filepath.Join(p, ".local")) {
		t.Fatal("removal")
	}
}
func TestTreeLifecycle(t *testing.T) {
	r, p, _, _ := inputFixture(t)
	run(t, r, 0, "worktree", "trust", "--apply")
	add := []string{"worktree", "add", "web", "feat/search"}
	dest := filepath.Join(r, ".worktrees/web/feat/search")
	run(t, r, 0, append(add, "--dry-run")...)
	if exists(dest) {
		t.Fatal("created")
	}
	run(t, r, 0, add...)
	run(t, r, 5, add...)
	if !exists(filepath.Join(dest, ".env")) || exists(filepath.Join(p, ".env")) {
		t.Fatal("scope")
	}
	rm := []string{"worktree", "remove", "web", "feat/search"}
	run(t, r, 0, rm...)
	extra := filepath.Join(dest, ".extra")
	write(t, extra, "user")
	run(t, r, 5, append(rm, "--apply")...)
	os.Remove(extra)
	run(t, r, 0, append(rm, "--apply")...)
	if exists(dest) || git(p, "rev-parse", "refs/heads/feat/search") == "" {
		t.Fatal("removal")
	}
}
func TestGitInputHook(t *testing.T) {
	r, p, _, _ := inputFixture(t)
	if os.Getenv("WH_TEST_BINARY") == "" {
		bin := filepath.Join(t.TempDir(), "wh")
		if out, e := exec.Command("go", "build", "-o", bin, "../../cmd/wh").CombinedOutput(); e != nil {
			t.Fatal(e, string(out))
		}
		t.Setenv("WH_TEST_BINARY", bin)
	}
	run(t, r, 0, "worktree", "trust", "--apply")
	custom := filepath.Join(r, "custom hooks")
	g(t, p, "config", "core.hooksPath", custom)
	path := filepath.Join(custom, "post-checkout")
	original := "#!/bin/sh\ntest -f .env && echo ready >.extra\nexit 7\n"
	write(t, path, original)
	os.Chmod(path, 0700)
	cli := os.Getenv("WH_TEST_BINARY")
	for _, action := range []string{"install", "uninstall"} {
		if out, e := exec.Command(cli, "worktree", action, "web", "--apply", "--cwd", r).CombinedOutput(); e != nil {
			t.Fatal(e, string(out))
		}
		if action == "install" {
			dest := filepath.Join(filepath.Dir(r), "external")
			out, e := exec.Command("git", "-C", p, "worktree", "add", "--detach", dest, "HEAD").CombinedOutput()
			if e == nil || !exists(filepath.Join(dest, ".extra")) {
				t.Fatalf("ordering or exit: %v %s", e, out)
			}
			if !exists(filepath.Join(dest, ".local/key")) {
				t.Fatal("external preparation")
			}
		}
	}
	g(t, p, "config", "--unset", "core.hooksPath")
	for _, action := range []string{"install", "uninstall"} {
		if out, e := exec.Command(cli, "worktree", action, "web", "--apply", "--cwd", r).CombinedOutput(); e != nil {
			t.Fatal(e, string(out))
		}
		if action == "install" {
			run(t, r, 0, "worktree", "add", "web", "hooked")
			if !exists(filepath.Join(r, ".worktrees/web/hooked/.env")) {
				t.Fatal("missing hook input")
			}
		}
	}
	if exists(filepath.Join(p, ".git/hooks/post-checkout")) {
		t.Fatal("hook not removed")
	}
	if b, _ := os.ReadFile(path); string(b) != original {
		t.Fatal("restore")
	}
}
func TestUnsafeInputs(t *testing.T) {
	r, p, file, raw := inputFixture(t)
	run(t, r, 0, "worktree", "trust", "--apply")
	if e := os.Symlink(r, filepath.Join(p, ".local")); e != nil {
		t.Fatal(e)
	}
	run(t, r, 5, "sync")
	if exists(filepath.Join(r, "key")) {
		t.Fatal("escaped")
	}
	for _, target := range []string{"README.md", "unignored"} {
		write(t, file, raw+"\ninputs:\n  - {kind: copy, source: vault/key, target: "+target+"}\n")
		run(t, r, 5, "sync", "--dry-run")
	}
}

func TestInterruptedInput(t *testing.T) {
	r, p, _, _ := inputFixture(t)
	run(t, r, 0, "worktree", "trust", "--apply")
	run(t, r, 0, "sync")
	s, _ := openSession(r)
	id := s.verifiedTree(s.M.Find("web"), p)
	file := filepath.Join(s.inputDir(), "web", id+".json")
	var j inputJournal
	if e := read(file, &j); e != nil {
		t.Fatal(e)
	}
	// Simulate death after the link was installed and before the receipt was finalized.
	j.Pending = ".local/key"
	j.Staged = j.Owned[j.Pending]
	delete(j.Owned, j.Pending)
	if e := save(file, j); e != nil {
		t.Fatal(e)
	}
	run(t, r, 0, "sync", "--rollback", j.ID)
	if exists(filepath.Join(p, ".local")) {
		t.Fatal("interrupted rollback")
	}
}
func TestInputDrift(t *testing.T) {
	r, p, file, raw := inputFixture(t)
	run(t, r, 0, "worktree", "trust", "--apply")
	run(t, r, 0, "sync")
	key := filepath.Join(p, ".local/key")
	os.Remove(key)
	run(t, r, 0, "sync")
	if !exists(key) {
		t.Fatal("link not repaired")
	}
	write(t, filepath.Join(r, "vault/new"), "next")
	write(t, file, raw+strings.Replace(declarations, "vault/key", "vault/new", 1))
	run(t, r, 0, "sync")
	if link, _ := os.Readlink(key); link != filepath.Join(r, "vault/new") {
		t.Fatal("retarget")
	}
	os.Remove(filepath.Join(r, "vault/new"))
	s, _ := openSession(r)
	result := s.doctor()
	b, _ := json.Marshal(result)
	if !strings.Contains(string(b), "broken-link") || strings.Contains(string(b), "SYNTHETIC-PRIVATE") {
		t.Fatal(result)
	}
	write(t, file, raw)
	run(t, r, 0, "sync", "--dry-run")
	if !exists(key) {
		t.Fatal("preview removed link")
	}
	run(t, r, 0, "sync")
}
func TestScopedWorktreeFailure(t *testing.T) {
	r, p, file, raw := inputFixture(t)
	write(t, file, raw+declarations+"worktrees: custom\n")
	run(t, r, 0, "worktree", "trust", "--apply")
	os.Remove(filepath.Join(r, "vault/key"))
	run(t, r, 5, "worktree", "add", "web", "task")
	if !exists(filepath.Join(r, "custom/web/task/.git")) {
		t.Fatal("missing preserved checkout")
	}
	write(t, filepath.Join(r, "vault/key"), "recovered")
	run(t, r, 0, "sync")
	if !exists(filepath.Join(r, "custom/web/task/.env")) {
		t.Fatal("recovery")
	}
	g(t, p, "remote", "add", "origin", "https://example.invalid/demo")
	run(t, r, 5, "worktree", "add", "web", "another")
}

func TestConcurrentCheckouts(t *testing.T) {
	r, p, _, _ := inputFixture(t)
	run(t, r, 0, "worktree", "trust", "--apply")
	s, _ := openSession(r)
	project := s.M.Find("web")
	results := make(chan Result, 2)
	for _, name := range []string{"one", "two"} {
		go func() {
			results <- s.worktree(Options{Args: []string{"worktree", "add", "web", name}}, fail(2, os.ErrInvalid))
		}()
	}
	for range 2 {
		if result := <-results; result.Code != 0 {
			t.Error(result)
		}
	}
	if git(p, "status", "--porcelain") != "" {
		t.Fatal("primary dirty")
	}
	first := filepath.Join(r, ".worktrees/web/one")
	id := s.verifiedTree(project, first)
	unlock, e := inputLock(s.inputDir(), id)
	if e != nil {
		t.Fatal(e)
	}
	if s.prepareOne(project, first).Code == 0 {
		t.Error("concurrent writer admitted")
	}
	unlock()
	if result := s.prepareOne(project, first); result.Code != 0 || len(result.Items) != 0 {
		t.Fatal(result)
	}
	// Reuse the same path for a different checkout containing a user file.
	g(t, p, "worktree", "remove", first)
	g(t, p, "worktree", "add", "--detach", first, "HEAD")
	write(t, filepath.Join(first, ".env"), "user")
	if result := s.prepareOne(project, first); result.Code == 0 {
		t.Fatal("adopted replacement")
	}
	if b, _ := os.ReadFile(filepath.Join(first, ".env")); string(b) != "user" {
		t.Fatal("replacement lost")
	}
}

func TestRollbackScope(t *testing.T) {
	r, p, file, raw := inputFixture(t)
	run(t, r, 0, "worktree", "trust", "--apply")
	run(t, r, 0, "sync")
	write(t, file, raw+declarations+"  - {kind: copy, source: vault/key, target: .extra}\n")
	changed := run(t, r, 0, "sync")
	link := filepath.Join(p, ".local/key")
	if e := os.Remove(link); e != nil {
		t.Fatal(e)
	}
	run(t, r, 0, "sync", "--rollback", changed.Items[1]["journal"].(string))
	if exists(link) || exists(filepath.Join(p, ".extra")) {
		t.Fatal("unrelated path restored")
	}
	write(t, file, raw+declarations)
	repair := run(t, r, 0, "sync")
	run(t, r, 0, "sync", "--rollback", repair.Items[1]["journal"].(string))
	if exists(link) {
		t.Fatal("missing path not restored to absence")
	}
}

func TestInputIsolation(t *testing.T) {
	r, p, _, _ := inputFixture(t)
	run(t, r, 0, "worktree", "trust", "--apply")
	run(t, r, 0, "init", filepath.Join(r, "vault"))
	run(t, r, 5, "sync")
	if exists(filepath.Join(p, ".env")) || exists(filepath.Join(p, ".vault")) {
		t.Fatal("nested binding exposed")
	}
}

func TestInputStaging(t *testing.T) {
	r, p, _, _ := inputFixture(t)
	s, _ := openSession(r)
	project := s.M.Find("web")
	want, _ := s.M.EffectiveInputs(project)
	root, e := os.OpenRoot(p)
	if e != nil {
		t.Fatal(e)
	}
	defer root.Close()
	c := preparation{s, project, p, "", "test", root}
	staged := false
	_, e = c.change(ownedInput{}, ownedInput{Effective: want[".env"]}, "create", []byte("synthetic"), func(x ownedInput) error {
		staged = true
		if git(p, "status", "--porcelain", "--untracked-files=all") != "" {
			t.Fatal("credential staging visible")
		}
		return os.ErrInvalid
	})
	if !staged || e == nil || exists(filepath.Join(p, ".env")) {
		t.Fatal("interruption")
	}
}

func TestHookBackupConflict(t *testing.T) {
	r, p, _, _ := inputFixture(t)
	run(t, r, 0, "worktree", "trust", "--apply")
	path := filepath.Join(p, ".git/hooks/post-checkout")
	write(t, path, "#!/bin/sh\nexit 0\n")
	run(t, r, 0, "worktree", "install", "web", "--apply")
	if e := os.Remove(path + ".wh-original"); e != nil {
		t.Fatal(e)
	}
	run(t, r, 5, "worktree", "uninstall", "web", "--apply")
	if !exists(path) {
		t.Fatal("lost wrapper")
	}
}

func TestRemoveRealCwd(t *testing.T) {
	r, _, _, _ := inputFixture(t)
	run(t, r, 0, "worktree", "trust", "--apply")
	run(t, r, 0, "worktree", "add", "web", "running")
	t.Chdir(filepath.Join(r, ".worktrees/web/running"))
	run(t, r, 5, "worktree", "remove", "web", "running", "--apply")
}

func TestInputBoundaryAliases(t *testing.T) {
	root := t.TempDir()
	s := Session{Binding: Binding{Root: root}, Registry: []Binding{{Root: root}, {Root: filepath.Join(root, "vault")}, {Root: filepath.Join(root, "café")}}}
	for _, name := range []string{"Vault/key", "VAULT", "cafe\u0301/key"} {
		if !s.crossesBinding(filepath.Join(root, name)) {
			t.Fatal(name)
		}
	}
	if s.crossesBinding(filepath.Join(root, "vault-two/key")) {
		t.Fatal("prefix collision")
	}
}

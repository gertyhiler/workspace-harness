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
		t.Skip("requires built CLI")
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

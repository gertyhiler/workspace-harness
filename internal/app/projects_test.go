package app

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

func editProject(t *testing.T, root string, code int, args ...string) Result {
	t.Helper()
	r := projectCommand(append(args, "--cwd", root, "--json"), os.Stdin, io.Discard)
	if r.Code != code {
		t.Fatalf("%v: %+v", args, r)
	}
	return r
}

func TestAddAndRemove(t *testing.T) {
	root := fixture(t)
	dir := t.TempDir()
	src := filepath.Join(dir, "source")
	write(t, filepath.Join(src, "file"), "test")
	repo(t, src)
	const ssh = "git@example.invalid:org/One_API.git"
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "url."+filepath.ToSlash(src)+".insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", ssh)
	args := []string{"add", ssh, "--path", "apps/One API", "--group", "travel"}
	editProject(t, root, 0, args...)
	run(t, root, 3, "resolve", "one-api")
	editProject(t, root, 0, append(args, "--apply")...)
	checkout := filepath.Join(root, "apps", "One API")
	if !exists(filepath.Join(checkout, "file")) || !originMatches(checkout, "https://example.invalid/org/One_API.git") {
		t.Fatal("clone failed")
	}
	run(t, root, 0, "resolve", "one-api")
	editProject(t, root, 5, append(args, "--apply")...)
	editProject(t, root, 0, "remove", "one-api")
	if !exists(checkout) {
		t.Fatal("preview modified checkout")
	}
	link := filepath.Join(dir, "linked")
	g(t, checkout, "worktree", "add", "--detach", link)
	editProject(t, root, 5, "remove", "one-api", "--apply")
	g(t, checkout, "worktree", "remove", link)
	write(t, filepath.Join(checkout, "note"), "private")
	editProject(t, root, 5, "remove", "one-api", "--apply")
	write(t, filepath.Join(checkout, ".git", "info", "exclude"), "note\n")
	r := editProject(t, root, 0, "remove", "one-api", "--apply")
	recovered := r.Items[0]["recovery"].(string)
	if exists(checkout) || !exists(filepath.Join(recovered, "note")) {
		t.Fatal("missing recovery")
	}
	run(t, root, 3, "resolve", "one-api")
	editProject(t, root, 0, append(args, "--apply")...)
	g(t, checkout, "commit", "--allow-empty", "-m", "unpushed")
	editProject(t, root, 5, "remove", "one-api", "--apply")
	run(t, root, 0, "resolve", "one-api")
}

func TestMapEdits(t *testing.T) {
	root := fixture(t)
	editProject(t, root, 5, "remove", "booking", "--apply")
	editProject(t, root, 2, "add", "https://user:secret@example.invalid/p", "--apply")
	editProject(t, root, 5, "add", "https://example.invalid/p", "--path", "../unsafe", "--apply")
	editProject(t, root, 0, "add", "git@example.invalid:org/remote.git", "--remote", "--workspace", "studio", "--new-group", "custom", "--apply")
	if i := run(t, root, 0, "resolve", "remote").Items[0]; i["checkout"] != "remote" || i["exists"] != false {
		t.Fatal(i)
	}
	write(t, filepath.Join(root, "remote", "local"), "preserve")
	editProject(t, root, 0, "remove", "remote", "--apply")
	if !exists(filepath.Join(root, "remote", "local")) {
		t.Fatal("remote removal touched local files")
	}
	t.Setenv("PATH", t.TempDir())
	editProject(t, root, 1, "add", "https://example.invalid/broken", "--new-group", "other", "--apply")
	if exists(filepath.Join(root, ".workspace-harness", "groups", "other.yaml")) {
		t.Fatal("partial group")
	}
	run(t, root, 3, "resolve", "broken")
}

func TestManagedEdit(t *testing.T) {
	root := fixture(t)
	local := filepath.Join(location("config"), "maps", "studio")
	source := filepath.Join(location("config"), "source")
	for _, dir := range []string{local, source} {
		if err := os.CopyFS(dir, os.DirFS(filepath.Join(root, ".workspace-harness"))); err != nil {
			t.Fatal(err)
		}
	}
	local, _ = canon(local)
	source, _ = canon(source)
	if err := save(registryFile(), []Binding{{Dir: local, Root: root}}); err != nil {
		t.Fatal(err)
	}
	prefix := filepath.Join(location("config"), "managed-maps", "studio")
	write(t, prefix+".json", "{}")
	args := []string{"add", "https://example.invalid/demo.git", "--remote", "--apply"}
	editProject(t, root, 5, args...)
	if err := save(prefix+".source.json", source); err != nil {
		t.Fatal(err)
	}
	editProject(t, root, 0, args...)
	f := filepath.Join("projects", "demo.yaml")
	if !exists(filepath.Join(local, f)) || !exists(filepath.Join(source, f)) {
		t.Fatal("missing map")
	}
	editProject(t, root, 0, "remove", "demo", "--apply")
	if exists(filepath.Join(local, f)) || exists(filepath.Join(source, f)) {
		t.Fatal("project was retained")
	}
}

func TestPurge(t *testing.T) {
	root := fixture(t)
	src := filepath.Join(t.TempDir(), "source")
	write(t, filepath.Join(src, "file"), "test")
	repo(t, src)
	const url = "https://example.invalid/team/clean.git"
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "url."+filepath.ToSlash(src)+".insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", url)
	editProject(t, root, 0, "add", url, "--apply")
	dir := filepath.Join(root, "clean")
	purge := func(code int) Result { return editProject(t, root, code, "remove", "clean", "--purge", "--apply") }
	write(t, filepath.Join(dir, "file"), "changed")
	purge(5)
	g(t, dir, "stash")
	purge(5)
	g(t, dir, "stash", "drop")
	write(t, filepath.Join(dir, ".git", "info", "exclude"), "private\n")
	write(t, filepath.Join(dir, "private"), "preserve")
	purge(5)
	if e := os.Remove(filepath.Join(dir, "private")); e != nil {
		t.Fatal(e)
	}
	g(t, dir, "tag", "unpublished")
	purge(5)
	g(t, dir, "tag", "-d", "unpublished")
	if e := os.Rename(src, src+".unavailable"); e != nil {
		t.Fatal(e)
	}
	purge(5)
	if e := os.Rename(src+".unavailable", src); e != nil {
		t.Fatal(e)
	}
	editProject(t, root, 0, "remove", "clean", "--purge", "--dry-run")
	if !exists(dir) {
		t.Fatal("missing checkout")
	}
	r := purge(0)
	if exists(dir) || r.Items[0]["purged"] != true || r.Items[0]["recovery"] != nil {
		t.Fatal(r)
	}
	run(t, root, 3, "resolve", "clean")
}

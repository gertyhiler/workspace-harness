package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPrimaryPolicy(t *testing.T) {
	// launchd stores user jobs under HOME even with an isolated WH_HOME.
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	r := fixture(t)
	src := filepath.Join(t.TempDir(), "origin")
	write(t, filepath.Join(src, "hello"), "1")
	write(t, filepath.Join(src, ".gitignore"), "private\n")
	repo(t, src)
	p := filepath.Join(r, "services", "reservations")
	if e := os.Rename(p, p+"-fixture"); e != nil {
		t.Fatal(e)
	}
	g(t, r, "clone", src, p)
	write(t, fetchConfig(), "[protocol \"file\"]\n allow = always\n")
	run(t, r, 0, "main", "pin", p)
	if exists(mainFile()) {
		t.Fatal("preview wrote")
	}
	run(t, r, 0, "main", "pin", p, "--apply")
	run(t, r, 0, "main", "install")
	run(t, r, 5, "maintenance", "main-invalid")
	check := func(want string, opts ...string) {
		t.Helper()
		v := run(t, p, 0, append([]string{"main"}, opts...)...).Items[0]
		if v["status"] != want {
			t.Fatalf("want %s, got %v", want, v)
		}
	}
	check("unverified")
	run(t, src, 3, "main")
	busy := filepath.Join(p, ".git", "MERGE_HEAD")
	write(t, busy, git(p, "rev-parse", "HEAD"))
	check("busy", "--apply")
	if err := os.Remove(busy); err != nil {
		t.Fatal(err)
	}
	wt := filepath.Join(t.TempDir(), "worktree")
	g(t, p, "worktree", "add", "--detach", wt)
	run(t, wt, 0, "main")
	run(t, wt, 2, "main", "pin", wt)
	ctx := func() any { return run(t, r, 0, "context", "web").Items[0]["main_warnings"] }
	if ctx() == nil {
		t.Fatal("missing warning")
	}
	session, err := openSession(r)
	if err != nil {
		t.Fatal(err)
	}
	session.Current = session.M.Find("web")
	session.Active = session.path(session.Current)
	if text := startup(session); !strings.Contains(text, "Primary warning") || !strings.Contains(text, "booking") {
		t.Fatal(text)
	}
	check("current", "--apply")
	if text := startup(session); strings.Contains(text, "Primary warning") {
		t.Fatal(text)
	}
	if ctx() != nil {
		t.Fatal(ctx())
	}
	write(t, filepath.Join(src, "hello"), "2")
	g(t, src, "commit", "-am", "next")
	old := git(p, "rev-parse", "HEAD")
	write(t, filepath.Join(p, "local"), "keep")
	check("dirty", "--apply")
	if err := os.Remove(filepath.Join(p, "local")); err != nil {
		t.Fatal(err)
	}
	g(t, p, "switch", "-c", "work")
	check("wrong-branch", "--apply")
	g(t, p, "switch", "main")
	g(t, p, "fetch", "origin")
	check("behind")
	if git(p, "rev-parse", "HEAD") != old || ctx() == nil {
		t.Fatal("unsafe preview")
	}
	check("current", "--apply")
	if git(p, "rev-parse", "HEAD") != git(src, "rev-parse", "HEAD") {
		t.Fatal("no fast-forward")
	}
	write(t, filepath.Join(p, "private"), "local")
	write(t, filepath.Join(src, "private"), "remote")
	g(t, src, "add", "-f", "private")
	g(t, src, "commit", "-m", "collision")
	check("ff-blocked", "--apply")
	if b, _ := os.ReadFile(filepath.Join(p, "private")); string(b) != "local" {
		t.Fatal("overwritten")
	}
	g(t, p, "commit", "--allow-empty", "-m", "local")
	check("diverged", "--apply")
	g(t, p, "remote", "set-url", "origin", "other")
	check("identity-changed", "--apply")
	g(t, p, "remote", "set-url", "origin", src)
	if err := os.Rename(src, src+"-gone"); err != nil {
		t.Fatal(err)
	}
	check("fetch-failed", "--apply")
	if (mainStamp{At: time.Now().Add(-26 * time.Hour), Ref: "a", Origin: "x"}).freshness("x", "a") != "stale" {
		t.Fatal("stale")
	}
}

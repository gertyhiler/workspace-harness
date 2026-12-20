package app

import (
	"encoding/json"
	"github.com/gertyhiler/workspace-harness/internal/model"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func run(t *testing.T, dir string, code int, args ...string) Result {
	t.Helper()
	o, e := parse(args)
	if e != nil {
		t.Fatal(e)
	}
	o.Cwd = dir
	r := execute(o)
	if r.Code != code {
		t.Fatalf("%v: %+v", args, r)
	}
	return r
}
func fixture(t *testing.T) string {
	t.Helper()
	base := t.TempDir()
	t.Setenv("WH_HOME", filepath.Join(base, "home"))
	root := filepath.Join(base, "Example Studio")
	src := os.Getenv("STUDIO")
	if src == "" {
		src = "../../examples/studio"
	}
	if e := os.CopyFS(root, os.DirFS(src)); e != nil {
		t.Fatal(e)
	}
	r, e := canon(root)
	if e != nil {
		t.Fatal(e)
	}
	run(t, r, 0, "attach", filepath.Join(r, ".workspace-harness"), r)
	return r
}
func write(t *testing.T, p, s string) {
	t.Helper()
	if e := atomic(p, []byte(s)); e != nil {
		t.Fatal(e)
	}
}
func g(t *testing.T, d string, args ...string) {
	t.Helper()
	c := exec.Command("git", append([]string{"-C", d, "-c", "user.name=Test", "-c", "user.email=test@example.org", "-c", "commit.gpgsign=false", "-c", "core.hooksPath=disabled"}, args...)...)
	if b, e := c.CombinedOutput(); e != nil {
		t.Fatalf("%v %s", e, b)
	}
}
func repo(t *testing.T, p string) {
	g(t, p, "init", "-b", "main")
	g(t, p, "add", ".")
	g(t, p, "commit", "-m", "seed")
}
func TestMap(t *testing.T) {
	r := fixture(t)
	for q, id := range map[string]string{"frontend": "web", "БРОНИРОВАНИЕ": "booking", "сайт студии": "web"} {
		if run(t, r, 0, "resolve", q).Items[0]["id"] != id {
			t.Fatal(q)
		}
	}
	if len(run(t, r, 4, "resolve", "backend").Items) != 2 {
		t.Fatal("ambiguous")
	}
	if run(t, r, 0, "resolve", "frontend", "--group", "editorial").Items[0]["id"] != "magazine" {
		t.Fatal("wrong group")
	}
	if len(run(t, r, 0, "dependencies", "mail", "--reverse").Items) != 3 {
		t.Fatal("reverse")
	}
	run(t, r, 3, "resolve", "unknown")
	run(t, r, 0, "resolve", "поездки")
	run(t, r, 2, "init", filepath.Join(r, "unused"), "--dry-run")
	run(t, r, 2, "sync", "--group", "travel")
	for _, item := range run(t, r, 0, "context", "web").Items {
		if item["current"] == true {
			t.Fatal("query misrepresented cwd")
		}
	}
	b, _ := json.Marshal(run(t, filepath.Join(r, "services/reservations"), 0, "context"))
	if !strings.Contains(string(b), "holds.md") || strings.Contains(string(b), "fictional workspace") {
		t.Fatal(string(b))
	}
	run(t, filepath.Dir(r), 3, "context")
	child := filepath.Join(r, "nested")
	run(t, r, 0, "init", child)
	run(t, r, 2, "init", child)
	if run(t, child, 0, "context").Workspace != "workspace" {
		t.Fatal("nested")
	}
}
func TestWorktree(t *testing.T) {
	r := fixture(t)
	p := filepath.Join(r, "apps/travel")
	repo(t, p)
	wt := filepath.Join(filepath.Dir(r), "detached")
	g(t, p, "worktree", "add", "--detach", wt, "HEAD")
	run(t, r, 0, "scan")
	s, e := openSession(wt)
	if e != nil || s.Current.ID != "web" || s.Active != wt {
		t.Fatal(e, s)
	}
	if row := run(t, wt, 0, "workspaces", "--json").Items[0]; row["current"] != true {
		t.Fatal(row)
	}
	if git(p, "status", "--porcelain") != "" {
		t.Fatal("mutated checkout")
	}
	g(t, p, "worktree", "remove", wt)
	g(t, p, "clone", p, wt)
	run(t, wt, 2, "context")
}
func TestInvalid(t *testing.T) {
	for _, raw := range []string{"version: 1\nid: x\nname: a\nname: b", "version: 1\nid: a\nname: x\ncommand: bad", "name: &x a\nid: *x", "id: a\nversion: 1\nname: x\n---\nid: a"} {
		if model.Decode([]byte(raw), &model.Workspace{}) == nil {
			t.Fatal(raw)
		}
	}
	for _, p := range []string{"../x", "/root", "x/../y", "C:/app", "~/bad", "a//b"} {
		if model.Portable(p) {
			t.Fatal(p)
		}
	}
	r := fixture(t)
	write(t, filepath.Join(r, ".workspace-harness/groups/travel.yaml"), "id: travel\nname: Travel\nparent: services")
	run(t, r, 2, "context")
}
func TestLink(t *testing.T) {
	r := fixture(t)
	if e := os.Symlink(filepath.Dir(r), filepath.Join(r, "escape")); e != nil {
		t.Skip(e)
	}
	if _, e := model.Resolve(r, "escape/missing"); e == nil {
		t.Fatal("link escape")
	}
}

func TestBareAndLocalInventory(t *testing.T) {
	root := fixture(t)
	p := filepath.Join(root, "apps", "travel")
	repo(t, p)
	bare := filepath.Join(filepath.Dir(root), "storage.git")
	g(t, p, "clone", "--bare", p, bare)
	g(t, bare, "worktree", "add", "--detach", filepath.Join(root, ".worktrees", "web"), "HEAD")
	for _, v := range trees(filepath.Join(root, ".worktrees", "web")) {
		if same(v, bare) {
			t.Fatal("bare store indexed")
		}
	}
	wt := filepath.Join(root, ".worktrees", "second")
	g(t, p, "worktree", "add", "--detach", wt, "HEAD")
	for _, it := range run(t, root, 0, "scan").Items {
		if it["path"] == wt && it["worktree_of"] == "web" && it["proposal"] == nil {
			return
		}
	}
	t.Fatal("linked checkout proposed as new project")
}

func TestStartupView(t *testing.T) {
	root := fixture(t)
	p := filepath.Join(root, "services", "reservations")
	repo(t, p)
	b, _ := json.Marshal(run(t, p, 0, "context", "--startup", "--json"))
	for _, key := range []string{"knowledge", "dirty", "upstream"} {
		if strings.Contains(string(b), key) {
			t.Fatal(key)
		}
	}
	if !strings.Contains(string(b), "revision") {
		t.Fatal("missing revision")
	}
	run(t, p, 2, "scan", "--startup")
}

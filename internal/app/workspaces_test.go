package app

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkspaceInventory(t *testing.T) {
	root := fixture(t)
	outside := t.TempDir()
	r := run(t, outside, 0, "workspaces", "--json")
	if len(r.Items) != 1 || r.Items[0]["id"] != "studio" || r.Items[0]["root"] != root || r.Items[0]["status"] != "ok" || r.Items[0]["worktrees"] != filepath.Join(root, ".worktrees") {
		t.Fatal(r)
	}
	regs, err := registry()
	if err != nil {
		t.Fatal(err)
	}
	invalid := filepath.Join(root, "invalid")
	write(t, filepath.Join(invalid, "workspace.yaml"), "bad: map")
	regs = append(regs, Binding{Root: invalid, Dir: invalid}, Binding{Root: filepath.Join(root, "gone"), Dir: invalid})
	if err := save(registryFile(), regs); err != nil {
		t.Fatal(err)
	}
	r = run(t, outside, 0, "workspaces", "--json")
	if len(r.Items) != 3 || r.Status != "warning" || r.Items[0]["status"] != "ok" || r.Items[1]["status"] != "missing" || r.Items[2]["status"] != "invalid" {
		t.Fatal(r)
	}
	data, err := json.Marshal(r)
	if err != nil || strings.Contains(string(data), ".workspace-harness") || bindingError(fs.ErrPermission) != "inaccessible" {
		t.Fatal(string(data), err)
	}
	if err := os.Remove(filepath.Join(invalid, "workspace.yaml")); err != nil {
		t.Fatal(err)
	}
	if row := run(t, outside, 0, "workspaces").Items[2]; row["status"] != "missing" {
		t.Fatal(row)
	}
	write(t, registryFile(), "{")
	run(t, outside, 1, "workspaces")
	t.Setenv("WH_HOME", t.TempDir())
	if r := run(t, outside, 0, "workspaces"); len(r.Items) != 0 || r.Status != "ok" {
		t.Fatal(r)
	}
}

func addField(t *testing.T, root, file, field string) {
	t.Helper()
	p := filepath.Join(root, ".workspace-harness", file+".yaml")
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	write(t, p, string(b)+"\n"+field+"\n")
}

func TestWorktreePrecedence(t *testing.T) {
	root := fixture(t)
	check := func(want string) {
		t.Helper()
		path := filepath.Join(root, want)
		for _, args := range [][]string{{"resolve", "booking"}, {"projects"}, {"context", "booking"}, {"dependencies", "web"}} {
			r := run(t, root, 0, args...)
			found := false
			for _, row := range r.Items {
				if row["id"] == "booking" {
					found = true
					if row["worktrees"] != path {
						t.Fatal(args, row)
					}
				}
			}
			if !found {
				t.Fatal(args, r)
			}
			if args[0] == "context" && r.Items[0]["worktrees"] != path {
				t.Fatal(r)
			}
		}
	}
	check(".worktrees")
	addField(t, root, "groups/travel", "worktrees: shared")
	check("shared")
	addField(t, root, "groups/services", "worktrees: services/trees")
	check("services/trees")
	if r := run(t, root, 0, "context", "--group", "services"); r.Items[0]["worktrees"] != filepath.Join(root, "services/trees") {
		t.Fatal(r)
	}
	addField(t, root, "projects/booking", "worktrees: special")
	check("special")
	s, err := openSession(root)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(startup(s), "wh resolve ID") {
		t.Fatal(startup(s))
	}
	s.Current = s.M.Find("booking")
	s.Active = s.path(s.Current)
	if !strings.Contains(startup(s), filepath.Base("special")) {
		t.Fatal(startup(s))
	}
	addField(t, root, "groups/editorial", "worktrees: different")
	if _, err := openSession(root); err == nil || !strings.Contains(err.Error(), "conflicting group worktrees") {
		t.Fatal(err)
	}
	addField(t, root, "projects/mail", "worktrees: messages")
	if r := run(t, root, 0, "resolve", "mail"); r.Items[0]["worktrees"] != filepath.Join(root, "messages") {
		t.Fatal(r)
	}
}

func TestWorktreePathValidation(t *testing.T) {
	for _, file := range []string{"groups/services", "projects/booking"} {
		t.Run(file, func(t *testing.T) {
			root := fixture(t)
			addField(t, root, file, "worktrees: ../escape")
			if _, err := openSession(root); err == nil {
				t.Fatal("unsafe root accepted")
			}
		})
	}
	root := fixture(t)
	addField(t, root, "groups/travel", "worktrees: shared")
	addField(t, root, "groups/editorial", "worktrees: shared")
	if r := run(t, root, 0, "resolve", "mail"); r.Items[0]["worktrees"] != filepath.Join(root, "shared") {
		t.Fatal(r)
	}
}

func TestInventoryCurrentWorkspace(t *testing.T) {
	root := fixture(t)
	child := filepath.Join(root, "nested")
	run(t, root, 0, "init", child)
	check := func(cwd, want string) {
		t.Helper()
		r := run(t, cwd, 0, "workspaces", "--json")
		if r.Workspace != "" || len(r.Items) != 2 {
			t.Fatal(r)
		}
		for _, row := range r.Items {
			if row["current"] != (row["root"] == want) {
				t.Fatalf("cwd=%s want=%s row=%v", cwd, want, row)
			}
		}
	}
	check(root, root)
	check(filepath.Join(root, "apps", "travel"), root)
	check(child, child)
	check(filepath.Dir(root), "")
	write(t, filepath.Join(child, ".workspace-harness", "workspace.yaml"), "invalid: true")
	check(child, "")
}

package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSync(t *testing.T) {
	root := fixture(t)
	s, _ := openSession(root)
	src := filepath.Join(filepath.Dir(root), "approved")
	write(t, filepath.Join(src, "planner.toml"), "name = \"planner\"\n")
	file := filepath.Join(s.Dir, "capabilities.yaml")
	entry := "  - client: codex\n    kind: role\n    id: planner\n    version: v1\n    targets: [workspace]\n"
	write(t, file, "capabilities:\n"+entry)
	run(t, root, 5, "sync", "--dry-run")
	data, _ := readSource(src)
	if e := save(s.trustPath(), map[string]Approval{"workspace/codex/role/planner@v1": {src, digest(data)}}); e != nil {
		t.Fatal(e)
	}
	run(t, root, 0, "sync", "--dry-run")
	if exists(s.profile()) {
		t.Fatal("preview wrote profile")
	}
	result := run(t, root, 0, "sync")
	id := result.Items[0]["journal"].(string)
	target := filepath.Join(s.profile(), "codex/agents/planner.toml")
	if !exists(target) || run(t, root, 0, "sync").Items[0]["changes"] != 0 {
		t.Fatal("sync")
	}
	if run(t, filepath.Join(root, "apps/travel"), 0, "sync", "--dry-run").Items[0]["changes"] != 0 {
		t.Fatal("scope leak")
	}
	write(t, file, "capabilities:\n"+entry+strings.Replace(entry, "v1", "v2", 1))
	run(t, root, 5, "sync")
	write(t, file, "capabilities:\n"+entry)
	write(t, target, "local edit")
	run(t, root, 5, "sync", "--rollback", id)
	run(t, root, 5, "sync")
	write(t, target, string(data["planner.toml"]))
	run(t, root, 0, "sync", "--rollback", id)
	if exists(target) {
		t.Fatal("rollback")
	}
	write(t, target, "foreign")
	run(t, root, 5, "sync")
}
func TestTransaction(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "z"), "user change")
	err := transition(dir, Files{}, Files{"a": []byte("first"), "z": []byte("last")}, Snapshot{})
	if err == nil || exists(filepath.Join(dir, "a")) {
		t.Fatal("partial write")
	}
	b, _ := os.ReadFile(filepath.Join(dir, "z"))
	if string(b) != "user change" {
		t.Fatal("user edit overwritten")
	}
}
func TestProviderMissing(t *testing.T) {
	dir := t.TempDir()
	skill := filepath.Join(dir, ".agents", "skills", "demo")
	write(t, filepath.Join(dir, ".agents", "skills.registry.json"), `{"skills":{"demo":{}}}`)
	write(t, filepath.Join(skill, "SKILL.md"), "test")
	t.Setenv("PATH", t.TempDir())
	if verifySkill(skill, "demo") == nil {
		t.Fatal("missing installer accepted")
	}
}

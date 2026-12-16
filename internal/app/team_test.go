package app

import (
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestTeam(t *testing.T) {
	t.Setenv("OPENCODE_CONFIG_DIR", filepath.Join(t.TempDir(), "opencode"))
	t.Setenv("CODEX_HOME", filepath.Join(t.TempDir(), "codex"))
	dir := t.TempDir()
	t.Setenv("WH_HOME", filepath.Join(dir, "home"))
	src := filepath.Join(dir, "remote")
	write(t, filepath.Join(src, "hello"), "1")
	repo(t, src)
	url := "https://example.invalid/service.git"
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "url."+filepath.ToSlash(src)+".insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", url)
	m := filepath.Join(dir, "team")
	write(t, filepath.Join(m, "workspace.yaml"), "version: 1\nid: enterprise\nname: Enterprise\n")
	write(t, filepath.Join(m, "groups", "g.yaml"), "id: core\nname: Core\n")
	write(t, filepath.Join(m, "projects", "api.yaml"), "id: api\nname: API\npath: services/api\ndescription: Service\nrole: backend\ngroups: [core]\norigin: "+url+"\n")
	repo(t, m)
	root := filepath.Join(dir, "new machine")
	run(t, dir, 0, "clone", m, root)
	run(t, root, 0, "bootstrap")
	api := filepath.Join(root, "services", "api")
	if exists(api) {
		t.Fatal("preview wrote")
	}
	run(t, root, 1, "doctor")
	run(t, root, 0, "bootstrap", "--apply")
	run(t, root, 0, "scan")
	run(t, root, 0, "doctor")
	head := git(api, "rev-parse", "HEAD")
	write(t, filepath.Join(src, "hello"), "2")
	g(t, src, "commit", "-am", "next")
	write(t, filepath.Join(api, "hello"), "dirty")
	run(t, root, 0, "bootstrap", "--apply")
	run(t, root, 0, "refresh", "api")
	i := run(t, root, 1, "doctor").Items[1]
	if head == "" || head != i["revision"] || i["dirty"] != true || i["behind"] != 1 || i["last_contact"] == nil {
		t.Fatal(i)
	}
	g(t, api, "remote", "set-url", "origin", "other")
	run(t, root, 1, "refresh")
	run(t, root, 1, "bootstrap", "--apply")
	run(t, root, 0, "schedule", "install", "--refresh")
	run(t, root, 5, "maintenance", "wrong")
}
func TestSchedules(t *testing.T) {
	for _, platform := range []string{"linux", "windows", "darwin"} {
		d := t.TempDir()
		file := filepath.Join(d, "job.json")
		j := renderJob(platform, "wh-test", "/test exe", "/Work & 50% 'x", "token", d)
		rec := scheduleRecord{"token", "/test exe", true, j}
		calls := 0
		run := func(c []string) error { calls++; return nil }
		if manage(file, rec, true, false, run).Code != 0 || calls != 0 || exists(file) {
			t.Fatal("preview")
		}
		if manage(file, rec, true, true, run).Code != 0 || calls == 0 {
			t.Fatal(platform)
		}
		for p, v := range j.Files {
			if strings.HasSuffix(p, "plist") && runtime.GOOS == "darwin" {
				if e := exec.Command("plutil", "-lint", p).Run(); e != nil {
					t.Fatal(e)
				}
			}
			write(t, p, "user change")
			if manage(file, rec, false, true, run).Code != 5 {
				t.Fatal("overwrote changes")
			}
			write(t, p, v)
		}
		if manage(file, rec, false, true, run).Code != 0 || exists(file) {
			t.Fatal(platform)
		}
	}
}

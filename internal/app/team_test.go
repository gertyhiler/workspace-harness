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

func TestRemoteCheckout(t *testing.T) {
	root := fixture(t)
	file := filepath.Join(root, ".workspace-harness", "projects", "remote.yaml")
	const url = "https://example.invalid/accounts.git"
	const spec = "id: accounts\nname: Accounts\npath: services/accounts\nrole: backend\ngroups: [services]\naliases: [login]\ndescription: Login service\n"
	for _, invalid := range []string{"checkout: remote", "checkout: invalid", "checkout: remote\norigin: https://user@example.invalid/accounts"} {
		write(t, file, spec+invalid+"\n")
		run(t, root, 2, "projects")
	}
	setMode := func(mode string) { write(t, file, spec+"origin: "+url+"\ncheckout: "+mode+"\n") }
	setMode("remote")
	r := run(t, root, 0, "resolve", "login").Items[0]
	if r["checkout"] != "remote" || r["origin"] != url || r["exists"] != false {
		t.Fatal(r)
	}
	for _, i := range run(t, root, 0, "scan").Items {
		if i["id"] == "accounts" {
			t.Fatal(i)
		}
	}
	if i := run(t, root, 0, "ph", "accounts").Items[0]; i["skipped"] != "remote" {
		t.Fatal(i)
	}
	if i := run(t, root, 0, "refresh", "accounts").Items[0]; i["state"] != "skipped" {
		t.Fatal(i)
	}
	for _, i := range run(t, root, 0, "context", "accounts").Items {
		if i["id"] == "accounts" && (i["git"] != nil || i["origin"] != url) {
			t.Fatal(i)
		}
	}
}

func TestCheckoutTransition(t *testing.T) {
	base := t.TempDir()
	t.Setenv("WH_HOME", filepath.Join(base, "home"))
	t.Setenv("OPENCODE_CONFIG_DIR", filepath.Join(base, "opencode"))
	t.Setenv("CODEX_HOME", filepath.Join(base, "codex"))
	root := filepath.Join(base, "workspace")
	src := filepath.Join(base, "source")
	write(t, filepath.Join(src, "file"), "original")
	repo(t, src)
	const origin = "https://example.invalid/backend.git"
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "url."+filepath.ToSlash(src)+".insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", origin)
	m := filepath.Join(root, ".workspace-harness")
	write(t, filepath.Join(m, "workspace.yaml"), "version: 1\nid: studio\nname: Studio\n")
	write(t, filepath.Join(m, "groups", "services.yaml"), "id: services\nname: Services\n")
	setMode := func(mode string) {
		write(t, filepath.Join(m, "projects", "api.yaml"), "id: api\nname: API\npath: services/api\ndescription: Service\nrole: backend\ngroups: [services]\norigin: "+origin+"\ncheckout: "+mode+"\n")
	}
	setMode("remote")
	run(t, root, 0, "attach", m, root)
	run(t, root, 0, "scan")
	run(t, root, 0, "doctor")
	api := filepath.Join(root, "services", "api")
	if i := run(t, root, 0, "bootstrap", "--apply").Items[0]; i["state"] != "skipped" || exists(api) {
		t.Fatal(i)
	}
	setMode("local")
	if i := run(t, root, 0, "bootstrap").Items[0]; i["state"] != "would clone" || exists(api) {
		t.Fatal(i)
	}
	run(t, root, 0, "bootstrap", "--apply")
	if !exists(filepath.Join(api, "file")) {
		t.Fatal("missing local checkout")
	}
	write(t, filepath.Join(api, "file"), "local change")
	setMode("remote")
	run(t, root, 0, "bootstrap", "--apply")
	if git(api, "status", "--porcelain") == "" {
		t.Fatal("lost working changes")
	}
}

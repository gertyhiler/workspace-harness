package app

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestAdapter(t *testing.T) {
	r := fixture(t)
	t.Setenv("CODEX_HOME", filepath.Join(r, "client"))
	t.Setenv("OPENCODE_CONFIG_DIR", filepath.Join(r, "other"))
	p := filepath.Join(clientHome("codex"), "hooks.json")
	write(t, p, `{"hooks":{"SessionStart":[{"hooks":[{"command":"preserved"}]}]}}`)
	for _, c := range []string{"codex", "opencode"} {
		run(t, r, 0, "adapter", "install", c)
		run(t, r, 0, "adapter", "install", c, "--apply")
		if run(t, r, 0, "adapter", "install", c, "--apply").Items[0]["status"] != "unchanged" {
			t.Fatal("not idempotent")
		}
		for _, dir := range []string{r, filepath.Join(r, "apps/travel"), filepath.Dir(r)} {
			for _, event := range []string{"startup", "resume"} {
				in, _ := json.Marshal(Item{"cwd": dir, "source": event})
				var out bytes.Buffer
				hook(c, bytes.NewReader(in), &out)
				if dir == filepath.Dir(r) {
					if out.Len() > 0 {
						t.Fatal("outside")
					}
					continue
				}
				if strings.Count(out.String(), "[WH workspace]") != 1 || strings.Contains(out.String(), "holds.md") {
					t.Fatal(out.String())
				}
			}
		}
		run(t, r, 0, "adapter", "remove", c, "--apply")
	}
	data, _ := os.ReadFile(p)
	if !bytes.Contains(data, []byte("preserved")) || bytes.Contains(data, []byte("Workspace Harness")) {
		t.Fatal("unmanaged hook changed")
	}
}
func TestBounded(t *testing.T) {
	r := fixture(t)
	s, _ := openSession(r)
	for i := 0; i < 100; i++ {
		s.M.Projects = append(s.M.Projects, s.M.Projects[0])
	}
	if text := startup(s); len(text) > hookLimit || !strings.Contains(text, "wh resolve") {
		t.Fatal(len(text))
	}
}

func TestProgressiveStartup(t *testing.T) {
	root := fixture(t)
	s, err := openSession(root)
	if err != nil {
		t.Fatal(err)
	}
	check := func(text string, want ...string) {
		t.Helper()
		if len(text) > hookLimit {
			t.Fatal(len(text))
		}
		for _, part := range append(want, "wh context", "wh resolve", "wh dependencies", "wh projects", "wh main") {
			if !strings.Contains(text, part) {
				t.Fatalf("missing %q in %s", part, text)
			}
		}
		for _, hidden := range []string{"Travel website", "сайт студии", "aliases=", "description=", "Omitted:"} {
			if strings.Contains(text, hidden) {
				t.Fatal(text)
			}
		}
	}
	text := startup(s)
	check(text, s.M.ID)
	if strings.Contains(text, "Active:") {
		t.Fatal(text)
	}
	s.Current = s.M.Find("web")
	s.Active = s.path(s.Current)
	check(startup(s), "Active: web", "travel", "booking", "Prepares invoices", "standard repository discovery", strconv.Quote(filepath.Join(root, ".worktrees")))
	s.Active = filepath.Join(root, "outside-branch")
	check(startup(s), "outside-branch", "Linked worktree")
	s.Active = strings.Repeat("長", hookLimit)
	check(startup(s), "Long paths")
}

func TestStartupOmitsSensitiveDescriptions(t *testing.T) {
	root := fixture(t)
	file := filepath.Join(root, ".workspace-harness", "projects", "web.yaml")
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	write(t, file, strings.Replace(string(data), "Displays trips and starts reservations.", "See https://person:example@example.org/path?private=value", 1))
	event, _ := json.Marshal(Item{"cwd": root})
	for _, client := range []string{"codex", "opencode"} {
		var out bytes.Buffer
		hook(client, bytes.NewReader(event), &out)
		if !strings.Contains(out.String(), "[omitted]") || strings.Contains(out.String(), "example.org") || strings.Contains(out.String(), "private=value") {
			t.Fatal(client, out.String())
		}
	}
}

func TestOpenCodeUpgrade(t *testing.T) {
	r := fixture(t)
	t.Setenv("OPENCODE_CONFIG_DIR", filepath.Join(r, "client"))
	path := filepath.Join(clientHome("opencode"), "plugins/workspace-harness.js")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	check := func(want string) {
		t.Helper()
		got, err := os.ReadFile(path)
		if err != nil || string(got) != want {
			t.Fatalf("unexpected adapter contents, read error: %v", err)
		}
	}
	for _, conflict := range []string{legacyPlugin(exe) + "// user edit", legacyPlugin(exe + ".other")} {
		write(t, path, conflict)
		run(t, r, 5, "adapter", "install", "opencode", "--apply")
		check(conflict)
	}
	write(t, path, legacyPlugin(exe))
	run(t, r, 0, "adapter", "install", "opencode")
	check(legacyPlugin(exe))
	run(t, r, 0, "adapter", "install", "opencode", "--apply")
	check(plugin(exe))
}

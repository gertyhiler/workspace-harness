package app

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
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

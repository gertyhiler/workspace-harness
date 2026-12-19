package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/gertyhiler/workspace-harness/internal/model"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Bound the rendered context in bytes, independently of inventory size.
const hookLimit = 768

func startup(s *Session) string {
	const guide = "Read workspace and active checkout instructions. No task inferred.\n" +
		"wh context [ID] — paths, instructions, worktree root\n" +
		"wh resolve QUERY — names and aliases | wh projects — inventory\n" +
		"wh dependencies ID — related projects | wh main — primary freshness"
	var b strings.Builder
	fmt.Fprintf(&b, "[WH workspace] %s · %q\n", s.M.ID, s.Root)
	if s.Current.ID != "" {
		fmt.Fprintf(&b, "Active: %s · %q\n", s.Current.ID, s.Active)
		if s.Active != s.path(s.Current) {
			b.WriteString("Linked worktree. Preserve active checkout.\n")
		}
	}
	// Warnings can include dependency IDs. Expand them only on request.
	warning := ""
	if len(s.mainWarnings(s.Current)) > 0 {
		warning = "Primary warning. Check wh context before relying on main.\n"
	}
	if b.Len()+len(warning)+len(guide) > hookLimit {
		return "[WH workspace] Long paths. Run wh context to identify the active checkout.\n" + warning + guide
	}
	return b.String() + warning + guide
}

func hook(client string, in io.Reader, out io.Writer) {
	var event struct {
		Cwd        string `json:"cwd"`
		Additional string `json:"additionalContext"`
	}
	if json.NewDecoder(io.LimitReader(in, 1<<20)).Decode(&event) != nil || !filepath.IsAbs(event.Cwd) || strings.Contains(event.Additional, "[WH workspace]") {
		return
	}
	s, e := openSession(event.Cwd)
	if e != nil {
		return
	}
	text := startup(s)
	switch client {
	case "codex":
		json.NewEncoder(out).Encode(Item{"hookSpecificOutput": Item{"hookEventName": "SessionStart", "additionalContext": text}})
	case "opencode":
		fmt.Fprint(out, text)
	}
}
func clientHome(client string) string {
	if client == "codex" {
		if v := os.Getenv("CODEX_HOME"); filepath.IsAbs(v) {
			return v
		}
		return filepath.Join(home(), ".codex")
	}
	if v := os.Getenv("OPENCODE_CONFIG_DIR"); filepath.IsAbs(v) {
		return v
	}
	if v := os.Getenv("XDG_CONFIG_HOME"); filepath.IsAbs(v) {
		return filepath.Join(v, "opencode")
	}
	return filepath.Join(home(), ".config", "opencode")
}

const pluginHead = "// workspace-harness managed v1\n"

func plugin(exe string) string {
	quoted, _ := json.Marshal(exe)
	return pluginHead + `import { execFileSync } from "node:child_process";
export default {
  id: "workspace-harness",
  async setup(ctx) {
    const directory = ctx.location.directory;
    await ctx.session.hook("context", event => {
      if (!directory || event.system.some(x => x.text?.includes("[WH workspace]"))) return;
      try {
        const text = execFileSync(` + string(quoted) + `, ["hook", "opencode"], {
          input: JSON.stringify({cwd: directory}), timeout: 2500, encoding: "utf8",
          stdio: ["pipe", "pipe", "ignore"]
        });
        if (text.trim()) event.system.push({type:"text", text});
      } catch { /* An unavailable workspace must not block a chat. */ }
    });
  }
};
`
}
func command(exe string) (string, error) {
	if runtime.GOOS == "windows" {
		if strings.ContainsAny(exe, "%!\"\r\n") {
			return "", errors.New("unsupported executable path")
		}
		return "\"" + exe + "\" hook codex", nil
	}
	return "'" + strings.ReplaceAll(exe, "'", "'\"'\"'") + "' hook codex", nil
}
func codexHooks(b []byte, exe string, install bool) ([]byte, error) {
	doc := map[string]json.RawMessage{}
	if len(b) > 0 && (json.Unmarshal(b, &doc) != nil || doc == nil) {
		return nil, errors.New("invalid hooks.json")
	}
	hooks := map[string]json.RawMessage{}
	if value, found := doc["hooks"]; found && (json.Unmarshal(value, &hooks) != nil || hooks == nil) {
		return nil, errors.New("unexpected hook format")
	}
	var list []json.RawMessage
	if v, found := hooks["SessionStart"]; found && json.Unmarshal(v, &list) != nil {
		return nil, errors.New("invalid SessionStart")
	}
	cmd, e := command(exe)
	if e != nil {
		return nil, e
	}
	entry, _ := json.Marshal(Item{"hooks": []Item{{"type": "command", "command": cmd, "timeout": 3, "statusMessage": "Workspace Harness"}}})
	next := []json.RawMessage{}
	found := false
	for _, raw := range list {
		var group struct {
			Hooks []struct{ Command, StatusMessage string }
		}
		if json.Unmarshal(raw, &group) != nil {
			return nil, errors.New("unexpected hook entry")
		}
		owned := false
		for _, h := range group.Hooks {
			if h.StatusMessage == "Workspace Harness" {
				var original, expected any
				json.Unmarshal(raw, &original)
				json.Unmarshal(entry, &expected)
				actual, _ := json.Marshal(original)
				want, _ := json.Marshal(expected)
				if string(actual) != string(want) {
					return nil, errors.New("managed hook drift: inspect hooks.json")
				}
				owned = true
				found = true
			} else if strings.HasSuffix(h.Command, " hook codex") {
				return nil, errors.New("unmanaged WH hook already present")
			}
		}
		if !owned {
			next = append(next, raw)
		}
	}
	if !install && !found {
		return b, nil
	}
	if install {
		next = append(next, entry)
	}
	hooks["SessionStart"], _ = json.Marshal(next)
	doc["hooks"], _ = json.Marshal(hooks)
	data, e := json.MarshalIndent(doc, "", "  ")
	return append(data, '\n'), e
}
func adapter(o Options) Result {
	a := o.Args
	if len(a) != 3 || (a[1] != "install" && a[1] != "remove") || (a[2] != "codex" && a[2] != "opencode") {
		return fail(2, errors.New("adapter install|remove codex|opencode"))
	}
	install := a[1] == "install"
	client := a[2]
	base := clientHome(client)
	rel := "hooks.json"
	if client == "opencode" {
		rel = "plugins/workspace-harness.js"
	}
	p, e := model.Resolve(base, rel)
	if e != nil {
		return fail(5, e)
	}
	exe, e := os.Executable()
	if e != nil {
		return fail(1, e)
	}
	b, e := os.ReadFile(p)
	if e != nil && !os.IsNotExist(e) {
		return fail(1, e)
	}
	var next []byte
	if client == "codex" {
		if e == nil && len(b) == 0 {
			return fail(5, errors.New("empty hooks file"))
		}
		next, e = codexHooks(b, exe, install)
		if e != nil {
			return fail(5, e)
		}
	} else {
		if e == nil && string(b) != plugin(exe) {
			return fail(5, errors.New("plugin ownership conflict"))
		}
		if install {
			next = []byte(plugin(exe))
		}
	}
	state := "unchanged"
	if string(next) != string(b) {
		state = "preview"
		if o.Apply {
			now, err := os.ReadFile(p)
			if err != nil && !os.IsNotExist(err) || string(now) != string(b) {
				return fail(5, errors.New("adapter file changed"))
			}
			if next == nil {
				e = os.Remove(p)
			} else {
				e = atomic(p, next)
			}
			if e != nil {
				return fail(1, e)
			}
			state = "applied"
		}
	}
	return ok(Item{"path": p, "operation": a[1], "status": state})
}

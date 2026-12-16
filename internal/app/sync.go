package app

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/gertyhiler/workspace-harness/internal/model"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
)

// The team file contains requests only. Local approvals bind the exact target,
// client and version to a machine-owned directory of reviewed native files.
type Request struct {
	Client  string   `json:"client"`
	Kind    string   `json:"kind"`
	ID      string   `json:"id"`
	Version string   `json:"version"`
	Targets []string `json:"targets"`
}
type Manifest struct {
	Capabilities []Request `json:"capabilities"`
}
type Approval struct {
	Source string `json:"source"`
	Digest string `json:"sha256"`
}
type Files map[string][]byte
type Snapshot struct {
	Hashes map[string]string
	Plan   string
	Last   string
}
type Journal struct {
	ID            string
	Before, After Snapshot
	Backup        Files
}

func (s *Session) profile() string {
	target := "workspace"
	if s.Cwd != s.Root {
		target = "unmapped-" + key(s.Cwd)
	}
	if s.Current.ID != "" {
		target = "project-" + s.Current.ID
	} else if s.Group != "" {
		target = "group-" + s.Group
	}
	return filepath.Join(location("data"), "profiles", key(s.Root), target)
}
func (s *Session) trustPath() string {
	return filepath.Join(location("config"), "trust", key(s.Root)+".json")
}
func (s *Session) requests() ([]Request, error) {
	p, e := model.Resolve(s.Dir, "capabilities.yaml")
	if e != nil {
		return nil, e
	}
	if !exists(p) {
		return nil, nil
	}
	st, e := os.Stat(p)
	if e != nil || !st.Mode().IsRegular() || st.Size() > 1<<20 {
		return nil, errors.New("invalid capability manifest")
	}
	b, e := os.ReadFile(p)
	if e != nil {
		return nil, e
	}
	var spec Manifest
	if e = model.Decode(b, &spec); e != nil {
		return nil, e
	}
	var wanted []Request
	pins := map[string]string{}
	for _, c := range spec.Capabilities {
		if !model.ValidID(c.ID) || !slices.Contains([]string{"codex", "opencode"}, c.Client) || !slices.Contains([]string{"mcp", "role", "skill"}, c.Kind) || len(c.Targets) == 0 || c.Version == "" || strings.ContainsAny(c.Version, "/@\\\n ") {
			return nil, errors.New("unsupported capability declaration")
		}
		matches := false
		for _, target := range c.Targets {
			switch {
			case target == "workspace":
				matches = matches || s.Cwd == s.Root
			case strings.HasPrefix(target, "project:"):
				id := strings.TrimPrefix(target, "project:")
				if s.M.Find(id).ID == "" {
					return nil, errors.New("unknown project target")
				}
				matches = matches || s.Current.ID == id
			case strings.HasPrefix(target, "group:"):
				id := strings.TrimPrefix(target, "group:")
				if s.M.Groups[id].ID == "" {
					return nil, errors.New("unknown group target")
				}
				matches = matches || s.Group == id || s.M.Member(s.Current, id)
			default:
				return nil, errors.New("unknown target")
			}
		}
		if !matches {
			continue
		}
		k := c.Client + "/" + c.Kind + "/" + c.ID
		if pin, seen := pins[k]; seen {
			if pin != c.Version {
				return nil, fmt.Errorf("conflicting pins: %s", k)
			}
			continue
		}
		pins[k] = c.Version
		wanted = append(wanted, c)
	}
	sort.Slice(wanted, func(i, j int) bool { return wanted[i].ref() < wanted[j].ref() })
	return wanted, nil
}
func (c Request) ref() string { return c.Client + "/" + c.Kind + "/" + c.ID + "@" + c.Version }
func readSource(dir string) (Files, error) {
	if !filepath.IsAbs(dir) {
		return nil, errors.New("source must be absolute")
	}
	abs, e := canon(dir)
	if e != nil || !same(dir, abs) {
		return nil, errors.New("invalid source directory")
	}
	root, e := os.OpenRoot(dir)
	if e != nil {
		return nil, e
	}
	defer root.Close()
	files := Files{}
	total := int64(0)
	e = fs.WalkDir(root.FS(), ".", func(p string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if p == "." {
			return nil
		}
		if !model.Portable(p) || d.Type()&fs.ModeSymlink != 0 || strings.HasPrefix(d.Name(), ".") {
			return errors.New("unsafe capability source")
		}
		if d.IsDir() {
			return nil
		}
		i, e := d.Info()
		if e != nil || !i.Mode().IsRegular() {
			return errors.New("invalid source file")
		}
		total += i.Size()
		if total > 16<<20 || len(files) >= 512 {
			return errors.New("oversized source")
		}
		b, e := root.ReadFile(filepath.FromSlash(p))
		if e != nil {
			return e
		}
		files[p] = b
		return nil
	})
	if e != nil || len(files) == 0 {
		return nil, errors.New("invalid or empty source directory")
	}
	return files, nil
}
func digest(v any) string { b, _ := json.Marshal(v); return hash(b) }
func verifySkill(dir, id string) error {
	for p := dir; filepath.Dir(p) != p; p = filepath.Dir(p) {
		reg := filepath.Join(p, ".agents", "skills.registry.json")
		if !exists(reg) {
			continue
		}
		var data struct {
			Skills map[string]struct {
				Category string `json:"categoryId"`
			}
		}
		if read(reg, &data) != nil {
			return errors.New("invalid skills registry")
		}
		def, ok := data.Skills[id]
		if !ok || !same(filepath.Join(p, ".agents", "skills", def.Category, id), dir) {
			return errors.New("skill source does not match SkillsX inventory")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "skillsx", "verify", "--root", p)
		if cmd.Run() != nil {
			return errors.New("SkillsX unavailable or source verification failed")
		}
		return nil
	}
	return errors.New("install this skill through SkillsX first")
}
func (s *Session) desired() (Files, []Item, error) {
	reqs, e := s.requests()
	if e != nil {
		return nil, nil, e
	}
	trust := map[string]Approval{}
	if exists(s.trustPath()) {
		if e = read(s.trustPath(), &trust); e != nil {
			return nil, nil, e
		}
	}
	out := Files{}
	var items []Item
	var problems []error
	for _, r := range reqs {
		ref := r.ref()
		approvalKey := filepath.Base(s.profile()) + "/" + ref
		record := Item{"id": approvalKey, "trust_file": s.trustPath()}
		items = append(items, record)
		ap, ok := trust[approvalKey]
		if !ok {
			record["state"] = "untrusted"
			problems = append(problems, errors.New("missing local approval"))
			continue
		}
		f, e := readSource(ap.Source)
		if e != nil || digest(f) != ap.Digest {
			record["state"] = "source drift"
			problems = append(problems, errors.New("verify source checksum"))
			continue
		}
		record["state"] = "approved"
		switch r.Kind {
		case "skill":
			if len(f["SKILL.md"]) == 0 {
				return nil, items, errors.New("missing SKILL.md")
			}
			if e = verifySkill(ap.Source, r.ID); e != nil {
				return nil, items, e
			}
			for p, b := range f {
				out[r.Client+"/skills/"+r.ID+"/"+p] = b
			}
		case "role":
			ext := ".toml"
			if r.Client == "opencode" {
				ext = ".md"
			}
			b := f[r.ID+ext]
			if len(f) != 1 || len(b) == 0 {
				return nil, items, errors.New("expected one native role file")
			}
			out[r.Client+"/agents/"+r.ID+ext] = b
		case "mcp":
			var spec struct {
				Command string   `json:"command"`
				Args    []string `json:"args"`
			}
			dec := json.NewDecoder(bytes.NewReader(f["server.json"]))
			dec.DisallowUnknownFields()
			if len(f) != 1 || dec.Decode(&spec) != nil || !filepath.IsAbs(spec.Command) || !exists(spec.Command) {
				return nil, items, errors.New("invalid local MCP descriptor or missing command")
			}
			if r.Client == "codex" {
				cmd, _ := json.Marshal(spec.Command)
				args, _ := json.Marshal(append([]string{}, spec.Args...))
				out["codex/config.toml"] = append(out["codex/config.toml"], []byte(fmt.Sprintf("[mcp_servers.%s]\ncommand = %s\nargs = %s\n", r.ID, cmd, args))...)
			} else {
				servers := map[string]Item{}
				if old := out["opencode/opencode.json"]; old != nil {
					var doc struct {
						MCP map[string]Item `json:"mcp"`
					}
					json.Unmarshal(old, &doc)
					servers = doc.MCP
				}
				servers[r.ID] = Item{"type": "local", "command": append([]string{spec.Command}, spec.Args...), "enabled": true}
				out["opencode/opencode.json"], _ = json.MarshalIndent(Item{"mcp": servers}, "", "  ")
			}
		}
	}
	return out, items, errors.Join(problems...)
}
func snapshot(profile string) (Snapshot, error) {
	var state Snapshot
	path := filepath.Join(profile, "managed.json")
	if exists(path) {
		if e := read(path, &state); e != nil {
			return state, e
		}
	}
	return state, nil
}
func signatures(f Files) map[string]string {
	m := map[string]string{}
	for k, v := range f {
		m[k] = hash(v)
	}
	return m
}
func sortedKeys[T any](v map[string]T) []string {
	var keys []string
	for k := range v {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
func original(profile string, state Snapshot, want Files) (Files, error) {
	before := Files{}
	for k, v := range state.Hashes {
		p, e := model.Resolve(profile, k)
		if e != nil {
			return nil, e
		}
		b, e := os.ReadFile(p)
		if e != nil || hash(b) != v {
			return nil, fmt.Errorf("managed file drift: %s", k)
		}
		before[k] = b
	}
	for k := range want {
		p, e := model.Resolve(profile, k)
		if e != nil {
			return nil, e
		}
		if _, owned := before[k]; !owned && exists(p) {
			return nil, fmt.Errorf("unmanaged conflict: %s", k)
		}
	}
	return before, nil
}
func replace(profile, k string, from, to Files) error {
	p, e := model.Resolve(profile, k)
	if e != nil {
		return e
	}
	old, owned := from[k]
	actual, err := os.ReadFile(p)
	if owned && (err != nil || !bytes.Equal(old, actual)) || !owned && !os.IsNotExist(err) {
		return errors.New("concurrent edit")
	}
	data, keep := to[k]
	if !keep {
		return os.Remove(p)
	}
	return atomic(p, data)
}
func transition(profile string, from, to Files, state Snapshot) error {
	keys := map[string]bool{}
	for k := range from {
		keys[k] = true
	}
	for k := range to {
		keys[k] = true
	}
	var applied []string
	undo := func(cause error) error {
		slices.Reverse(applied)
		for _, k := range applied {
			if e := replace(profile, k, to, from); e != nil {
				cause = errors.Join(cause, errors.New("rollback incomplete"))
			}
		}
		return cause
	}
	for _, k := range sortedKeys(keys) {
		if _, yes := to[k]; yes && bytes.Equal(from[k], to[k]) && from[k] != nil {
			continue
		}
		if e := replace(profile, k, from, to); e != nil {
			return undo(e)
		}
		applied = append(applied, k)
	}
	if e := save(filepath.Join(profile, "managed.json"), state); e != nil {
		return undo(e)
	}
	return nil
}
func (s *Session) sync(o Options) Result {
	profile := s.profile()
	rel, e := filepath.Rel(location("data"), profile)
	if e != nil {
		return fail(5, e)
	}
	if _, e = model.Resolve(location("data"), filepath.ToSlash(rel)); e != nil {
		return fail(5, e)
	}
	if !o.Dry {
		unlock, e := lock(key(profile))
		if e != nil {
			return fail(5, e)
		}
		defer unlock()
	}
	current, e := snapshot(profile)
	if e != nil {
		return fail(5, e)
	}
	if o.Rollback != "" {
		if current.Last != o.Rollback || !model.ValidID(o.Rollback) || o.Dry {
			return fail(5, errors.New("expected latest journal ID"))
		}
		var j Journal
		if read(filepath.Join(profile, o.Rollback+".json"), &j) != nil || digest(current) != digest(j.After) || digest(signatures(j.Backup)) != digest(j.Before.Hashes) {
			return fail(5, errors.New("invalid rollback journal"))
		}
		before, e := original(profile, current, j.Backup)
		if e != nil {
			return fail(5, e)
		}
		if e = transition(profile, before, j.Backup, j.Before); e != nil {
			return fail(5, e)
		}
		return ok(Item{"rolled_back": o.Rollback})
	}
	files, items, e := s.desired()
	if e != nil {
		r := fail(5, e)
		r.Items = items
		return r
	}
	before, e := original(profile, current, files)
	if e != nil {
		return fail(5, e)
	}
	changes := 0
	for _, p := range sortedKeys(files) {
		if current.Hashes[p] != hash(files[p]) {
			changes++
			items = append(items, Item{"write": p})
		}
	}
	for _, p := range sortedKeys(current.Hashes) {
		if _, yes := files[p]; !yes {
			changes++
			items = append(items, Item{"remove": p})
		}
	}
	summary := Item{"profile": profile, "changes": changes, "dry_run": o.Dry}
	if !o.Dry && changes > 0 {
		id := "j" + key(rand.Text())
		if current.Hashes == nil {
			current.Hashes = map[string]string{}
		}
		next := Snapshot{signatures(files), digest(files), id}
		if e = save(filepath.Join(profile, id+".json"), Journal{id, current, next, before}); e != nil {
			return fail(1, e)
		}
		if e = transition(profile, before, files, next); e != nil {
			return fail(5, fmt.Errorf("%s: %w", id, e))
		}
		summary["journal"] = id
	}
	return ok(append([]Item{summary}, items...)...)
}

// launch selects a dedicated client home. Never import a user's authentication files.
func launch(args []string) int {
	if len(args) == 0 || !(args[0] == "codex" || args[0] == "opencode") {
		fmt.Fprintln(os.Stderr, "launch codex|opencode [args]")
		return 2
	}
	s, e := openSession(".")
	if e != nil {
		fmt.Fprintln(os.Stderr, e)
		return 3
	}
	plan := s.sync(Options{Dry: true})
	if plan.Code != 0 || plan.Items[0]["changes"] != 0 {
		fmt.Fprintln(os.Stderr, "run wh sync and resolve drift first")
		return 5
	}
	client := args[0]
	profile := filepath.Join(s.profile(), client)
	if e = os.MkdirAll(profile, 0700); e != nil {
		return 1
	}
	env := "CODEX_HOME"
	if client == "opencode" {
		env = "OPENCODE_CONFIG_DIR"
	}
	if e = os.Setenv(env, profile); e != nil {
		return 1
	}
	if client == "codex" {
		r := adapter(Options{Args: []string{"adapter", "install", client}, Apply: true})
		if r.Code != 0 {
			fmt.Fprintln(os.Stderr, r.Warnings)
			return r.Code
		}
	}
	cmd := exec.Command(client, args[1:]...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		if x, ok := err.(*exec.ExitError); ok {
			return x.ExitCode()
		}
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/gertyhiler/workspace-harness/internal/model"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

type Binding struct {
	Root, Dir string
	External  map[string]string
}
type Session struct {
	Binding
	Cwd      string
	M        *model.Map
	Current  model.Project
	Active   string
	Registry []Binding
	Group    string
}

func home() string { h, _ := os.UserHomeDir(); return h }
func location(kind string) string {
	if b := os.Getenv("WH_HOME"); filepath.IsAbs(b) {
		return filepath.Join(b, kind)
	}
	if runtime.GOOS == "windows" {
		if kind == "config" {
			return filepath.Join(os.Getenv("APPDATA"), "workspace-harness")
		}
		return filepath.Join(os.Getenv("LOCALAPPDATA"), kind, "workspace-harness")
	}
	base := os.Getenv("XDG_" + strings.ToUpper(kind) + "_HOME")
	if !filepath.IsAbs(base) {
		base = filepath.Join(home(), map[string]string{"config": ".config", "data": ".local/share", "cache": ".cache", "state": ".local/state"}[kind])
	}
	return filepath.Join(base, "workspace-harness")
}
func hash(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
func key(s string) string  { return hash([]byte(s))[:24] }
func atomic(p string, b []byte) error {
	dir := filepath.Dir(p)
	if e := os.MkdirAll(dir, 0700); e != nil {
		return e
	}
	f, e := os.CreateTemp(dir, ".wh-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	_, e = f.Write(b)
	closeErr := f.Close()
	if e != nil {
		return e
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), p)
}
func save(p string, v any) error {
	b, e := json.MarshalIndent(v, "", "  ")
	if e != nil {
		return e
	}
	return atomic(p, append(b, '\n'))
}
func read(p string, v any) error {
	b, e := os.ReadFile(p)
	if e != nil {
		return e
	}
	if json.Unmarshal(b, v) != nil {
		return errors.New("invalid local state")
	}
	return nil
}
func lock(name string) (func(), error) {
	dir := location("state")
	if e := os.MkdirAll(dir, 0700); e != nil {
		return nil, e
	}
	path := filepath.Join(dir, name+".lock")
	if e := os.Mkdir(path, 0700); e != nil {
		return nil, errors.New("writer lock unavailable")
	}
	return func() { os.Remove(path) }, nil
}
func registryFile() string { return filepath.Join(location("config"), "bindings.json") }
func registry() ([]Binding, error) {
	var regs []Binding
	e := read(registryFile(), &regs)
	if os.IsNotExist(e) {
		e = nil
	}
	return regs, e
}
func canon(p string) (string, error) {
	if strings.HasPrefix(p, "~/") {
		p = filepath.Join(home(), p[2:])
	}
	a, e := filepath.Abs(p)
	if e != nil {
		return "", e
	}
	return filepath.EvalSymlinks(a)
}
func directory(p string) bool { i, e := os.Stat(p); return e == nil && i.IsDir() }
func exists(p string) bool    { _, e := os.Lstat(p); return !os.IsNotExist(e) }
func bind(dir, root string) (string, error) {
	r, e := canon(root)
	if e != nil || !directory(r) {
		return "", errors.New("root not found")
	}
	d, e := canon(dir)
	if e != nil {
		return "", e
	}
	m, e := model.Load(d, r)
	if e != nil {
		return "", e
	}
	unlock, e := lock("registry")
	if e != nil {
		return "", e
	}
	defer unlock()
	regs, e := registry()
	if e != nil {
		return "", e
	}
	for _, v := range regs {
		if same(v.Root, r) {
			if v.Dir == d {
				return m.ID, nil
			}
			return "", errors.New("root already bound")
		}
	}
	regs = append(regs, Binding{Root: r, Dir: d})
	return m.ID, save(registryFile(), regs)
}
func same(a, b string) bool { return model.Inside(a, b) && model.Inside(b, a) }
func nearest(regs []Binding, cwd string) Binding {
	var best Binding
	for _, v := range regs {
		if model.Inside(v.Root, cwd) && len(v.Root) > len(best.Root) {
			best = v
		}
	}
	return best
}
func openSession(cwd string) (*Session, error) {
	path, e := canon(cwd)
	if e != nil {
		return nil, e
	}
	regs, e := registry()
	if e != nil {
		return nil, e
	}
	best := nearest(regs, path)
	external, id := "", ""
	for _, v := range regs {
		for w, p := range v.External {
			if model.Inside(w, path) {
				if external != "" || best.Root != "" {
					return nil, errors.New("conflicting worktree boundary")
				}
				best = v
				external = w
				id = p
			}
		}
	}
	if best.Root == "" {
		return nil, fs.ErrNotExist
	}
	for _, p := range []string{best.Dir, best.Root} {
		if resolved, e := canon(p); e != nil || !same(p, resolved) {
			return nil, errors.New("binding changed")
		}
	}
	m, e := model.Load(best.Dir, best.Root)
	if e != nil {
		return nil, e
	}
	s := &Session{Binding: best, Cwd: path, M: m, Registry: regs}
	for _, p := range m.Projects {
		root := s.path(p)
		if !s.allowed(root) {
			return nil, errors.New("project crosses registered boundary")
		}
		if model.Inside(root, path) && len(root) > len(s.Active) {
			s.Active = root
			s.Current = p
		}
	}
	if external != "" {
		p := m.Find(id)
		if p.ID == "" || !linked(s.path(p), external) {
			return nil, errors.New("stale external worktree, scan from workspace")
		}
		s.Current = p
		s.Active = external
	} else if s.Active == "" && path != best.Root {
		for cur := path; cur != s.Root && filepath.Dir(cur) != cur; cur = filepath.Dir(cur) {
			if exists(filepath.Join(cur, ".git")) {
				for _, p := range m.Projects {
					if linked(s.path(p), cur) {
						s.Current = p
						s.Active = cur
						return s, nil
					}
				}
				break
			}
		}
		var groups []string
		for _, p := range m.Projects {
			if model.Inside(path, s.path(p)) {
				groups = append(groups, p.Groups...)
			}
		}
		if len(groups) > 0 && len(slices.Compact(groups)) == 1 {
			s.Group = groups[0]
		}
	}
	return s, nil
}
func (s *Session) allowed(p string) bool { return nearest(s.Registry, p).Root == s.Root }
func (s *Session) path(p model.Project) string {
	return filepath.Join(s.Root, filepath.FromSlash(p.Path))
}
func git(dir string, args ...string) string {
	value, e := gitResult(dir, args...)
	if e != nil {
		return ""
	}
	return value
}
func gitResult(dir string, args ...string) (string, error) {
	timeout := 2 * time.Second
	if len(args) > 0 && args[0] == "ls-remote" {
		timeout = 45 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"--no-optional-locks", "-c", "core.fsmonitor=false", "-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_NO_LAZY_FETCH=1", "GIT_DIR=")
	cmd.Env = slices.DeleteFunc(cmd.Env, func(v string) bool {
		return strings.HasPrefix(v, "GIT_INDEX_FILE=") || strings.HasPrefix(v, "GIT_DIR=") || strings.HasPrefix(v, "GIT_WORK_TREE=") || strings.HasPrefix(v, "GIT_COMMON_DIR=")
	})
	out, e := cmd.Output()
	return strings.TrimSpace(string(out)), e
}
func trees(dir string) []string {
	if !exists(filepath.Join(dir, ".git")) {
		return nil
	}
	var paths []string
	for _, record := range strings.Split(git(dir, "worktree", "list", "--porcelain", "-z"), "\x00\x00") {
		line, fields, _ := strings.Cut(record, "\x00")
		if slices.Contains(strings.Split(fields, "\x00"), "bare") {
			continue
		}
		if rest, ok := strings.CutPrefix(line, "worktree "); ok {
			if p, e := canon(rest); e == nil && exists(filepath.Join(p, ".git")) {
				paths = append(paths, p)
			}
		}
	}
	return paths
}
func linked(root, path string) bool {
	if same(root, path) || !slices.Contains(trees(root), path) {
		return false
	}
	a := git(root, "rev-parse", "--path-format=absolute", "--git-common-dir")
	return a != "" && a == git(path, "rev-parse", "--path-format=absolute", "--git-common-dir") && same(path, git(path, "rev-parse", "--show-toplevel"))
}

type Item map[string]any

func facts(p string, detail bool) Item {
	r := Item{"path": p, "exists": directory(p)}
	if !exists(filepath.Join(p, ".git")) {
		return r
	}
	head := git(p, "rev-parse", "--verify", "HEAD")
	if head == "" {
		return r
	}
	r["revision"] = head
	r["branch"] = git(p, "branch", "--show-current")
	if !detail {
		return r
	}
	r["observed_at"] = time.Now().UTC().Format(time.RFC3339)
	if status, e := gitResult(p, "status", "--porcelain"); e == nil {
		r["dirty"] = status != ""
	} else {
		r["dirty"] = nil
	}
	r["upstream"] = git(p, "rev-parse", "--abbrev-ref", "@{upstream}")
	r["remote_freshness"] = "unknown"
	r["tracking_revision"] = git(p, "rev-parse", "--verify", "@{upstream}")
	var ahead, behind int
	if _, e := fmt.Sscan(git(p, "rev-list", "--left-right", "--count", "HEAD...@{upstream}"), &ahead, &behind); e == nil {
		r["ahead"] = ahead
		r["behind"] = behind
	}
	return r
}

var scanRegistry sync.Mutex

func (s *Session) scan(write bool) ([]Item, error) {
	found := map[string]bool{}
	ext := map[string]string{}
	linkedOwners := map[string]string{}
	var items []Item
	known := map[string]string{}
	for _, p := range s.M.Projects {
		known[s.path(p)] = p.ID
	}
	e := filepath.WalkDir(s.Root, func(path string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if !d.IsDir() {
			return nil
		}
		if path != s.Root && (!s.allowed(path) || path == s.Dir || slices.Contains([]string{".git", "vendor", "node_modules", ".venv", ".agents", ".codex"}, d.Name())) {
			return filepath.SkipDir
		}
		if !exists(filepath.Join(path, ".git")) {
			return nil
		}
		found[path] = true
		id := known[path]
		r := facts(path, false)
		r["id"] = id
		if id == "" {
			r["proposal"] = "unmapped"
		}
		var visible []string
		for _, w := range trees(path) {
			if w == path {
				continue
			}
			if !model.Inside(s.Root, w) {
				if id == "" || nearest(s.Registry, w).Root != "" {
					continue
				}
				if old := ext[w]; old != "" && old != id {
					return errors.New("ambiguous worktree owner")
				}
				ext[w] = id
			} else if !s.allowed(w) {
				continue
			}
			if id != "" {
				linkedOwners[w] = id
			}
			visible = append(visible, w)
		}
		r["worktrees"] = visible
		items = append(items, r)
		return nil
	})
	if e != nil {
		return nil, e
	}
	for _, item := range items {
		path := item["path"].(string)
		if id := linkedOwners[path]; id != "" && item["id"] == "" && linked(s.path(s.M.Find(id)), path) {
			delete(item, "proposal")
			item["worktree_of"] = id
		}
	}
	for _, p := range s.M.Projects {
		if !p.Remote() && !found[s.path(p)] {
			items = append(items, Item{"id": p.ID, "path": s.path(p), "proposal": "missing Git checkout"})
		}
	}
	if write {
		scanRegistry.Lock()
		defer scanRegistry.Unlock()
		unlock, e := lock("registry")
		if e != nil {
			return nil, e
		}
		defer unlock()
		regs, e := registry()
		if e != nil {
			return nil, e
		}
		for i, v := range regs {
			if v.Root == s.Root {
				regs[i].External = ext
			}
		}
		if e = save(filepath.Join(location("cache"), key(s.Root), "index.json"), Item{"version": 1, "digest": s.M.Digest, "inventory": items}); e != nil {
			return nil, e
		}
		e = save(registryFile(), regs)
	}
	return items, e
}
func initMap(root string) (string, error) {
	if e := os.MkdirAll(root, 0755); e != nil {
		return "", e
	}
	dir := filepath.Join(root, ".workspace-harness")
	if e := os.Mkdir(dir, 0755); e != nil {
		return "", e
	}
	for _, sub := range []string{"projects", "groups"} {
		if e := os.Mkdir(filepath.Join(dir, sub), 0755); e != nil {
			return "", e
		}
	}
	b := bytes.NewBufferString("version: 1\nid: workspace\nname: Local workspace\nworktrees: .worktrees\n")
	if e := atomic(filepath.Join(dir, "workspace.yaml"), b.Bytes()); e != nil {
		return "", e
	}
	return bind(dir, root)
}

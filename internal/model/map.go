// Package model loads the portable map without executing its contents.
package model

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"go.yaml.in/yaml/v3"
	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

type Link struct {
	Title string `json:"title"`
	Path  string `json:"path,omitempty"`
	URL   string `json:"url,omitempty"`
}
type Entry struct {
	Inputs       []Input  `json:"inputs,omitempty"`
	Worktrees    string   `json:"worktrees,omitempty"`
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Aliases      []string `json:"aliases,omitempty"`
	Instructions []string `json:"instructions,omitempty"`
	Knowledge    []Link   `json:"knowledge,omitempty"`
}
type Workspace struct {
	WorktreeBase string `json:"worktree_base,omitempty"`
	Entry
	Version int    `json:"version"`
	Default string `json:"default_group,omitempty"`
}
type Group struct {
	Entry
	Parent  string `json:"parent,omitempty"`
	Default string `json:"default_project,omitempty"`
}
type Project struct {
	WorktreeBase string   `json:"worktree_base,omitempty"`
	Exclude      []string `json:"exclude_inputs,omitempty"`
	File         string   `json:"-"`
	Entry
	Path         string   `json:"path"`
	Role         string   `json:"role"`
	Description  string   `json:"description"`
	Groups       []string `json:"groups"`
	Dependencies []string `json:"dependencies,omitempty"`
	Checkout     string   `json:"checkout,omitempty"`
	Origin       string   `json:"origin,omitempty"`
}
type Map struct {
	Workspace
	Groups   map[string]Group
	Projects []Project
	Digest   string
}

var idRE = regexp.MustCompile("^[a-z][a-z0-9-]*$")

func ValidID(s string) bool { return idRE.MatchString(s) }
func Fold(s string) string  { return cases.Fold().String(norm.NFC.String(strings.TrimSpace(s))) }
func Inside(parent, p string) bool {
	rel, e := filepath.Rel(parent, p)
	return e == nil && filepath.IsLocal(rel)
}
func Portable(p string) bool {
	if !fs.ValidPath(p) || p == "." || !filepath.IsLocal(filepath.FromSlash(p)) || strings.ContainsAny(p, `\:$%`) || strings.IndexFunc(p, unicode.IsControl) >= 0 {
		return false
	}
	for _, s := range strings.Split(p, "/") {
		if s == "~" || strings.HasSuffix(s, " ") || strings.HasSuffix(s, ".") {
			return false
		}
	}
	return true
}

// Resolve refuses links even through a parent of a path that does not yet exist.
func Resolve(root, p string) (string, error) {
	if !Portable(p) {
		return "", errors.New("unsafe relative path")
	}
	path := root
	for _, part := range strings.Split(p, "/") {
		path = filepath.Join(path, part)
		i, e := os.Lstat(path)
		if e != nil && !os.IsNotExist(e) {
			return "", e
		}
		if e == nil && i.Mode()&os.ModeSymlink != 0 {
			return "", errors.New("link in managed path")
		}
	}
	return path, nil
}
func checkNode(n *yaml.Node, depth int) error {
	if depth > 32 || n.Anchor != "" || n.Kind == yaml.AliasNode || n.Style&yaml.TaggedStyle != 0 || n.Tag == "!!merge" || n.Tag == "!!null" || n.Tag == "!!timestamp" {
		return errors.New("unsupported YAML construct")
	}
	if n.Kind == yaml.SequenceNode && len(n.Content) == 0 {
		return errors.New("empty list")
	}
	if n.Kind == yaml.ScalarNode && (strings.TrimSpace(n.Value) == "" || strings.IndexFunc(n.Value, func(r rune) bool { return unicode.IsControl(r) && r != '\n' }) >= 0) {
		return errors.New("empty or unsafe value")
	}
	for i, c := range n.Content {
		if n.Kind == yaml.MappingNode && i%2 == 0 && (c.Tag != "!!str" || strings.ToLower(c.Value) != c.Value) {
			return errors.New("invalid key")
		}
		if e := checkNode(c, depth+1); e != nil {
			return e
		}
	}
	return nil
}
func Decode(data []byte, out any) error {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	var node yaml.Node
	if dec.Decode(&node) != nil || checkNode(&node, 0) != nil {
		return errors.New("invalid YAML or unsupported construct")
	}
	if dec.Decode(&yaml.Node{}) != io.EOF {
		return errors.New("expected one YAML document")
	}
	var raw any
	if node.Decode(&raw) != nil {
		return errors.New("invalid mapping or duplicate key")
	}
	b, e := json.Marshal(raw)
	if e != nil {
		return errors.New("invalid scalar")
	}
	j := json.NewDecoder(bytes.NewReader(b))
	j.DisallowUnknownFields()
	if j.Decode(out) != nil {
		return errors.New("invalid field or type")
	}
	return nil
}
func Unique[T comparable](xs []T) bool {
	seen := map[T]bool{}
	for _, v := range xs {
		if seen[v] {
			return false
		}
		seen[v] = true
	}
	return true
}
func Load(dir, root string) (*Map, error) {
	base, e := os.OpenRoot(dir)
	if e != nil {
		return nil, e
	}
	defer base.Close()
	m := &Map{Groups: map[string]Group{}}
	h := sha256.New()
	count, total := 0, 0
	read := func(path string, x any) error {
		count++
		st, e := base.Lstat(path)
		if e != nil {
			return fmt.Errorf("map file %s: %w", path, e)
		}
		if !st.Mode().IsRegular() || count > 4096 || st.Size() > 1<<20 {
			return fmt.Errorf("missing, unsafe or oversized map file %s", path)
		}
		f, e := base.Open(path)
		if e != nil {
			return e
		}
		defer f.Close()
		b, e := io.ReadAll(io.LimitReader(f, 1<<20+1))
		total += len(b)
		if e != nil || len(b) > 1<<20 || total > 16<<20 {
			return errors.New("map byte limit exceeded")
		}
		fmt.Fprintf(h, "%q:%d:", path, len(b))
		h.Write(b)
		if e = Decode(b, x); e != nil {
			return fmt.Errorf("%s: %w", path, e)
		}
		return nil
	}
	ids := map[string]bool{}
	validate := func(v Entry) error {
		if !ValidID(v.ID) || ids[v.ID] || v.Name == "" || !Unique(v.Aliases) || !Unique(v.Instructions) || !Unique(v.Knowledge) {
			return errors.New("invalid or duplicate entry")
		}
		ids[v.ID] = true
		if v.Worktrees != "" {
			if _, err := Resolve(root, v.Worktrees); err != nil {
				return err
			}
		}
		for _, s := range v.Instructions {
			if _, e := Resolve(root, s); e != nil {
				return e
			}
		}
		for _, l := range v.Knowledge {
			if l.Title == "" || (l.Path == "") == (l.URL == "") {
				return errors.New("invalid knowledge pointer")
			}
			if l.Path != "" {
				if _, e := Resolve(root, l.Path); e != nil {
					return e
				}
			} else {
				u, e := url.Parse(l.URL)
				if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || strings.ContainsAny(l.URL, "?# \n") {
					return errors.New("unsafe knowledge URL")
				}
			}
		}
		return nil
	}
	if e = read("workspace.yaml", &m.Workspace); e != nil {
		return nil, e
	}
	if m.Version != 1 || validate(m.Entry) != nil {
		return nil, errors.New("invalid workspace or schema version")
	}
	paths := map[string]bool{}
	for _, kind := range []string{"groups", "projects"} {
		if _, e := base.Lstat(kind); os.IsNotExist(e) {
			continue
		}
		e := fs.WalkDir(base.FS(), kind, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.Type()&fs.ModeSymlink != 0 || strings.Count(p, "/") > 32 {
				return errors.New("unsafe map tree")
			}
			if d.IsDir() || !strings.HasSuffix(p, ".yaml") {
				return nil
			}
			if kind == "groups" {
				var g Group
				if e := read(p, &g); e != nil {
					return e
				}
				if e := validate(g.Entry); e != nil {
					return fmt.Errorf("%s: %w", p, e)
				}
				m.Groups[g.ID] = g
				return nil
			}
			var project Project
			if e := read(p, &project); e != nil {
				return e
			}
			if e := validate(project.Entry); e != nil {
				return fmt.Errorf("%s: %w", p, e)
			}
			key := Fold(project.Path)
			if strings.Split(key, "/")[0] == ".workspace-harness" || slices.Contains(strings.Split(key, "/"), ".git") || paths[key] || !ValidID(project.Role) || project.Description == "" || len(project.Groups) == 0 || !Unique(project.Groups) || !Unique(project.Dependencies) {
				return fmt.Errorf("%s: invalid project or duplicate path", p)
			}
			if _, e := Resolve(root, project.Path); e != nil {
				return e
			}
			switch project.Checkout {
			case "", "local":
				project.Checkout = "local"
			case "remote":
				if project.Origin == "" {
					return fmt.Errorf("%s: remote checkout requires origin", p)
				}
			default:
				return fmt.Errorf("%s: checkout must be local or remote", p)
			}
			if project.Origin != "" && !SafeOrigin(project.Origin) {
				return errors.New("unsafe project origin")
			}
			paths[key] = true
			project.File = p
			m.Projects = append(m.Projects, project)
			return nil
		})
		if e != nil {
			return nil, e
		}
	}
	if m.Default != "" && m.Groups[m.Default].ID == "" {
		return nil, errors.New("missing default group")
	}
	for id, g := range m.Groups {
		seen := map[string]bool{}
		for v := id; v != ""; v = m.Groups[v].Parent {
			if seen[v] || m.Groups[v].ID == "" {
				return nil, errors.New("group cycle or unknown parent")
			}
			seen[v] = true
		}
		if g.Default != "" && !slices.Contains(m.Find(g.Default).Groups, id) {
			return nil, errors.New("invalid default project")
		}
	}
	for _, p := range m.Projects {
		for _, g := range p.Groups {
			if m.Groups[g].ID == "" {
				return nil, errors.New("unknown group")
			}
		}
		if _, err := m.WorktreeRoot(p); err != nil {
			return nil, err
		}
		for _, id := range p.Dependencies {
			if !ids[id] || m.Find(id).ID == "" {
				return nil, errors.New("unknown dependency")
			}
		}
	}
	slices.SortFunc(m.Projects, func(a, b Project) int { return strings.Compare(a.ID, b.ID) })
	m.Digest = fmt.Sprintf("%x", h.Sum(nil))
	return m, m.validateInputs()
}
func (p Project) Remote() bool { return p.Checkout == "remote" }

func SafeOrigin(s string) bool {
	u, e := url.Parse(s)
	return e == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && !strings.ContainsAny(s, "?# \n")
}
func (m *Map) Find(id string) Project {
	for _, p := range m.Projects {
		if p.ID == id {
			return p
		}
	}
	return Project{}
}
func (m *Map) Member(p Project, g string) bool {
	for _, v := range p.Groups {
		for ; v != ""; v = m.Groups[v].Parent {
			if v == g {
				return true
			}
		}
	}
	return false
}
func (v Entry) Matches(q string) bool {
	return Fold(v.ID) == q || Fold(v.Name) == q || slices.ContainsFunc(v.Aliases, func(a string) bool { return Fold(a) == q })
}
func (m *Map) Match(query, group string, current Project) []Project {
	q := Fold(query)
	var named, roles []Project
	for _, p := range m.Projects {
		if group != "" && !m.Member(p, group) {
			continue
		}
		if p.ID == q {
			return []Project{p}
		}
		if p.Matches(q) {
			named = append(named, p)
		}
		if p.Role == q {
			roles = append(roles, p)
		}
	}
	if len(named) > 0 {
		return named
	}
	if group != "" {
		return roles
	}
	var scoped []Project
	for _, p := range roles {
		if current.ID == "" {
			if m.Default == "" || m.Member(p, m.Default) {
				scoped = append(scoped, p)
			}
			continue
		}
		if slices.Contains(current.Dependencies, p.ID) || slices.ContainsFunc(current.Groups, func(g string) bool { return m.Member(p, g) }) {
			scoped = append(scoped, p)
		}
	}
	return scoped
}

// GroupWorktrees returns the closest configured group root, excluding the workspace default.
func (m *Map) GroupWorktrees(id string) string {
	for ; id != ""; id = m.Groups[id].Parent {
		if dir := m.Groups[id].Worktrees; dir != "" {
			return dir
		}
	}
	return ""
}

// WorktreeRoot requires agreement across membership branches. A direct project
// setting resolves any conflict without depending on the order of groups.
func (m *Map) WorktreeRoot(p Project) (string, error) {
	if p.Worktrees != "" {
		return p.Worktrees, nil
	}
	var dir string
	for _, id := range p.Groups {
		candidate := m.GroupWorktrees(id)
		if candidate == "" {
			continue
		}
		if dir != "" && dir != candidate {
			return "", fmt.Errorf("project %s: conflicting group worktrees, set worktrees on the project", p.ID)
		}
		dir = candidate
	}
	if dir == "" {
		dir = m.Worktrees
	}
	return dir, nil
}

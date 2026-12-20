package app

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/gertyhiler/workspace-harness/internal/model"
	"go.yaml.in/yaml/v3"
)

const pilotVersion = "0.12.0-factory.1"

type trigger struct {
	Label    string
	Workflow string
	Enabled  *bool
}
type policy struct {
	Model    string
	Effort   string `yaml:"reasoning_effort"`
	Sandbox  string
	Approval string
	Minutes  int `yaml:"max_minutes"`
	Tokens   int `yaml:"max_tokens"`
	Attempts int `yaml:"max_attempts"`
}
type scope struct {
	policy     `yaml:",inline"`
	Base       string `yaml:"worktree_base"`
	Max        int    `yaml:"max_agents"`
	Tracker    string
	Host       string
	Repository string
	Prefix     string
	Reviewer   string
	Target     string
	Triggers   map[string]trigger
}
type settings struct {
	scope     `yaml:",inline"`
	Groups    map[string]scope
	Projects  map[string]scope
	Workflows map[string]policy
	Retain    *int `yaml:"retention_hours"`
}
type route struct {
	scope
	Root, ID, Workspace, Repo string
	Limits                    map[string]int
	Flows                     map[string]policy
	Text                      map[string]string
	RetainHours               int
}

func (r route) key() string    { return r.Root + "|" + r.ID }
func (r route) digest() string { b, _ := json.Marshal(r); return fmt.Sprintf("%x", sha256.Sum256(b)) }
func (p *policy) apply(q policy) {
	if q.Model != "" {
		p.Model = q.Model
	}
	if q.Effort != "" {
		p.Effort = q.Effort
	}
	if q.Approval != "" {
		p.Approval = q.Approval
	}
	if q.Sandbox != "" {
		p.Sandbox = q.Sandbox
	}
	if q.Minutes != 0 {
		p.Minutes = q.Minutes
	}
	if q.Tokens != 0 {
		p.Tokens = q.Tokens
	}
	if q.Attempts != 0 {
		p.Attempts = q.Attempts
	}
}
func (r *route) overlay(s scope, level string) {
	r.policy.apply(s.policy)
	if s.Base != "" {
		r.Base = s.Base
	}
	if s.Max > 0 {
		r.Limits[level] = s.Max
	}
	if s.Tracker != "" {
		r.Tracker = s.Tracker
	}
	if s.Host != "" {
		r.Host = s.Host
	}
	if s.Repository != "" {
		r.Repository = s.Repository
	}
	if s.Prefix != "" {
		r.Prefix = s.Prefix
	}
	if s.Target != "" {
		r.Target = s.Target
	}
	if s.Reviewer != "" {
		r.Reviewer = s.Reviewer
	}
	for k, v := range s.Triggers {
		t := r.Triggers[k]
		if v.Label != "" {
			t.Label = v.Label
		}
		if v.Workflow != "" {
			t.Workflow = v.Workflow
		}
		if v.Enabled != nil {
			t.Enabled = v.Enabled
		}
		r.Triggers[k] = t
	}
}

func factoryRoutes(root string) ([]route, error) {
	s, err := openSession(root)
	if err != nil {
		return nil, err
	}
	if !same(root, s.Root) {
		return nil, errors.New("workspace binding changed")
	}
	read := func(file string) ([]byte, error) {
		path, e := model.Resolve(root, ".factory/"+file)
		if e != nil {
			return nil, e
		}
		st, e := os.Lstat(path)
		if e != nil || !st.Mode().IsRegular() || st.Size() > 128*1024 || st.Mode().Perm()&0022 != 0 {
			return nil, fmt.Errorf("missing or unsafe .factory/%s", file)
		}
		return os.ReadFile(path)
	}
	raw, err := read("config.yaml")
	if err != nil {
		return nil, err
	}
	var c settings
	dec := yaml.NewDecoder(strings.NewReader(string(raw)))
	dec.KnownFields(true)
	if err = dec.Decode(&c); err != nil {
		return nil, err
	}
	for g := range c.Groups {
		if s.M.Groups[g].ID == "" {
			return nil, fmt.Errorf("unknown group %s", g)
		}
	}
	for id := range c.Projects {
		if s.M.Find(id).ID == "" {
			return nil, fmt.Errorf("unknown project %s", id)
		}
	}
	var out []route
	for _, p := range s.M.Projects {
		pr, explicit := c.Projects[p.ID]
		r := route{Root: root, Workspace: s.M.ID, ID: p.ID, Repo: s.path(p), Limits: map[string]int{root + "/" + p.ID: 1}, Flows: map[string]policy{}, Text: map[string]string{}, RetainHours: 24}
		if c.Retain != nil {
			r.RetainHours = *c.Retain
		}
		r.Triggers = map[string]trigger{}
		r.overlay(c.scope, root)
		var groups []string
		for g := range c.Groups {
			if s.M.Member(p, g) {
				groups = append(groups, g)
			}
		}
		if !explicit && len(groups) == 0 && c.Tracker == "" {
			continue
		}
		if p.Remote() {
			continue
		}
		depth := func(g string) int {
			n := 0
			for ; g != ""; g = s.M.Groups[g].Parent {
				n++
			}
			return n
		}
		sort.Slice(groups, func(i, j int) bool { return depth(groups[i]) < depth(groups[j]) })
		for i, g := range groups {
			if i > 0 && !s.M.Member(model.Project{Groups: []string{g}}, groups[i-1]) {
				return nil, fmt.Errorf("overlapping unrelated Factory groups for %s", p.ID)
			}
			r.overlay(c.Groups[g], root+"/group/"+g)
		}
		r.overlay(pr, root+"/"+p.ID)
		if r.Tracker != "gitlab" && r.Tracker != "jira" && r.Tracker != "fixture" {
			return nil, fmt.Errorf("%s: invalid tracker", p.ID)
		}
		if r.Tracker != "fixture" && (r.Host == "" || strings.ContainsAny(r.Host, " /:@") || strings.HasPrefix(r.Host, "-")) {
			return nil, errors.New("missing or invalid GitLab host")
		}
		if r.Base != "" && r.Base != "main" {
			return nil, errors.New("only main is supported")
		}
		if r.Target == "" {
			r.Target = "main"
		}
		for name, over := range c.Workflows {
			if !model.ValidID(name) {
				return nil, errors.New("invalid workflow name")
			}
			pol := r.policy
			pol.apply(over)
			if pol.Sandbox == "" {
				pol.Sandbox = "workspace-write"
			}
			if name == "triage" {
				pol.Sandbox = "read-only"
			}
			if pol.Approval == "" {
				pol.Approval = "on-request"
			}
			if pol.Attempts == 0 {
				pol.Attempts = 3
			}
			if pol.Minutes == 0 {
				pol.Minutes = 180
			}
			if pol.Minutes < 0 || pol.Tokens < 0 || pol.Attempts < 0 || r.RetainHours < 0 {
				return nil, errors.New("negative limit")
			}
			if pol.Sandbox != "" && pol.Sandbox != "read-only" && pol.Sandbox != "workspace-write" {
				return nil, errors.New("unsupported sandbox")
			}
			if pol.Approval != "" && pol.Approval != "on-request" && pol.Approval != "untrusted" {
				return nil, errors.New("unsupported approval setting")
			}
			b, e := read("workflows/" + name + ".md")
			if e != nil {
				return nil, e
			}
			r.Flows[name] = pol
			r.Text[name] = string(b)
		}
		for k, t := range r.Triggers {
			if t.Enabled != nil && !*t.Enabled {
				delete(r.Triggers, k)
				continue
			}
			if r.Tracker != "gitlab" || t.Label == "" || r.Text[t.Workflow] == "" {
				return nil, fmt.Errorf("%s: invalid trigger %s", p.ID, k)
			}
		}
		if r.Tracker == "jira" && r.Prefix == "" {
			return nil, errors.New("jira requires prefix")
		}
		out = append(out, r)
	}
	return out, nil
}

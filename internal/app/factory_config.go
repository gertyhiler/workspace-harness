package app

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/gertyhiler/workspace-harness/internal/model"
	"go.yaml.in/yaml/v3"
)

const pilotVersion = Version + "-factory.9"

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
	Board      *githubBoard `json:",omitempty"`
	Owner      actor
	Trusted    []int `yaml:"trusted_reviewers"`
	Rules      map[string]eventRule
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
	if s.Board != nil {
		r.Board = s.Board
	}
	r.mergeRules(s)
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

// Keep a private board pilot invisible to older schedulers on the same host.
func factorySettingsFile() string {
	if os.Getenv("WH_FACTORY_PROFILE") == "github" {
		return "github.yaml"
	}
	return "config.yaml"
}

func factoryRoutes(root string) ([]route, error) {
	return factoryRoutesFor(root, factorySettingsFile())
}
func factoryRoutesFor(root, file string) ([]route, error) {
	s, err := openSession(root)
	if err != nil {
		return nil, err
	}
	if !same(root, s.Root) {
		return nil, errors.New("workspace binding changed")
	}
	raw, err := readFactoryFile(root, file, false)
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
	areas := map[string]bool{}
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
		if r.Tracker != "github" && r.Tracker != "gitlab" && r.Tracker != "jira" && r.Tracker != "fixture" {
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
			pol, text, e := r.loadWorkflow(name, over, false)
			if e != nil {
				return nil, e
			}
			r.Flows[name] = pol
			r.Text[name] = text
		}
		for k, t := range r.Triggers {
			if t.Enabled != nil && !*t.Enabled {
				delete(r.Triggers, k)
				continue
			}
			if _, ok := r.Flows[t.Workflow]; !ok {
				pol, text, e := r.loadWorkflow(t.Workflow, policy{}, false)
				if e != nil {
					return nil, e
				}
				r.Flows[t.Workflow] = pol
				r.Text[t.Workflow] = text
			}
			if (r.Tracker != "gitlab" && r.Tracker != "github") || t.Label == "" || r.Text[t.Workflow] == "" {
				return nil, fmt.Errorf("%s: invalid trigger %s", p.ID, k)
			}
		}
		if r.Tracker == "github" && !r.validBoard(areas) {
			return nil, errors.New("invalid private GitHub board route, duplicate area or unsafe workflow")
		}
		if r.Tracker == "jira" && r.Prefix == "" {
			return nil, errors.New("jira requires prefix")
		}
		if err := r.prepareRules(); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

func readFactoryFile(root, file string, manual bool) ([]byte, error) {
	path, e := model.Resolve(root, ".factory/"+file)
	if e != nil {
		return nil, e
	}
	st, e := os.Lstat(path)
	if e != nil || !st.Mode().IsRegular() || st.Size() > 128*1024 || st.Mode().Perm()&0022 != 0 && !(manual && privateTemplate(path, st)) {
		return nil, fmt.Errorf("missing or unsafe .factory/%s", file)
	}
	return os.ReadFile(path)
}

func (r route) loadWorkflow(name string, over policy, manual bool) (policy, string, error) {
	if !model.ValidID(name) {
		return policy{}, "", errors.New("invalid workflow name")
	}
	pol := r.policy
	pol.apply(over)
	if err := validateChoice(pol.Model, pol.Effort); err != nil {
		return policy{}, "", err
	}
	if pol.Attempts == 0 {
		pol.Attempts = 3
	}
	if pol.Minutes == 0 {
		pol.Minutes = 180
	}
	if pol.Minutes < 0 || pol.Tokens < 0 || pol.Attempts < 0 || r.RetainHours < 0 {
		return policy{}, "", errors.New("negative limit")
	}
	if pol.Sandbox != "" && pol.Sandbox != "read-only" && pol.Sandbox != "workspace-write" {
		return policy{}, "", errors.New("unsupported sandbox")
	}
	if pol.Approval != "" && pol.Approval != "on-request" && pol.Approval != "untrusted" {
		return policy{}, "", errors.New("unsupported approval setting")
	}
	b, e := readFactoryFile(r.Root, "workflows/"+name+".md", manual)
	if e != nil {
		return policy{}, "", e
	}

	if !utf8.Valid(b) || strings.TrimSpace(string(b)) == "" || strings.ContainsRune(string(b), 0) {
		return policy{}, "", fmt.Errorf("invalid or empty workflow %q", name)
	}
	return pol, string(b), nil
}

// Manual-only files are authorized by an explicit enqueue. Bind the selected
// bytes to this job without changing the policy of every other job in the root.
func (r route) manual(name string) (route, string, error) {
	pol, text, e := r.loadWorkflow(name, policy{}, true)
	if e != nil {
		return r, "", e
	}
	r.Text = maps.Clone(r.Text)
	r.Flows = maps.Clone(r.Flows)
	r.Text[name] = text
	r.Flows[name] = pol
	return r, fmt.Sprintf("%x", sha256.Sum256([]byte(text))), nil
}

func (r route) forJob(j factoryJob) (route, error) {
	if j.WorkflowHash == "" {
		return r, nil
	}
	if j.Turn != "" {
		// Reattach even if the operator has since edited the template.
		r.Flows = maps.Clone(r.Flows)
		r.Flows[j.Flow] = j.ManualPolicy
		return r, nil
	}
	effective, hash, e := r.manual(j.Flow)
	if e != nil {
		return r, e
	}
	if hash != j.WorkflowHash {
		return r, errors.New("workflow changed since enqueue; restore the reviewed file before resuming")
	}
	return effective, nil
}

func workflowNames(root string) ([]string, error) {
	dir, e := model.Resolve(root, ".factory/workflows")
	if e != nil {
		return nil, e
	}
	entries, e := os.ReadDir(dir)
	if e != nil {
		return nil, e
	}
	var names []string
	for _, entry := range entries {
		name, ok := strings.CutSuffix(entry.Name(), ".md")
		if !ok || !model.ValidID(name) {
			continue
		}
		if _, _, err := (route{Root: root}).loadWorkflow(name, policy{}, true); err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	return names, nil
}

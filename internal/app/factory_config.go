package app

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gertyhiler/workspace-harness/internal/model"
	"github.com/google/cel-go/cel"
	"go.yaml.in/yaml/v3"
)

const pilotVersion = Version

type trigger struct {
	Label    string `yaml:"owner_label"`
	When     string `yaml:"where" json:",omitempty"`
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
	issuePolicy  `yaml:",inline"`
	CI           string   `yaml:"ci_handoff" json:",omitempty"`
	Provider     string   `json:",omitempty"`
	Sources      []source `json:",omitempty"`
	Poll         string   `json:",omitempty"`
	RepositoryID int      `yaml:"repository_id" json:",omitempty"`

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
	Triggers   map[string]trigger `yaml:"selectors"`
}
type settings struct {
	scope     `yaml:",inline"`
	Groups    map[string]scope
	Projects  map[string]scope
	Workflows map[string]policy
	Retain    *int `yaml:"retention_hours"`
}
type route struct {
	compare   map[string]cel.Program
	groupPath []string
	since     time.Time
	previous  map[string]string
	programs  map[string]cel.Program
	scope
	Root, ID, Workspace, Repo string
	Limits                    map[string]int
	Flows                     map[string]policy
	Text                      map[string]string
	RetainHours               int
}

func (r route) supportsImplementation() bool {
	switch r.codeProvider() {
	case "gitlab":
		return true
	case "github":
		return r.Flows["review"].Sandbox == "read-only" && r.Text["review"] != ""
	}
	return r.Tracker == "fixture"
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
	if s.CI != "" {
		r.CI = s.CI
	}
	if s.Board != nil {
		r.Board = s.Board
	}
	r.mergeRules(s)
	r.mergeIssuePolicy(s)
	r.policy.apply(s.policy)
	if s.Base != "" {
		r.Base = s.Base
	}
	if s.Max > 0 {
		r.Limits[level] = s.Max
	}
	if s.Poll != "" {
		r.Poll = s.Poll
	}
	if s.RepositoryID != 0 {
		r.RepositoryID = s.RepositoryID
	}
	if s.Sources != nil || s.Provider != "" || s.Tracker != "" {
		r.Provider = s.Provider
		r.Sources = append([]source(nil), s.Sources...)
		r.Tracker = ""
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
		if v.When != "" {
			t.When = v.When
		}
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
	raw, err := readFactoryFile(root, "config.yaml", false)
	if err != nil {
		return nil, err
	}
	return parseFactoryRoutes(root, raw)
}
func parseFactoryRoutes(root string, raw []byte) ([]route, error) {
	s, err := openSession(root)
	if err != nil {
		return nil, err
	}
	if !same(root, s.Root) {
		return nil, errors.New("workspace binding changed")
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
		if !explicit && len(groups) == 0 && c.Tracker == "" && c.Provider == "" && c.Sources == nil {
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
		r.groupPath = groups
		r.overlay(pr, root+"/"+p.ID)
		if err := r.resolveSources(); err != nil {
			return nil, fmt.Errorf("%s: %w", p.ID, err)
		}
		if r.Tracker != "fixture" && (r.Host == "" || strings.ContainsAny(r.Host, " /:@") || strings.HasPrefix(r.Host, "-")) {
			return nil, errors.New("missing or invalid repository host")
		}
		if r.codeProvider() == "github" && r.Host != "github.com" {
			return nil, errors.New("GitHub changes require github.com")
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
			if r.Tracker == "fixture" || t.When == "" || r.Text[t.Workflow] == "" {
				return nil, fmt.Errorf("%s: invalid trigger %s", p.ID, k)
			}
		}
		if err := r.prepareSelectors(); err != nil {
			return nil, fmt.Errorf("%s: %w", p.ID, err)
		}
		if r.Board != nil && !r.validBoard(areas) {
			return nil, errors.New("invalid private GitHub board route, duplicate area or unsafe workflow")
		}
		if r.Tracker == "github" && r.Board == nil && (r.RepositoryID <= 0 || r.Owner.ID <= 0 || r.Host != "github.com") {
			return nil, errors.New("GitHub Issues requires pinned repository_id and owner")
		}
		if r.Tracker == "jira" && r.Prefix == "" {
			return nil, errors.New("jira requires prefix")
		}
		if r.CI != "" && !slices.ContainsFunc(r.Sources, func(s source) bool { return s.Provider == r.codeProvider() && slices.Contains(s.Resources, "ci") }) {
			return nil, errors.New("ci_handoff requires a CI subscription on the code host")
		}
		switch r.CI {
		case "", "owner":
		case "review":
			if r.codeProvider() != "github" || !r.supportsImplementation() {
				return nil, errors.New("review CI handoff requires GitHub and read-only review")
			}
		case "check-release", "gated":
			if r.codeProvider() != "gitlab" || r.Owner.ID <= 0 || r.Owner.Username == "" || r.Text[r.checkFlow()] == "" {
				return nil, errors.New("check-release requires GitLab, owner and workflow")
			}
		default:
			return nil, errors.New("unsupported ci_handoff")
		}
		if r.CI != "" {
			for _, rule := range r.Rules {
				if normalized(rule.Event) == "ci.completed" && (rule.Enabled == nil || *rule.Enabled) {
					return nil, errors.New("ci.completed rules conflict with ci_handoff")
				}
			}
		}
		if err := r.validateStages(); err != nil {
			return nil, err
		}
		if err := r.prepareRules(); err != nil {
			return nil, err
		}
		for _, tr := range r.Triggers {
			if (factoryJob{Flow: tr.Workflow}).implementation() && !r.supportsImplementation() {
				return nil, errors.New("implementation needs a change source and GitHub needs a read-only review workflow")
			}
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

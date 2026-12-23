package app

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"go.yaml.in/yaml/v3"
	"maps"
)

// The previous JSON field order is part of the locally trusted fingerprint.
// These types are used only for hashing. No legacy predicate is executed.
type legacyScope struct {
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
type legacyRoute struct {
	legacyScope
	Root, ID, Workspace, Repo string
	Limits                    map[string]int
	Flows                     map[string]policy
	Text                      map[string]string
	RetainHours               int
}

func (r route) priorDigest(raw []byte) (string, error) {
	type old struct {
		CI    string `yaml:"ci_handoff"`
		Rules map[string]eventRule
	}
	var config struct {
		CI               string `yaml:"ci_handoff"`
		Groups, Projects map[string]old
		Rules            map[string]eventRule
		Workflows        map[string]policy
	}
	if err := yaml.Unmarshal(raw, &config); err != nil {
		return "", err
	}
	ci := config.CI
	priorRules := map[string]eventRule{}
	maps.Copy(priorRules, config.Rules)
	for _, g := range r.groupPath {
		maps.Copy(priorRules, config.Groups[g].Rules)
		if x := config.Groups[g].CI; x != "" {
			ci = x
		}
	}
	maps.Copy(priorRules, config.Projects[r.ID].Rules)
	if x := config.Projects[r.ID].CI; x != "" {
		ci = x
	}
	v := legacyRoute{Root: r.Root, ID: r.ID, Workspace: r.Workspace, Repo: r.Repo, Limits: r.Limits, RetainHours: r.RetainHours, Flows: map[string]policy{}, Text: map[string]string{}}
	v.legacyScope = legacyScope{CI: ci, issuePolicy: r.issuePolicy, Provider: r.Provider, Sources: r.Sources, Poll: r.Poll, RepositoryID: r.RepositoryID, Board: r.Board, Owner: r.Owner, Trusted: r.Trusted, Rules: r.Rules, policy: r.policy, Base: r.Base, Max: r.Max, Tracker: r.Tracker, Host: r.Host, Repository: r.Repository, Prefix: r.Prefix, Reviewer: r.Reviewer, Target: r.Target, Triggers: r.Triggers}
	// A reviewed return flag changes routing. All other event permissions must match.
	v.Rules = maps.Clone(r.Rules)
	for k, rule := range v.Rules {
		rule.Action.ReturnToDelivery = priorRules[k].Action.ReturnToDelivery
		v.Rules[k] = rule
	}
	if len(v.Rules) == 0 {
		v.Rules = nil
	}
	if config.Workflows == nil {
		config.Workflows = map[string]policy{}
	}
	for _, tr := range r.Triggers {
		config.Workflows[tr.Workflow] = config.Workflows[tr.Workflow]
	}
	for name, over := range config.Workflows {
		pol, text, e := r.loadWorkflow(name, over, false)
		if e != nil {
			return "", e
		}
		v.Flows[name] = pol
		v.Text[name] = text
	}
	b, e := json.Marshal(v)
	return fmt.Sprintf("%x", sha256.Sum256(b)), e
}

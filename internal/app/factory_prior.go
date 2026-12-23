package app

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"go.yaml.in/yaml/v3"
)

// The previous JSON field order is part of the locally trusted fingerprint.
// These types are used only for hashing. No legacy predicate is executed.
type legacyScope struct {
	CI           string   `yaml:"ci_handoff" json:",omitempty"`
	Provider     string   `json:",omitempty"`
	Sources      []source `json:",omitempty"`
	Poll         string   `json:",omitempty"`
	RepositoryID int      `yaml:"repository_id" json:",omitempty"`

	Board      *legacyBoard `json:",omitempty"`
	Owner      actor
	Trusted    []int `yaml:"trusted_reviewers"`
	Rules      map[string]legacyRule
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
type legacyRoute struct {
	legacyScope
	Root, ID, Workspace, Repo string
	Limits                    map[string]int
	Flows                     map[string]policy
	Text                      map[string]string
	RetainHours               int
}

type legacyBoard struct {
	ID, Result, Status, Active string
	Areas                      []string
}
type legacyRule struct {
	Event, When, JQL string
	Subject          string `json:",omitempty"`
	Enabled          *bool
	Action           ruleAction
}

type legacyInputs struct {
	Triggers map[string]struct {
		Label, When, Workflow string
		Enabled               *bool
	}
	Rules map[string]legacyRule
}

func (r route) priorDigest(raw []byte) (string, error) {
	var cfg struct {
		legacyInputs     `yaml:",inline"`
		Projects, Groups map[string]legacyInputs
	}
	if e := yaml.Unmarshal(raw, &cfg); e != nil {
		return "", e
	}
	// Take every capability, workflow byte and identity from the candidate.
	// Restore only the old selector syntax to prove all other fields unchanged.
	v := legacyRoute{Root: r.Root, ID: r.ID, Workspace: r.Workspace, Repo: r.Repo, Limits: r.Limits, Flows: r.Flows, Text: r.Text, RetainHours: r.RetainHours}
	v.legacyScope = legacyScope{CI: r.CI, Provider: r.Provider, Sources: r.Sources, Poll: r.Poll, RepositoryID: r.RepositoryID, Owner: r.Owner, Trusted: r.Trusted, policy: r.policy, Base: r.Base, Max: r.Max, Tracker: r.Tracker, Host: r.Host, Repository: r.Repository, Prefix: r.Prefix, Reviewer: r.Reviewer, Target: r.Target, Triggers: map[string]trigger{}}
	if b := r.Board; b != nil {
		v.Board = &legacyBoard{b.ID, b.Result, b.Status, b.Active, b.Areas}
	}
	if r.Rules != nil {
		v.Rules = map[string]legacyRule{}
	}
	for k, a := range r.Rules {
		v.Rules[k] = legacyRule{Event: a.Event, When: a.When, Subject: a.Subject, Enabled: a.Enabled, Action: a.Action}
	}
	layers := []legacyInputs{cfg.legacyInputs}
	for _, g := range r.groupPath {
		layers = append(layers, cfg.Groups[g])
	}
	layers = append(layers, cfg.Projects[r.ID])
	oldRules := map[string]legacyRule{}
	for _, layer := range layers {
		for name, x := range layer.Triggers {
			t := v.Triggers[name]
			if x.When != "" {
				t.When = x.When
			}
			if x.Label != "" {
				t.Label = x.Label
			}
			if x.Workflow != "" {
				t.Workflow = x.Workflow
			}
			if x.Enabled != nil {
				t.Enabled = x.Enabled
			}
			v.Triggers[name] = t
		}
		for k, rule := range layer.Rules {
			oldRules[k] = rule
		}
	}
	for name, t := range v.Triggers {
		if t.Enabled != nil && !*t.Enabled {
			delete(v.Triggers, name)
		}
	}
	for k, rule := range oldRules {
		if rule.JQL != "" && (rule.Enabled == nil || *rule.Enabled) {
			if _, ok := r.Rules[k]; ok {
				return "", fmt.Errorf("cannot replace prior selector with an event rule")
			}
			if v.Rules == nil {
				v.Rules = map[string]legacyRule{}
			}
			v.Rules[k] = rule
		}
	}
	b, e := json.Marshal(v)
	return fmt.Sprintf("%x", sha256.Sum256(b)), e
}

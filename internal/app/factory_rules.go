package app

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/gertyhiler/workspace-harness/internal/model"
	"github.com/google/cel-go/cel"
)

type eventRule struct {
	Event, When string
	Subject     string `json:",omitempty"`
	Enabled     *bool
	Action      ruleAction
}
type ruleAction struct {
	Ref, Wait, Timeout, Stop                           string     `json:",omitempty"`
	Complete                                           bool       `json:",omitempty"`
	Inputs                                             stepInputs `json:",omitzero"`
	ReturnToDelivery                                   bool       `yaml:"return_to_delivery,omitempty" json:",omitempty"`
	Command, Workflow, Prompt, Session, Busy, Reaction string
	Allowed                                            []string
	RequireOwnerMR                                     bool `yaml:"require_owner_mr,omitempty" json:",omitempty"`
	RequireApproval                                    bool `yaml:"require_approval"`
}
type actor struct {
	ID       int
	Username string
}
type activity struct {
	Provider, Before, Label, Field                string
	ID                                            int
	Kind, Body, Issue, URL, SHA, Decision, Status string
	Author                                        actor
	MR, Note                                      int
	Diff                                          bool
	Imported                                      bool
}
type eventRun struct {
	Source                          activity
	Rule, Prompt, Session, Reaction string
	Interrupt, RequireApproval      bool
}

func (r *route) mergeRules(s scope) {
	if s.Owner.ID != 0 {
		r.Owner = s.Owner
	}
	if s.Trusted != nil {
		r.Trusted = s.Trusted
	}
	if r.Rules == nil && len(s.Rules) > 0 {
		r.Rules = map[string]eventRule{}
	}
	for name, rule := range s.Rules {
		r.Rules[name] = rule
	}
}
func compileRule(rule eventRule) (cel.Program, error) {
	env, e := cel.NewEnv(cel.Variable("event", cel.DynType), cel.Variable("owner", cel.DynType), cel.Variable("trusted_reviewers", cel.ListType(cel.IntType)))
	if e != nil {
		return nil, e
	}
	ast, issues := env.Compile(rule.When)
	if issues.Err() != nil {
		return nil, issues.Err()
	}
	if ast.OutputType() != cel.BoolType {
		return nil, errors.New("when must return bool")
	}
	return env.Program(ast, cel.CostLimit(10000))
}
func (r *route) prepareRules() error {
	for name, v := range r.Rules {
		if v.Enabled != nil && !*v.Enabled {
			delete(r.Rules, name)
			continue
		}
		if !model.ValidID(name) || r.Owner.ID <= 0 || r.Owner.Username == "" {
			return errors.New("expected a named rule and pinned owner")
		}
		if err := r.validateEvent(v); err != nil {
			return fmt.Errorf("rule %s: %w", name, err)
		}
		if _, e := compileRule(v); e != nil {
			return fmt.Errorf("rule %s: %w", name, e)
		}
		a := v.Action
		if a.ReturnToDelivery && (a.Session != "implementer" || a.Prompt == "" || a.Busy == "interrupt" || !(normalized(v.Event) == "review.submitted" || normalized(v.Event) == "comment.created" && eventSubject(v) == "change")) {
			return fmt.Errorf("invalid review return for %s", name)
		}
		if a.RequireOwnerMR && eventSubject(v) != "change" && !strings.HasPrefix(v.Event, "change.") && !strings.HasPrefix(v.Event, "review.") {
			return fmt.Errorf("%s requires an MR event", name)
		}
		for _, flow := range a.Allowed {
			if r.Text[flow] == "" {
				return fmt.Errorf("unknown command workflow %s", flow)
			}
		}
		if a.Reaction != "" && a.Reaction != "eyes" || !slices.Contains([]string{"", "implementer", "new"}, a.Session) || !slices.Contains([]string{"", "queue", "interrupt"}, a.Busy) {
			return fmt.Errorf("invalid action for %s", name)
		}
		count := 0
		for _, s := range []string{a.Prompt, a.Command, a.Workflow} {
			if s != "" {
				count++
			}
		}
		if count > 1 || count == 0 && a.Busy != "interrupt" {
			return fmt.Errorf("expected a single action for %s", name)
		}
		if a.Command != "" {
			re, e := regexp.Compile(a.Command)
			if e != nil || re.NumSubexp() != 1 || !strings.HasPrefix(a.Command, "^") {
				return fmt.Errorf("expected anchored command with one capture for %s", name)
			}
		}
		if a.Workflow != "" && r.Text[a.Workflow] == "" {
			return fmt.Errorf("unknown workflow %s", a.Workflow)
		}
	}
	return nil
}

var mentionRE = regexp.MustCompile(`@[a-zA-Z0-9_.-]+`)

func (r route) matches(rule eventRule, a activity) (bool, error) {
	kind := normalized(a.Kind)
	subject := "issue"
	id := a.Issue
	if a.MR > 0 {
		subject = "change"
		id = fmt.Sprint(a.MR)
	}
	if normalized(rule.Event) != kind || a.Imported || eventSubject(rule) != "" && eventSubject(rule) != subject {
		return false, nil
	}
	// Run expressions only inside the locally authorized actor boundary.
	if a.Author.ID <= 0 || a.Author.ID != r.Owner.ID && !slices.Contains(r.Trusted, a.Author.ID) {
		return false, nil
	}
	return r.evaluate(rule, a, subject, id, kind)
}
func (r route) evaluate(rule eventRule, a activity, subject, id, kind string) (bool, error) {
	var mentions = []string{}
	for _, m := range mentionRE.FindAllString(a.Body, -1) {
		mentions = append(mentions, strings.TrimRight(m[1:], "."))
	}
	who := func(v actor) obj { return obj{"id": v.ID, "username": v.Username} }
	p, e := compileRule(rule)
	if e != nil {
		return false, e
	}
	result, _, e := p.Eval(obj{"event": obj{"type": kind, "provider": a.Provider, "subject": obj{"type": subject, "id": id, "status": a.Status}, "before": obj{"status": a.Before}, "after": obj{"status": a.Status}, "label": a.Label, "field": a.Field, "author": who(a.Author), "body": a.Body, "mentions": mentions, "issue": a.Issue, "mr": a.MR, "sha": a.SHA, "decision": a.Decision, "status": a.Status, "diff": a.Diff}, "owner": who(r.Owner), "trusted_reviewers": r.Trusted})
	if e != nil {
		return false, e
	}
	return result.Value() == true, nil
}

func (r route) selectAction(a activity) (*eventRun, string, error) {
	var run *eventRun
	flow := ""
	for name, rule := range r.Rules {
		ok, e := r.matches(rule, a)
		if e != nil {
			return nil, "", e
		}
		if !ok {
			continue
		}
		if run != nil {
			return nil, "", errors.New("multiple matching event rules")
		}
		act := rule.Action
		run = &eventRun{Source: a, Rule: name, Session: act.Session, Reaction: act.Reaction, Interrupt: act.Busy == "interrupt", RequireApproval: act.RequireApproval, Prompt: act.Prompt}
		flow = act.Workflow
		if act.Command != "" {
			if a.Author.ID != r.Owner.ID || a.Author.Username != r.Owner.Username {
				return nil, "", errors.New("commands require owner identity")
			}
			parts := regexp.MustCompile(act.Command).FindStringSubmatch(a.Body)
			if len(parts) != 2 {
				return nil, "", nil
			}
			cmd := strings.TrimSpace(parts[1])
			if strings.HasPrefix(cmd, "$") {
				flow = strings.TrimPrefix(strings.Fields(cmd)[0], "$")
				if !model.ValidID(flow) || !slices.Contains(act.Allowed, flow) || r.Text[flow] == "" {
					return nil, "", errors.New("command workflow unavailable or not allowed")
				}
				cmd = strings.TrimSpace(strings.TrimPrefix(cmd, "$"+flow))
			}
			run.Prompt = cmd
		}
		if flow == "" && run.Prompt == "" && !run.Interrupt {
			return nil, "", errors.New("empty event command")
		}
	}
	return run, flow, nil
}

// Only acknowledge commands from the configured account. The workflow name
// may be invalid, so match the command envelope independently of dispatch.
func (r route) commandReaction(a activity) bool {
	if a.Note <= 0 || a.Author != r.Owner || a.Imported {
		return false
	}
	for _, rule := range r.Rules {
		act := rule.Action
		if act.Command == "" || act.Reaction != "eyes" {
			continue
		}
		if ok, e := r.matches(rule, a); e == nil && ok && regexp.MustCompile(act.Command).MatchString(a.Body) {
			return true
		}
	}
	return false
}

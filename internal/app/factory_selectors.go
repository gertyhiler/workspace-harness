package app

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/google/cel-go/cel"
)

// Fields are local aliases. Provider identifiers never become CEL source.
type issueField struct {
	Optional bool
	Type     string
	Source   struct {
		FieldID string `yaml:"field_id"`
		Label   string
	}
	Values map[string]string
}
type branchPolicy struct {
	Template, Pattern string
	Parent            bool
	Sources           []string
}
type issuePolicy struct {
	Fields   map[string]issueField
	Gates    map[string]string
	Branch   *branchPolicy
	Feedback string
}

func (r *route) mergeIssuePolicy(s scope) {
	if r.Fields == nil {
		r.Fields = map[string]issueField{}
		r.Gates = map[string]string{}
	}
	for k, v := range s.Fields {
		r.Fields[k] = v
	}
	for k, v := range s.Gates {
		r.Gates[k] = v
	}
	if s.Branch != nil {
		r.Branch = s.Branch
	}
	if s.Feedback != "" {
		r.Feedback = s.Feedback
	}
}

var fieldName = regexp.MustCompile("^[a-zA-Z_][a-zA-Z0-9_]*$")

func (r route) issueEnv() (*cel.Env, error) {
	opts := []cel.EnvOption{}
	names := []string{"key", "project", "title", "state"}
	if r.Board != nil {
		names = append(names, "type")
	} else {
		names = append(names, "assignee", "status")
		for _, n := range []string{"labels", "assignees"} {
			opts = append(opts, cel.Variable("issue."+n, cel.ListType(cel.StringType)))
		}
	}
	if r.Tracker == "jira" {
		names = append(names, "type", "parent")
		opts = append(opts, cel.Variable("issue.comments", cel.ListType(cel.StringType)))
	}
	for _, name := range names {
		opts = append(opts, cel.Variable("issue."+name, cel.StringType))
	}
	for name, f := range r.Fields {
		ty := map[string]*cel.Type{"string": cel.StringType, "bool": cel.BoolType}[f.Type]
		if r.Board != nil && f.Source.Label != "" || ty == nil || !fieldName.MatchString(name) || (f.Source.Label == "") == (f.Source.FieldID == "") || f.Source.Label != "" && f.Type != "bool" || len(f.Values) > 0 && f.Type != "string" {
			return nil, fmt.Errorf("invalid issue field %s", name)
		}
		if id := f.Source.FieldID; id != "" && (r.Board == nil && (r.Tracker != "jira" || !fieldName.MatchString(id))) {
			return nil, fmt.Errorf("unsupported field_id for %s", name)
		}
		opts = append(opts, cel.Variable("issue.fields."+name, ty))
	}
	return cel.NewEnv(opts...)
}
func compileIssue(env *cel.Env, expr string) (cel.Program, error) {
	ast, issues := env.Compile(expr)
	if issues.Err() != nil {
		return nil, issues.Err()
	}
	if ast.OutputType() != cel.BoolType {
		return nil, errors.New("selector must return bool")
	}
	return env.Program(ast, cel.CostLimit(10000))
}
func (r *route) prepareSelectors() error {
	if b := r.Branch; b != nil {
		re, e := regexp.Compile(b.Pattern)
		if e != nil || re.NumSubexp() != 1 || !strings.Contains(b.Template, "{key}") || len(b.Sources) == 0 || b.Sources[0] != "branch" {
			return errors.New("branch requires {key}, pattern with one capture and branch first")
		}
		for _, s := range b.Sources {
			if s != "branch" && s != "title" && s != "description" {
				return errors.New("unknown binding source")
			}
		}
	}
	env, e := r.issueEnv()
	if e != nil {
		return e
	}
	r.programs = map[string]cel.Program{}
	add := func(expr string) error {
		p, e := compileIssue(env, expr)
		if e == nil {
			r.programs[expr] = p
		}
		return e
	}
	for name, tr := range r.Triggers {
		if e := add(tr.When); e != nil {
			return fmt.Errorf("selector %s: %w", name, e)
		}
		if (tr.Label != "") != (r.Tracker == "github" && r.Board == nil) {
			return errors.New("owner_label is required only on GitHub Issues")
		}
		if (factoryJob{Flow: tr.Workflow}).implementation() && r.Branch == nil {
			return errors.New("implementation requires branch settings")
		}
	}
	for name, expr := range r.Gates {
		if !slices.Contains([]string{"triage", "resolved", "delivery", "handoff", "paused", "activate"}, name) {
			return fmt.Errorf("unknown gate %s", name)
		}
		if e := add(expr); e != nil {
			return fmt.Errorf("gate %s: %w", name, e)
		}
	}
	if r.Tracker == "gitlab" && r.Text["triage"] != "" && (r.Gates["triage"] == "" || r.Gates["resolved"] == "") {
		return errors.New("GitLab triage requires triage and resolved gates")
	}
	if r.releaseCI() && strings.TrimSpace(r.Feedback) == "" {
		return errors.New("release checks require feedback")
	}
	if r.staged() && (r.Gates["delivery"] == "" || r.Gates["handoff"] == "" || r.Branch == nil || strings.TrimSpace(r.Feedback) == "") {
		return errors.New("staged delivery requires delivery and handoff gates, branch and feedback")
	}
	return nil
}
func (r route) facts(t ticket) (obj, error) {
	key := t.Key
	if key == "" && t.IID > 0 {
		key = fmt.Sprint(t.IID)
	}
	vars := obj{"issue.key": key, "issue.project": r.ID, "issue.state": t.State, "issue.status": t.Status, "issue.title": t.Title, "issue.type": t.Type, "issue.parent": t.Parent, "issue.labels": t.Labels, "issue.comments": t.Comments, "issue.assignee": t.Assignee, "issue.assignees": t.People}
	for k, f := range r.Fields {
		var v any
		if f.Source.Label != "" {
			v = slices.Contains(t.Labels, f.Source.Label)
		} else {
			v = t.Raw[f.Source.FieldID]
			if v == nil && f.Optional && f.Type == "string" {
				v = ""
			}
			if len(f.Values) > 0 {
				s, ok := v.(string)
				if !ok {
					return nil, fmt.Errorf("missing field %s", k)
				}
				val, ok := f.Values[s]
				if !ok {
					return nil, fmt.Errorf("unmapped field %s", k)
				}
				v = val
			}
			if fmt.Sprintf("%T", v) != f.Type {
				return nil, fmt.Errorf("missing or invalid field %s", k)
			}
		}
		vars["issue.fields."+k] = v
	}
	return vars, nil
}
func (r route) testIssue(expr string, vars obj) (bool, error) {
	p := r.programs[expr]
	if p == nil {
		env, e := r.issueEnv()
		if e != nil {
			return false, e
		}
		p, e = compileIssue(env, expr)
		if e != nil {
			return false, e
		}
	}
	result, _, e := p.Eval(vars)
	if e != nil {
		return false, e
	}
	return result.Value() == true, nil
}
func (r route) gate(t ticket, name string) bool {
	expr := r.Gates[name]
	if expr == "" {
		return false
	}
	vars, e := r.facts(t)
	if e != nil {
		return false
	}
	ok, e := r.testIssue(expr, vars)
	return e == nil && ok
}
func (r route) selectIssue(t ticket) (trigger, error) {
	var selected trigger
	if t.State == "" {
		return selected, errors.New("missing issue state")
	}
	if t.State != "opened" {
		return selected, nil
	}
	vars, e := r.facts(t)
	if e != nil {
		return selected, e
	}
	for name, tr := range r.Triggers {
		ok, e := r.testIssue(tr.When, vars)
		if e != nil {
			return trigger{}, fmt.Errorf("selector %s: %w", name, e)
		}
		if !ok {
			continue
		}
		if selected.Workflow != "" {
			return trigger{}, errors.New("ambiguous issue selection")
		}
		selected = tr
	}
	gate := ""
	if (factoryJob{Flow: selected.Workflow}).implementation() {
		gate = "delivery"
	} else if selected.Workflow == "triage" {
		gate = "triage"
	}
	if expr := r.Gates[gate]; gate != "" && expr != "" {
		ok, e := r.testIssue(expr, vars)
		if e != nil || !ok {
			return trigger{}, e
		}
	}
	return selected, nil
}
func (r route) eligible(t ticket) string {
	tr, e := r.selectIssue(t)
	if e != nil || t.State == "ineligible" {
		return ""
	}
	return tr.Workflow
}
func (r route) collect(m map[string]string, t ticket) error {
	if t.Key == "" {
		return errors.New("missing issue key")
	}
	tr, e := r.selectIssue(t)
	if e != nil {
		return fmt.Errorf("%s: %w", t.Key, e)
	}
	if len(r.compare) > 0 && t.State == "opened" {
		vars, e := r.facts(t)
		if e != nil {
			return e
		}
		var previous string
		for name, p := range r.compare {
			value, _, e := p.Eval(vars)
			if e != nil {
				return e
			}
			if value.Value() == true {
				if previous != "" {
					return errors.New("ambiguous comparison")
				}
				previous = name
			}
		}
		if previous != tr.Workflow {
			return fmt.Errorf("%s: comparison selected %q, candidate selected %q", t.Key, previous, tr.Workflow)
		}
	}
	if t.State == "ineligible" {
		delete(m, t.Key)
		return nil
	}
	if tr.Workflow != "" {
		m[t.Key] = tr.Workflow
	} else {
		delete(m, t.Key)
	}
	return nil
}

package app

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gertyhiler/workspace-harness/internal/model"
	"github.com/google/cel-go/cel"
)

// Kinds describe capabilities and evidence. Only the workspace names steps
// and chooses which of them, if any, consumes a verified result.
type processStep struct {
	Kind, Guard, Template                                   string
	Publish                                                 bool
	Requires                                                []string
	Environment, Ref, Recipient, Mention, Account, Scenario string
}
type stepInputs struct{ Environment string }
type processTransition struct {
	rule    eventRule
	program cel.Program
}
type pipelineRef struct {
	ID  int    `json:"id"`
	SHA string `json:"sha"`
	Ref string `json:"ref"`
}
type stepResult struct {
	Result   string       `json:"result"`
	MR       int          `json:"mr,omitempty"`
	SHA      string       `json:"sha,omitempty"`
	Fixable  bool         `json:"fixable,omitempty"`
	Pipeline *pipelineRef `json:"deploy_pipeline,omitempty"`
	Comment  int          `json:"comment,omitempty"`
}
type processEvent struct {
	Kind, Workflow, Result, Wait, Status, Details string
	Output                                        stepResult
}
type waitRecord struct {
	Name, Ref string
	Deadline  int64
}
type stepProof struct {
	Name, Thread, Turn, Body, Marker string
	Note                             int
}
type transitionRecord struct {
	Step, Result, Rule, Thread, Turn, Source, Target, Pipeline, Deployment string
	Attempt, Note                                                          int
}
type processRun struct {
	ID, Step, Writer, Session, Intent, Details string
	Counts                                     map[string]int
	Candidate                                  ciSnapshot
	Deploy                                     *pipelineRef
	Environment, DeployState                   string
	Wait                                       *waitRecord
	Proofs                                     []stepProof
	History                                    []transitionRecord
	Pending                                    stepResult
	Notified                                   bool
	LastNote                                   int
	Manual, Publishing, Returning              bool
}

func (r route) author(name string) bool { return r.Steps[name].Kind == "author" }
func (r route) intake(name string) bool { return r.Steps[name].Kind == "intake" }
func (j factoryJob) step() string {
	if j.Run != nil {
		return j.Run.Step
	}
	return j.Flow
}
func (j factoryJob) turnPolicy(r route) policy {
	if j.step() == j.Flow {
		return j.executionPolicy(r.Flows[j.Flow])
	}
	return r.Flows[j.step()]
}
func internalEvent(name string) bool { return name == "workflow.completed" || name == "ci.completed" }
func (r *route) prepareProcess() error {
	env, e := cel.NewEnv(cel.Variable("event.workflow", cel.StringType), cel.Variable("event.result", cel.StringType), cel.Variable("event.wait", cel.StringType), cel.Variable("event.status", cel.StringType), cel.Variable("event.output.fixable", cel.BoolType), cel.Variable("event.manual", cel.BoolType), cel.Variable("event.attempt", cel.IntType))
	if e != nil {
		return e
	}
	r.transitions = map[string]processTransition{}
	for name, step := range r.Steps {
		if !model.ValidID(name) || r.Text[name] == "" {
			return fmt.Errorf("unknown step workflow %s", name)
		}
		if step.Template != "" && (step.Kind != "verdict" || r.Text[step.Template] == "") {
			return errors.New("invalid verdict template")
		}
		switch step.Kind {
		case "author":
			if r.Branch == nil || !r.supportsImplementation() {
				return errors.New("author needs a branch and change source")
			}
		case "intake":
			if r.Tracker != "gitlab" || r.Gates["triage"] == "" || r.Gates["resolved"] == "" {
				return errors.New("intake requires issue comment and outcome gates")
			}
		case "verdict":
			if r.codeProvider() == "gitlab" && !step.Publish {
				return errors.New("GitLab verdict requires publication")
			}
			if r.codeProvider() == "github" && r.Flows[name].Sandbox != "read-only" {
				return errors.New("GitHub verdict requires read-only sandbox")
			}
		case "handoff":
			if r.Tracker != "gitlab" || r.Reviewer == "" || r.Gates["handoff"] == "" || len(step.Requires) == 0 {
				return errors.New("handoff requires reviewer, gate and verified verdict")
			}
		case "deploy", "notify":
			if r.Tracker != "jira" || r.codeProvider() != "gitlab" || step.Guard == "" || len(step.Requires) == 0 || step.Environment == "" || step.Ref == "" || step.Ref == r.Target {
				return errors.New("deployment requires a guarded environment, dedicated ref and proof")
			}
			if step.Kind == "notify" && (step.Recipient == "" || step.Account == "" || step.Scenario == "" || step.Mention == "" || r.Gates["handoff"] == "") {
				return errors.New("notification requires recipient, mention and readback gate")
			}
		case "report", "card":
		default:
			return fmt.Errorf("unsupported step kind %s", step.Kind)
		}
		if step.Guard != "" {
			env, e := r.issueEnv()
			if e != nil {
				return e
			}
			p, e := compileIssue(env, step.Guard)
			if e != nil {
				return e
			}
			r.programs[step.Guard] = p
		}
		if step.Publish && (step.Kind != "verdict" || r.codeProvider() != "gitlab" || r.Owner.ID <= 0 || r.Owner.Username == "" || r.Feedback == "") {
			return errors.New("publication requires a GitLab verdict, pinned owner and feedback marker")
		}
		for _, prior := range step.Requires {
			if prior == name || r.Steps[prior].Kind != "verdict" {
				return fmt.Errorf("%s requires an unknown or invalid verdict", name)
			}
		}
	}
	for name, v := range r.Rules {
		if !internalEvent(v.Event) {
			continue
		}
		delete(r.Rules, name)
		if r.Transitions == nil {
			r.Transitions = map[string]eventRule{}
		}
		r.Transitions[name] = v
		if v.Enabled != nil && !*v.Enabled {
			continue
		}
		a := v.Action
		if !model.ValidID(name) || v.Subject != "" || a.Command != "" || a.Prompt != "" || a.Reaction != "" || a.Busy != "" || a.ReturnToDelivery || a.RequireApproval || a.RequireOwnerMR || len(a.Allowed) > 0 {
			return fmt.Errorf("invalid transition %s", name)
		}
		choices := 0
		for _, b := range []bool{a.Workflow != "", a.Wait != "", a.Complete, a.Stop != ""} {
			if b {
				choices++
			}
		}
		if choices != 1 {
			return fmt.Errorf("%s requires one transition action", name)
		}
		if a.Wait != "" {
			d, e := time.ParseDuration(a.Timeout)
			if a.Wait != "ci" || v.Event != "workflow.completed" || !slices.Contains([]string{"event.output.mr_pipeline", "event.output.deploy_pipeline"}, a.Ref) || e != nil || d < time.Second || d > 7*24*time.Hour || !slices.ContainsFunc(r.Sources, func(s source) bool { return s.Provider == r.codeProvider() && slices.Contains(s.Resources, "ci") }) {
				return fmt.Errorf("invalid CI wait %s", name)
			}
		} else if a.Ref != "" || a.Timeout != "" {
			return errors.New("ref and timeout require wait")
		}
		if a.Workflow != "" {
			step, ok := r.Steps[a.Workflow]
			if !ok || step.Kind == "intake" || step.Kind == "card" || !slices.Contains([]string{"", "implementer", "new"}, a.Session) || (step.Kind == "author") != (a.Session == "implementer") {
				return fmt.Errorf("invalid workflow or session for %s", name)
			}
			if step.Kind == "deploy" && a.Inputs.Environment != step.Environment || step.Kind != "deploy" && a.Inputs.Environment != "" {
				return errors.New("environment differs from allowed deployment")
			}
		} else if a.Session != "" || a.Inputs.Environment != "" {
			return errors.New("session or inputs without workflow")
		}
		p, e := compileIssue(env, v.When)
		if e != nil {
			return fmt.Errorf("transition %s: %w", name, e)
		}
		r.transitions[name] = processTransition{v, p}
	}
	for _, v := range r.Rules {
		a := v.Action
		if a.Ref != "" || a.Wait != "" || a.Stop != "" || a.Complete || a.Timeout != "" || a.Inputs.Environment != "" {
			return errors.New("process actions require internal events")
		}
	}
	for _, tr := range r.Triggers {
		switch r.Steps[tr.Workflow].Kind {
		case "", "author", "intake", "card":
		default:
			return errors.New("selector cannot start a protected step")
		}
	}
	return nil
}
func (r route) next(run *processRun, ev processEvent) (string, ruleAction, error) {
	var name string
	var selected ruleAction
	vars := obj{"event.workflow": ev.Workflow, "event.result": ev.Result, "event.output.fixable": ev.Output.Fixable, "event.status": ev.Status, "event.wait": ev.Wait, "event.manual": run.Manual, "event.attempt": run.Counts[run.Step]}
	for k, t := range r.transitions {
		if t.rule.Event != ev.Kind {
			continue
		}
		v, _, e := t.program.Eval(vars)
		if e != nil {
			return "", ruleAction{}, e
		}
		if v.Value() != true {
			continue
		}
		if name != "" {
			return "", ruleAction{}, fmt.Errorf("ambiguous transitions %s and %s", name, k)
		}
		name, selected = k, t.rule.Action
	}
	if name == "" {
		return "", ruleAction{}, errors.New("no matching transition")
	}
	return name, selected, nil
}
func (j *factoryJob) block(reason string) {
	j.state("waiting_input", reason+"; inspect evidence and policy before retry")
	j.Due = 0
}
func (j *factoryJob) advance(r route, ev processEvent, now int64) {
	p := j.Run
	name, a, e := r.next(p, ev)
	result := ev.Result
	if ev.Kind == "ci.completed" {
		result = ev.Status
	}
	trace := transitionRecord{Step: p.Step, Attempt: p.Counts[p.Step], Rule: name, Result: result, Thread: j.Thread, Turn: p.Intent, Source: p.Candidate.Source, Target: p.Candidate.Target, Pipeline: p.Candidate.Pipeline}
	trace.Note = p.LastNote
	p.LastNote = 0
	if p.Deploy != nil {
		trace.Deployment = ticketData(p.Deploy)
	}
	p.History = append(p.History, trace)
	p.Details = ev.Details
	p.Wait = nil
	p.Intent = ""
	j.Due = 0
	if ev.Kind == "ci.completed" && (result == "timeout" || result == "canceled") {
		j.block(result + ": " + ev.Wait)
		return
	}
	if e != nil {
		j.block(result + ": " + e.Error())
		return
	}
	if a.Stop != "" {
		j.block(result + ": " + a.Stop)
		return
	}
	if result == "BLOCKED" || ev.Result == "NO-GO" && !ev.Output.Fixable {
		j.block(result + ": decision required")
		return
	}
	if a.Complete {
		if p.DeployState == "failed" {
			j.block("diagnosis recorded after deployment failure")
			return
		}
		if ev.Result == "NO-GO" || ev.Kind == "ci.completed" && ev.Status != "success" {
			j.block("cannot complete a failed step")
			return
		}
		j.state("completed", "verified "+name)
		return
	}
	if a.Wait != "" {
		if ev.Result == "PUSHED" && a.Ref == "event.output.mr_pipeline" || ev.Result == "STARTED" && a.Ref == "event.output.deploy_pipeline" && p.Deploy != nil {
			d, _ := time.ParseDuration(a.Timeout)
			p.Wait = &waitRecord{name, a.Ref, now + int64(d.Seconds())}
			j.state("waiting_external", "waiting for "+name)
			return
		}
		j.block("result has no matching pipeline")
		return
	}
	step := r.Steps[a.Workflow]
	if result == "NO-GO" && step.Kind != "author" || result == "failed" && step.Kind != "author" && step.Kind != "report" {
		j.block("invalid failure transition")
		return
	}
	if (step.Kind == "deploy" || step.Kind == "notify" || step.Kind == "handoff") && p.Counts[a.Workflow] > 0 {
		j.block("effect already attempted")
		return
	}
	if p.Manual && step.Kind != "verdict" && step.Kind != "report" {
		j.block("manual assessment cannot grant delivery authority")
		return
	}
	if p.Counts[a.Workflow] >= r.Flows[a.Workflow].Attempts || len(p.History) >= 256 {
		j.block("attempt limit for " + a.Workflow)
		return
	}
	if step.Kind == "report" && p.Deploy != nil && p.DeployState == "failed" && r.Flows[a.Workflow].Sandbox != "read-only" {
		j.block("diagnosis requires read-only workflow")
		return
	}
	if step.Kind == "author" {
		if p.Writer == "" || a.Workflow != j.Flow || p.Deploy != nil {
			j.block("original writer unavailable or deployment started")
			return
		}
		j.Thread = p.Writer
	} else {
		j.Thread = ""
	}
	p.Session = a.Session
	p.Step = a.Workflow
	j.Tokens = 0
	j.Seconds = 0
	j.Failures = 0
	j.state("queued", "transition "+name+" to "+a.Workflow)
}
func (j factoryJob) afterNotification(r route, t ticket) bool {
	return j.Run != nil && j.Run.Notified && r.Steps[j.step()].Kind == "report" && r.Flows[j.step()].Sandbox == "read-only" && r.gate(t, "handoff")
}
func (r route) guard(step processStep, t ticket) bool {
	if strings.TrimSpace(step.Guard) == "" {
		return true
	}
	vars, e := r.facts(t)
	if e != nil {
		return false
	}
	ok, e := r.testIssue(step.Guard, vars)
	return e == nil && ok
}

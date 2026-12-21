package app

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

type selection struct {
	Model, Effort string
	CandidateMR   int
	CandidateSHA  string
}

func parseSelection(cmd string, opts map[string]string) (selection, error) {
	var s selection
	for _, key := range []string{"--model", "--effort", "--sha", "--mr"} {
		if v, ok := opts[key]; ok && !(cmd == "explain" && key == "--mr") && (cmd != "enqueue" || v == "") {
			return s, fmt.Errorf("%s requires enqueue and a value", key)
		}
	}
	if cmd != "enqueue" {
		return s, nil
	}
	s.Model = opts["--model"]
	s.Effort = opts["--effort"]
	if err := validateChoice(s.Model, s.Effort); err != nil {
		return s, err
	}
	if opts["--sha"] != "" || opts["--mr"] != "" {
		n, err := strconv.Atoi(opts["--mr"])
		if err != nil || n <= 0 || !regexp.MustCompile("^[0-9a-fA-F]{40}$").MatchString(opts["--sha"]) {
			return s, errors.New("supply --mr IID and --sha FULL_COMMIT together")
		}
		s.CandidateMR = n
		s.CandidateSHA = strings.ToLower(opts["--sha"])
	}
	return s, nil
}

func validateChoice(model, effort string) error {
	if model != "" && !regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9._:/-]{0,127}$").MatchString(model) {
		return errors.New("invalid model ID")
	}
	switch effort {
	case "", "none", "minimal", "low", "medium", "high", "xhigh", "max", "ultra", "persistent":
		return nil
	default:
		return errors.New("invalid reasoning effort")
	}
}

func (j *factoryJob) selectPolicy(p policy) {
	if j.Model == "" {
		j.Model = p.Model
	}
	if j.Effort == "" {
		j.Effort = p.Effort
	}
}

func (j factoryJob) executionPolicy(p policy) policy {
	p.apply(policy{Model: j.Model, Effort: j.Effort})
	return p
}

func (j factoryJob) settings() string {
	model, effort := j.Model, j.Effort
	if model == "" {
		model = "default"
	}
	if effort == "" {
		effort = "default"
	}
	return fmt.Sprintf("model=%s effort=%s", model, effort)
}

func (j factoryJob) implementation() bool { return j.Flow == "delivery" || j.Flow == "implement" }

func (j factoryJob) checkCandidate(r route, t ticket, m mergeRequest) error {
	if m.IID != j.CandidateMR || m.SHA != j.CandidateSHA || m.State != "opened" || m.Target != r.Target || m.Project == 0 || m.Project != m.Destination || m.Source == "" || m.Source == m.Target {
		return errors.New("candidate MR identity, target, state or SHA changed")
	}
	key, err := r.issueFor(m)
	if err != nil || key != j.Issue && key != t.Parent {
		return errors.New("candidate MR issue mismatch")
	}
	return nil
}

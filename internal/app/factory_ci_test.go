package app

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCIGithubChecks(t *testing.T) {
	for state, want := range map[string]string{"FAILURE": "failed", "CANCELLED": "cancelled or unsupported check", "SUCCESS": "green"} {
		var p githubPR
		if json.Unmarshal([]byte(`{"mergeable":"MERGEABLE","statusCheckRollup":[{"status":"COMPLETED","conclusion":"`+state+`","detailsUrl":"https://example.org/run/4/job/5"}]}`), &p) != nil {
			t.Fatal()
		}
		s := p.snapshot()
		if s.Result != want || !strings.Contains(s.Pipeline, "job/5") {
			t.Fatal(s)
		}
	}
}

package app

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Read the high-water mark before dispatch. System events and earlier
// discussions cannot stand in for a new triage report.
func (r route) latestNote(ctx context.Context, id string) (int, error) {
	var me struct{ ID int }
	if e := provider(ctx, r.Repo, &me, "glab", "api", "--hostname", r.Host, "user"); e != nil {
		return 0, e
	}
	if me.ID <= 0 {
		return 0, fmt.Errorf("missing GitLab user identity")
	}
	var notes []struct {
		Author struct{ ID int }
		ID     int
		System bool
		Body   string
	}
	if e := r.api(ctx, "/issues/"+id+"/notes?sort=desc&order_by=created_at&per_page=100", &notes); e != nil {
		return 0, e
	}
	latest := 0
	for _, n := range notes {
		if n.Author.ID == me.ID && !n.System && strings.TrimSpace(n.Body) != "" {
			latest = max(latest, n.ID)
		}
	}
	return latest, nil
}

func (q queue) follow(ctx context.Context, r route, j *factoryJob) {
	j.Due = time.Now().Unix() + 20
	defer func() { q.save(*j) }()
	t, e := r.ticket(ctx, j.Issue)
	if e != nil {
		j.Reason = e.Error()
		return
	}
	label := ""
	for _, s := range []string{"ready-for-agent", "ready-for-human", "needs-info", "wontfix"} {
		if singleLabel(t, s) {
			label = s
		}
	}
	if label == "" || (label == "wontfix") != (t.State == "closed") {
		j.Reason = "awaiting triage outcome in GitLab"
		return
	}
	id, e := r.latestNote(ctx, j.Issue)
	if e != nil {
		j.Reason = e.Error()
		return
	}
	if id <= j.BeforeNote {
		j.Reason = "awaiting new triage comment"
		return
	}
	if flow := r.eligible(t); label == "ready-for-agent" && (flow == "implement" || flow == "delivery") {
		if _, e = q.enqueue(r, j.Issue, flow, true); e != nil {
			j.Reason = e.Error()
			return
		}
	}
	j.NoteID = id
	j.Evidence = fmt.Sprintf("GitLab #%s note %d · %s", j.Issue, id, label)
	j.DecisionTurn = ""
	j.state("completed", "verified comment and label")
}
func singleLabel(t ticket, want string) bool {
	for _, s := range []string{"needs-triage", "ready-for-agent", "ready-for-human", "needs-info", "wontfix"} {
		if slices.Contains(t.Labels, s) != (s == want) {
			return false
		}
	}
	return true
}

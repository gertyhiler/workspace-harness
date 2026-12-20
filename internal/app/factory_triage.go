package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"
)

type note struct {
	ID     int
	Body   string
	System bool
}

func (r route) contextFor(ctx context.Context, t *ticket) error {
	path := "/issues/" + strconv.Itoa(t.IID)
	var notes []note
	if err := r.api(ctx, path+"/notes?per_page=100&sort=asc", &notes); err != nil {
		return err
	}
	if len(notes) >= 100 || t.Updated == "" {
		return errors.New("incomplete tracker context")
	}
	var b strings.Builder
	fmt.Fprintf(&b, "GitLab #%d %s (%s)\n%s", t.IID, t.Title, strings.Join(t.Labels, ", "), t.Description)
	for _, n := range notes {
		if !n.System {
			fmt.Fprintf(&b, "\nComment %d\n%s", n.ID, n.Body)
		}
	}
	if b.Len() > 75000 {
		return errors.New("tracker context too large")
	}
	t.Context = b.String()
	return nil
}

func needsApproval(p policy) bool { return p.RequireApproval == nil || *p.RequireApproval }

func draftInstructions(p policy) string {
	s := `
Factory alone publishes the approved comment and label. Never write to GitLab or edit files yourself. Do not start implementation. Discuss unresolved decisions with the operator. For a complete proposal, start the message with exactly one standalone heading "## ready-for-agent", "## needs-info" or "## ready-for-human". Then write the proposed tracker comment, including the required AI disclosure. End the comment with a standalone horizontal rule --- and put private instructions to the operator below it. Do not include private content or GitLab quick actions in the comment. When questions need discussion without publication, omit the heading. After approval acknowledge briefly, do not call tools.`
	if needsApproval(p) {
		return s + " Below the rule ask the operator to reply with the single word «подтверждаю» to publish. Mention that ready-for-agent starts implementation automatically. For revisions return a full new proposal."
	}
	return s + " A formatted proposal will be published automatically."
}

func proposal(text string) (string, string) {
	h, rest, ok := strings.Cut(strings.TrimSpace(text), "\n")
	label := strings.TrimPrefix(h, "## ")
	if !ok || h != "## "+label || !slices.Contains([]string{"ready-for-agent", "needs-info", "ready-for-human"}, label) {
		return "", ""
	}
	body, _, ok := strings.Cut(rest, "\n---\n")
	body = strings.TrimSpace(body)
	if !ok || body == "" || len(body) > 32000 {
		return "", ""
	}
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "/") {
			return "", ""
		}
	}
	return label, body
}

// Only a standalone operator message in the immediately following turn can
// approve the displayed draft. Neither quoted tracker data nor tools count.
func approved(t codexTurn) bool {
	var texts []string
	for _, item := range t.Items {
		if item.Type != "userMessage" {
			continue
		}
		if len(item.Content) != 1 || item.Content[0].Type != "text" {
			return false
		}
		texts = append(texts, strings.TrimSpace(item.Content[0].Text))
	}
	return t.Status == "completed" && len(texts) == 1 && strings.EqualFold(texts[0], "подтверждаю")
}
func decision(turns []codexTurn, start string, p policy) (string, string) {
	if len(turns) == 0 {
		return "", ""
	}
	i := len(turns) - 1
	if needsApproval(p) {
		if i == 0 || !approved(turns[i]) {
			return "", ""
		}
		i--
	}
	if !slices.ContainsFunc(turns[:i+1], func(t codexTurn) bool { return t.ID == start }) {
		return "", ""
	}
	return proposal(report(turns[i]))
}

func (q queue) follow(ctx context.Context, r route, j *factoryJob) {
	j.Due = time.Now().Unix() + 6
	defer func() { q.save(*j) }()
	if j.Draft == "" {
		c, e := connectCodex(ctx)
		if e != nil {
			j.Reason = e.Error()
			return
		}
		defer c.Close()
		t, e := c.read(j.Thread, true)
		if e != nil || len(t.Turns) == 0 {
			j.Reason = "cannot read triage thread"
			return
		}
		if t.Status.Type == "active" {
			j.Reason = "discussion in codex agents"
			return
		}
		j.Label, j.Draft = decision(t.Turns, j.DecisionTurn, r.Flows[j.Flow])
		if j.Draft == "" {
			j.Reason = "review triage in codex agents"
			if text := report(t.Turns[len(t.Turns)-1]); text != "" {
				j.Evidence = text
			}
			return
		}
		j.state("waiting_input", "checking approved proposal")
		q.save(*j)
	}
	if err := q.publish(ctx, r, j); err != nil {
		j.Reason = err.Error()
		j.Due = time.Now().Unix() + 60
		return
	}
	j.Evidence = fmt.Sprintf("GitLab #%s note %d · %s", j.Issue, j.NoteID, j.Label)
	j.state("completed", "verified comment and label")
	j.DecisionTurn = ""
	if j.Label == "ready-for-agent" {
		if _, e := q.enqueue(r, j.Issue, "delivery", true); e != nil {
			j.state("waiting_input", e.Error())
		}
	}
}

func (r route) writeIssue(ctx context.Context, method, path string, data obj, out any) error {
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	body, e := json.Marshal(data)
	if e != nil {
		return e
	}
	c := exec.CommandContext(ctx, "glab", "api", "--hostname", r.Host, "projects/"+url.PathEscape(r.Repository)+path, "--method", method, "--header", "Content-Type: application/json", "--input", "-")
	c.Dir = r.Repo
	c.Stdin = bytes.NewReader(body)
	b, e := c.Output()
	if e != nil || json.Unmarshal(b, out) != nil {
		return errors.New("uncertain GitLab write, checking tracker")
	}
	return nil
}

func (q queue) publish(ctx context.Context, r route, j *factoryJob) error {
	t, e := r.ticket(ctx, j.Issue)
	if e != nil {
		return e
	}
	path := "/issues/" + j.Issue
	if t.State != "opened" {
		return errors.New("issue closed")
	}
	if !j.Posting {
		if t.Updated != j.Snapshot || !singleLabel(t, "needs-triage") {
			return errors.New("issue changed, inspect and resume triage")
		}
		j.Posting = true
		q.save(*j)
		var n note
		if e = r.writeIssue(ctx, "POST", path+"/notes", obj{"body": j.Draft}, &n); e != nil {
			return e
		}
		j.NoteID = n.ID
		q.save(*j)
	}
	if j.NoteID <= 0 {
		return errors.New("unconfirmed comment, inspect GitLab before resume")
	}
	var n note
	if e = r.api(ctx, path+"/notes/"+strconv.Itoa(j.NoteID), &n); e != nil {
		return e
	}
	if n.ID != j.NoteID || strings.TrimSpace(n.Body) != j.Draft || n.System {
		return errors.New("comment mismatch")
	}
	t, e = r.ticket(ctx, j.Issue)
	if e != nil {
		return e
	}
	if t.State == "opened" && singleLabel(t, "needs-triage") {
		var updated ticket
		if e = r.writeIssue(ctx, "PUT", path, obj{"add_labels": j.Label, "remove_labels": "needs-triage"}, &updated); e != nil {
			return e
		}
		t, e = r.ticket(ctx, j.Issue)
		if e != nil {
			return e
		}
	}
	if t.State != "opened" || !singleLabel(t, j.Label) {
		return errors.New("triage status mismatch")
	}
	return nil
}
func singleLabel(t ticket, want string) bool {
	for _, s := range []string{"needs-triage", "ready-for-agent", "ready-for-human", "needs-info", "wontfix"} {
		if slices.Contains(t.Labels, s) != (s == want) {
			return false
		}
	}
	return true
}

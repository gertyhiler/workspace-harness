package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"strconv"
)

type githubIssue struct {
	Number             int
	State, Title, Body string
	User               struct{ ID int }
	Labels             []struct{ Name string }
	PR                 json.RawMessage `json:"pull_request"`
}
type githubEvent struct {
	Event string
	Label struct{ Name string }
	Actor struct{ ID int }
}

func (r route) githubRead(ctx context.Context, path string, dst any) error {
	if r.Host != "github.com" || r.RepositoryID <= 0 || r.Owner.ID <= 0 {
		return errors.New("untrusted GitHub route")
	}
	read := func(s string, target any) error {
		return provider(ctx, r.Repo, target, "gh", "api", "--hostname", r.Host, "repos/"+r.Repository+s)
	}
	var meta struct {
		Private bool
		ID      int
	}
	if err := read("", &meta); err != nil {
		return err
	}
	if !meta.Private || meta.ID != r.RepositoryID {
		return errors.New("unexpected repository")
	}
	return read(path, dst)
}
func (r route) trustedLabel(events []githubEvent, label string) bool {
	if len(events) >= 100 {
		return false
	}
	for i := len(events) - 1; i >= 0; i-- {
		e := events[i]
		if e.Label.Name == label && (e.Event == "labeled" || e.Event == "unlabeled") {
			return e.Event == "labeled" && e.Actor.ID == r.Owner.ID
		}
	}
	return false
}
func (r route) githubTicket(ctx context.Context, x githubIssue) (ticket, error) {
	t := ticket{Key: strconv.Itoa(x.Number), IID: x.Number, Title: x.Title, State: "closed"}
	if x.Number < 1 || x.State != "open" || x.PR != nil {
		return t, nil
	}
	if x.User.ID != r.Owner.ID || len(x.Body) > 12000 {
		t.State = "ineligible"
		return t, nil
	}
	for _, l := range x.Labels {
		t.Labels = append(t.Labels, l.Name)
	}
	t.State = "opened"
	if r.eligible(t) == "" {
		t.State = "ineligible"
		return t, nil
	}
	var events []githubEvent
	if err := r.githubRead(ctx, "/issues/"+t.Key+"/events?per_page=100", &events); err != nil {
		return ticket{}, err
	}
	t.Status = x.Title + "\n" + x.Body
	allowed := false
	for _, tr := range r.Triggers {
		if slices.Contains(t.Labels, tr.Label) && tr.Workflow == r.eligible(t) && r.trustedLabel(events, tr.Label) {
			allowed = true
		}
	}
	if !allowed {
		t.Status = ""
		t.State = "ineligible"
	}
	return t, nil
}

func (r route) githubScan(ctx context.Context) (map[string]string, error) {
	m := map[string]string{}
	for _, tr := range r.Triggers {
		var issues []githubIssue
		if err := r.githubRead(ctx, "/issues?state=open&per_page=100&labels="+url.QueryEscape(tr.Label), &issues); err != nil {
			return nil, err
		}
		if len(issues) >= 100 {
			return nil, errors.New("incomplete issue listing")
		}
		for _, x := range issues {
			t, err := r.githubTicket(ctx, x)
			if err != nil {
				return nil, err
			}
			if f := r.eligible(t); f != "" {
				m[t.Key] = f
			}
		}
	}
	return m, nil
}

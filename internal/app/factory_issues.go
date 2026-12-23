package app

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
)

type githubIssue struct {
	Number             int
	State, Title, Body string
	Assignees          []struct{ Login string }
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
	if x.Number < 1 || x.PR != nil || x.Labels == nil || x.User.ID <= 0 {
		return ticket{}, errors.New("incomplete GitHub issue")
	}
	if x.User.ID != r.Owner.ID || len(x.Body) > 12000 {
		t.State = "ineligible"
		return t, nil
	}
	for _, l := range x.Labels {
		t.Labels = append(t.Labels, l.Name)
	}
	if x.State == "open" {
		t.State = "opened"
	} else if x.State != "closed" {
		return ticket{}, errors.New("missing issue state")
	}
	for _, p := range x.Assignees {
		t.People = append(t.People, p.Login)
	}
	if len(t.People) > 0 {
		t.Assignee = t.People[0]
	}
	t.Status = t.State
	tr, e := r.selectIssue(t)
	if e != nil {
		return ticket{}, e
	}
	if tr.Workflow == "" {
		if r.compare == nil {
			t.State = "ineligible"
		}
		return t, nil
	}
	var events []githubEvent
	if err := r.githubRead(ctx, "/issues/"+t.Key+"/events?per_page=100", &events); err != nil {
		return ticket{}, err
	}
	if events == nil || len(events) >= 100 {
		return ticket{}, errors.New("incomplete label history")
	}
	t.Body = x.Title + "\n" + x.Body
	allowed := slices.Contains(t.Labels, tr.Label) && r.trustedLabel(events, tr.Label)
	if !allowed {
		t.Body = ""
		t.State = "ineligible"
	}
	return t, nil
}

func (r route) githubScan(ctx context.Context) (map[string]string, error) {
	m := r.issueSnapshot()
	seen := map[int]bool{}
	for page := 1; page <= 50; page++ {
		var issues []githubIssue
		if e := r.githubRead(ctx, "/issues?state=all&sort=updated&direction=asc&per_page=100&page="+strconv.Itoa(page)+r.deltaParam("since"), &issues); e != nil {
			return nil, e
		}
		if issues == nil {
			return nil, errors.New("missing GitHub issues")
		}
		for _, x := range issues {
			if x.Number < 1 || seen[x.Number] {
				return nil, errors.New("unstable GitHub listing")
			}
			seen[x.Number] = true
			if x.PR != nil {
				continue
			}
			t, e := r.githubTicket(ctx, x)
			if e != nil {
				return nil, e
			}
			if e = r.collect(m, t); e != nil {
				return nil, e
			}
		}
		if len(issues) < 100 {
			return m, nil
		}
	}
	return nil, errors.New("incomplete issue listing")
}

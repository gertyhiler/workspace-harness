package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"sort"
	"strconv"
	"strings"
)

type ghUser struct {
	ID    int
	Login string
}

func (u ghUser) actor() actor { return actor{u.ID, u.Login} }
func (r route) ghAPI(ctx context.Context, path string, dst any) error {
	if r.Host != "github.com" || r.checkOrigin() != nil {
		return errors.New("invalid GitHub source")
	}
	return provider(ctx, r.Repo, dst, "gh", "api", "--hostname", r.Host, "repos/"+r.Repository+path)
}
func (r route) githubIdentity(ctx context.Context) error {
	var user ghUser
	if err := provider(ctx, r.Repo, &user, "gh", "api", "--hostname", r.Host, "user"); err != nil {
		return err
	}
	if user.actor() != r.Owner || user.ID <= 0 {
		return errors.New("GitHub account changed")
	}
	return nil
}
func (r route) githubNote(ctx context.Context, a activity) error {
	var note struct {
		ID       int
		Body     string
		User     ghUser
		IssueURL string `json:"issue_url"`
	}
	if e := r.ghAPI(ctx, fmt.Sprintf("/issues/comments/%d", a.Note), &note); e != nil {
		return e
	}
	id := a.Issue
	if a.MR > 0 {
		id = strconv.Itoa(a.MR)
	}
	if note.ID != a.Note || note.Body != a.Body || note.User.actor() != a.Author || note.IssueURL != "https://api.github.com/repos/"+r.Repository+"/issues/"+id {
		return reject("GitHub comment changed")
	}
	return nil
}
func (r route) githubReaction(ctx context.Context, a activity, emoji string) error {
	if emoji == "x" {
		emoji = "-1"
	}
	if err := r.githubNote(ctx, a); err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "gh", "api", "--hostname", r.Host, "--method", "POST", fmt.Sprintf("repos/%s/issues/comments/%d/reactions", r.Repository, a.Note), "-f", "content="+emoji)
	cmd.Dir = r.Repo
	return cmd.Run()
}
func (r route) githubChange(ctx context.Context, n int) (mergeRequest, error) {
	var p struct {
		Number                      int
		State, Title, Body, HTMLURL string
		Merged, Draft               bool
		User                        ghUser
		Base, Head                  struct {
			Ref, SHA string
			Repo     struct {
				ID   int
				Name string `json:"full_name"`
			}
		}
	}
	if e := r.ghAPI(ctx, fmt.Sprintf("/pulls/%d", n), &p); e != nil {
		return mergeRequest{}, e
	}
	if n <= 0 || p.Number != n || p.Base.Repo.Name != r.Repository || p.Head.Repo.Name != r.Repository || p.Base.Repo.ID <= 0 || p.Base.Repo.ID != p.Head.Repo.ID {
		return mergeRequest{}, reject("unverified pull request")
	}
	state := p.State
	if state == "open" {
		state = "opened"
	} else if p.Merged {
		state = "merged"
	}
	m := mergeRequest{IID: n, Author: p.User.actor(), State: state, Title: p.Title, Description: p.Body, URL: fmt.Sprintf("https://github.com/%s/pull/%d", r.Repository, n), Project: p.Head.Repo.ID, Destination: p.Base.Repo.ID, SHA: p.Head.SHA, Target: p.Base.Ref, Source: p.Head.Ref, Draft: p.Draft}
	return m, nil
}

type ghFeedItem struct {
	ID, Type string
	Repo     struct{ Name string }
	Payload  struct {
		Action string
		Number int
		Issue  struct {
			Number int
			State  string
			PR     json.RawMessage `json:"pull_request"`
		}
		Comment struct {
			ID   int
			Body string
			User ghUser
		}
		Label  struct{ Name string }
		Review struct {
			State, Body string
			User        ghUser
			Commit      string `json:"commit_id"`
		}
		PR struct {
			Number int
			Merged bool
			Head   struct{ SHA string }
		} `json:"pull_request"`
	}
}

func (f ghFeedItem) activity(user actor) (activity, error) {
	id, e := strconv.Atoi(f.ID)
	if e != nil || id <= 0 {
		return activity{}, errors.New("invalid GitHub event id")
	}
	p := f.Payload
	a := activity{Provider: "github", ID: id, Author: user, MR: p.Number}
	if p.PR.Number > 0 {
		a.MR = p.PR.Number
	}
	if p.Issue.Number > 0 {
		if len(p.Issue.PR) > 0 {
			a.MR = p.Issue.Number
		} else {
			a.Issue = strconv.Itoa(p.Issue.Number)
		}
	}
	switch f.Type {
	case "IssueCommentEvent":
		if p.Action == "created" || p.Action == "edited" {
			a.Kind = "comment.created"
			if p.Action == "edited" {
				a.Kind = "comment.updated"
			}
			a.Author = p.Comment.User.actor()
			a.Body = p.Comment.Body
			a.Note = p.Comment.ID
			if a.Note <= 0 || a.Author != user {
				return activity{}, nil
			}
		}
	case "IssuesEvent":
		a.Kind = map[string]string{"opened": "issue.created", "closed": "issue.closed", "reopened": "issue.status.changed", "edited": "issue.updated", "assigned": "issue.assignee.changed", "unassigned": "issue.assignee.changed", "labeled": "label.added", "unlabeled": "label.removed"}[p.Action]
		a.Status = p.Issue.State
		a.Label = p.Label.Name
	case "PullRequestEvent":
		a.Kind = map[string]string{"opened": "change.opened", "reopened": "change.opened", "closed": "change.closed", "synchronize": "change.updated", "edited": "change.updated"}[p.Action]
		if p.PR.Merged {
			a.Kind = "change.merged"
		}
		a.SHA = p.PR.Head.SHA
	case "PullRequestReviewEvent":
		if p.Action == "submitted" && p.Review.User.actor() == user {
			a.Kind = "review.submitted"
			a.Body = p.Review.Body
			a.Decision = strings.ToLower(p.Review.State)
			a.SHA = p.Review.Commit
			if a.Decision == "changes_requested" {
				a.Decision = "requested_changes"
			}
		}
	}
	return a, nil
}
func (q queue) githubActivity(ctx context.Context, r route, s source, mode string) error {
	if !r.hasFeed() {
		return nil
	}
	if err := r.identity(ctx); err != nil {
		return err
	}
	key := "github-events:" + r.key()
	previous := q.get(key)
	if mode == "poll" && previous == "" {
		return errors.New("missing GitHub activity baseline")
	}
	var list []activity
	high := "empty"
	for page := 1; ; page++ {
		var batch []struct {
			ghFeedItem
			Actor ghUser
		}
		if page > 3 {
			return errors.New("GitHub activity gap; inspect before reinitializing")
		}
		if e := r.ghAPI(ctx, fmt.Sprintf("/events?per_page=100&page=%d", page), &batch); e != nil {
			return e
		}
		found := false
		for i, x := range batch {
			if x.Repo.Name != r.Repository || x.ID == "" {
				return errors.New("GitHub event source mismatch")
			}
			if page == 1 && i == 0 {
				high = x.ID
			}
			if x.ID == previous {
				found = true
				break
			}
			a, e := x.activity(x.Actor.actor())
			if e != nil {
				return e
			}
			if a.Kind == "" || a.MR == 0 && !slices.Contains(s.Resources, "issues") || a.MR > 0 && !slices.Contains(s.Resources, "changes") {
				continue
			}
			list = append(list, a)
		}
		if found || mode != "poll" {
			break
		}
		if len(batch) < 100 {
			if previous != "empty" {
				return errors.New("GitHub activity history gap")
			}
			break
		}
	}
	if mode == "poll" {
		slices.Reverse(list)
		for _, a := range list {
			if err := q.deliver(ctx, r, a); err != nil {
				return err
			}
		}
	}
	if mode != "preview" {
		q.set(key, high)
	}
	return q.candidates(ctx, r, s, mode)
}

// Include check identities so a re-run at the same revision can complete again.
func (r route) ghChecks(ctx context.Context, m mergeRequest) (*factoryPipeline, error) {
	var p struct {
		HeadRefOid        string
		StatusCheckRollup []struct{ Status, Conclusion, State, DetailsURL, TargetURL, CompletedAt, Name, Context string }
	}
	if e := provider(ctx, r.Repo, &p, "gh", "pr", "view", strconv.Itoa(m.IID), "--repo", r.Host+"/"+r.Repository, "--json", "headRefOid,statusCheckRollup"); e != nil {
		return nil, e
	}
	if p.HeadRefOid != m.SHA || len(p.StatusCheckRollup) == 0 {
		return nil, nil
	}
	var ids []string
	status := "success"
	for _, c := range p.StatusCheckRollup {
		if c.Status != "COMPLETED" && !slices.Contains([]string{"SUCCESS", "FAILURE", "ERROR"}, c.State) {
			return nil, nil
		}
		if c.Conclusion != "SUCCESS" && c.State != "SUCCESS" {
			status = "failed"
		}
		ids = append(ids, ticketData(c))
	}
	sort.Strings(ids)
	id, e := strconv.ParseInt(key(ticketData(ids) + m.SHA + strconv.Itoa(m.IID))[:15], 16, 64)
	if e != nil {
		return nil, e
	}
	return &factoryPipeline{ID: int(id), SHA: m.SHA, Status: status}, nil
}

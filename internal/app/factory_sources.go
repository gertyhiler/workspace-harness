package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"
)

type source struct {
	Provider  string
	Resources []string
	Poll      string
}
type subscription struct {
	route
	source   source
	interval time.Duration
}

func (s subscription) key() string      { return "poll:" + s.keyRoute() + ":" + s.source.Provider }
func (s subscription) keyRoute() string { return s.route.key() }

// Providers own transport and baselines. Jobs and thread bindings belong to
// the project, even when its issue and code review live on different hosts.
type sourceProvider struct {
	resources []string
	get       func(context.Context, route, string) (ticket, error)
	scan      func(context.Context, route) (map[string]string, error)
	change    func(context.Context, route, int) (mergeRequest, error)
	sync      func(context.Context, queue, route, source, string) error
}

var providers map[string]sourceProvider

func init() {
	providers = map[string]sourceProvider{
		"github":  {[]string{"projects", "issues", "changes", "ci"}, ghGetTicket, ghScan, func(ctx context.Context, r route, n int) (mergeRequest, error) { return r.githubChange(ctx, n) }, githubSync},
		"gitlab":  {[]string{"issues", "changes", "ci"}, glGetTicket, glScan, glChange, gitlabSync},
		"jira":    {[]string{"issues"}, jiraGetTicket, jiraScan, nil, jiraSync},
		"fixture": {[]string{"issues"}, fixtureGetTicket, nil, nil, func(context.Context, queue, route, source, string) error { return nil }},
	}

}
func (r route) matchScope(opts map[string]string) bool {
	if v := opts["--workspace"]; v != "" && v != r.Workspace {
		return false
	}
	if v := opts["--project"]; v != "" && v != r.ID {
		return false
	}
	if v := opts["--group"]; v != "" {
		s, e := openSession(r.Root)
		return e == nil && s.M.Groups[v].ID != "" && s.M.Member(s.M.Find(r.ID), v)
	}
	return true
}
func (r *route) resolveSources() error {
	count := 0
	for _, on := range []bool{r.Provider != "", r.Tracker != "", r.Sources != nil} {
		if on {
			count++
		}
	}
	if count != 1 {
		return errors.New("choose provider or sources")
	}
	if r.Sources == nil {
		name := r.Provider
		if name == "" {
			name = r.Tracker
		}
		rr := []string{"issues"}
		if name == "github" && r.Board != nil {
			rr = []string{"projects", "changes", "ci"}
		}
		if name == "gitlab" {
			rr = []string{"issues", "changes", "ci"}
		}
		r.Sources = []source{{Provider: name, Resources: rr}}
		if name == "jira" && r.Tracker != "" {
			r.Sources = append(r.Sources, source{Provider: "gitlab", Resources: []string{"changes", "ci"}})
		}
	}
	r.Tracker = ""
	used := map[string]string{}
	seen := map[string]bool{}
	for i, s := range r.Sources {
		p, ok := providers[s.Provider]
		if !ok || seen[s.Provider] || len(s.Resources) == 0 {
			return errors.New("unknown or duplicate source or missing resources")
		}
		seen[s.Provider] = true
		if s.Poll == "" {
			s.Poll = r.Poll
		}
		if s.Poll != "" {
			d, e := time.ParseDuration(s.Poll)
			if e != nil || d < 10*time.Second || d > 24*time.Hour {
				return errors.New("poll must be 10s..24h")
			}
		}
		if i == 0 {
			r.Sources = slices.Clone(r.Sources)
		}
		r.Sources[i] = s
		for _, resource := range s.Resources {
			if !slices.Contains(p.resources, resource) || used[resource] != "" {
				return fmt.Errorf("unsupported or ambiguous resource %s", resource)
			}
			used[resource] = s.Provider
			if resource == "projects" || resource == "issues" {
				if r.Tracker != "" {
					return errors.New("multiple issue authorities")
				}
				r.Tracker = s.Provider
			}
		}
	}
	if r.Tracker == "" || (r.Board != nil) != (used["projects"] != "") {
		return errors.New("expected one issue authority and matching board settings")
	}
	if used["ci"] != "" && used["ci"] != used["changes"] {
		return errors.New("CI requires matching change source")
	}
	if v := used["changes"]; v != "" && v != r.Tracker && r.Tracker != "jira" {
		return errors.New("repository mismatch")
	}
	return nil
}
func subscriptions(rs routes, seconds int) []subscription {
	var subs []subscription
	if seconds <= 0 {
		return nil
	}
	for _, r := range rs {
		for _, s := range r.Sources {
			interval := time.Duration(seconds) * time.Second
			if s.Poll != "" {
				interval, _ = time.ParseDuration(s.Poll)
			}
			subs = append(subs, subscription{r, s, interval})
		}
	}
	return subs
}
func (q queue) baseline(ctx context.Context, r route, mode string) error {
	for _, s := range r.Sources {
		if err := providers[s.Provider].sync(ctx, q, r, s, mode); err != nil {
			return err
		}
	}
	return nil
}

// A local switch for future polls. In-flight work and manual dispatch
// retain their existing authorization and lifecycle.
func (q queue) intake(root string) string {
	if q.get("intake:"+root) == "off" {
		return "off"
	}
	return "on"
}
func (q queue) pollSource(ctx context.Context, s subscription) error {
	if q.intake(s.Root) == "off" {
		return nil
	}
	err := providers[s.source.Provider].sync(ctx, q, s.route, s.source, "poll")
	key := "error:" + s.key()
	if ctx.Err() != nil {
		return nil
	}
	if err != nil {
		q.set(key, err.Error())
		return nil
	}
	q.set(key, "")
	q.set("checked:"+s.key(), time.Now().UTC().Format(time.RFC3339))
	return nil
}
func syncSelectors(ctx context.Context, q queue, r route, mode string) error {
	if len(r.Triggers) == 0 {
		return nil
	}
	cursor := "selector-time:" + r.key()
	now := time.Now().UTC()
	// Reconcile deletions with a complete snapshot at least hourly.
	if mode == "poll" && r.Board == nil {
		prev, e := time.Parse(time.RFC3339, q.get(cursor))
		full, _ := time.Parse(time.RFC3339, q.get("full:"+cursor))
		if e == nil && !prev.After(now) && now.Sub(full) >= 0 && now.Sub(full) < time.Hour {
			if e := json.Unmarshal([]byte(q.get("seen:"+r.key())), &r.previous); e != nil || r.previous == nil {
				return errors.New("invalid baseline")
			}
			r.since = prev.Add(-2 * time.Minute)
		}
	}
	var m map[string]string
	var err error
	if mode == "poll" && r.Board != nil {
		m, err = q.syncBoard(ctx, r)
	} else {
		m, err = r.scan(ctx)
	}
	if err != nil {
		return err
	}
	if err = q.observe(r, m, mode); err != nil {
		return err
	}
	if mode != "preview" {
		q.set(cursor, now.Format(time.RFC3339))
		if r.since.IsZero() {
			q.set("full:"+cursor, now.Format(time.RFC3339))
		}
	}
	return nil
}
func githubSync(ctx context.Context, q queue, r route, s source, mode string) error {
	if r.Tracker == "github" {
		if err := syncSelectors(ctx, q, r, mode); err != nil {
			return err
		}
	}
	return q.githubActivity(ctx, r, s, mode)
}
func gitlabSync(ctx context.Context, q queue, r route, s source, mode string) error {
	var err error
	if r.Tracker == "gitlab" {
		err = syncSelectors(ctx, q, r, mode)
	}
	if r.hasFeed() {
		if e := q.events(ctx, r, mode); e != nil {
			return errors.Join(err, e)
		}
		if mode == "poll" {
			q.set("last-events:"+r.key(), time.Now().UTC().Format(time.RFC3339))
		}
	}
	return err
}
func jiraSync(ctx context.Context, q queue, r route, s source, mode string) error {
	return syncSelectors(ctx, q, r, mode)
}
func (r route) hasFeed() bool {
	return len(r.Rules) > 0
}
func (r route) acceptsEvent(a activity) bool {
	resource := "issues"
	if a.MR > 0 {
		resource = "changes"
	}
	for _, s := range r.Sources {
		if s.Provider == a.Provider && slices.Contains(s.Resources, resource) {
			return true
		}
	}
	return false
}

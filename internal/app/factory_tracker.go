package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

type ticket struct {
	Head                                    string
	Body                                    string
	Assignee                                string `json:"-"`
	People, Comments                        []string
	Raw                                     obj
	Assignees                               []struct{ Username string }
	IID                                     int
	Key, Title, State, Status, Parent, Type string
	Labels                                  []string
}
type factoryPipeline struct {
	ID          int
	SHA, Status string
}
type mergeRequest struct {
	Author             actor
	URL                string `json:"web_url"`
	Title, Description string

	IID         int
	State, SHA  string
	Draft       bool
	Target      string `json:"target_branch"`
	Source      string `json:"source_branch"`
	Project     int    `json:"source_project_id"`
	Destination int    `json:"target_project_id"`
	Reviewers   []struct{ Username string }
	Pipeline    *factoryPipeline `json:"head_pipeline"`
	MergedAt    string           `json:"merged_at"`
}

func provider(ctx context.Context, dir string, dst any, cmd string, args ...string) error {
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, cmd, args...)
	c.Dir = dir
	c.Env = append(os.Environ(), "GLAB_CHECK_UPDATE=false", "GLAB_SEND_TELEMETRY=false", "NO_COLOR=1", "GIT_TERMINAL_PROMPT=0")
	out, e := c.StdoutPipe()
	if e != nil {
		return e
	}
	if e = c.Start(); e != nil {
		return fmt.Errorf("%s unavailable", filepath.Base(cmd))
	}
	buf, e := io.ReadAll(io.LimitReader(out, 8<<20))
	out.Close()
	if wait := c.Wait(); wait != nil || e != nil || json.Unmarshal(buf, dst) != nil {
		return fmt.Errorf("%s read failed (check connection and auth)", filepath.Base(cmd))
	}
	return nil
}
func (r route) api(ctx context.Context, path string, dst any) error {
	if r.Repository == "" {
		return errors.New("missing repository")
	}
	return provider(ctx, r.Repo, dst, "glab", "api", "--hostname", r.Host, "projects/"+url.PathEscape(r.Repository)+path)
}
func (r route) checkOrigin() error {
	if r.Tracker == "fixture" {
		return nil
	}
	origin := strings.TrimSuffix(git(r.Repo, "remote", "get-url", "origin"), ".git")
	if origin != "git@"+r.Host+":"+r.Repository && origin != "https://"+r.Host+"/"+r.Repository && origin != "ssh://git@"+r.Host+"/"+r.Repository {
		return errors.New("project origin mismatch")
	}
	return nil
}
func (r route) ticket(ctx context.Context, id string) (t ticket, e error) {
	if e = r.checkOrigin(); e != nil {
		return
	}
	p, ok := providers[r.Tracker]
	if !ok || p.get == nil {
		return t, errors.New("no issue provider")
	}
	return p.get(ctx, r, id)
}
func ghGetTicket(ctx context.Context, r route, id string) (t ticket, e error) {
	if r.Board != nil {
		return r.boardTicket(ctx, id)
	}
	if !regexp.MustCompile(`^[1-9][0-9]*$`).MatchString(id) {
		return t, errors.New("invalid issue number")
	}
	var x githubIssue
	if err := r.githubRead(ctx, "/issues/"+id, &x); err != nil {
		return t, err
	}
	if strconv.Itoa(x.Number) != id {
		return t, errors.New("issue mismatch")
	}
	return r.githubTicket(ctx, x)
}
func fixtureGetTicket(ctx context.Context, r route, id string) (t ticket, e error) {
	if !regexp.MustCompile(`^TEST-[1-9][0-9]*$`).MatchString(id) {
		return t, errors.New("expected TEST-N")
	}
	return ticket{Key: id, Title: "Synthetic test only", State: "opened"}, nil
}
func jiraGetTicket(ctx context.Context, r route, id string) (t ticket, e error) {
	if !regexp.MustCompile("^" + regexp.QuoteMeta(r.Prefix) + `-[1-9][0-9]*$`).MatchString(id) {
		return t, errors.New("invalid Jira key")
	}
	t, e = r.jiraGet(ctx, id)
	if e == nil && t.Key != id {
		e = errors.New("unexpected Jira key")
	}
	return
}
func glGetTicket(ctx context.Context, r route, id string) (t ticket, e error) {
	if !regexp.MustCompile(`^[1-9][0-9]*$`).MatchString(id) {
		return t, errors.New("expected issue number")
	}
	e = r.api(ctx, "/issues/"+id, &t)
	t.normalizeGL()
	if e == nil && (strconv.Itoa(t.IID) != id || t.State == "" || t.Labels == nil) {
		e = errors.New("unexpected issue identity")
	}
	return
}
func (r route) scan(ctx context.Context) (map[string]string, error) {
	if e := r.checkOrigin(); e != nil {
		return nil, e
	}
	p := providers[r.Tracker]
	if p.scan == nil {
		return nil, errors.New("provider has no issue selector")
	}
	return p.scan(ctx, r)
}
func ghScan(ctx context.Context, r route) (map[string]string, error) {
	if r.Board == nil {
		return r.githubScan(ctx)
	}
	_, m, err := r.boardItems(ctx)
	return m, err
}
func glScan(ctx context.Context, r route) (map[string]string, error) {
	m := r.issueSnapshot()
	seen := map[int]bool{}
	for page := 1; ; page++ {
		var ts []ticket
		if page > 50 {
			return nil, errors.New("pagination limit")
		}
		path := "/issues?scope=all&state=all&order_by=updated_at&sort=asc&per_page=100&page=" + strconv.Itoa(page) + r.deltaParam("updated_after")
		if e := r.api(ctx, path, &ts); e != nil {
			return nil, e
		}
		if ts == nil {
			return nil, errors.New("missing issues")
		}
		for _, t := range ts {
			if seen[t.IID] {
				return nil, errors.New("unstable issue listing")
			}
			seen[t.IID] = true
			t.normalizeGL()
			if t.IID <= 0 || t.State == "" || t.Labels == nil {
				return nil, errors.New("incomplete GitLab issue")
			}
			if e := r.collect(m, t); e != nil {
				return nil, e
			}
		}
		if len(ts) < 100 {
			break
		}
	}
	return m, nil
}

// Bootstrap records existing activations without creating work. Persist the
// snapshot after inserts so a crash can only repeat idempotent inserts.
func (q queue) observe(r route, m map[string]string, mode string) error {
	k := "seen:" + r.key()
	last := map[string]string{}
	raw := q.get(k)
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &last); err != nil {
			return err
		}
	}
	if mode == "poll" && raw == "" {
		return errors.New("no baseline, run init")
	}
	counts := map[string]int{}
	for id, f := range m {
		counts[f]++
		if last[id] == f {
			continue
		}
		if mode == "poll" {
			if _, err := q.enqueue(r, id, f, true); err != nil {
				return err
			}
		} else if mode == "preview" && raw != "" {
			fmt.Println("eligible", r.ID, id, f)
		}
	}
	if mode != "poll" {
		fmt.Println(r.ID, mode, counts)
	}
	if mode != "preview" {
		b, _ := json.Marshal(m)
		q.set(k, string(b))
	}
	return nil
}
func (r route) mr(ctx context.Context, n int) (m mergeRequest, e error) {
	p := providers[r.codeProvider()]
	if p.change == nil {
		return m, errors.New("source cannot read changes")
	}
	return p.change(ctx, r, n)
}
func glChange(ctx context.Context, r route, n int) (m mergeRequest, e error) {
	e = r.api(ctx, "/merge_requests/"+strconv.Itoa(n), &m)
	return
}
func (r route) checkMR(j factoryJob, m mergeRequest) error {
	if m.IID != j.MR || m.Source != j.Branch || m.Target != r.Target || m.Project != m.Destination || m.Project == 0 || m.State != "opened" || m.SHA == "" || m.SHA != git(j.Path, "rev-parse", "HEAD") {
		return errors.New("MR identity, target, state or candidate mismatch")
	}
	if r.Tracker == "gitlab" {
		if m.Draft {
			return errors.New("MR still Draft")
		}
		if r.Reviewer != "" && !slices.ContainsFunc(m.Reviewers, func(x struct{ Username string }) bool { return x.Username == r.Reviewer }) {
			return errors.New("reviewer missing")
		}
		if m.Pipeline == nil || m.Pipeline.SHA != m.SHA || m.Pipeline.Status != "success" {
			return errors.New("no successful pipeline for HEAD")
		}
	}
	return nil
}

func (t *ticket) normalizeGL() {
	t.Key = strconv.Itoa(t.IID)
	t.Status = t.State
	for _, a := range t.Assignees {
		t.People = append(t.People, a.Username)
	}
	if len(t.People) > 0 {
		t.Assignee = t.People[0]
	}
}

func (r route) issueSnapshot() map[string]string {
	if r.previous != nil {
		return r.previous
	}
	return map[string]string{}
}
func (r route) deltaParam(name string) string {
	if r.since.IsZero() {
		return ""
	}
	return "&" + name + "=" + url.QueryEscape(r.since.UTC().Format(time.RFC3339))
}

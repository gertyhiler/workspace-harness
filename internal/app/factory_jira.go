package app

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// The Jira connection is local to this machine. The workspace cannot
// select an executable, supply arguments or access credentials.
type jiraConnection struct{ Root string }

var jiraFailure = errors.New("Jira MCP read failed; check the local connector")

func jiraCall(parent context.Context, name string, args obj, dst any) (jiraConnection, error) {
	var cfg jiraConnection
	path := filepath.Join(location("config"), "jira.json")
	info, e := os.Lstat(path)
	if e != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || read(path, &cfg) != nil || !filepath.IsAbs(cfg.Root) {
		return cfg, errors.New("expected private local jira.json with absolute root")
	}
	ctx, cancel := context.WithTimeout(parent, 40*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", filepath.Join(cfg.Root, "dist/jira-mcp.mjs"), "--env-file", filepath.Join(cfg.Root, ".env"))
	cmd.Dir = cfg.Root
	cmd.Env = append(os.Environ(), "JIRA_MCP_LOG_TO_FILE=false")
	in, e := cmd.StdinPipe()
	if e != nil {
		return cfg, jiraFailure
	}
	out, e := cmd.StdoutPipe()
	if e != nil {
		return cfg, jiraFailure
	}
	if cmd.Start() != nil {
		return cfg, jiraFailure
	}
	defer func() { in.Close(); cancel(); cmd.Wait() }()
	scan := bufio.NewScanner(out)
	scan.Buffer(nil, 8<<20)
	enc := json.NewEncoder(in)
	call := func(id int, method string, params obj) (json.RawMessage, error) {
		if enc.Encode(obj{"jsonrpc": "2.0", "id": id, "method": method, "params": params}) != nil {
			return nil, jiraFailure
		}
		for scan.Scan() {
			var response struct {
				ID     *int
				Result json.RawMessage
				Error  json.RawMessage
			}
			if json.Unmarshal(scan.Bytes(), &response) != nil {
				return nil, jiraFailure
			}
			if response.ID == nil {
				continue
			}
			if *response.ID != id || response.Error != nil || response.Result == nil {
				return nil, jiraFailure
			}
			return response.Result, nil
		}
		return nil, jiraFailure
	}
	if _, e := call(1, "initialize", obj{"protocolVersion": "2025-06-18", "capabilities": obj{}, "clientInfo": obj{"name": "wh-factory", "version": Version}}); e != nil {
		return cfg, e
	}
	if enc.Encode(obj{"jsonrpc": "2.0", "method": "notifications/initialized"}) != nil {
		return cfg, jiraFailure
	}
	result, e := call(2, "tools/call", obj{"name": name, "arguments": args})
	if e != nil {
		return cfg, e
	}
	return cfg, decodeJira(result, dst)
}
func decodeJira(result json.RawMessage, dst any) error {
	var r struct {
		IsError           bool
		StructuredContent json.RawMessage
		Content           []struct{ Type, Text string }
	}
	if json.Unmarshal(result, &r) != nil || r.IsError {
		return jiraFailure
	}
	data := r.StructuredContent
	if len(data) == 0 {
		for _, v := range r.Content {
			if v.Type == "text" {
				data = []byte(v.Text)
				break
			}
		}
	}
	var envelope struct{ Data json.RawMessage }
	if json.Unmarshal(data, &envelope) != nil || len(envelope.Data) == 0 || string(envelope.Data) == "null" || json.Unmarshal(envelope.Data, dst) != nil {
		return jiraFailure
	}
	return nil
}

type jiraIssue struct {
	Raw    obj
	Key    string
	Fields struct {
		Summary string
		Labels  []string
		Status  struct {
			Name           string
			StatusCategory struct{ Key string }
		}
		IssueType  struct{ Name string }
		Parent     struct{ Key string }
		Resolution any
		Assignee   *struct{ Name, AccountID string }
		Comment    struct {
			Total    *int
			Comments []struct{ Body any }
		}
	}
}

func (x *jiraIssue) UnmarshalJSON(b []byte) error {
	type plain jiraIssue
	var raw struct{ Fields obj }
	if json.Unmarshal(b, (*plain)(x)) != nil || json.Unmarshal(b, &raw) != nil {
		return jiraFailure
	}
	x.Raw = raw.Fields
	return nil
}
func (r route) jiraFields() []string {
	names := []string{"summary", "status", "issuetype", "parent", "resolution", "assignee", "labels"}
	if r.needsComments() {
		names = append(names, "comment")
	}
	for _, f := range r.Fields {
		if f.Source.FieldID != "" {
			names = append(names, f.Source.FieldID)
		}
	}
	return names
}
func (r route) jiraTicket(x jiraIssue) (ticket, error) {
	f := x.Fields
	if !regexp.MustCompile("^"+regexp.QuoteMeta(r.Prefix)+"-[1-9][0-9]*$").MatchString(x.Key) || f.Status.Name == "" || f.Status.StatusCategory.Key == "" || f.Labels == nil {
		return ticket{}, jiraFailure
	}
	t := ticket{Key: x.Key, Title: f.Summary, State: "opened", Status: f.Status.Name, Type: f.IssueType.Name, Parent: f.Parent.Key, Labels: f.Labels, Raw: x.Raw}
	if _, ok := x.Raw["assignee"]; !ok {
		return ticket{}, jiraFailure
	}
	if f.Resolution != nil || f.Status.StatusCategory.Key == "done" {
		t.State = "closed"
	}
	if f.Assignee != nil {
		t.Assignee = f.Assignee.Name
		if t.Assignee == "" {
			t.Assignee = f.Assignee.AccountID
		}
		if t.Assignee == "" {
			return ticket{}, jiraFailure
		}
		t.People = []string{t.Assignee}
	}
	if r.needsComments() {
		if f.Comment.Total == nil || *f.Comment.Total != len(f.Comment.Comments) {
			return ticket{}, jiraFailure
		}
		for _, c := range f.Comment.Comments {
			body, ok := c.Body.(string)
			if !ok {
				return ticket{}, jiraFailure
			}
			t.Comments = append(t.Comments, body)
		}
	}
	return t, nil
}
func (r route) jiraGet(ctx context.Context, id string) (ticket, error) {
	var x jiraIssue
	if _, e := jiraCall(ctx, "jira_get_issue", obj{"issueKey": id, "fields": r.jiraFields()}, &x); e != nil {
		return ticket{}, e
	}
	return r.jiraTicket(x)
}
func jiraScan(ctx context.Context, r route) (map[string]string, error) {
	if !regexp.MustCompile("^[A-Za-z][A-Za-z0-9_]*$").MatchString(r.Prefix) {
		return nil, jiraFailure
	}
	query := "project = " + r.Prefix
	if !r.since.IsZero() {
		query += fmt.Sprintf(" AND updated >= \"-%dm\"", int(time.Since(r.since).Minutes())+2)
	}
	query += " ORDER BY key ASC"
	m := r.issueSnapshot()
	seen := map[string]bool{}
	total := -1
	for start := 0; start < 10000; {
		var page struct {
			Total, StartAt *int
			Issues         []jiraIssue
		}
		_, e := jiraCall(ctx, "jira_search_issues", obj{"jql": query, "startAt": start, "maxResults": 50, "fields": r.jiraFields()}, &page)
		if e != nil {
			return nil, e
		}
		if page.Total == nil || page.Issues == nil || *page.Total > 10000 || total >= 0 && total != *page.Total || page.StartAt != nil && *page.StartAt != start {
			return nil, jiraFailure
		}
		total = *page.Total
		for _, x := range page.Issues {
			if seen[x.Key] {
				return nil, jiraFailure
			}
			seen[x.Key] = true
			t, e := r.jiraTicket(x)
			if e != nil {
				return nil, e
			}
			if e = r.collect(m, t); e != nil {
				return nil, e
			}
		}
		start += len(page.Issues)
		if start == total {
			return m, nil
		}
		if len(page.Issues) == 0 || start > total {
			return nil, jiraFailure
		}
	}
	return nil, jiraFailure
}

func (r route) needsComments() bool {
	for _, step := range r.Steps {
		if strings.Contains(step.Guard, "comments") {
			return true
		}
	}
	for _, expr := range r.Gates {
		if strings.Contains(expr, "comments") {
			return true
		}
	}
	for _, tr := range r.Triggers {
		if strings.Contains(tr.When, "comments") {
			return true
		}
	}
	return false
}

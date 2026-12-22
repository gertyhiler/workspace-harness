package app

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// The Jira connection is local to this machine. The workspace cannot
// select an executable, supply arguments or access credentials.
type jiraConnection struct{ Root, QAStatus string }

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
	Key    string
	Fields struct {
		Summary string
		Status  struct {
			Name           string
			StatusCategory struct{ Key string }
		}
		IssueType  struct{ Name string }
		Parent     struct{ Key string }
		Resolution any
		Assignee   *struct{ Name string }
		Comment    struct{ Comments []struct{ Body any } }
	}
}

func jiraGet(ctx context.Context, id string) (ticket, error) {
	var x jiraIssue
	cfg, e := jiraCall(ctx, "jira_get_issue", obj{"issueKey": id, "fields": []string{"summary", "status", "issuetype", "parent", "resolution", "assignee", "comment"}}, &x)
	f := x.Fields
	if e != nil {
		return ticket{}, e
	}
	if x.Key != id || f.Status.Name == "" || f.Status.StatusCategory.Key == "" {
		return ticket{}, jiraFailure
	}
	t := ticket{Key: id, Title: f.Summary, State: "opened", Status: f.Status.Name, Type: f.IssueType.Name, Parent: f.Parent.Key, Assigned: f.Assignee != nil, QAReady: f.Status.Name == cfg.QAStatus}
	if f.Resolution != nil || f.Status.StatusCategory.Key == "done" {
		t.State = "closed"
	}
	if t.Assigned && f.Assignee.Name != "" {
		for _, c := range f.Comment.Comments {
			if b, ok := c.Body.(string); ok && regexp.MustCompile(`deliver-to (test|dev)`).MatchString(b) && strings.Contains(b, "[~"+f.Assignee.Name+"]") {
				t.QAComment = true
			}
		}
	}
	return t, nil
}
func jiraSearch(ctx context.Context, jql string) ([]ticket, error) {
	var out []ticket
	for len(out) < 1000 {
		var page struct {
			Total  *int
			Issues []jiraIssue
		}
		_, e := jiraCall(ctx, "jira_search_issues", obj{"jql": jql, "startAt": len(out), "maxResults": 50, "fields": []string{"status"}}, &page)
		if e != nil {
			return nil, e
		}
		if page.Total == nil || *page.Total > 1000 {
			return nil, jiraFailure
		}
		for _, x := range page.Issues {
			out = append(out, ticket{Key: x.Key, Status: x.Fields.Status.Name})
		}
		if len(out) == *page.Total {
			return out, nil
		}
		if len(page.Issues) == 0 {
			return nil, jiraFailure
		}
	}
	return nil, jiraFailure
}

type querySearch func(context.Context, string) ([]ticket, error)

func (r route) queryMatches(ctx context.Context, search querySearch) (map[string]string, error) {
	matches := map[string]string{}
	for name, rule := range r.Rules {
		if rule.JQL == "" {
			continue
		}
		items, e := search(ctx, rule.JQL)
		if e != nil {
			return nil, e
		}
		for _, t := range items {
			if !strings.HasPrefix(t.Key, r.Prefix+"-") {
				continue
			}
			ok, e := r.matches(rule, activity{Kind: "jira.entered", Provider: "jira", Issue: t.Key, Status: t.Status})
			if e != nil {
				return nil, e
			}
			if !ok {
				continue
			}
			if prior := matches[t.Key]; prior != "" && prior != name {
				return nil, errors.New("ambiguous Jira issue selection")
			}
			matches[t.Key] = name
		}
	}
	return matches, nil
}
func (r route) stillSelected(ctx context.Context, j factoryJob, search querySearch) (bool, error) {
	matches, e := r.queryMatches(ctx, search)
	return e == nil && j.QueryRule != "" && matches[j.Issue] == j.QueryRule && r.Rules[j.QueryRule].Action.Workflow == j.Flow, e
}
func (q queue) syncQueries(ctx context.Context, r route, mode string, search querySearch) error {
	matches, e := r.queryMatches(ctx, search)
	if e != nil {
		return e
	}
	before := map[string]map[string]bool{}
	after := map[string]map[string]bool{}
	prefix := "query:" + r.key() + ":"
	for name, v := range r.Rules {
		if v.JQL == "" {
			continue
		}
		last := map[string]bool{}
		if mode == "poll" && (json.Unmarshal([]byte(q.get(prefix+name)), &last) != nil || last == nil) {
			return errors.New("missing JQL baseline")
		}
		before[name] = last
		after[name] = map[string]bool{}
	}
	for id, name := range matches {
		after[name][id] = true
		if mode == "poll" && !before[name][id] {
			if _, e = q.enqueueFrom(r, id, r.Rules[name].Action.Workflow, false, selection{}, name); e != nil {
				return e
			}
		}
	}
	if mode != "preview" {
		for name, items := range after {
			q.set(prefix+name, ticketData(items))
		}
	}
	return nil
}

package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

type obj = map[string]any
type codexClient struct {
	*websocket.Conn
	seq int
}
type runtimeStatus struct {
	Type        string
	ActiveFlags []string
}
type turnItem struct {
	Tool, SenderThreadID, Status, Model string
	ReceiverThreadIDs                   []string
	Type, Text                          string
	Questions                           []json.RawMessage
}
type codexTurn struct {
	ID, Status string
	Items      []turnItem
}
type codexThread struct {
	ID, Cwd string
	Status  runtimeStatus
	Turns   []codexTurn
}
type rpcResult struct {
	Thread         codexThread
	Turn           codexTurn
	ApprovalPolicy any
	Sandbox        struct{ Type string }
}
type envelope struct {
	ID     json.RawMessage
	Method string
	Result rpcResult
	Error  *struct {
		Code    int
		Message string
	}
	Params struct {
		ThreadID   string
		Turn       codexTurn
		Status     runtimeStatus
		Item       turnItem
		TokenUsage struct{ Total tokenTotals }
	}
}

func connectCodex(ctx context.Context) (*codexClient, error) {
	path := filepath.Join(home(), ".codex", "app-server-control", "app-server-control.sock")
	if h := os.Getenv("CODEX_HOME"); filepath.IsAbs(h) {
		path = filepath.Join(h, "app-server-control", "app-server-control.sock")
	}
	dial := websocket.Dialer{HandshakeTimeout: 5 * time.Second, NetDialContext: func(c context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(c, "unix", path)
	}}
	conn, _, e := dial.DialContext(ctx, "ws://localhost/", nil)
	if e != nil {
		return nil, errors.New("Codex daemon unavailable. Run codex agents on this host")
	}
	conn.SetReadLimit(64 << 20)
	c := &codexClient{Conn: conn}
	_, e = c.call("initialize", obj{"clientInfo": obj{"name": "wh_factory", "version": pilotVersion}, "capabilities": obj{"experimentalApi": true}})
	if e == nil {
		e = c.WriteJSON(obj{"method": "initialized"})
	}
	if e != nil {
		c.Close()
		return nil, e
	}
	return c, nil
}

// Approval and input requests belong to the operator's Codex client.
func (c *codexClient) call(method string, params obj) (rpcResult, error) {
	var empty rpcResult
	c.seq++
	c.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if e := c.WriteJSON(obj{"id": c.seq, "method": method, "params": params}); e != nil {
		return empty, e
	}
	c.SetReadDeadline(time.Now().Add(40 * time.Second))
	defer c.SetReadDeadline(time.Time{})
	for {
		var msg envelope
		if e := c.ReadJSON(&msg); e != nil {
			return empty, e
		}
		if msg.Method != "" || msg.ID == nil || string(msg.ID) != fmt.Sprint(c.seq) {
			continue
		}
		if msg.Error != nil {
			if method == "thread/resume" && msg.Error.Code == -32600 && msg.Error.Message == "thread "+fmt.Sprint(params["threadId"])+" already has an active writer" {
				return empty, errWriterLease
			}
			return empty, fmt.Errorf("Codex %s rejected (%d)", method, msg.Error.Code)
		}
		return msg.Result, nil
	}
}
func (c *codexClient) read(id string, full bool) (codexThread, error) {
	rr, e := c.call("thread/read", obj{"threadId": id, "includeTurns": full})
	if e == nil && rr.Thread.ID != id {
		return rr.Thread, errors.New("Codex thread mismatch")
	}
	return rr.Thread, e
}
func (c *codexClient) interrupt(j factoryJob) error {
	if j.Thread == "" || j.Turn == "" {
		return errors.New("no running turn")
	}
	_, e := c.call("turn/interrupt", obj{"threadId": j.Thread, "turnId": j.Turn})
	return e
}
func (c *codexClient) prepare(j *factoryJob, pol policy) error {
	args := obj{"cwd": j.Path}
	if pol.Model != "" {
		args["model"] = pol.Model
	}
	if pol.Sandbox != "" {
		args["sandbox"] = pol.Sandbox
	}
	if pol.Approval != "" {
		args["approvalPolicy"] = pol.Approval
	}
	if j.Thread != "" {
		t, e := c.read(j.Thread, false)
		if e != nil {
			return e
		}
		if t.Status.Type == "active" {
			return errors.New("thread already active")
		}
		args["threadId"] = j.Thread
		res, e := c.call("thread/resume", args)
		if e == nil && (res.Thread.ID != j.Thread || !same(res.Thread.Cwd, j.Path)) {
			return errors.New("resumed thread identity changed")
		}
		return e
	}
	args["ephemeral"] = false
	res, e := c.call("thread/start", args)
	if e != nil {
		return e
	}
	if res.Thread.ID == "" || !same(res.Thread.Cwd, j.Path) {
		return fmt.Errorf("unexpected thread directory %q", res.Thread.Cwd)
	}
	j.Thread = res.Thread.ID
	return nil
}
func (c *codexClient) begin(j *factoryJob, r route, pol policy) error {
	label := "Factory · " + r.ID + " " + j.Issue + " · " + j.Flow
	if j.Run != nil {
		label += " · " + j.step()
	}
	prompt := assignment(*j, r)
	if j.Targeted {
		prompt += "\nFull review allowance exhausted. Only verify fixes and affected scenarios against prior evidence for this exact base, candidate, requirements and inputs. Do not start another full review. If prior evidence is missing, required coverage cannot be established or a new material issue appears, withhold GO and escalate to the owner using the workflow output contract."
	}
	args := obj{"threadId": j.Thread, "input": []obj{{"type": "text", "text": prompt}}}
	if pol.Effort != "" {
		args["effort"] = pol.Effort
	}
	if pol.Approval != "" {
		args["approvalPolicy"] = pol.Approval
	}
	res, e := c.call("turn/start", args)
	if e != nil {
		return e
	}
	j.Turn = res.Turn.ID
	if j.Turn == "" {
		return errors.New("missing turn identity")
	}
	c.SetWriteDeadline(time.Now().Add(5 * time.Second))
	_ = c.WriteJSON(obj{"method": "thread/name/set", "id": 1000000, "params": obj{"threadId": j.Thread, "name": label}})
	return nil
}
func ticketData(v any) string { b, _ := json.Marshal(v); return string(b) }
func statusNote(s runtimeStatus) (string, string) {
	if slices.Contains(s.ActiveFlags, "waitingOnApproval") {
		return "waiting_input", "approval in codex agents"
	}
	if slices.Contains(s.ActiveFlags, "waitingOnUserInput") {
		return "waiting_input", "question in codex agents"
	}
	return "running", "Codex active"
}
func (j *factoryJob) account() {
	if j.Started > 0 {
		j.Seconds += time.Now().Unix() - j.Started
		j.Started = 0
	}
}

func report(turn codexTurn) string {
	if turn.Status != "completed" {
		return ""
	}
	for i := len(turn.Items) - 1; i >= 0; i-- {
		if item := turn.Items[i]; item.Type == "agentMessage" {
			return strings.TrimSpace(item.Text)
		}
	}
	return ""
}

func assignment(j factoryJob, r route) string {
	ref := j.Issue
	if r.Tracker == "github" && r.Board == nil {
		ref = "https://" + r.Host + "/" + r.Repository + "/issues/" + j.Issue
	}
	if r.Tracker == "gitlab" {
		ref = "https://" + r.Host + "/" + r.Repository + "/-/issues/" + j.Issue
	}
	if j.Event != nil {
		return eventPrompt(j, r, ref)
	}
	prompt := j.render(r, ref, r.Text[j.Flow], j.CandidateMR, j.CandidateSHA)
	if j.Request != nil && j.Request.Prompt != "" {
		prompt += "\nOwner instruction: " + j.Request.Prompt
	}
	if r.author(j.Flow) && j.InitialBranch != "" && j.Branch == j.InitialBranch {
		prompt += fmt.Sprintf("\nFactory created temporary branch %s. After reading the task and project branch rules, before implementation rename this branch in place with git branch -m to the project's task branch name. Keep the same linked worktree. Do not switch branches, overwrite another branch or push the temporary name. Stop on a collision.", j.Branch)
	}
	return j.processPrompt(r, ref, prompt)
}

// The shared server also sends unrelated events with scalar status fields.
func (s *runtimeStatus) UnmarshalJSON(b []byte) error {
	if len(b) == 0 || b[0] != '{' {
		return nil
	}
	type plain runtimeStatus
	return json.Unmarshal(b, (*plain)(s))
}

func (j factoryJob) render(r route, ref, text string, mr int, sha string) string {
	change := ""
	if mr > 0 {
		path := "/-/merge_requests/"
		if r.codeProvider() == "github" {
			path = "/pull/"
		}
		change = fmt.Sprintf("https://%s/%s%s%d", r.Host, r.Repository, path, mr)
	}
	return strings.TrimSpace(strings.NewReplacer("{mr.url}", change, "{mr.iid}", fmt.Sprint(mr), "{mr.sha}", sha, "{issue}", ref, "{branch}", j.Branch, "{base}", j.Base, "{target}", r.Target, "{reviewer}", r.Reviewer, "{reason}", j.Reason).Replace(text))
}

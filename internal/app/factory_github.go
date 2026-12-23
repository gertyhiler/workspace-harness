package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Board and field identities are trusted configuration, never supplied by an issue.
type githubBoard struct {
	ID, Result, Status, Active, Partition, Format string
	Areas                                         []string
}
type boardItem struct {
	ID          string
	IsArchived  bool
	Raw         obj
	FieldValues struct {
		PageInfo struct{ HasNextPage *bool }
		Nodes    []struct {
			Field      struct{ ID string }
			Name, Text string
		}
	}
	Content struct {
		Kind                                                      string `json:"__typename"`
		Title, Body, State, PRState, URL, HeadRefOid, BaseRefName string
		Repository                                                struct{ NameWithOwner string }
	}
}

func (r route) validBoard(areas map[string]bool) bool {
	b := r.Board
	if b == nil || r.Host != "github.com" || b.Partition == "" || b.Format == "" || len(b.Areas) == 0 || b.ID == "" || b.Result == "" || b.Status == "" || b.Active == "" || len(r.Rules) > 0 {
		return false
	}
	for _, tr := range r.Triggers {
		if r.Text[tr.Workflow] == "" || tr.Workflow != "implement" && r.Flows[tr.Workflow].Sandbox != "read-only" {
			return false
		}
	}
	partitionKey := b.ID + "\x00partition:" + b.Partition
	for k := range areas {
		if strings.HasPrefix(k, b.ID+"\x00partition:") && k != partitionKey {
			return false
		}
	}
	areas[partitionKey] = true
	for _, area := range b.Areas {
		k := b.ID + "\x00" + area
		if strings.TrimSpace(area) == "" || areas[k] {
			return false
		}
		areas[k] = true
	}
	return len(r.Triggers) > 0
}

const boardQuery = `query($id:ID!){
 viewer{login} node(id:$id){...on ProjectV2{
 id public closed viewerCanUpdate owner{...on User{login}}
 fields(first:100){pageInfo{hasNextPage} nodes{...on ProjectV2SingleSelectField{id} ...on ProjectV2Field{id}}}
 items(first:100){pageInfo{hasNextPage} nodes{
 id isArchived
 fieldValues(first:50){pageInfo{hasNextPage} nodes{
 ...on ProjectV2ItemFieldSingleSelectValue{name field{...on ProjectV2FieldCommon{id}}}
 ...on ProjectV2ItemFieldTextValue{text field{...on ProjectV2FieldCommon{id}}}
 }}
 content{__typename ...on Issue{title body state url repository{nameWithOwner}} ...on DraftIssue{title body} ...on PullRequest{title prState:state url headRefOid baseRefName repository{nameWithOwner}}}
 }}}}}`

func (r route) accepts(i boardItem) bool {
	c := i.Content
	if i.ID == "" || i.IsArchived || !slices.Contains(r.Board.Areas, fmt.Sprint(i.Raw[r.Board.Partition])) {
		return false
	}
	switch c.Kind {
	case "DraftIssue":
		return true
	case "Issue", "PullRequest":
		return c.Repository.NameWithOwner == r.Repository && c.State == "OPEN"
	}
	return false
}
func (r route) boardItems(ctx context.Context) (map[string]boardItem, map[string]string, error) {
	var response struct {
		Data struct {
			Viewer struct{ Login string }
			Node   struct {
				ID                              string
				Public, Closed, ViewerCanUpdate bool
				Owner                           struct{ Login string }
				Fields                          struct {
					PageInfo struct{ HasNextPage *bool }
					Nodes    []struct{ ID string }
				}
				Items struct {
					PageInfo struct{ HasNextPage *bool }
					Nodes    []boardItem
				}
			}
		}
	}
	if err := r.checkOrigin(); err != nil {
		return nil, nil, err
	}
	if err := provider(ctx, r.Repo, &response, "gh", "api", "--hostname", "github.com", "graphql", "-f", "query="+boardQuery, "-f", "id="+r.Board.ID); err != nil {
		return nil, nil, err
	}
	n := response.Data.Node
	if n.ID != r.Board.ID || n.Public || n.Closed || !n.ViewerCanUpdate || n.Owner.Login == "" || n.Owner.Login != response.Data.Viewer.Login || !strings.HasPrefix(r.Repository, n.Owner.Login+"/") || n.Items.Nodes == nil || n.Items.PageInfo.HasNextPage == nil || *n.Items.PageInfo.HasNextPage {
		return nil, nil, errors.New("expected private owner board with at most 100 items")
	}
	if n.Fields.PageInfo.HasNextPage == nil || *n.Fields.PageInfo.HasNextPage {
		return nil, nil, errors.New("partial board schema")
	}
	ids := map[string]bool{}
	for _, f := range n.Fields.Nodes {
		if f.ID != "" {
			ids[f.ID] = true
		}
	}
	if !ids[r.Board.Partition] || !ids[r.Board.Status] || !ids[r.Board.Result] {
		return nil, nil, errors.New("unknown board field")
	}
	for _, f := range r.Fields {
		if !ids[f.Source.FieldID] {
			return nil, nil, errors.New("unknown mapped field")
		}
	}
	items := map[string]boardItem{}
	m := map[string]string{}
	for _, i := range n.Items.Nodes {
		if i.Content.Kind == "" || i.ID == "" || i.FieldValues.PageInfo.HasNextPage == nil || *i.FieldValues.PageInfo.HasNextPage || i.FieldValues.Nodes == nil {
			return nil, nil, errors.New("incomplete board fields")
		}
		i.Raw = obj{}
		for _, v := range i.FieldValues.Nodes {
			if v.Field.ID != "" {
				i.Raw[v.Field.ID] = v.Name + v.Text
			}
		}

		if i.Content.Kind == "PullRequest" {
			i.Content.State = i.Content.PRState
		}
		if i.Content.Kind == "PullRequest" && (i.Content.HeadRefOid == "" || i.Content.BaseRefName != r.Target) {
			continue
		}
		if i.IsArchived {
			continue
		}
		if !r.accepts(i) {
			continue
		}
		t := i.ticket()
		if e := r.collect(m, t); e != nil {
			return nil, nil, e
		}
		if i.Content.Kind == "PullRequest" && m[i.ID] != "" && m[i.ID] != "review" {
			return nil, nil, errors.New("only independent review allowed on pull request cards")
		}
		items[i.ID] = i
	}
	return items, m, nil
}
func (i boardItem) ticket() ticket {
	return ticket{Head: i.Content.HeadRefOid, Key: i.ID, State: "opened", Raw: i.Raw, Type: i.Content.Kind, Title: i.Content.Title, Body: ticketData(i.Content)}
}
func (r route) boardTicket(ctx context.Context, id string) (ticket, error) {
	items, _, e := r.boardItems(ctx)
	if e != nil {
		return ticket{}, e
	}
	if i, ok := items[id]; ok {
		return i.ticket(), nil
	}
	return ticket{State: "closed"}, nil
}
func (r route) writeBoard(ctx context.Context, id, field, kind, value string) error {
	q := `mutation($p:ID!,$i:ID!,$f:ID!,$v:String!){updateProjectV2ItemFieldValue(input:{projectId:$p,itemId:$i,fieldId:$f,value:{` + kind + `:$v}}){projectV2Item{id}}}`
	var out any
	return provider(ctx, r.Repo, &out, "gh", "api", "--hostname", "github.com", "graphql", "-f", "query="+q, "-f", "p="+r.Board.ID, "-f", "i="+id, "-f", "f="+field, "-f", "v="+value)
}
func (q queue) syncBoard(ctx context.Context, r route) (map[string]string, error) {
	items, m, e := r.boardItems(ctx)
	if e != nil {
		return nil, e
	}
	for _, j := range q.list() {
		if j.Route != r.key() || j.Policy != r.digest() {
			continue
		}
		i, ok := items[j.Issue]
		if !ok || m[j.Issue] != j.Flow {
			if ok && r.gate(i.ticket(), "paused") && (j.State == "waiting_input" || j.State == "failed") {
				q.set("board-paused:"+j.Key, "yes")
			}
			if j.Action == "" && (j.slot() || j.State == "queued" || j.State == "retrying" || j.State == "waiting_external") {
				q.set("board-paused:"+j.Key, "yes")
				if err := q.action(j.Key, "pause"); err != nil {
					return nil, err
				}
			}
			continue
		}
		if j.Action == "" && j.Turn == "" && slices.Contains([]string{"paused", "waiting_input", "failed"}, j.State) && q.get("board-paused:"+j.Key) == "yes" {
			if err := q.action(j.Key, "resume"); err != nil {
				return nil, err
			}
			q.set("board-paused:"+j.Key, "")
		}
		link, evidence := "", ""
		if j.MR > 0 {
			link = fmt.Sprintf(" https://github.com/%s/pull/%d", r.Repository, j.MR)
		}
		if j.State == "completed" || j.State == "waiting_input" {
			evidence = "\n" + j.Evidence
		}
		result := strings.NewReplacer("{workflow}", j.Flow, "{state}", j.State, "{reason}", j.Reason, "{link}", link, "{evidence}", evidence).Replace(r.Board.Format)
		if utf8.RuneCountInString(result) > 900 {
			result = string([]rune(result)[:897]) + "..."
		}
		if i.Raw[r.Board.Result] != result {
			if err := r.writeBoard(ctx, i.ID, r.Board.Result, "text", result); err != nil {
				return nil, err
			}
		}
		if r.gate(i.ticket(), "activate") && j.Flow == "implement" && j.Attempts > 0 {
			if err := r.writeBoard(ctx, i.ID, r.Board.Status, "singleSelectOptionId", r.Board.Active); err != nil {
				return nil, err
			}
		}
	}
	return m, nil
}

type githubPR struct {
	BaseRefOid                                                             string
	Number                                                                 int
	State, HeadRefName, BaseRefName, HeadRefOid, ReviewDecision, Mergeable string
	IsDraft, IsCrossRepository                                             bool
	StatusCheckRollup                                                      []struct{ Status, Conclusion, State, DetailsURL, TargetURL, Name, Context string }
}

func (p githubPR) green() bool {
	if p.IsDraft || p.Mergeable != "MERGEABLE" || p.ReviewDecision == "CHANGES_REQUESTED" || len(p.StatusCheckRollup) == 0 {
		return false
	}
	for _, c := range p.StatusCheckRollup {
		if c.State == "SUCCESS" || c.Status == "COMPLETED" && c.Conclusion == "SUCCESS" {
			continue
		}
		return false
	}
	return true
}
func reviewPass(j factoryJob) bool {
	lines := strings.Split(strings.TrimSpace(j.Evidence), "\n")
	return j.Implementer != "" && j.ReviewThread != "" && j.ReviewThread != j.Implementer && j.ReviewSHA != "" && lines[len(lines)-1] == "PASS "+j.ReviewSHA
}
func (r route) cardPass(j factoryJob, t ticket) bool {
	lines := strings.Split(strings.TrimSpace(j.Evidence), "\n")
	return j.CardHead != "" && t.Head == j.CardHead && r.eligible(t) == "review" && lines[len(lines)-1] == "PASS "+j.CardHead
}
func (q queue) finishBoard(ctx context.Context, r route, j *factoryJob) {
	if j.Flow == "review" && j.CardHead != "" {
		t, err := r.boardTicket(ctx, j.Issue)
		if err != nil || !r.cardPass(*j, t) {
			j.state("waiting_input", "verify standalone review verdict and current PR revision")
			return
		}
	}
	if !j.implementation() {
		j.state("completed", "report ready")
		return
	}
	if j.ReviewSHA != "" {
		j.ReviewThread = j.Thread
		j.Thread = j.Implementer
		if !reviewPass(*j) {
			j.ReviewSHA = ""
			if j.ReviewRounds < 2 && j.Attempts < 4 {
				j.state("queued", "address independent review")
				j.Due = 0
			} else {
				j.state("waiting_input", "review needs changes")
			}
			return
		}
	}
	q.checkBoardPR(ctx, r, j)
}
func (q queue) checkBoardPR(ctx context.Context, r route, j *factoryJob) {
	j.AwaitPR = true
	j.Due = time.Now().Unix() + 60
	var p githubPR
	err := provider(ctx, r.Repo, &p, "gh", "pr", "view", "--repo", "github.com/"+r.Repository, "--json", "number,state,headRefName,baseRefName,headRefOid,isDraft,isCrossRepository,statusCheckRollup,reviewDecision,mergeable", "--", j.Branch)
	if err != nil || p.Number <= 0 || p.IsCrossRepository || p.State != "OPEN" || p.HeadRefName != j.Branch || p.BaseRefName != r.Target || p.HeadRefOid == "" || p.HeadRefOid != git(j.Path, "rev-parse", "HEAD") || j.MR != 0 && j.MR != p.Number {
		j.AwaitPR = j.ReviewSHA != ""
		j.state("waiting_input", "verify PR identity and local head")
		return
	}
	j.MR = p.Number
	if j.ReviewSHA != "" && j.ReviewSHA != p.HeadRefOid {
		j.state("waiting_input", "candidate changed during review")
		return
	}
	if !p.green() {
		j.state("waiting_external", "awaiting green non-draft PR")
		for _, c := range p.StatusCheckRollup {
			if c.Conclusion == "FAILURE" || c.State == "FAILURE" {
				j.ReviewSHA = ""
				if j.Attempts < 4 {
					j.AwaitPR = false
					j.state("queued", "fix CI failure")
					j.Due = 0
				} else {
					j.state("waiting_input", "CI needs attention")
				}
				break
			}
		}
		return
	}
	j.AwaitPR = false
	if j.ReviewSHA == p.HeadRefOid && reviewPass(*j) {
		j.state("completed", "green PR and independent agent review @ "+p.HeadRefOid)
		return
	}
	if j.ReviewRounds >= 2 {
		j.state("waiting_input", "independent review round limit")
		return
	}
	j.ReviewRounds++
	j.ReviewSHA = p.HeadRefOid
	j.Implementer = j.Thread
	j.Thread = ""
	j.ReviewThread = ""
	j.Due = 0
	j.state("queued", "independent review")
}

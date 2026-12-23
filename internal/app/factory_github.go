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
	ID, Result, Status, Active string
	Areas                      []string
}
type boardOption struct{ Name string }
type boardItem struct {
	ID                    string
	IsArchived            bool
	Area, Factory, Status boardOption
	Result                struct{ Text string }
	Content               struct {
		Kind                                                      string `json:"__typename"`
		Title, Body, State, PRState, URL, HeadRefOid, BaseRefName string
		Repository                                                struct{ NameWithOwner string }
	}
}

func (r route) validBoard(areas map[string]bool) bool {
	b := r.Board
	if b == nil || r.Host != "github.com" || r.Target != "" && r.Target != "main" || len(b.Areas) == 0 || b.ID == "" || b.Result == "" || b.Status == "" || b.Active == "" || len(r.Rules) > 0 {
		return false
	}
	for _, f := range []string{"triage", "implement", "review"} {
		if r.Text[f] == "" || f != "implement" && r.Flows[f].Sandbox != "read-only" || r.Triggers[f].Workflow != f || strings.ToLower(r.Triggers[f].Label) != f {
			return false
		}
	}
	for _, area := range b.Areas {
		k := b.ID + "\x00" + area
		if strings.TrimSpace(area) == "" || areas[k] {
			return false
		}
		areas[k] = true
	}
	return len(r.Triggers) == 3
}

const boardQuery = `query($id:ID!){
 viewer{login} node(id:$id){...on ProjectV2{
 id public closed viewerCanUpdate owner{...on User{login}}
 items(first:100){pageInfo{hasNextPage} nodes{
 id isArchived
 area:fieldValueByName(name:"Area"){...on ProjectV2ItemFieldSingleSelectValue{name}}
 factory:fieldValueByName(name:"Factory"){...on ProjectV2ItemFieldSingleSelectValue{name}}
 status:fieldValueByName(name:"Status"){...on ProjectV2ItemFieldSingleSelectValue{name}}
 result:fieldValueByName(name:"Result"){...on ProjectV2ItemFieldTextValue{text}}
 content{__typename ...on Issue{title body state url repository{nameWithOwner}} ...on DraftIssue{title body} ...on PullRequest{title prState:state url headRefOid baseRefName repository{nameWithOwner}}}
 }}}}}`

func (r route) accepts(i boardItem) bool {
	c := i.Content
	if i.ID == "" || i.IsArchived || i.Status.Name == "Done" || !slices.Contains(r.Board.Areas, i.Area.Name) {
		return false
	}
	switch c.Kind {
	case "DraftIssue":
		return true
	case "Issue", "PullRequest":
		return c.Repository.NameWithOwner == r.Repository && c.State == "OPEN" && (c.Kind != "PullRequest" || i.Factory.Name == "Review" || i.Factory.Name == "Paused")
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
				Items                           struct {
					PageInfo struct{ HasNextPage bool }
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
	if n.ID != r.Board.ID || n.Public || n.Closed || !n.ViewerCanUpdate || n.Owner.Login == "" || n.Owner.Login != response.Data.Viewer.Login || !strings.HasPrefix(r.Repository, n.Owner.Login+"/") || n.Items.PageInfo.HasNextPage {
		return nil, nil, errors.New("expected private owner board with at most 100 items")
	}
	items := map[string]boardItem{}
	m := map[string]string{}
	for _, i := range n.Items.Nodes {
		if i.Content.Kind == "PullRequest" {
			i.Content.State = i.Content.PRState
		}
		if i.Content.Kind == "PullRequest" && (i.Content.HeadRefOid == "" || i.Content.BaseRefName != r.Target) {
			continue
		}
		if !r.accepts(i) {
			continue
		}
		items[i.ID] = i
		if f := r.eligible(i.ticket()); f != "" {
			m[i.ID] = f
		}
	}
	return items, m, nil
}
func (i boardItem) ticket() ticket {
	return ticket{Head: i.Content.HeadRefOid, Key: i.ID, State: "opened", Status: i.Status.Name, Labels: []string{i.Factory.Name}, Title: ticketData(i.Content)}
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
			if ok && i.Factory.Name == "Paused" && (j.State == "waiting_input" || j.State == "failed") {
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
		result := j.Flow + " · " + j.State + " · " + j.Reason
		if j.MR > 0 {
			result += fmt.Sprintf(" https://github.com/%s/pull/%d", r.Repository, j.MR)
		}
		if j.State == "completed" || j.State == "waiting_input" {
			result += "\n" + j.Evidence
		}
		if utf8.RuneCountInString(result) > 900 {
			result = string([]rune(result)[:897]) + "..."
		}
		if i.Result.Text != result {
			if err := r.writeBoard(ctx, i.ID, r.Board.Result, "text", result); err != nil {
				return nil, err
			}
		}
		if i.Status.Name == "Todo" && j.Flow == "implement" && j.Attempts > 0 {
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

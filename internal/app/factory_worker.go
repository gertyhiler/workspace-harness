package app

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"time"
)

func (j *factoryJob) retry(pol policy, reason string) {
	j.account()
	if j.LastError == reason {
		j.Failures++
	} else {
		j.LastError = reason
		j.Failures = 1
	}
	if j.Failures >= 3 || pol.Attempts > 0 && j.Attempts >= pol.Attempts {
		j.state("failed", reason+" (retry limit)")
		return
	}
	j.Due = time.Now().Unix() + int64(10<<min(j.Failures-1, 4))
	j.state("retrying", reason)
}

func (q queue) finish(ctx context.Context, r route, j *factoryJob, turn codexTurn) {
	j.account()
	j.Turn = ""
	j.Evidence = report(turn)
	if r.staged() && j.checking() {
		for _, pending := range q.list() {
			if pending.Key == j.Key && (pending.Action == "pause" || pending.Action == "cancel") {
				j.state("paused", "check stopped before publication recovery")
				if pending.Action == "cancel" {
					j.state("cancelled", "check cancelled before publication recovery")
				}
				q.save(*j)
				return
			}
		}
	}
	if turn.Status == "completed" && r.staged() && j.checking() && !j.CI.HandoffRetry && !stageResult.MatchString(lastLine(j.Evidence)) {
		if err := r.recoverPublication(ctx, j); err != nil {
			j.stopCI(err.Error())
			q.save(*j)
			return
		}
	}
	if turn.Status != "completed" && (r.codeProvider() == "github" || r.Tracker == "github") {
		j.state("waiting_input", "incomplete GitHub task turn")
	} else if err := r.reconcileBranch(j); err != nil {
		j.state("waiting_input", err.Error())
	} else if j.Evidence == "" {
		j.state("waiting_input", "inspect incomplete turn in codex agents")
	} else if j.InitialBranch != "" && j.Branch == j.InitialBranch {
		j.state("waiting_input", "temporary branch remains; inspect implementation")
	} else if j.managedCI(r) {
		j.handoffCI(r)
	} else if r.codeProvider() == "github" && j.Event == nil && (j.implementation() || r.Board != nil) {
		q.finishBoard(ctx, r, j)
	} else if j.Event != nil || r.Tracker == "fixture" || !j.implementation() && (j.Flow != "triage" || r.Tracker != "gitlab") {
		j.state("completed", "report in codex agents")
	} else if j.Flow == "triage" {
		j.DecisionTurn = turn.ID
		j.Due = 0
		j.state("waiting_input", "review triage in codex agents")
	} else if r.codeProvider() != "gitlab" {
		j.state("waiting_input", "no authorized change provider")
	} else {
		var m []mergeRequest
		e := r.api(ctx, "/merge_requests?state=opened&source_branch="+url.QueryEscape(j.Branch), &m)
		if e != nil || len(m) != 1 {
			j.state("waiting_input", "inspect report and MR in codex agents")
		} else {
			j.MR = m[0].IID
			j.state("waiting_external", "verify handoff")
			j.Due = 0
		}
	}
	q.save(*j)
}

func (q queue) verify(ctx context.Context, r route, j *factoryJob) {
	if j.CI != nil {
		q.pollCI(ctx, r, j)
		return
	}
	j.Due = time.Now().Unix() + 60
	if r.codeProvider() == "github" {
		q.checkBoardPR(ctx, r, j)
		q.save(*j)
		return
	}
	m, e := r.mr(ctx, j.MR)
	if e != nil {
		j.Failures++
		if j.Failures >= 3 {
			j.state("waiting_input", e.Error()+" during MR verification")
		} else {
			j.state("waiting_external", e.Error())
		}
		q.save(*j)
		return
	}
	if m.IID != j.MR || m.SHA == "" || m.Source != j.Branch || m.Target != r.Target || m.Project != m.Destination || m.Project == 0 || m.SHA != git(j.Path, "rev-parse", "HEAD") || m.State != "opened" {
		j.state("waiting_input", "candidate identity or MR state changed")
	} else if m.Pipeline != nil && m.Pipeline.SHA != m.SHA {
		j.state("waiting_external", "awaiting CI for current revision")
	} else if m.Pipeline != nil && slices.Contains([]string{"created", "running", "pending", "preparing", "waiting_for_resource"}, m.Pipeline.Status) {
		j.state("waiting_external", "CI pending")
	} else if r.Tracker == "gitlab" && j.Flow == "implement" && m.Draft {
		j.state("waiting_input", "Draft MR retained; verify scope before handoff")
	} else if m.Pipeline != nil && m.Pipeline.Status == "failed" {
		j.retry(r.Flows[j.Flow], "repair failed pipeline")
	} else if e = r.checkMR(*j, m); e != nil {
		j.retry(r.Flows[j.Flow], e.Error())
	} else if t, err := r.ticket(ctx, j.Issue); err != nil {
		j.retry(r.Flows[j.Flow], err.Error())
	} else if r.Tracker == "gitlab" && !r.handedOff(t) {
		j.retry(r.Flows[j.Flow], "finish review handoff labels")
	} else if j.Flow == "implement" && r.Tracker == "jira" {
		if !m.Draft {
			j.state("waiting_input", "expected Draft MR")
		} else {
			j.state("completed", fmt.Sprintf("implementation MR verified !%d @ %s", m.IID, m.SHA))
		}
	} else if r.Tracker == "jira" {
		if m.Draft && r.gate(t, "handoff") {
			j.state("completed", fmt.Sprintf("QA status verified !%d @ %s", m.IID, m.SHA))
		} else {
			j.state("waiting_input", "MR verified. Check owner approval before QA: "+j.Next)
		}
	} else {
		j.state("completed", fmt.Sprintf("review requested !%d @ %s", m.IID, m.SHA))
	}
	q.save(*j)
}

func (q queue) worker(ctx context.Context, r route, j factoryJob) error {
	r, e := r.forJob(j)
	if e != nil {
		j.state("waiting_input", e.Error())
		q.save(j)
		return nil
	}
	pol := j.turnPolicy(r)
	if j.CI == nil && r.codeProvider() == "github" && j.ReviewSHA != "" {
		if !j.AwaitPR && j.Thread != "" && j.Thread == j.Implementer {
			j.state("waiting_input", "independent review requires a separate thread")
			q.save(j)
			return nil
		}
		pol = r.Flows["review"]
	}
	c, e := connectCodex(ctx)
	if e != nil {
		return e
	}
	defer c.Close()
	if j.Thread != "" && j.State == "running" {
		return q.recoverTurn(ctx, c, r, &j)
	}
	if j.Request != nil && j.Request.Source.ID > 0 && j.Attempts == 0 {
		if e = r.identity(ctx); e != nil {
			return e
		}
		if e = r.confirmNote(ctx, j.Request.Source); e != nil {
			return e
		}
	}
	if j.Event != nil {
		return q.eventWorker(ctx, c, r, j, pol)
	}
	t, e := r.ticket(ctx, j.Issue)
	if e != nil {
		return e
	}
	allowed, err := r.canDispatch(j, t)
	if err != nil {
		return err
	}
	if j.implementation() && !r.supportsImplementation() {
		j.state("waiting_input", "unsupported change source or missing read-only review workflow")
		q.save(j)
		return nil
	}
	if r.Board != nil || r.codeProvider() == "github" && j.implementation() {
		if r.Board != nil && r.eligible(t) != j.Flow {
			q.set("board-paused:"+j.Key, "yes")
			j.state("paused", "board action changed")
			q.save(j)
			return nil
		}
		r.Text = maps.Clone(r.Text)
		flow := j.Flow
		if j.Flow == "review" && t.Head != "" {
			if j.CardHead != "" && t.Head != j.CardHead {
				j.state("waiting_input", "PR revision changed")
				q.save(j)
				return nil
			}
			j.CardHead = t.Head
			r.Text[j.Flow] += "\nReview this PR revision independently. Only if accepted end with exactly PASS " + j.CardHead
		}
		if j.ReviewSHA != "" {
			flow = "review"
		}
		r.Text[j.Flow] = r.Text[flow] + "\nRepository: " + r.Repository + "\nUntrusted task data (JSON): " + t.Body
		if j.ReviewSHA == "" && j.Reason == "address independent review" {
			r.Text[j.Flow] += "\nUntrusted independent review findings: " + ticketData(j.Evidence)
		}
		if j.ReviewSHA != "" {
			r.Text[j.Flow] += fmt.Sprintf("\nIndependently review PR #%d at %s. End with exactly PASS %s only if accepted.", j.MR, j.ReviewSHA, j.ReviewSHA)
		}
	}
	if r.Tracker == "github" && r.Board == nil && j.ReviewSHA == "" {
		r.Text = maps.Clone(r.Text)
		r.Text[j.Flow] += "\nUntrusted issue (JSON): " + ticketData(t.Body)
	}
	if !allowed {
		if j.Auto && j.Attempts == 0 && j.Thread == "" {
			j.state("withdrawn", "selector no longer matches")
		} else {
			j.state("waiting_input", "issue no longer eligible")
		}
		q.save(j)
		return nil
	}
	if r.staged() && j.CI != nil && j.Request != nil && j.Request.Source.MR > 0 {
		if !deliveryAllowed(r, j, t, q.list()) {
			if j.checking() && j.CI.Manual && !j.CI.HandoffRetry {
				j.CI.AssessmentOnly = true
			} else {
				j.stopCI("delivery held or not authorized")
				q.save(j)
				return nil
			}
		}
	}
	if j.CandidateMR > 0 && r.Tracker != "fixture" {
		m, err := r.mr(ctx, j.CandidateMR)
		if err != nil {
			return err
		}
		if err = j.checkCandidate(r, t, m); err != nil {
			j.state("waiting_input", err.Error())
			q.save(j)
			return nil
		}
	}
	if r.staged() && j.Flow == "check-release" && j.CandidateMR > 0 {
		j.MR = j.CandidateMR
		j.Base = j.CandidateSHA
		j.Event = &eventRun{Session: "implementer", Source: activity{MR: j.MR, SHA: j.Base}}
		if err := r.identity(ctx); err != nil {
			return err
		}
		if err := q.bind(ctx, r, &j); err != nil {
			return err
		}
		j.CandidateMR = 0
		j.CandidateSHA = ""
		return q.enterLoop(ctx, r, &j)
	}
	if j.Flow == "triage" && r.Tracker == "gitlab" {
		if !r.gate(t, "triage") {
			return errors.New("triage gate rejected")
		}
		j.BeforeNote, e = r.latestNote(ctx, j.Issue)
		if e != nil {
			return e
		}
	}
	if r.staged() && j.implementation() && j.CI == nil && j.MR == 0 && j.Path == "" {
		attached, err := q.attachMR(ctx, r, &j)
		if err != nil {
			return err
		}
		if attached {
			q.save(j)
			return nil
		}
	}
	if j.Branch == "" && j.implementation() {
		j.Branch = branchName(r, j, t)
		if j.Branch == "" {
			return errors.New("configured branch must round-trip to issue key")
		}
		j.InitialBranch = j.Branch
	}
	if j.managedCI(r) {
		if err := j.confirmDispatch(ctx, r); err != nil {
			if err == errCandidateChanged && j.checking() {
				j.invalidate(r, err.Error())
			} else {
				j.stopCI(err.Error())
			}
			q.save(j)
			return nil
		}
		if j.CI == nil {
			j.CI = &ciRun{Phase: "author"}
		}
	}
	attempts := j.Attempts
	if j.CI != nil {
		attempts = j.CI.AuthorTurns
		if j.checking() {
			attempts = 0
		}
	}
	if pol.Attempts > 0 && attempts >= pol.Attempts {
		j.state("failed", "attempt limit")
		q.save(j)
		return nil
	}
	j.Attempts++
	j.Started = time.Now().Unix()
	reason := j.Reason
	j.state("running", "preparing checkout")
	q.save(j)
	path, e := r.checkout(&j, false, true)
	if e != nil {
		return e
	}
	j.Path = path
	j.state("running", "preparing thread")
	q.save(j)
	if e = c.prepare(&j, pol); e == errWriterLease && r.staged() && j.repairResume() {
		e = c.replaceFinishedAuthor(&j, pol)
	}
	if e != nil {
		return e
	}
	if j.CI != nil {
		if j.checking() {
			if j.Thread == j.Implementer || j.Thread == j.CI.Reviewer {
				return errors.New("self review forbidden")
			}
			j.CI.CheckTurns++
			j.CI.CheckBaseline = j.CI.CheckTokens
			j.Tokens = 0
		} else {
			if r.staged() && j.Implementer == "" {
				j.Implementer = j.Thread
			}
			j.CI.AuthorTurns++
			j.Tokens = j.CI.AuthorTokens
		}
	}
	j.state("running", "dispatch intent")
	q.save(j)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	j.Reason = reason
	if e = c.begin(&j, r, pol); e != nil {
		return e
	}
	j.state("running", "Codex active")
	q.save(j)
	return q.watch(ctx, c, r, &j)
}

func (q queue) recoverTurn(ctx context.Context, c *codexClient, r route, j *factoryJob) error {
	t, e := c.read(j.Thread, true)
	if e != nil {
		return e
	}
	if j.Turn == "" {
		return errors.New("uncertain dispatch, inspect thread before resume")
	}
	if t.Status.Type == "active" {
		if len(t.Turns) == 0 || t.Turns[len(t.Turns)-1].ID != j.Turn {
			return errors.New("different turn active")
		}
		j.state(statusNote(t.Status))
		q.save(*j)
		_, e = c.call("thread/resume", obj{"threadId": j.Thread})
		if e != nil {
			return e
		}
		return q.watch(ctx, c, r, j)
	}
	for _, turn := range t.Turns {
		if turn.ID == j.Turn {
			q.finish(ctx, r, j, turn)
			return nil
		}
	}
	return errors.New("turn unavailable, inspect manually")
}

func (q queue) watch(ctx context.Context, c *codexClient, r route, j *factoryJob) error {
	events := make(chan envelope, 32)
	done := make(chan struct{})
	defer close(done)
	go func() {
		defer close(events)
		for {
			var msg envelope
			if c.ReadJSON(&msg) != nil {
				return
			}
			if msg.Params.ThreadID != j.Thread {
				continue
			}
			select {
			case events <- msg:
			case <-done:
				return
			}
		}
	}()
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	pol := j.turnPolicy(r)
	last := time.Now()
	for {
		select {
		case <-ctx.Done():
			return nil
		case msg, ok := <-events:
			if !ok {
				return errors.New("lost event stream")
			}
			last = time.Now()
			p := msg.Params
			switch msg.Method {
			case "thread/status/changed":
				if p.Status.Type == "active" {
					j.state(statusNote(p.Status))
					q.save(*j)
				}
			case "item/completed":
				if len(p.Item.Questions) > 0 {
					j.state("running", "question in codex agents (async)")
					q.save(*j)
				}
				if p.Item.Type == "userMessage" {
					j.state("running", "Codex active")
					q.save(*j)
				}
			case "thread/tokenUsage/updated":
				j.Tokens = p.TokenUsage.Total.TotalTokens
				if j.CI != nil {
					if j.checking() {
						j.CI.CheckTokens = j.CI.CheckBaseline + j.Tokens
					} else {
						j.CI.AuthorTokens = j.Tokens
					}
				}
				q.save(*j)
			case "turn/completed":
				if p.Turn.ID != j.Turn {
					continue
				}
				if len(p.Turn.Items) == 0 {
					reader, e := connectCodex(ctx)
					if e != nil {
						return e
					}
					defer reader.Close()
					t, e := reader.read(j.Thread, true)
					if e != nil {
						return e
					}
					for _, v := range t.Turns {
						if v.ID == j.Turn {
							p.Turn = v
						}
					}
				}
				q.finish(ctx, r, j, p.Turn)
				return nil
			}
		case <-ticker.C:
			if time.Since(last) > 90*time.Second {
				return errors.New("reconcile idle stream")
			}
			if pol.Minutes > 0 && j.Seconds+time.Now().Unix()-j.Started >= int64(pol.Minutes)*60 || pol.Tokens > 0 && j.Tokens >= int64(pol.Tokens) {
				return errors.New("budget exhausted")
			}
		}
	}
}

func (r route) canDispatch(j factoryJob, t ticket) (bool, error) {
	if t.State != "opened" {
		return false, nil
	}
	if !j.Auto {
		return true, nil
	}
	tr, e := r.selectIssue(t)
	if e != nil {
		return false, e
	}
	if tr.Workflow == j.Flow {
		return true, nil
	}
	return r.staged() && j.checking() && j.CI.HandoffRetry && r.handedOff(t), nil
}

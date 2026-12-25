package app

import (
	"context"
	"errors"
	"maps"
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
	defer func() { q.save(*j) }()
	j.Evidence = report(turn)
	if j.Run != nil && (j.Run.Intent == "" || turn.ID != j.Run.Intent || j.Turn != turn.ID) {
		j.block("turn identity mismatch")
		return
	}
	j.Turn = ""
	if j.Run != nil {
		for _, pending := range q.list() {
			if pending.Key == j.Key && (pending.Action == "cancel" || pending.Action == "pause") {
				j.state("paused", "stopped before transition")
				return
			}
		}
	}
	if turn.Status != "completed" || j.Evidence == "" {
		if j.Run != nil {
			q.denied(ctx, r, j, errors.New("incomplete turn"))
		} else {
			j.block("incomplete turn")
		}
		return
	}
	if err := r.reconcileBranch(j); err != nil {
		j.block(err.Error())
		return
	}
	if j.InitialBranch != "" && j.Branch == j.InitialBranch {
		j.block("temporary branch remains")
		return
	}
	switch {
	case j.Run != nil:
		if err := q.accept(ctx, r, j); err != nil {
			j.block(err.Error())
		}
	case r.Board != nil && j.Event == nil:
		q.finishBoard(ctx, r, j)
	case r.intake(j.Flow) && j.Event == nil:
		j.DecisionTurn = turn.ID
		j.Due = 0
		j.state("waiting_input", "review triage in codex agents")
	default:
		j.state("completed", "report in codex agents")
	}
}

func (q queue) worker(ctx context.Context, r route, j factoryJob) error {
	r, e := r.forJob(j)
	if e != nil {
		j.state("waiting_input", e.Error())
		q.save(j)
		return nil
	}
	pol := j.turnPolicy(r)
	if len(j.Previous) > 0 {
		j.block("prior process held")
		q.save(j)
		return nil
	}
	c, e := connectCodex(ctx)
	if e != nil {
		return e
	}
	defer c.Close()
	if j.Thread != "" && j.State == "running" {
		return q.recoverTurn(ctx, c, r, &j)
	}
	if j.Request != nil && j.Request.Source.Note > 0 && j.Attempts == 0 {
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
	if r.author(j.Flow) && !r.supportsImplementation() {
		j.state("waiting_input", "unsupported change source or missing read-only review workflow")
		q.save(j)
		return nil
	}
	if r.Board != nil || r.codeProvider() == "github" && r.author(j.Flow) {
		if r.Board != nil && r.eligible(t) != j.Flow {
			q.set("board-paused:"+j.Key, "yes")
			j.state("paused", "board action changed")
			q.save(j)
			return nil
		}
		r.Text = maps.Clone(r.Text)
		if r.Steps[j.Flow].Kind == "card" && t.Head != "" {
			if j.CardHead != "" && t.Head != j.CardHead {
				j.state("waiting_input", "PR revision changed")
				q.save(j)
				return nil
			}
			j.CardHead = t.Head
			r.Text[j.Flow] += "\nReview this PR revision independently. Only if accepted end with exactly PASS " + j.CardHead
		}
		r.Text[j.Flow] += "\nUntrusted task data: " + ticketData(t.Body)
	}
	if !allowed {
		if j.Run != nil && r.Steps[j.step()].Publish {
			q.denied(ctx, r, &j, errors.New("issue no longer eligible"))
			q.save(j)
			return nil
		}
		if j.Auto && j.Attempts == 0 && j.Thread == "" {
			j.state("withdrawn", "selector no longer matches")
		} else {
			j.state("waiting_input", "issue no longer eligible")
		}
		q.save(j)
		return nil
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
	if r.Steps[j.Flow].Kind == "verdict" && j.CandidateMR > 0 {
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
		return q.startBound(ctx, r, &j)
	}
	if r.intake(j.Flow) && r.Tracker == "gitlab" {
		if !r.gate(t, "triage") {
			return errors.New("triage gate rejected")
		}
		j.BeforeNote, e = r.latestNote(ctx, j.Issue)
		if e != nil {
			return e
		}
	}
	if j.Run == nil && r.author(j.Flow) {
		j.newRun()
	}
	if j.Run != nil {
		kind := r.Steps[j.step()].Kind
		if (kind == "deploy" || kind == "notify" || kind == "handoff") && j.Run.Counts[j.step()] > 0 {
			j.block("effect already attempted")
			q.save(j)
			return nil
		}
		if j.Run.Intent != "" || j.Run.Publishing {
			j.block("uncertain dispatch")
			q.save(j)
			return nil
		}
		if err := r.ready(ctx, &j, t); err != nil {
			q.denied(ctx, r, &j, err)
			q.save(j)
			return nil
		}
	}
	if r.Tracker == "gitlab" && r.author(j.Flow) && j.Run != nil && j.MR == 0 && j.Path == "" {
		attached, err := q.attachMR(ctx, r, &j)
		if err != nil {
			return err
		}
		if attached {
			q.save(j)
			return nil
		}
	}
	if j.Branch == "" && r.author(j.Flow) {
		j.Branch = branchName(r, j, t)
		if j.Branch == "" {
			return errors.New("configured branch must round-trip to issue key")
		}
		j.InitialBranch = j.Branch
	}
	attempts := j.Attempts
	if j.Run != nil {
		attempts = j.Run.Counts[j.step()]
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
	if e = c.prepare(&j, pol); e != nil {
		if e == errWriterLease && j.Run != nil && j.Run.Writer == j.Thread && j.Attempts < pol.Attempts+3 {
			j.account()
			j.Due = time.Now().Unix() + 20
			j.state("retrying", "waiting for original writer lease")
			q.save(j)
			return nil
		}
		return e
	}
	if p := j.Run; p != nil {
		if r.author(p.Step) {
			if p.Writer != "" && j.Thread != p.Writer {
				return errors.New("writer changed")
			}
			p.Writer = j.Thread
			j.Implementer = j.Thread
		} else {
			if j.Thread == "" || j.Thread == p.Writer {
				return errors.New("independent thread required")
			}
			for _, x := range p.History {
				if x.Thread == j.Thread {
					return errors.New("thread reused")
				}
			}
		}
		p.Counts[p.Step]++
		p.Intent = "pending"
	}
	if j.Run != nil {
		t, err := r.ticket(ctx, j.Issue)
		if err != nil {
			return err
		}
		allowed, err := r.canDispatch(j, t)
		if err != nil || !allowed {
			j.Run.Intent = ""
			q.denied(ctx, r, &j, errors.New("selector changed during preparation"))
			q.save(j)
			return nil
		}
		if err := r.ready(ctx, &j, t); err != nil {
			j.Run.Intent = ""
			q.denied(ctx, r, &j, err)
			q.save(j)
			return nil
		}
	}
	j.state("running", "dispatch intent")
	q.save(j)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if q.stopped(j.Key) {
		j.state("paused", "cancelled before dispatch")
		q.save(j)
		return nil
	}
	j.Reason = reason
	if e = q.dispatchWork(r, &j, pol); e != nil {
		return e
	}
	if e = c.begin(&j, r, pol); e != nil {
		return e
	}
	if j.Run != nil {
		j.Run.Intent = j.Turn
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
	managed := *j
	stage := managed.step()
	managed.Flow = stage
	managed.Run = nil
	go func() {
		defer close(events)
		for {
			var msg envelope
			if c.ReadJSON(&msg) != nil {
				return
			}
			if msg.Params.ThreadID != managed.Thread || msg.Params.Item.Tool == "spawnAgent" {
				if msg.Method == "thread/tokenUsage/updated" || (msg.Method == "item/completed" && msg.Params.Item.Tool == "spawnAgent") {
					q.observeChild(r.Root, managed, msg)
				}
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
			p := msg.Params
			last = time.Now()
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
				if err := q.usage("codex", j.Thread, j.step(), j.Attempts, j.turnPolicy(r).Model, p.TokenUsage.Total); err != nil {
					return err
				}
				j.Tokens = p.TokenUsage.Total.TotalTokens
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
	if j.afterNotification(r, t) || j.Run != nil && j.Run.Returning && r.handedOff(t) {
		return true, nil
	}
	if tr.Workflow == j.Flow {
		return true, nil
	}
	return false, nil
}

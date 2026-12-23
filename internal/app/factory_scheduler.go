package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"slices"
	"sort"
	"strconv"
	"sync"
	"syscall"
	"time"
)

type routes map[string]route
type slots struct {
	count  map[string]int
	issues map[string]bool
	total  int
}

func newSlots() slots { return slots{map[string]int{}, map[string]bool{}, 0} }
func (s *slots) take(j factoryJob, r route) {
	s.total++
	for level := range r.Limits {
		s.count[level]++
	}
	s.issues[j.Route+"/"+j.Issue] = true
}
func (s slots) fits(j factoryJob, r route, cap int) bool {
	if s.total >= cap || s.issues[j.Route+"/"+j.Issue] {
		return false
	}
	for level, n := range r.Limits {
		if s.count[level] >= n {
			return false
		}
	}
	return true
}
func rank(j factoryJob) int {
	switch {
	case j.Boost:
		return 0
	case j.Reason == "repair failed pipeline":
		return 1
	case j.Reason == "review return":
		return 2
	case j.Reason == "operator resumed":
		return 3
	case j.Flow == "triage":
		return 5
	default:
		return 4
	}
}

// Compare workspaces by their last dispatch before ordering jobs within one.
func choose(js []factoryJob, rs routes, s slots, cap int, last map[string]int64, now int64) int {
	best := -1
	for i, j := range js {
		r, ok := rs[j.Route]
		if !ok || r.digest() != j.Policy || j.Due > now || j.Action != "" || !slices.Contains([]string{"queued", "retrying"}, j.State) || !s.fits(j, r, cap) {
			continue
		}
		if j.implementation() && slices.ContainsFunc(js, func(other factoryJob) bool {
			return other.Route == j.Route && other.Issue == j.Issue && other.Flow == "triage" && other.State != "completed" && other.State != "cancelled" && other.State != "withdrawn" && !(r.Board != nil && other.State == "paused")
		}) {
			continue
		}
		if best == -1 {
			best = i
			continue
		}
		b := js[best]
		aTime, bTime := last[r.Root], last[rs[b.Route].Root]
		if aTime < bTime || aTime == bTime && (rank(j) < rank(b) || rank(j) == rank(b) && j.Created < b.Created) {
			best = i
		}
	}
	return best
}

func (q queue) handle(j *factoryJob, r route) {
	a := j.Action
	if j.CI != nil && j.CI.Phase == "approval" && j.State == "waiting_input" && r.CI == "gated" && a == "authorize "+j.approval() {
		j.CI.Phase = "authorized"
		j.CI.Since = time.Now().Unix()
		j.Due = 0
		j.state("waiting_external", "verify authorized check-release candidate")
	}
	switch a {
	case "boost":
		j.Boost = true
	case "pause", "cancel":
		if j.Turn != "" {
			return
		}
		if a == "cancel" {
			j.state("cancelled", "operator cancelled")
		} else {
			j.state("paused", "operator paused")
		}
	case "resume", "reopen", "fresh":
		if j.Turn != "" {
			return
		}
		if j.CI != nil && a != "reopen" {
			if j.CI.Phase == "wait" || j.CI.Phase == "proof" || j.CI.Phase == "authorized" {
				j.Due = 0
				j.state("waiting_external", "resume CI verification")
				break
			}
			if j.CI.Phase == "approval" {
				j.state("waiting_input", "owner approval required")
				break
			}
			if a == "fresh" || j.CI.Phase == "blocked" || j.CI.Phase == "done" {
				j.state("waiting_input", "inspect CI binding before a new activation")
				break
			}
		}
		if j.AwaitPR && a != "reopen" {
			j.Due = 0
			j.state("waiting_external", "recheck PR after pause")
			break
		}
		if a == "fresh" {
			j.CardHead = ""
			j.Thread = ""
		}
		if a == "reopen" && j.Cleaned {
			j.state("waiting_input", "prior worktree removed, inspect before restart")
			break
		}
		j.Due = 0
		j.Failures = 0
		j.LastError = ""
		j.DecisionTurn = ""
		j.NoteID = 0
		j.BeforeNote = 0
		j.Attempts = 0
		j.Seconds = 0
		if a == "fresh" {
			j.Tokens = 0
		}
		if a == "reopen" && j.CI != nil {
			j.CI = nil
			j.ReviewRounds = 0
			j.ReviewSHA = ""
			j.Implementer = ""
			j.ReviewThread = ""
			j.Thread = ""
			j.MR = 0
			j.Evidence = ""
		}
		if a == "reopen" && (r.Tracker == "github" || r.codeProvider() == "github" || r.Board != nil) {
			j.CardHead = ""
			j.ReviewThread = ""
			j.ReviewRounds = 0
			j.AwaitPR = false
			j.ReviewSHA = ""
			j.Implementer = ""
			j.Thread = ""
			j.Evidence = ""
			j.MR = 0
		}
		if a == "reopen" {
			j.Request = nil // A new label activation never inherits an old command.
			j.state("queued", "review return")
		} else {
			j.state("queued", "operator resumed")
		}
	}
	q.save(*j)
	_, e := q.Exec("UPDATE jobs SET action='' WHERE id=? AND action=?", j.Key, a)
	must(e)
}

type resultEvent struct {
	key string
	err error
}

func (q queue) serve(parent context.Context, rs routes, cap, seconds int) error {
	return q.serveIn(parent, rs, cap, seconds, factoryDir())
}
func (q queue) serveIn(parent context.Context, rs routes, cap, seconds int, dir string) error {
	unlock, err := inputLock(dir, "scheduler")
	if err != nil {
		return errors.New("Factory already running")
	}
	defer unlock()
	ctx, stop := signal.NotifyContext(parent, os.Interrupt, syscall.SIGTERM)
	ctx, cancel := context.WithCancel(ctx)
	defer stop()
	var wg sync.WaitGroup
	q.set("stop", "")
	q.set("pid", strconv.Itoa(os.Getpid()))
	defer func() { cancel(); wg.Wait(); q.set("pid", ""); q.set("heartbeat", "") }()
	busy := map[string]bool{}
	interrupted := map[string]bool{}
	last := map[string]int64{}
	for _, r := range rs {
		last[r.Root], _ = strconv.ParseInt(q.get("last:"+r.Root), 10, 64)
	}
	events := make(chan resultEvent, 128)
	launch := func(id string, fn func() error) {
		busy[id] = true
		wg.Add(1)
		go func() {
			defer wg.Done()
			e := runFactoryTask(fn)
			select {
			case events <- resultEvent{id, e}:
			case <-ctx.Done():
			}
		}()
	}
	fmt.Printf("Factory started · %d routes · %d slots · codex agents\n", len(rs), cap)
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	next := map[string]time.Time{}
	polls := subscriptions(rs, seconds)
	for {
		if q.get("stop") != "" || ctx.Err() != nil {
			return nil
		}
		now := time.Now()
		q.set("heartbeat", strconv.FormatInt(now.Unix(), 10))
		for _, sub := range polls {
			id := sub.key()
			if !busy[id] && !now.Before(next[id]) {
				next[id] = now.Add(sub.interval)
				launch(id, func() error { return q.pollSource(ctx, sub) })
			}
		}
		js := q.list()
		s := newSlots()
		for i := range js {
			j := js[i]
			r, ok := rs[j.Route]
			if !ok || r.digest() != j.Policy {
				if j.slot() {
					s.total++
				}
				continue
			}
			if (j.Action == "pause" || j.Action == "cancel") && j.Turn != "" && !interrupted[j.Key] {
				c, e := connectCodex(ctx)
				if e == nil {
					e = c.interrupt(j)
					c.Close()
				}
				if e == nil {
					interrupted[j.Key] = true
				}
			}
			if busy[j.Key] {
				if j.State == "waiting_external" {
					s.issues[j.Route+"/"+j.Issue] = true
				} else {
					s.take(j, r)
				}
				js[i].State = "busy"
				continue
			}
			delete(interrupted, j.Key)
			if r.staged() && j.recoverRejectedResume() {
				q.save(j)
				js[i] = j
			}
			if j.Action != "" && (j.Turn == "" || j.Action == "boost") {
				q.handle(&j, r)
				js[i] = j
				continue
			}
			if j.State == "waiting_input" && j.Turn == "" && j.DecisionTurn != "" && j.Flow == "triage" && r.Tracker == "gitlab" {
				if j.Due <= now.Unix() {
					launch(j.Key, func() error { q.follow(ctx, r, &j); return nil })
				}
				continue
			}
			if j.State == "waiting_external" && j.CI != nil {
				s.issues[j.Route+"/"+j.Issue] = true
			}
			if j.slot() {
				s.take(j, r)
				if j.Turn == "" {
					j.account()
					j.state("waiting_input", "interrupted preparation or dispatch, inspect before resume")
					q.save(j)
					continue
				}
				if j.Due <= now.Unix() {
					j.State = "running"
					launch(j.Key, func() error { return q.worker(ctx, r, j) })
				}
			} else if j.State == "waiting_external" && j.Due <= now.Unix() {
				launch(j.Key, func() error { q.verify(ctx, r, &j); return nil })
			}
		}
		for {
			idx := choose(js, rs, s, cap, last, now.Unix())
			if idx < 0 {
				break
			}
			j := js[idx]
			r := rs[j.Route]
			js[idx].State = "busy"
			s.take(j, r)
			last[r.Root] = time.Now().UnixNano()
			q.set("last:"+r.Root, strconv.FormatInt(last[r.Root], 10))
			launch(j.Key, func() error { return q.worker(ctx, r, j) })
		}
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		case ev := <-events:
			if errors.Is(ev.err, errFactoryFailure) {
				return ev.err
			}
			delete(busy, ev.key)
			if ev.err == nil {
				continue
			}
			for _, j := range q.list() {
				if j.Key != ev.key {
					continue
				}
				reason := ev.err.Error()
				if j.Turn != "" {
					if reason == "budget exhausted" {
						_ = q.action(j.Key, "pause")
					}
					j.Due = time.Now().Unix() + 4
					if reason != "reconcile idle stream" || j.State != "waiting_input" {
						j.state("running", reason)
					}
				} else if j.State == "running" {
					j.account()
					j.state("waiting_input", reason)
				} else {
					pol := rs[j.Route].Flows[j.Flow]
					if j.WorkflowHash != "" {
						pol = j.ManualPolicy
					}
					j.retry(pol, reason)
				}
				q.save(j)
			}
		}
	}
}

func (q queue) active() bool {
	stamp, _ := strconv.ParseInt(q.get("heartbeat"), 10, 64)
	return time.Now().Unix()-stamp < 15
}
func (q queue) status(rs routes, asJSON bool) {
	q.statusScope(rs, asJSON, false)
}
func (q queue) statusScope(rs routes, asJSON, filter bool) {
	js := q.list()
	if filter {
		js = slices.DeleteFunc(js, func(j factoryJob) bool { _, ok := rs[j.Route]; return !ok })
	}
	warnings := []string{}
	for _, r := range rs {
		for _, sub := range subscriptions(routes{r.key(): r}, 30) {
			if msg := q.get("error:" + sub.key()); msg != "" {
				warnings = append(warnings, r.ID+" "+sub.source.Provider+" "+msg)
			}
		}
		for _, prefix := range []string{"events-error:", "rejected:"} {
			if s := q.get(prefix + r.key()); s != "" {
				warnings = append(warnings, r.ID+" "+s)
			}
		}
		if s := q.get("error:" + r.key()); s != "" {
			warnings = append(warnings, r.ID+" "+s)
		}
	}
	for _, j := range js {
		if r, ok := rs[j.Route]; (!ok || r.digest() != j.Policy) && j.State != "completed" && j.State != "cancelled" {
			warnings = append(warnings, j.Key+" unavailable or changed policy")
		}
	}
	sort.Strings(warnings)
	if asJSON {
		sources := map[string]any{}
		for _, r := range rs {
			if len(r.Sources) > 0 {
				checked := map[string]string{}
				for _, s := range subscriptions(routes{r.key(): r}, 30) {
					checked[s.source.Provider] = q.get("checked:" + s.key())
				}
				sources[r.Workspace+"/"+r.ID] = obj{"last_poll": checked, "sources": r.Sources, "skipped": q.get("skipped:" + r.key()), "cursor": q.get("events:" + r.key()), "checked": q.get("last-events:" + r.key())}
			}
		}
		fmt.Println(ticketData(obj{"running": q.active(), "jobs": js, "warnings": warnings, "sources": sources}))
		return
	}
	fmt.Printf("Factory %s · running=%v · tasks=%d\n", pilotVersion, q.active(), len(js))
	for _, r := range rs {
		if s := q.get("skipped:" + r.key()); s != "" {
			fmt.Println("Last skipped:", r.ID, s)
		}
	}
	for _, w := range warnings {
		fmt.Println("Warning:", w)
	}
	for _, j := range js {
		fmt.Printf("%s  %s  %q  action=%s  attempts=%d  tokens=%d\n", j.Key, j.State, j.Reason, j.Action, j.Attempts, j.Tokens)
		fmt.Println(" ", j.settings(), j.trace())
		if j.Thread != "" {
			fmt.Printf("  Codex %s  %q\n", j.Thread, j.Path)
		}
		if j.Next != "" {
			fmt.Printf("  next=%q  evidence=%q\n", j.Next, j.Evidence)
		}
	}
}

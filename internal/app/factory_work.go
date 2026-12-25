package app

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"
)

// Only the scheduler and explicit managed launches establish identity.
// A hook can update an existing binding, never create one.
const workSchema = `
CREATE TABLE IF NOT EXISTS pads(root TEXT,id TEXT,goal TEXT,status TEXT DEFAULT 'active',stamp INTEGER,PRIMARY KEY(root,id));
CREATE TABLE IF NOT EXISTS members(root TEXT,job TEXT,id TEXT,PRIMARY KEY(root,job));
CREATE TABLE IF NOT EXISTS notes(root TEXT,id TEXT,kind TEXT,body TEXT,stamp INTEGER);
CREATE TABLE IF NOT EXISTS bindings(root TEXT,job TEXT,client TEXT,sid TEXT,parent TEXT,activity TEXT,stamp INTEGER,PRIMARY KEY(client,sid));
CREATE TABLE IF NOT EXISTS children(sid TEXT PRIMARY KEY,ancestor TEXT,stage TEXT,attempt INTEGER,model TEXT);
CREATE TABLE IF NOT EXISTS consumption(client TEXT,sid TEXT,stage TEXT,attempt INTEGER,model TEXT,uncached INTEGER,cached INTEGER,output INTEGER,PRIMARY KEY(client,sid,stage,attempt,model));
CREATE TRIGGER IF NOT EXISTS pad_update AFTER INSERT ON notes BEGIN UPDATE pads SET stamp=NEW.stamp WHERE root=NEW.root AND id=NEW.id; END;
CREATE TABLE IF NOT EXISTS reviews(root TEXT,id TEXT,dispatch TEXT,PRIMARY KEY(root,id,dispatch));
`

var workID = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$")

const workUsage = `wh factory work render | reconcile ID | new ID GOAL | link ID JOB | state ID active|decision|acceptance|blocked|done | scope|decision|progress|proof|blocker|next|result ID TEXT | child CLIENT REGISTERED_PARENT CHILD | attach ID CLIENT NEW_MANAGED_SESSION`

func (q queue) member(root, key string) string {
	var id string
	e := q.QueryRow("SELECT id FROM members WHERE root=? AND job=?", root, key).Scan(&id)
	if !errors.Is(e, sql.ErrNoRows) {
		must(e)
	}
	return id
}
func (q queue) track(root string, j factoryJob) string {
	if id := q.member(root, j.Key); id != "" {
		return id
	}
	identity := j.Key
	if j.Route != "" && j.Issue != "" {
		identity = j.Route + "\x00" + j.Issue
	}
	id := fmt.Sprintf("job-%x", sha256.Sum256([]byte(identity)))[:20]
	for _, old := range q.list() {
		if old.Route == j.Route && old.Issue == j.Issue && j.Issue != "" {
			if linked := q.member(root, old.Key); linked != "" {
				id = linked
				break
			}
		}
	}
	tx, e := q.Begin()
	must(e)
	defer tx.Rollback()
	_, e = tx.Exec("INSERT OR IGNORE INTO pads(root,id,goal,stamp) VALUES(?,?,?,?)", root, id, j.Issue+" · "+j.Flow, time.Now().Unix())
	must(e)
	_, e = tx.Exec("INSERT OR IGNORE INTO members VALUES(?,?,?)", root, j.Key, id)
	must(e)
	must(tx.Commit())
	return q.member(root, j.Key)
}
func (q queue) bindWork(root, job, client, sid, parent string) error {
	if (client != "codex" && client != "opencode") || !workID.MatchString(sid) || job == "" {
		return errors.New("invalid managed session")
	}
	var prior string
	if q.QueryRow("SELECT job FROM bindings WHERE root=? AND client=? AND sid=? AND parent=?", root, client, sid, parent).Scan(&prior) == nil && prior != job {
		if id := q.member(root, prior); id != "" && id == q.member(root, job) {
			return nil
		}
	}
	res, e := q.Exec(`INSERT INTO bindings VALUES(?,?,?,?,?,'registered',?) ON CONFLICT(client,sid) DO UPDATE SET job=excluded.job WHERE root=excluded.root AND job=excluded.job AND parent=excluded.parent`, root, job, client, sid, parent, time.Now().Unix())
	if e != nil {
		return e
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return errors.New("session already bound")
	}
	return nil
}
func (q queue) activity(root, client, sid, kind string) {
	switch kind {
	case "SessionStart", "Stop", "UserPromptSubmit", "context", "session.idle":
	default:
		return
	}
	var job string
	if q.QueryRow("SELECT job FROM bindings WHERE root=? AND client=? AND sid=?", root, client, sid).Scan(&job) != nil {
		return
	}
	_, _ = q.Exec("UPDATE bindings SET activity=?,stamp=? WHERE client=? AND sid=? AND activity<>?", kind, time.Now().Unix(), client, sid, kind)
}

type tokenTotals struct{ TotalTokens, InputTokens, CachedInputTokens, OutputTokens int64 }

// Allocate only positive deltas of cumulative thread counters. Missing fields
// stay unknown. A reset without a new session identity cannot prove new usage.
func (q queue) usage(client, sid, stage string, attempt int, model string, t tokenTotals) error {
	if t.InputTokens < t.CachedInputTokens || t.CachedInputTokens < 0 || t.OutputTokens < 0 || t.InputTokens+t.OutputTokens == 0 {
		return nil
	}
	_, e := q.Exec(`INSERT INTO consumption
 SELECT ?,?,?,?,?,max(0,?-coalesce(sum(uncached),0)),max(0,?-coalesce(sum(cached),0)),max(0,?-coalesce(sum(output),0))
 FROM consumption WHERE client=? AND sid=?
 HAVING EXISTS(SELECT 1 FROM bindings WHERE client=? AND sid=?)
 ON CONFLICT(client,sid,stage,attempt,model) DO UPDATE SET uncached=uncached+excluded.uncached,cached=cached+excluded.cached,output=output+excluded.output`,
		client, sid, stage, attempt, model, t.InputTokens-t.CachedInputTokens, t.CachedInputTokens, t.OutputTokens, client, sid, client, sid)
	return e
}

func workCLI(args []string) error {
	if len(args) == 0 {
		return errors.New(workUsage)
	}
	cwd, e := os.Getwd()
	if e != nil {
		return e
	}
	s, e := openSession(cwd)
	if e != nil {
		return e
	}
	q, e := openQueue()
	if e != nil {
		return e
	}
	defer q.Close()
	if e = q.editWork(s.Root, args); e != nil {
		return e
	}
	return q.renderWork(s.Root)
}
func (q queue) editWork(root string, args []string) error {
	if len(args) == 1 && args[0] == "render" {
		return nil
	}
	if len(args) == 2 && args[0] == "reconcile" {
		return q.reconcileWork(root, args[1])
	}
	if len(args) < 3 {
		return errors.New(workUsage)
	}
	op, id, v := args[0], args[1], strings.TrimSpace(strings.Join(args[2:], " "))
	if !workID.MatchString(id) || v == "" || len(v) > 4096 {
		return errors.New(workUsage)
	}
	now := time.Now().Unix()
	if op == "new" {
		if strings.HasPrefix(id, "job-") {
			return errors.New("reserved id")
		}
		_, e := q.Exec("INSERT INTO pads(root,id,goal,stamp) VALUES(?,?,?,?)", root, id, v, now)
		return e
	}
	if op == "child" && len(args) == 4 {
		var job string
		if e := q.QueryRow("SELECT job FROM bindings WHERE root=? AND client=? AND sid=?", root, id, args[2]).Scan(&job); e != nil {
			return errors.New("unknown parent")
		}
		return q.bindWork(root, job, id, args[3], args[2])
	}
	var status string
	if e := q.QueryRow("SELECT status FROM pads WHERE root=? AND id=?", root, id).Scan(&status); e != nil {
		return errors.New("unknown work")
	}
	switch op {
	case "attach":
		if len(args) != 4 {
			return errors.New(workUsage)
		}
		job := "local:" + id
		_, e := q.Exec("INSERT OR IGNORE INTO members VALUES(?,?,?)", root, job, id)
		if e != nil {
			return e
		}
		return q.bindWork(root, job, args[2], args[3], "")
	case "link":
		for _, j := range q.list() {
			if j.Key != v || !strings.HasPrefix(j.Route, root+"|") {
				continue
			}
			old := q.member(root, v)
			if strings.HasPrefix(id, "job-") {
				return errors.New("link into a named workpad")
			}
			if old == id {
				return nil
			}
			if old != "" && !strings.HasPrefix(old, "job-") {
				return errors.New("already linked")
			}
			tx, e := q.Begin()
			if e != nil {
				return e
			}
			defer tx.Rollback()
			_, e = tx.Exec("INSERT OR REPLACE INTO members VALUES(?,?,?)", root, v, id)
			if e != nil {
				return e
			}
			if old != "" {
				for _, query := range []string{"UPDATE members SET id=? WHERE root=? AND id=?", "UPDATE notes SET id=? WHERE root=? AND id=?", "UPDATE reviews SET id=? WHERE root=? AND id=?", "DELETE FROM pads WHERE ?<>'' AND root=? AND id=?"} {
					if _, e = tx.Exec(query, id, root, old); e != nil {
						return e
					}
				}
			}
			return tx.Commit()
		}
		return errors.New("unknown workspace job")
	case "state":
		switch v {
		case "active", "decision", "acceptance", "blocked", "done":
		default:
			return errors.New(workUsage)
		}
		_, e := q.Exec("UPDATE pads SET status=?,stamp=? WHERE root=? AND id=?", v, now, root, id)
		return e
	case "scope", "decision", "progress", "proof", "blocker", "next", "result":
		_, e := q.Exec("INSERT INTO notes VALUES(?,?,?,?,?)", root, id, op, v, now)
		return e
	}
	return errors.New(workUsage)
}

// Review capacity belongs to the assignment, independent of workflow counters.
func (q queue) dispatchWork(r route, j *factoryJob, pol policy) error {
	id := q.track(r.Root, *j)
	if err := q.bindWork(r.Root, j.Key, "codex", j.Thread, ""); err != nil {
		return err
	}
	j.Targeted = false
	if pol.FullReviews <= 0 {
		return nil
	}
	res, err := q.Exec(`INSERT INTO reviews SELECT ?,?,? WHERE (SELECT count(*) FROM reviews WHERE root=? AND id=?)<?`, r.Root, id, rand.Text(), r.Root, id, pol.FullReviews)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	j.Targeted = n == 0
	return err
}

// A successful spawn from this job is a capability. Other collab messages
// (including sendInput to a pre-existing thread) never establish ownership.
func (q queue) observeChild(root string, j factoryJob, msg envelope) {
	p := msg.Params
	var job string
	if p.ThreadID == "" || q.QueryRow("SELECT job FROM bindings WHERE root=? AND client='codex' AND sid=?", root, p.ThreadID).Scan(&job) != nil {
		return
	}
	if job != j.Key {
		if id := q.member(root, job); id == "" || id != q.member(root, j.Key) {
			return
		}
	}
	stage, attempt := j.step(), j.Attempts
	if p.ThreadID != j.Thread {
		var model string
		if q.QueryRow("SELECT stage,attempt,model FROM children WHERE sid=? AND ancestor=?", p.ThreadID, j.Thread).Scan(&stage, &attempt, &model) != nil {
			return
		}
		if msg.Method == "thread/tokenUsage/updated" {
			_ = q.usage("codex", p.ThreadID, stage, attempt, model, p.TokenUsage.Total)
			return
		}
	}
	it := p.Item
	if msg.Method != "item/completed" || it.Type != "collabAgentToolCall" || it.Tool != "spawnAgent" || it.Status != "completed" || it.SenderThreadID != p.ThreadID {
		return
	}
	for _, id := range it.ReceiverThreadIDs {
		if id != p.ThreadID {
			if q.bindWork(root, j.Key, "codex", id, p.ThreadID) == nil {
				_, _ = q.Exec("INSERT OR IGNORE INTO children VALUES(?,?,?,?,?)", id, j.Thread, stage, attempt, it.Model)
			}
		}
	}
}

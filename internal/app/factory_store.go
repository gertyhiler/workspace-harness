package app

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	_ "modernc.org/sqlite"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type factoryJob struct {
	Targeted  bool            `json:",omitempty"`
	Previous  json.RawMessage `json:"CI,omitempty"`
	Run       *processRun     `json:",omitempty"`
	CardHead  string          `json:",omitempty"`
	QueryRule string          `json:",omitempty"`
	selection
	ReviewRounds                                                                     int
	AwaitPR                                                                          bool
	ReviewSHA, Implementer, ReviewThread                                             string
	InitialBranch, TreeID                                                            string
	Request                                                                          *eventRun
	Event                                                                            *eventRun
	WorkflowHash                                                                     string
	ManualPolicy                                                                     policy
	DecisionTurn                                                                     string
	NoteID, BeforeNote                                                               int
	Key, Route, Issue, Flow, State, Reason, Branch, Path, Thread, Turn, Base, Policy string
	Evidence, Next, LastError, Action                                                string
	Auto, Boost, Cleaned                                                             bool
	Attempts, Failures, MR                                                           int
	Created, Updated, Due, Started, Seconds, Tokens, Merged                          int64
}

func (j *factoryJob) state(s, note string) {
	j.State = s
	j.Reason = note
	j.Updated = time.Now().Unix()
}
func (j factoryJob) slot() bool {
	return j.State == "running" || j.State == "waiting_input" && j.Turn != ""
}

type queue struct{ *sql.DB }

func factoryDir() string { return filepath.Join(location("state"), "factory") }
func openQueue() (queue, error) {
	return openQueueAt(factoryDir())
}
func openQueueAt(dir string) (queue, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return queue{}, err
	}
	path := filepath.Join(dir, "queue.db")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return queue{}, err
	}
	f.Close()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return queue{}, err
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`PRAGMA busy_timeout=5000;
 CREATE TABLE IF NOT EXISTS jobs (id TEXT PRIMARY KEY, data TEXT NOT NULL, action TEXT DEFAULT '');
 CREATE TABLE IF NOT EXISTS meta (id TEXT PRIMARY KEY, value TEXT NOT NULL);` + workSchema)
	if err != nil {
		db.Close()
		return queue{}, err
	}
	return queue{db}, nil
}
func must(err error) {
	if err != nil {
		panic(fmt.Errorf("factory storage: %w", err))
	}
}
func (q queue) get(k string) string {
	var v string
	err := q.QueryRow("SELECT value FROM meta WHERE id=?", k).Scan(&v)
	if !errors.Is(err, sql.ErrNoRows) {
		must(err)
	}
	return v
}
func (q queue) set(k, v string) {
	_, e := q.Exec("INSERT OR REPLACE INTO meta VALUES (?,?)", k, v)
	must(e)
}
func (q queue) save(j factoryJob) {
	j.Action = ""
	data, e := json.Marshal(j)
	must(e)
	_, e = q.Exec("INSERT INTO jobs(id,data) VALUES (?,?) ON CONFLICT(id) DO UPDATE SET data=excluded.data", j.Key, string(data))
	must(e)
}
func (q queue) list() []factoryJob {
	rows, e := q.Query("SELECT data,action FROM jobs ORDER BY rowid")
	must(e)
	defer rows.Close()
	var js []factoryJob
	for rows.Next() {
		var b []byte
		var a string
		must(rows.Scan(&b, &a))
		var j factoryJob
		must(json.Unmarshal(b, &j))
		j.Action = a
		js = append(js, j)
	}
	must(rows.Err())
	return js
}
func (q queue) action(key, action string) error {
	if action == "resume" || action == "fresh" {
		for _, j := range q.list() {
			if j.Key == key && (j.Turn != "" || j.State == "running" || j.Cleaned) {
				return errors.New("inspect live thread or removed checkout first")
			}
		}
	}
	res, e := q.Exec("UPDATE jobs SET action=? WHERE id=? AND action IN ('','boost',?)", action, key, action)
	if e != nil {
		return e
	}
	n, e := res.RowsAffected()
	if e != nil || n != 1 {
		return errors.New("unknown task key or pending action")
	}
	return nil
}
func (q queue) enqueue(r route, id, flow string, auto bool) (string, error) {
	return q.enqueueWith(r, id, flow, auto, selection{})
}

func (q queue) enqueueWith(r route, id, flow string, auto bool, choice selection) (string, error) {
	if r.author(flow) && !r.supportsImplementation() {
		return "", errors.New("unsupported implementation handoff")
	}
	if auto && r.Text[flow] == "" {
		return "", errors.New("unknown workflow")
	}
	key := r.Workspace + "/" + r.ID + "/" + id + "/" + flow
	if choice.CandidateMR > 0 {
		key += fmt.Sprintf("/mr-%d/%s", choice.CandidateMR, choice.CandidateSHA)
	}
	if !auto && r.Steps[flow].Kind == "verdict" {
		base := key
		count := 0
		for _, old := range q.list() {
			if old.Key != base && !strings.HasPrefix(old.Key, base+"/attempt-") {
				continue
			}
			if old.Route != r.key() || old.Policy != r.digest() {
				return "", errors.New("prior assessment policy changed")
			}
			if old.Action != "" || old.Turn != "" || old.Run != nil && old.Run.Publishing || old.State != "completed" && old.State != "failed" && old.State != "waiting_input" && old.State != "cancelled" {
				return old.Key, nil
			}
			count++
		}
		if count > 0 {
			key = fmt.Sprintf("%s/attempt-%d", base, count+1)
		}
	}
	if auto && r.author(flow) {
		for _, other := range q.list() {
			if other.Key != key && other.Route == r.key() && other.Issue == id && other.Run != nil && other.Run.Returning && other.State != "completed" && other.State != "cancelled" && other.State != "withdrawn" {
				return other.Key, nil
			}
		}
	}
	now := time.Now().Unix()
	j := factoryJob{selection: choice, Key: key, Issue: id, Flow: flow, Auto: auto, Route: r.key(), Created: now, Policy: r.digest()}
	if r.Text[flow] == "" {
		effective, hash, e := r.manual(flow)
		if e != nil {
			return "", e
		}
		j.WorkflowHash = hash
		j.ManualPolicy = effective.Flows[flow]
		r = effective
	}
	wantsMR := strings.Contains(r.Text[flow], "{mr.iid}")
	wantsSHA := strings.Contains(r.Text[flow], "{mr.sha}")
	if k := r.Steps[flow].Kind; k == "deploy" || k == "notify" || k == "handoff" {
		return "", errors.New("protected transition")
	} else if k == "verdict" {
		wantsMR, wantsSHA = true, true
	}
	if wantsMR != wantsSHA || wantsMR != (choice.CandidateMR > 0) {
		return "", errors.New("candidate workflows require both {mr.iid} and {mr.sha} with --mr and --sha")
	}
	j.selectPolicy(r.Flows[flow])
	j.state("queued", "awaiting slot")
	data, e := json.Marshal(j)
	if e != nil {
		return "", e
	}
	res, e := q.Exec("INSERT OR IGNORE INTO jobs(id,data) VALUES (?,?)", key, string(data))
	if e != nil {
		return "", e
	}
	if n, _ := res.RowsAffected(); n == 0 {
		for _, old := range q.list() {
			if old.Key == key {
				if old.Route != r.key() {
					return "", errors.New("duplicate workspace ID")
				}
				if choice.Model != "" && choice.Model != old.Model || choice.Effort != "" && choice.Effort != old.Effort {
					return "", fmt.Errorf("existing job %s already has %s", key, old.settings())
				}
				if auto && (old.State == "withdrawn" || old.State == "completed") && old.Policy == r.digest() {
					return key, q.action(key, "reopen")
				}
				return key, nil
			}
		}
	}
	return key, nil
}

func (j factoryJob) trace() string {
	source := "manual"
	if j.Auto {
		source = "trigger"
	}
	run := j.Event
	if run == nil {
		run = j.Request
	}
	if run != nil {
		source = fmt.Sprintf("%s:%d rule=%s session=%s", run.Source.Kind, run.Source.ID, run.Rule, run.Session)
	}
	return fmt.Sprintf("source=%s branch=%q MR=%d thread=%q", source, j.Branch, j.MR, j.Thread)
}

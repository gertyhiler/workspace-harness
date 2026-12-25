package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Reconciliation is read-only outside the local projection. In particular
// it must never call verify, publish, transition or repair a checkout.
func (q queue) reconcileWork(root, id string) error {
	if !workID.MatchString(id) {
		return os.ErrInvalid
	}
	rs := q.discover()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	found := false
	for _, j := range q.list() {
		if !strings.HasPrefix(j.Route, root+"|") || q.member(root, j.Key) != id {
			continue
		}
		found = true
		r, ok := rs[j.Route]
		observation := "policy changed or untrusted · verify manually"
		if ok && j.Policy == r.digest() {
			observation = "tracker unknown"
			if t, e := r.ticket(ctx, j.Issue); e == nil {
				observation = "tracker " + t.State + " " + t.Status
			}
			if j.Run != nil && j.MR > 0 {
				s, e := r.snapshot(ctx, j)
				if e != nil {
					observation += " · CI unknown"
				} else if s.Source == "" || s.Source != j.Run.Candidate.Source || s.Target != j.Run.Candidate.Target || s.Pipeline != j.Run.Candidate.Pipeline {
					observation += " · candidate changed or unavailable · prior proof invalid"
				} else {
					observation += fmt.Sprintf(" · %s → %s · CI %s %s", s.Source, s.Target, s.Pipeline, s.Result)
					if len(r.Steps[j.step()].Requires) > 0 {
						if r.proofs(ctx, j) != nil {
							observation += " · remote evidence unverified"
						} else {
							observation += " · required proofs checked"
						}
					}
				}
			}
		}
		if e := q.editWork(root, []string{"progress", id, r.ID + " " + j.Issue + " · " + observation}); e != nil {
			return e
		}
	}
	if !found {
		return errors.New("no linked jobs")
	}
	return nil
}

// Metadata hooks must not initialize storage or write anything for
// unregistered sessions. No text, tool calls or transcript paths accepted.
func workHook(root, client, sid, kind string) {
	path := filepath.Join(factoryDir(), "queue.db")
	if !workID.MatchString(sid) || !exists(path) {
		return
	}
	db, e := sql.Open("sqlite", "file:"+filepath.ToSlash(path)+"?mode=rw")
	if e != nil {
		return
	}
	defer db.Close()
	queue{db}.activity(root, client, sid, kind)
}

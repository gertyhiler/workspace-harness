package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Keep event cursors and queue identities. A config/DB interruption leaves an
// untrusted fingerprint, so discovery cannot run half-migrated policy.
func (q queue) migrateSelectors(ctx context.Context, root string, apply bool) error {
	if apply {
		unlock, e := inputLock(factoryDir(), "scheduler")
		if e != nil {
			return errors.New("stop scheduler before migration")
		}
		defer unlock()
	}
	old, e := readFactoryFile(root, "config.yaml", false)
	if e != nil {
		return e
	}
	next, e := readFactoryFile(root, "config.next.yaml", false)
	if e != nil {
		return e
	}
	rr, e := parseFactoryRoutes(root, next)
	if e != nil {
		return e
	}
	if len(rr) == 0 {
		return errors.New("empty migration")
	}
	seen := map[string]map[string]string{}
	prior := map[string]string{}
	policies := map[string]string{}
	for _, r := range rr {
		k := r.key()
		prior[k] = q.get("trust:" + k)
		if prior[k] == "" {
			return fmt.Errorf("%s: no prior trust, use init for a new route", r.ID)
		}
		policies[k] = r.digest()
		before := map[string]string{}
		if raw := q.get("seen:" + k); raw != "" && (json.Unmarshal([]byte(raw), &before) != nil || before == nil) {
			return errors.New("invalid prior membership")
		}
		m := map[string]string{}
		if len(r.Triggers) > 0 {
			m, e = r.scan(ctx)
			if e != nil {
				return fmt.Errorf("%s: %w", r.ID, e)
			}
		}
		seen[k] = m
		fmt.Println(r.ID, prior[k], "->", policies[k], "matches", len(m))
		for id, f := range m {
			if before[id] != f {
				fmt.Println("baseline only", r.ID, id, f)
			}
		}
		for id, f := range before {
			if m[id] != f {
				fmt.Println("leaving", r.ID, id, f)
			}
		}
	}
	rows, e := q.Query("SELECT id FROM meta WHERE id LIKE 'trust:%'")
	if e != nil {
		return e
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if e = rows.Scan(&id); e != nil {
			return e
		}
		if strings.HasPrefix(id, "trust:"+root+"|") && prior[strings.TrimPrefix(id, "trust:")] == "" {
			return errors.New("migration would drop a trusted route")
		}
	}
	if e = rows.Err(); e != nil {
		return e
	}
	if !apply {
		return nil
	}
	dir, e := os.MkdirTemp(factoryDir(), "migration-")
	if e != nil {
		return e
	}
	if e = atomic(filepath.Join(dir, "config.yaml"), old); e != nil {
		return e
	}
	if _, e = q.Exec("VACUUM INTO ?", filepath.Join(dir, "queue.db")); e != nil {
		return e
	}
	fmt.Println("backup", dir)
	check, e := readFactoryFile(root, "config.yaml", false)
	if e != nil || string(check) != string(old) {
		return errors.New("policy changed during migration")
	}
	jobs := q.list()
	tx, e := q.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	for _, j := range jobs {
		if prior[j.Route] == "" || prior[j.Route] != j.Policy {
			continue
		}
		j.Policy = policies[j.Route]
		if j.QueryRule != "" {
			j.Auto = true
			j.QueryRule = ""
		}
		data, e := json.Marshal(j)
		if e != nil {
			return e
		}
		if _, e = tx.Exec("UPDATE jobs SET data=? WHERE id=?", string(data), j.Key); e != nil {
			return e
		}
	}
	for k, m := range seen {
		for key, val := range map[string]string{"trust:" + k: policies[k], "seen:" + k: ticketData(m), "selector-time:" + k: ""} {
			if _, e = tx.Exec("INSERT OR REPLACE INTO meta VALUES (?,?)", key, val); e != nil {
				return e
			}
		}
	}
	path := filepath.Join(root, ".factory", "config.yaml")
	if e = atomic(path, next); e != nil {
		return e
	}
	if e = tx.Commit(); e != nil {
		return errors.Join(e, atomic(path, old))
	}
	return nil
}

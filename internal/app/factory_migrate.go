package app

import (
	"context"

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
	prior := map[string]string{}
	policies := map[string]string{}
	for _, r := range rr {
		k := r.key()
		prior[k] = q.get("trust:" + k)
		if prior[k] == "" {
			return fmt.Errorf("%s: no prior trust, use init for a new route", r.ID)
		}
		proof, e := r.priorDigest(old)
		if e != nil || proof != prior[k] {
			return fmt.Errorf("%s: migration would change trusted identity, workflow or permissions", r.ID)
		}
		policies[k] = r.digest()
		fmt.Println(r.ID, prior[k], "->", policies[k])
	}
	for _, j := range q.list() {
		if prior[j.Route] != "" && (j.Action != "" || j.Turn != "" || j.State == "waiting_external" || j.State == "running" || j.State == "retrying" || j.State == "queued" || j.Run != nil && j.Run.Wait != nil) {
			return fmt.Errorf("drain job %s before migration", j.Key)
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
	tx, e := q.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	for k, hash := range policies {
		res, err := tx.Exec("UPDATE meta SET value=? WHERE id=? AND value=?", hash, "trust:"+k, prior[k])
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return errors.New("trust changed before migration")
		}
		if _, err = tx.Exec("UPDATE jobs SET data=json_set(data,'$.Policy',?) WHERE json_extract(data,'$.Route')=? AND json_extract(data,'$.Policy')=?", hash, k, prior[k]); err != nil {
			return err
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

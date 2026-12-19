package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/gertyhiler/workspace-harness/internal/model"
	"go.yaml.in/yaml/v3"
)

type projectEdit struct {
	purge            bool
	s                *Session
	p                model.Project
	add              bool
	source, newGroup string
}

func (x projectEdit) check() error {
	p, s := x.p, x.s
	dest, e := model.Resolve(s.Root, p.Path)
	if e != nil || !s.allowed(dest) || model.Inside(dest, s.Dir) || model.Inside(s.Dir, dest) {
		return errors.New("invalid path or map boundary")
	}
	for _, b := range s.Registry {
		if model.Inside(dest, b.Root) || model.Inside(dest, b.Dir) {
			return errors.New("destination contains a workspace or map")
		}
	}
	for _, v := range s.M.Projects {
		if !x.add && p.ID == v.ID {
			continue
		}
		if model.Inside(dest, s.path(v)) || model.Inside(s.path(v), dest) {
			return fmt.Errorf("overlapping checkout: %s", v.ID)
		}
	}
	if x.add {
		if !model.ValidID(p.ID) || p.Name == "" || !model.ValidID(p.Role) || strings.TrimSpace(p.Description) == "" || (p.Checkout != "local" && !p.Remote()) {
			return errors.New("invalid project ID, role, description or checkout")
		}
		if exists(dest) {
			return errors.New("destination already exists")
		}
		if p.ID == s.M.ID || s.M.Find(p.ID).ID != "" || s.M.Groups[p.ID].ID != "" || p.ID == x.newGroup {
			return errors.New("ID already in use")
		}
		for _, part := range strings.Split(strings.ToLower(p.Path), "/") {
			if part == ".git" || part == ".workspace-harness" {
				return errors.New("reserved path")
			}
		}
		return nil
	}
	var refs []string
	for _, v := range s.M.Projects {
		if slices.Contains(v.Dependencies, p.ID) {
			refs = append(refs, v.ID)
		}
	}
	for id, g := range s.M.Groups {
		if g.Default == p.ID {
			refs = append(refs, "group "+id)
		}
	}
	if len(refs) > 0 {
		return fmt.Errorf("still referenced by %s", strings.Join(refs, ", "))
	}
	if p.Remote() || !exists(dest) {
		return nil
	}
	if primaryDir(dest) == "" || git(dest, "rev-parse", "--show-toplevel") != filepath.ToSlash(dest) {
		return errors.New("expected a primary Git checkout")
	}
	if p.Origin != "" && !originMatches(dest, p.Origin) {
		return errors.New("origin mismatch")
	}
	status, e := gitResult(dest, "status", "--porcelain", "--untracked-files=normal", "--ignore-submodules=none")
	if e != nil || status != "" {
		return errors.New("checkout dirty or unreadable")
	}
	list, e := gitResult(dest, "worktree", "list", "--porcelain", "-z")
	if e != nil || !strings.HasPrefix(list, "worktree ") || strings.Contains(list, "\x00worktree ") {
		return errors.New("linked worktrees or unknown worktree state")
	}
	pending, e := gitResult(dest, "rev-list", "--max-count=1", "HEAD", "--branches", "--not", "--remotes")
	if e != nil || pending != "" {
		return errors.New("local commits absent from remote-tracking refs or unknown Git state")
	}
	return nil
}

// Local-only pointers opt generated maps into write-through. A portable map
// cannot nominate a second write target.
func (x *projectEdit) targets() ([]string, string, map[string]string, error) {
	s := x.s
	dirs := []string{s.Dir}
	managed, err := canon(filepath.Join(location("config"), "maps", s.M.ID))
	if err != nil || !same(s.Dir, managed) {
		return dirs, "", nil, nil
	}
	prefix := filepath.Join(location("config"), "managed-maps", s.M.ID)
	receipt := prefix + ".json"
	if !exists(receipt) {
		return dirs, "", nil, nil
	}
	var digests map[string]string
	var source string
	if read(receipt, &digests) != nil || digests == nil || read(prefix+".source.json", &source) != nil || !filepath.IsAbs(source) {
		return nil, "", nil, errors.New("managed map requires a local managed-maps/<id>.source.json with its absolute source directory")
	}
	real, e := canon(source)
	if e != nil || real != source || same(source, s.Dir) {
		return nil, "", nil, errors.New("invalid map source")
	}
	m, e := model.Load(source, s.Root)
	if e != nil || m.ID != s.M.ID {
		return nil, "", nil, errors.New("source map unavailable or changed")
	}
	if !x.add {
		other := m.Find(x.p.ID)
		if other.File != x.p.File || other.Path != x.p.Path || other.Checkout != x.p.Checkout {
			return nil, "", nil, errors.New("source project changed")
		}
		if model.Fold(other.ID) != x.p.ID || (x.p.Origin != "" && other.Origin != x.p.Origin) {
			return nil, "", nil, errors.New("source identity differs")
		}
		if x.p.Origin == "" {
			x.p.Origin = other.Origin
		}
		if !other.Remote() && exists(s.path(x.p)) && other.Origin != "" && !originMatches(s.path(x.p), other.Origin) {
			return nil, "", nil, errors.New("source origin mismatch")
		}
	}
	return append(dirs, source), receipt, digests, nil
}

func createFile(file string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		return err
	}
	f, e := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	_, e = f.Write(data)
	e = errors.Join(e, f.Close())
	if e != nil {
		os.Remove(file)
	}
	return e
}

func (x projectEdit) run(w *wizard, apply bool) Result {
	s, p := x.s, x.p
	if err := x.check(); err != nil {
		return fail(5, err)
	}
	dirs, receipt, digests, e := x.targets()
	if e != nil {
		return fail(5, e)
	}
	if x.add {
		p.File = "projects/" + p.ID + ".yaml"
	}
	dest := s.path(p)
	move := !x.add && !p.Remote() && exists(dest)
	item := Item{"id": p.ID, "path": dest, "checkout": p.Checkout, "maps": dirs, "operation": "remove", "move_checkout": move}
	if x.add {
		item = Item{"id": p.ID, "path": dest, "checkout": p.Checkout, "group": p.Groups[0], "origin": p.Origin, "maps": dirs, "operation": "add"}
	}
	if x.purge && move {
		item["operation"] = "purge"
		item["permanent"] = true
	}
	if w != nil {
		fmt.Fprintln(w.out, s.M.ID, line(item))
		if x.add {
			apply = w.ask("Add project? y/n", "y") == "y"
		} else {
			label := "Type project ID to remove"
			if x.purge && move {
				label = "PERMANENT deletion: type project ID"
			}
			apply = w.ask(label, "") == p.ID
		}
		if w.err != nil || !apply {
			return result("cancelled", 1)
		}
	}
	if !apply {
		item["preview"] = true
		return ok(item)
	}
	unlock, e := lock("transfer-" + key(s.Root))
	if e != nil {
		return fail(5, e)
	}
	defer unlock()
	current, e := model.Load(s.Dir, s.Root)
	if e != nil || current.Digest != s.M.Digest {
		return fail(5, errors.New("map changed; retry"))
	}
	if e = x.check(); e != nil {
		return fail(5, e)
	}
	var proof string
	if x.purge && move {
		proof, e = purgeCheck(dest, x.p.Origin, "")
		if e != nil {
			return fail(5, e)
		}
	}
	files := map[string][]byte{p.File: nil}
	if x.add {
		var data map[string]any
		b, _ := json.Marshal(p)
		if e = json.Unmarshal(b, &data); e != nil {
			return fail(2, e)
		}
		files[p.File], e = yaml.Marshal(data)
		if e != nil {
			return fail(2, e)
		}
		if x.newGroup != "" {
			files["groups/"+x.newGroup+".yaml"], e = yaml.Marshal(map[string]string{"name": x.newGroup, "id": x.newGroup})
			if e != nil {
				return fail(2, e)
			}
		}
	}
	var recovery string
	if !x.add && (!x.purge || move) {
		base := filepath.Join(location("state"), "removed")
		if model.Inside(dest, base) {
			return fail(5, errors.New("recovery directory inside checkout"))
		}
		if e = os.MkdirAll(base, 0700); e != nil {
			return fail(1, e)
		}
		recovery, e = os.MkdirTemp(base, p.ID+"-")
		if e != nil {
			return fail(1, e)
		}
		if !x.purge {
			item["definitions"] = recovery
		}
	}
	var undo []func() error
	rollback := func(err error) Result {
		for i := len(undo) - 1; i >= 0; i-- {
			err = errors.Join(err, undo[i]())
		}
		return fail(1, err)
	}
	for _, dir := range dirs {
		for rel, data := range files {
			f, err := model.Resolve(dir, rel)
			if err != nil {
				return rollback(err)
			}
			if x.add {
				if err = createFile(f, data); err != nil {
					return rollback(err)
				}
				undo = append(undo, func() error { return os.Remove(f) })
				if receipt != "" && dir == s.Dir {
					digests[rel] = hash(data)
				}
			} else {
				old, err := os.ReadFile(f)
				if err != nil {
					return rollback(err)
				}
				if receipt != "" && dir == s.Dir {
					if digests[rel] != hash(old) {
						return rollback(errors.New("local project definition changed"))
					}
					delete(digests, rel)
				}
				if !x.purge {
					name := "project.yaml"
					if dir != s.Dir {
						name = "source.yaml"
					}
					if err = createFile(filepath.Join(recovery, name), old); err != nil {
						return rollback(err)
					}
				}
				if err = os.Remove(f); err != nil {
					return rollback(err)
				}
				undo = append(undo, func() error { return createFile(f, old) })
			}
		}
		updated, err := model.Load(dir, s.Root)
		if err != nil {
			return rollback(err)
		}
		if dir == s.Dir {
			s.M = updated
		}
	}
	if x.add && !p.Remote() {
		if e = cloneInto(x.source, dest); e != nil {
			return rollback(e)
		}
	} else if move {
		folder := recovery
		backup := filepath.Join(folder, "checkout")
		if e = os.Rename(dest, backup); e != nil {
			return rollback(e)
		}
		item["recovery"] = backup
		if x.purge {
			if _, err := purgeCheck(backup, x.p.Origin, proof); err != nil {
				restore := os.Rename(backup, dest)
				if restore == nil {
					os.Remove(folder)
				}
				return rollback(errors.Join(err, restore))
			}
		}
	}
	r := ok(item)
	if receipt != "" {
		if e = save(receipt, digests); e != nil {
			r.Code = 1
			r.Status = "partial"
			r.Warnings = append(r.Warnings, "map changed, receipt update failed: "+e.Error())
		}
	}
	if x.purge && move && r.Code == 0 {
		backup := item["recovery"].(string)
		if err := os.RemoveAll(backup); err != nil {
			r.Code = 1
			r.Status = "partial"
			r.Warnings = append(r.Warnings, "incomplete purge: "+err.Error())
		} else {
			os.Remove(filepath.Dir(backup))
			delete(item, "recovery")
			item["purged"] = true
		}
	}
	if _, e = s.scan(true); e != nil {
		r.Code = 1
		r.Status = "partial"
		r.Warnings = append(r.Warnings, "map changed, run wh scan: "+e.Error())
	}
	return r
}

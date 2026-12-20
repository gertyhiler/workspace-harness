package app

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"github.com/gertyhiler/workspace-harness/internal/model"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

type ownedInput struct {
	model.Effective
	Identity, MAC string
}
type inventory map[string]ownedInput
type inputJournal struct {
	Checkout, ID  string
	Owned, Before inventory
	Changed       map[string]bool
	Pending       string
	Staged        ownedInput
}

func (s *Session) inputDir() string {
	return filepath.Join(location("state"), "inputs", key(s.Root+"\x00"+s.Dir+"\x00"+s.M.ID))
}
func (s *Session) inputTrust() string { return filepath.Join(s.inputDir(), "trust.json") }

func (s *Session) verifiedTree(p model.Project, path string) string {
	root, e := model.Resolve(s.Root, p.Path)
	if p.Remote() || e != nil || !s.allowed(root) || primaryDir(root) == "" || git(root, "rev-parse", "--show-toplevel") != filepath.ToSlash(root) || p.Origin != "" && !originMatches(root, p.Origin) {
		return ""
	}
	if s.crossesBinding(path) {
		return ""
	}
	if owner := nearest(s.Registry, path).Root; owner != "" && owner != s.Root {
		return ""
	}
	if path != root && !linked(root, path) {
		return ""
	}
	real, e := canon(path)
	if e != nil || real != path {
		return ""
	}
	dot := filepath.Join(path, ".git")
	st, e := os.Lstat(dot)
	if e != nil || st.Mode()&os.ModeSymlink != 0 || fileIdentity(st) == "" {
		return ""
	}
	admin := filepath.FromSlash(git(path, "rev-parse", "--absolute-git-dir"))
	// Only standard Git administration directories can safely host private staging.
	if primaryDir(root) != filepath.Join(root, ".git") {
		return ""
	}
	if real, e := canon(admin); e != nil || real != admin {
		return ""
	}
	if path != root {
		if !model.Inside(filepath.Join(primaryDir(root), "worktrees"), admin) || git(path, "rev-parse", "--is-inside-work-tree") != "true" {
			return ""
		}
		back, e := os.ReadFile(filepath.Join(admin, "gitdir"))
		if e != nil || strings.TrimSpace(string(back)) != filepath.ToSlash(dot) {
			return ""
		}
	}
	info, e := os.Lstat(admin)
	if e != nil || !info.IsDir() {
		return ""
	}
	identity := path + "\x00" + admin + "\x00" + fileIdentity(st) + "\x00" + fileIdentity(info)
	if path != root {
		identity += fmt.Sprint(st.ModTime().UnixNano())
	}
	return key(identity)
}

type preparation struct {
	s                      *Session
	p                      model.Project
	tree, identity, secret string
	root                   *os.Root
}

// Access boundaries fail closed even on case-sensitive hosts so the same
// declaration cannot bypass a binding on a case-insensitive volume.
func overlapsInput(a, b string) bool {
	a, b = model.Fold(a), model.Fold(b)
	return model.Inside(a, b) || model.Inside(b, a)
}

func (s *Session) crossesBinding(path string) bool {
	for _, binding := range s.Registry {
		if binding.Root == s.Root || model.Inside(binding.Root, s.Root) && model.Inside(s.Root, path) {
			continue
		}
		if overlapsInput(path, binding.Root) {
			return true
		}
	}
	return false
}

func (c preparation) protected(path string) bool {
	for _, dir := range []string{primaryDir(c.s.path(c.p)), git(c.tree, "rev-parse", "--path-format=absolute", "--git-path", "hooks")} {
		if dir == "" || overlapsInput(dir, path) {
			return true
		}
	}
	return c.s.crossesBinding(path)
}

func (c preparation) allowedTarget(in model.Input) bool {
	if !in.Valid() {
		return false
	}
	parent := filepath.ToSlash(filepath.Dir(in.Target))
	if parent != "." {
		if _, e := model.Resolve(c.tree, parent); e != nil {
			return false
		}
	}
	path := filepath.Join(c.tree, in.Target)
	if c.protected(path) {
		return false
	}
	if b := nearest(c.s.Registry, path); b.Root != "" && b.Root != c.s.Root {
		return false
	}
	for d := filepath.Dir(path); d != c.tree; d = filepath.Dir(d) {
		if exists(filepath.Join(d, ".git")) {
			return false
		}
	}
	name := in.Target
	if in.Kind == "directory" {
		name += "/"
	}
	if _, e := gitResult(c.tree, "check-ignore", "-q", "--", name); e != nil {
		return false
	}
	tracked, e := gitResult(c.tree, "--literal-pathspecs", "ls-files", "-z", "--", in.Target)
	return e == nil && tracked == ""
}

func (c preparation) mac(data []byte) string {
	h := hmac.New(sha256.New, []byte(c.secret))
	h.Write(data)
	return fmt.Sprintf("%x", h.Sum(nil))
}
func readInput(root *os.Root, name string) ([]byte, error) {
	f, e := root.Open(name)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil || !info.Mode().IsRegular() || info.Size() > 16<<20 {
		return nil, errors.New("unsupported input")
	}
	b, e := io.ReadAll(io.LimitReader(f, 16<<20+1))
	if len(b) > 16<<20 {
		return nil, errors.New("input too large")
	}
	return b, e
}
func (c preparation) source(in model.Input) ([]byte, string) {
	if in.Kind == "directory" {
		return nil, ""
	}
	src, e := model.Resolve(c.s.Root, in.Source)
	if e != nil || !c.s.allowed(src) || c.protected(src) {
		return nil, "unsafe-source"
	}
	st, e := os.Lstat(src)
	if os.IsNotExist(e) {
		return nil, "missing-source"
	}
	if e != nil || !st.Mode().IsRegular() && !(in.Kind == "symlink" && st.IsDir()) || model.Inside(src, filepath.Join(c.tree, in.Target)) {
		return nil, "unsafe-source"
	}
	if in.Kind == "symlink" {
		return nil, ""
	}
	r, e := os.OpenRoot(c.s.Root)
	if e != nil {
		return nil, "unreadable-source"
	}
	defer r.Close()
	b, e := readInput(r, in.Source)
	if e != nil {
		return nil, "unreadable-source"
	}
	return b, ""
}
func modeOf(in model.Input) os.FileMode {
	v, _ := strconv.ParseUint(in.Mode, 8, 9)
	return os.FileMode(v)
}
func (c preparation) matches(x ownedInput, st os.FileInfo) bool {
	if x.Identity == "" || fileIdentity(st) != x.Identity {
		return false
	}
	switch x.Kind {
	case "copy":
		if !st.Mode().IsRegular() || st.Mode().Perm() != 0600 {
			return false
		}
		b, e := readInput(c.root, x.Target)
		return e == nil && c.mac(b) == x.MAC
	case "directory":
		return st.IsDir() && st.Mode().Perm() == modeOf(x.Input)
	case "symlink":
		link, e := c.root.Readlink(x.Target)
		return e == nil && link == filepath.Join(c.s.Root, x.Source)
	}
	return false
}

// Inspect without following a destination link. Unknown objects are never adopted.
func (c preparation) inspect(old, next ownedInput, rollback bool) (string, []byte) {
	in := next.Input
	if in.Kind == "" {
		in = old.Input
	}
	if !c.allowedTarget(in) {
		return "unsafe-target", nil
	}
	st, e := c.root.Lstat(in.Target)
	absent := os.IsNotExist(e)
	if !absent {
		if e != nil {
			return "unsafe-target", nil
		}
		if old.Kind == "" {
			return "unmanaged", nil
		}
		if !c.matches(old, st) {
			return "user-modified", nil
		}
	}
	if next.Kind == "" {
		if absent {
			return "forget", nil
		}
		if old.Kind == "directory" {
			f, e := c.root.Open(old.Target)
			if e != nil {
				return "unsafe-target", nil
			}
			_, e = f.Readdirnames(1)
			f.Close()
			if e != io.EOF {
				return "nonempty", nil
			}
		}
		return "remove", nil
	}
	b, problem := c.source(in)
	if problem == "missing-source" && old.Kind == "symlink" && !absent && old.Source == in.Source {
		return "broken-link", nil
	}
	if problem != "" {
		return problem, nil
	}
	if rollback && next.Kind == "copy" && c.mac(b) != next.MAC {
		return "previous-bytes-unavailable", nil
	}
	if absent {
		if old.Kind == "symlink" {
			return "missing-link", b
		}
		return "create", b
	}
	if old.Kind != next.Kind {
		return "type-conflict", nil
	}
	if old.Kind == "directory" && old.Mode != next.Mode {
		return "mode-conflict", nil
	}
	if next.Kind == "copy" && old.MAC != c.mac(b) {
		return "stale-copy", b
	}
	if next.Kind == "symlink" && old.Source != next.Source {
		return "retarget", b
	}
	return "healthy", nil
}

func (c preparation) change(old, next ownedInput, action string, b []byte, stage func(ownedInput) error) (ownedInput, error) {
	if action == "forget" {
		return next, nil
	}
	if action == "remove" {
		return next, c.root.Remove(old.Target)
	}
	// Never stage credential bytes in a working tree. Both descriptors remain
	// pinned through publication. A cross-device rename fails without fallback.
	admin := git(c.tree, "rev-parse", "--absolute-git-dir")
	staging, e := os.OpenRoot(admin)
	if e != nil {
		return next, e
	}
	defer staging.Close()
	from, e := staging.Open(".")
	if e != nil {
		return next, e
	}
	defer from.Close()
	to, e := c.root.Open(filepath.Dir(next.Target))
	if e != nil {
		return next, e
	}
	defer to.Close()
	tmp := "wh-input-" + rand.Text()
	switch next.Kind {
	case "directory":
		e = staging.Mkdir(tmp, modeOf(next.Input))
	case "symlink":
		e = staging.Symlink(filepath.Join(c.s.Root, next.Source), tmp)
	case "copy":
		e = writeExclusive(staging, tmp, b)
		next.MAC = c.mac(b)
	}
	if e != nil {
		return next, e
	}
	defer staging.Remove(tmp)
	if next.Kind == "directory" {
		if e = staging.Chmod(tmp, modeOf(next.Input)); e != nil {
			return next, e
		}
	}
	info, e := staging.Lstat(tmp)
	if e != nil {
		return next, e
	}
	next.Identity = fileIdentity(info)
	if e = stage(next); e != nil {
		return next, e
	}
	create := action == "create" || action == "missing-link"
	if !create {
		st, e := c.root.Lstat(next.Target)
		if e != nil || !c.matches(old, st) {
			return next, errors.New("destination changed")
		}
	}
	e = placeInput(int(from.Fd()), tmp, int(to.Fd()), filepath.Base(next.Target), create)
	return next, e
}

func writeExclusive(root *os.Root, name string, data []byte) error {
	f, e := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	_, e = f.Write(data)
	e = errors.Join(e, f.Close())
	if e != nil {
		root.Remove(name)
	}
	return e
}

func issue(r *Result, msg string) {
	r.Code = 5
	r.Status = "degraded"
	r.Warnings = append(r.Warnings, msg)
}

func (s *Session) prepare(p model.Project, tree string, want map[string]model.Effective, o Options, doctor bool) Result {
	r := ok()
	id := s.verifiedTree(p, tree)
	if id == "" {
		return fail(5, fmt.Errorf("%s: unverified checkout or unsupported platform", p.ID))
	}
	file := filepath.Join(s.inputDir(), p.ID, id+".json")
	if !o.Dry {
		unlock, e := inputLock(s.inputDir(), id)
		if e != nil {
			return fail(5, e)
		}
		defer unlock()
	}
	j := inputJournal{Checkout: id, Owned: inventory{}}
	if exists(file) && (read(file, &j) != nil || j.Checkout != id || j.Owned == nil) {
		return fail(5, errors.New("invalid input journal"))
	}
	rollback := o.Rollback != ""
	if rollback && o.Rollback != j.ID {
		return r
	}
	root, e := os.OpenRoot(tree)
	if e != nil {
		return fail(5, e)
	}
	defer root.Close()
	c := preparation{s, p, tree, id, "", root}
	if read(s.inputTrust(), &c.secret) != nil || c.secret == "" {
		issue(&r, "review map and run wh worktree trust --apply")
		for _, k := range sortedKeys(want) {
			x := want[k]
			r.Items = append(r.Items, Item{"id": p.ID, "checkout": tree, "origin": x.Origin, "operation": x.Kind, "target": k, "status": "untrusted"})
		}
		return r
	}
	desired := inventory{}
	for k, v := range want {
		desired[k] = ownedInput{Effective: v}
	}
	if rollback {
		desired = j.Before
		r.Items = append(r.Items, Item{"rollback": j.ID, "checkout": tree})
	}
	if j.Pending != "" {
		k := j.Pending
		st, err := root.Lstat(k)
		previous := j.Owned[k]
		switch {
		case err == nil && j.Staged.Target == k && c.allowedTarget(j.Staged.Input) && c.matches(j.Staged, st):
			j.Owned[k] = j.Staged
		case os.IsNotExist(err):
			delete(j.Owned, k)
		case err == nil && previous.Target == k && c.allowedTarget(previous.Input) && c.matches(previous, st):
		default:
			return fail(5, fmt.Errorf("interrupted journal %s: inspect %s before recovery", j.ID, k))
		}
		r.Items = append(r.Items, Item{"interrupted": j.ID, "target": k})
		j.Pending = ""
		j.Staged = ownedInput{}
		if !o.Dry && save(file, j) != nil {
			return fail(5, errors.New("cannot recover journal"))
		}
	}
	var paths []string
	for k := range j.Owned {
		if _, ok := desired[k]; !ok && (!rollback || j.Changed[k]) {
			paths = append(paths, k)
		}
	}
	slices.Sort(paths)
	slices.Reverse(paths)
	paths = append(paths, sortedKeys(desired)...)
	started := false
	removing := map[string]bool{}
	for _, k := range paths {
		old, next := j.Owned[k], desired[k]
		x := next
		if x.Kind == "" {
			x = old
		}
		action, b := c.inspect(old, next, rollback)
		if action == "create" || action == "missing-link" {
			parent := filepath.ToSlash(filepath.Dir(k))
			if parent != "." {
				st, err := root.Lstat(parent)
				if err != nil && (!o.Dry || desired[parent].Kind != "directory") || err == nil && !st.IsDir() {
					action = "missing-or-unsafe-parent"
				}
			}
		}
		if o.Dry && action == "nonempty" {
			entries, e := fs.ReadDir(root.FS(), k)
			if e == nil && len(entries) > 0 {
				action = "remove"
				for _, entry := range entries {
					if !removing[k+"/"+entry.Name()] {
						action = "nonempty"
						break
					}
				}
			}
		}
		if action == "remove" {
			removing[k] = true
		}
		if action == "healthy" && !o.Dry && old.Effective != next.Effective {
			old.Effective = next.Effective
			j.Owned[k] = old
			if save(file, j) != nil {
				issue(&r, "journal update failed")
				break
			}
		}
		if action == "healthy" && !doctor {
			continue
		}
		item := Item{"id": p.ID, "checkout": tree, "identity": id, "operation": x.Kind, "target": k, "origin": x.Origin, "owned": old.Kind != "", "status": action}
		r.Items = append(r.Items, item)
		switch action {
		case "healthy":
			continue
		case "create", "missing-link", "remove", "forget", "stale-copy", "retarget":
			if doctor {
				issue(&r, "review wh sync --dry-run")
			}
		default:
			issue(&r, p.ID+": inspect "+k+" ("+action+")")
			continue
		}
		if o.Dry {
			continue
		}
		if !started {
			if !rollback {
				j.Before = inventory{}
				j.Changed = map[string]bool{}
				j.ID = "i" + key(rand.Text())
			}
			started = true
		}
		item["journal"] = j.ID
		if !rollback {
			j.Changed[k] = true
			if action != "create" && action != "missing-link" && action != "forget" {
				j.Before[k] = old
			}
		}
		j.Pending = k
		if save(file, j) != nil {
			issue(&r, "journal unavailable")
			break
		}
		check, data := c.inspect(old, next, rollback)
		current, loadErr := model.Load(s.Dir, s.Root)
		if loadErr != nil || current.Digest != s.M.Digest || check != action || !hmac.Equal(data, b) || s.verifiedTree(p, tree) != id {
			issue(&r, "checkout or inputs changed; inspect and retry")
			break
		}
		updated, err := c.change(old, next, action, b, func(x ownedInput) error { j.Staged = x; return save(file, j) })
		if err != nil {
			issue(&r, "write failed; check parent directories, permissions and link support")
			break
		}
		if updated.Kind == "" {
			delete(j.Owned, k)
		} else {
			j.Owned[k] = updated
		}
		j.Pending = ""
		j.Staged = ownedInput{}
		if save(file, j) != nil {
			issue(&r, "journal update failed")
			break
		}
	}
	if rollback && r.Code == 0 {
		j.ID = ""
		j.Before = nil
		j.Changed = nil
		if save(file, j) != nil {
			issue(&r, "journal update failed")
		}
	}
	return r
}

func combine(r *Result, extra Result) {
	r.Items = append(r.Items, extra.Items...)
	r.Warnings = append(r.Warnings, extra.Warnings...)
	if extra.Code != 0 {
		r.Code = extra.Code
		r.Status = extra.Status
	}
}
func (s *Session) reconcile(o Options, doctor bool) Result {
	r := ok()
	for _, p := range s.M.Projects {
		if p.Remote() {
			continue
		}
		want, e := s.M.EffectiveInputs(p)
		if e != nil && o.Rollback == "" {
			issue(&r, e.Error())
			continue
		}
		if len(want) == 0 && !exists(filepath.Join(s.inputDir(), p.ID)) {
			continue
		}
		root := s.path(p)
		if s.verifiedTree(p, root) == "" {
			issue(&r, p.ID+": unverified checkout or unsupported platform")
			continue
		}
		if doctor {
			s.checkInputHook(p, &r)
		}
		paths := trees(root)
		if len(paths) == 0 {
			issue(&r, p.ID+": cannot enumerate worktrees")
		}
		for _, path := range paths {
			combine(&r, s.prepare(p, path, want, o, doctor))
		}
	}
	if o.Rollback != "" && len(r.Items) == 0 {
		issue(&r, "unknown or superseded input journal")
	}
	return r
}

func (s *Session) syncAll(o Options) Result {
	if strings.HasPrefix(o.Rollback, "i") {
		if o.Dry || !model.ValidID(o.Rollback) {
			return fail(5, errors.New("expected latest input journal"))
		}
		return s.reconcile(o, false)
	}
	r := s.sync(o)
	if o.Rollback == "" && r.Code == 0 {
		combine(&r, s.reconcile(o, false))
	}
	return r
}

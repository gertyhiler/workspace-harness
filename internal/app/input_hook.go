package app

import (
	"bytes"
	"errors"
	"fmt"
	"github.com/gertyhiler/workspace-harness/internal/model"
	"os"
	"path/filepath"
	"strings"
)

func hookQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'" }
func (s *Session) hookPlan(p model.Project) (string, []byte, error) {
	root := s.path(p)
	path, e := gitResult(root, "rev-parse", "--path-format=absolute", "--git-path", "hooks/post-checkout")
	if e != nil || !filepath.IsAbs(path) {
		return "", nil, errors.New("unknown hooks path")
	}
	if v := git(root, "config", "--get", "core.hooksPath"); v != "" && !filepath.IsAbs(v) {
		return "", nil, errors.New("relative core.hooksPath: integrate manually or use wh sync")
	}
	dir := filepath.Dir(path)
	if !model.Inside(primaryDir(root), dir) && git(dir, "rev-parse", "--is-inside-work-tree") == "true" {
		return "", nil, errors.New("checkout-controlled hook directory; integrate manually")
	}
	if exists(dir) {
		real, e := canon(dir)
		if e != nil || real != dir {
			return "", nil, errors.New("unsafe hook directory")
		}
	} else if dir != filepath.Join(primaryDir(root), "hooks") {
		return "", nil, errors.New("missing custom hook directory")
	}
	exe, e := os.Executable()
	if e != nil {
		return "", nil, e
	}
	chain := ""
	backup := path + ".wh-original"
	if exists(backup) {
		st, err := os.Lstat(backup)
		if err != nil || !st.Mode().IsRegular() || st.Size() > 1<<20 {
			return "", nil, errors.New("unsafe hook backup")
		}
		oid := git(root, "hash-object", "--no-filters", "--", backup)
		if oid == "" {
			return "", nil, errors.New("cannot verify hook backup")
		}
		chain = fmt.Sprintf(`original=%s
if [ -L "$original" ] || [ ! -f "$original" ] || [ "$(git hash-object --no-filters -- "$original")" != %s ]; then
  echo 'WH hook backup missing or changed. Inspect post-checkout.' >&2
  exit 1
fi
if [ -x "$original" ]; then exec "$original" "$@"; fi`, hookQuote(backup), hookQuote(oid))
	}
	script := fmt.Sprintf(`#!/bin/sh
# Workspace Harness post-checkout
if [ "$3" = 1 ] && [ -z "$WH_PREPARING" ]; then
  WH_PREPARING=1 %s worktree post-checkout %s --cwd %s >/dev/null || echo 'WH preparation incomplete. Run wh sync --dry-run.' >&2
fi
%s
exit 0
`, hookQuote(exe), hookQuote(p.ID), hookQuote(s.Root), chain)
	return path, []byte(script), nil
}
func hookState(path string, script []byte) string {
	st, e := os.Lstat(path)
	if os.IsNotExist(e) && !exists(path+".wh-original") {
		return "absent"
	}
	if e != nil || !st.Mode().IsRegular() || st.Size() > 1<<20 {
		return "conflict"
	}
	b, e := os.ReadFile(path)
	if e != nil {
		return "conflict"
	}
	if bytes.Equal(b, script) && st.Mode()&0111 != 0 {
		return "installed"
	}
	if bytes.Contains(b, []byte("# Workspace Harness post-checkout")) || exists(path+".wh-original") {
		return "conflict"
	}
	return "existing"
}
func (s *Session) checkInputHook(p model.Project, r *Result) {
	path, b, e := s.hookPlan(p)
	state := "conflict"
	if e == nil {
		state = hookState(path, b)
	}
	r.Items = append(r.Items, Item{"id": p.ID, "hook": state})
	if state == "conflict" {
		issue(r, p.ID+": inspect core.hooksPath and post-checkout")
	}
}
func (s *Session) inputHook(p model.Project, action string, apply bool) Result {
	path, script, e := s.hookPlan(p)
	if e != nil {
		return fail(5, e)
	}
	if apply {
		unlock, e := lock(key(path))
		if e != nil {
			return fail(5, e)
		}
		defer unlock()
	}
	state := hookState(path, script)
	item := Item{"hook": path, "status": state, "action": action}
	if state == "conflict" {
		return fail(5, errors.New("hook conflict; inspect existing hook and backup"))
	}
	if !apply {
		return ok(item)
	}
	backup := path + ".wh-original"
	if action == "uninstall" {
		if state != "installed" {
			return ok(item)
		}
		if exists(backup) {
			e = os.Rename(backup, path)
		} else {
			e = os.Remove(path)
		}
	} else {
		if state == "installed" {
			return ok(item)
		}
		if !exists(s.inputTrust()) {
			return fail(5, errors.New("review map and run wh worktree trust --apply"))
		}
		if e = os.MkdirAll(filepath.Dir(path), 0700); e != nil {
			return fail(5, e)
		}
		if state == "existing" {
			if e = os.Link(path, backup); e != nil {
				return fail(5, e)
			}
		}
		_, script, e = s.hookPlan(p)
		if e == nil {
			e = installScript(path, script)
		}
		if e != nil && state == "existing" {
			os.Remove(backup)
		}
	}
	if e != nil {
		return fail(5, e)
	}
	item["status"] = hookState(path, script)
	return ok(item)
}
func installScript(path string, script []byte) error {
	f, e := os.CreateTemp(filepath.Dir(path), ".wh-hook-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	_, e = f.Write(script)
	if e = errors.Join(e, f.Chmod(0700), f.Close()); e != nil {
		return e
	}
	return os.Rename(f.Name(), path)
}

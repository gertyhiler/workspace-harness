package app

import (
	"context"
	"errors"
	"fmt"
	"github.com/gertyhiler/workspace-harness/internal/model"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

func transport(dir string, args ...string) error {
	return gitTransfer(dir, true, args...)
}
func gitTransfer(dir string, skipSmudge bool, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	disabled := filepath.Join(location("state"), "no-hooks")
	if exists(disabled) {
		return errors.New("unexpected hooks directory")
	}
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir, "-c", "core.hooksPath=" + disabled, "-c", "submodule.recurse=false", "-c", "fetch.recurseSubmodules=false", "-c", "http.followRedirects=false"}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	if skipSmudge {
		cmd.Env = append(cmd.Env, "GIT_LFS_SKIP_SMUDGE=1")
	}
	cmd.Env = slices.DeleteFunc(cmd.Env, func(v string) bool {
		return strings.HasPrefix(v, "GIT_DIR=") || strings.HasPrefix(v, "GIT_WORK_TREE=") || strings.HasPrefix(v, "GIT_COMMON_DIR=") || strings.HasPrefix(v, "GIT_INDEX_FILE=")
	})
	if e := cmd.Run(); e != nil {
		return errors.New("Git transfer failed (details suppressed)")
	}
	return nil
}
func cloneInto(source, target string) error {
	if exists(target) {
		return errors.New("destination exists")
	}
	parent := filepath.Dir(target)
	if e := os.MkdirAll(parent, 0755); e != nil {
		return e
	}
	tmp, e := os.MkdirTemp(parent, ".wh-clone-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(tmp)
	if e = transport(parent, "clone", "--no-local", "--no-recurse-submodules", "--", source, tmp); e != nil {
		return e
	}
	if exists(target) {
		return errors.New("destination changed")
	}
	return os.Rename(tmp, target)
}
func team(source, dir string, newRoot bool) Result {
	if !model.SafeOrigin(source) {
		if !newRoot || !directory(source) {
			return fail(2, errors.New("expected a credential-free remote or a local map repository"))
		}
		var e error
		source, e = canon(source)
		if e != nil {
			return fail(2, e)
		}
	}
	if newRoot && exists(dir) {
		return fail(5, errors.New("clone requires an absent destination"))
	}
	if !newRoot && !directory(dir) {
		return fail(3, errors.New("attach requires an existing directory"))
	}
	dest := filepath.Join(dir, ".workspace-harness")
	if e := cloneInto(source, dest); e != nil {
		return fail(1, e)
	}
	id, e := bind(dest, dir)
	if e != nil {
		return fail(2, fmt.Errorf("map cloned but unbound: %w", e))
	}
	return ok(Item{"id": id, "map": dest, "next": "wh bootstrap"})
}
func originMatches(path, origin string) bool {
	raw := git(path, "config", "--get-all", "remote.origin.url")
	return model.SafeOrigin(origin) && (raw == origin || (strings.HasPrefix(raw, "git@") && projectOrigin(raw) == origin))
}
func (s *Session) stamp(project string) string {
	return filepath.Join(location("state"), "freshness", key(s.Root), project+".json")
}

type observation struct {
	When   string `json:"last_success"`
	Failed bool   `json:"failed"`
	Source string `json:"source_digest"`
}

func (s *Session) observed(p model.Project) observation {
	var data observation
	if read(s.stamp(p.ID), &data) != nil || data.Source != key(p.Origin) {
		return observation{Source: key(p.Origin)}
	}
	return data
}
func (s *Session) transfer(o Options) Result {
	refresh := o.Args[0] == "refresh"
	if len(o.Args) > 2 || !refresh && len(o.Args) != 1 {
		return fail(2, errors.New("bootstrap [--apply] or refresh [PROJECT]"))
	}
	apply := o.Apply || refresh && !o.Dry
	if apply {
		unlock, e := lock("transfer-" + key(s.Root))
		if e != nil {
			return fail(5, e)
		}
		defer unlock()
	}
	r := ok()
	for _, p := range s.M.Projects {
		if len(o.Args) == 2 && o.Args[1] != p.ID {
			continue
		}
		if p.Remote() {
			item := s.item(p)
			item["state"] = "skipped"
			r.Items = append(r.Items, item)
			continue
		}
		path, e := model.Resolve(s.Root, p.Path)
		if e != nil || !s.allowed(path) {
			return fail(5, errors.New("unsafe project path"))
		}
		item := Item{"id": p.ID, "path": path}
		r.Items = append(r.Items, item)
		bad := func(msg string) { item["state"] = msg; r.Code = 1; r.Status = "incomplete" }
		if exists(path) {
			if !exists(filepath.Join(path, ".git")) {
				bad("unrelated destination")
				continue
			}
			if p.Origin != "" && !originMatches(path, p.Origin) {
				bad("origin mismatch")
				continue
			}
			if !refresh {
				item["state"] = "preserved"
				continue
			}
		} else if refresh {
			bad("missing checkout")
			continue
		}
		if p.Origin == "" {
			bad("no approved origin")
			continue
		}
		item["origin"] = p.Origin
		if refresh {
			item["state"] = "would fetch"
		} else {
			item["state"] = "would clone"
		}
		if !apply {
			continue
		}
		if refresh {
			e = transport(path, "fetch", "--no-tags", "--refmap=", "--no-recurse-submodules", "--no-write-fetch-head", "--no-auto-maintenance", "origin", "+refs/heads/*:refs/remotes/origin/*")
		} else {
			e = cloneInto(p.Origin, path)
		}
		obs := s.observed(p)
		obs.Failed = e != nil
		if e != nil {
			bad("transfer failed")
		} else {
			obs.When = time.Now().UTC().Format(time.RFC3339)
			item["state"] = "cloned"
			if refresh {
				item["state"] = "fetched"
			}
			item["last_success"] = obs.When
		}
		if save(s.stamp(p.ID), obs) != nil {
			bad("observation write failed")
		}
	}
	if len(o.Args) == 2 && len(r.Items) == 0 {
		return result("no match", 3)
	}
	return r
}

func (s *Session) doctor() Result {
	result := ok(Item{"map_digest": s.M.Digest, "binding": s.Root})
	warn := func(msg string) {
		result.Warnings = append(result.Warnings, msg)
		result.Code = 1
		result.Status = "degraded"
	}
	if _, e := exec.LookPath("git"); e != nil {
		warn("git unavailable")
	}
	var index struct{ Digest string }
	if read(filepath.Join(location("cache"), key(s.Root), "index.json"), &index) != nil || index.Digest != s.M.Digest {
		warn("index missing or out of date: wh scan")
	}
	for _, p := range s.M.Projects {
		if p.Remote() {
			result.Items = append(result.Items, s.item(p))
			continue
		}
		path := s.path(p)
		item := facts(path, true)
		item["id"] = p.ID
		result.Items = append(result.Items, item)
		if item["revision"] == nil {
			warn(p.ID + ": missing Git checkout")
			continue
		}
		if p.Origin != "" && !originMatches(path, p.Origin) {
			warn(p.ID + ": origin mismatch")
		}
		if n, _ := item["behind"].(int); n > 0 {
			warn(p.ID + ": behind tracking ref")
		}
		obs := s.observed(p)
		if obs.When != "" {
			item["last_contact"] = obs.When
		}
		if obs.Failed {
			warn(p.ID + ": last transfer failed")
		}
	}
	combine(&result, s.reconcile(Options{Dry: true}, true))
	plan := s.sync(Options{Dry: true})
	result.Items = append(result.Items, plan.Items...)
	if plan.Code != 0 {
		warn(strings.Join(plan.Warnings, ", "))
	} else if plan.Items[0]["changes"] != 0 {
		warn("profile differs: wh sync --dry-run")
	}
	for _, client := range []string{"codex", "opencode"} {
		a := adapter(Options{Args: []string{"adapter", "install", client}})
		state := "conflict"
		if a.Code == 0 {
			state = "missing"
			if a.Items[0]["status"] == "unchanged" {
				state = "installed"
			}
		} else {
			warn(client + ": adapter conflict")
		}
		result.Items = append(result.Items, Item{"adapter": client, "state": state})
	}
	return result
}

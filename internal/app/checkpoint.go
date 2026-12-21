package app

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Backup is independently opt-in per repository. A task branch may only
// receive already committed work. Never rewrite it with a synthetic tip.
func checkpoint(path, branch, head, pin, mode string) string {
	if !slices.Contains([]string{"local", "separate", "task"}, mode) || !safeCheckpoint(path, branch, head, pin) {
		return "blocked"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	run := func(dir string, in []byte, a ...string) ([]byte, bool) {
		cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, a...)...)
		cmd.Stdin = bytes.NewReader(in)
		cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
		out, e := cmd.Output()
		return out, e == nil
	}
	target := "refs/heads/" + branch
	tip := head
	if mode != "task" {
		private := "refs/wh/checkpoints/" + branch
		target = "refs/heads/checkpoint/" + branch
		old := git(path, "rev-parse", "--verify", private)
		parent := old
		if parent == "" {
			parent = head
		}
		// Compare tracked files only. Never collect untracked or ignored local inputs.
		patch, ok := run(path, nil, "diff", "--no-ext-diff", "--no-textconv", "--binary", parent, "--")
		if !ok {
			return "diff-failed"
		}
		tip = parent
		if len(patch) > 0 {
			temp, e := os.MkdirTemp("", "wh-checkpoint-")
			if e != nil {
				return "setup-failed"
			}
			defer os.Remove(temp)
			tmp := filepath.Join(temp, "tree")
			if !worktreeGit(path, "add", "--detach", tmp, parent) {
				return "setup-failed"
			}
			// Leave a failed or modified checkout registered for inspection.
			if _, ok = run(tmp, patch, "apply", "--index", "--binary", "-"); !ok {
				return "apply-failed"
			}
			if _, ok = run(tmp, nil, "commit", "-m", "chore: checkpoint tracked work"); !ok {
				return "commit-failed"
			}
			tip = git(tmp, "rev-parse", "HEAD")
			if tip == "" {
				return "commit-failed"
			}
			if _, ok = run(path, nil, "update-ref", private, tip, old); !ok {
				return "ref-changed"
			}
			if files, e := gitResult(tmp, "status", "--porcelain", "--ignored"); e != nil || files != "" || !worktreeGit(path, "remove", tmp) {
				return "inspect-temporary-checkout"
			}
		} else if old == "" {
			if _, ok = run(path, nil, "update-ref", private, head, ""); !ok {
				return "ref-changed"
			}
		}
		if mode == "local" {
			return "local"
		}
	}
	if !safeCheckpoint(path, branch, head, pin) {
		return "identity-changed"
	}
	if _, ok := run(path, nil, "-c", "push.followTags=false", "push", "--no-recurse-submodules", "origin", tip+":"+target); !ok {
		return "push-failed"
	}
	if v, e := gitResult(path, "ls-remote", "--heads", "origin", target); e != nil || v != tip+"\t"+target {
		return "unconfirmed"
	}
	return "published"
}
func safeCheckpoint(path, branch, head, pin string) bool {
	if pin == "" || branch == "" || head == "" || strings.HasPrefix(branch, "checkpoint/") || git(path, "symbolic-ref", "HEAD") != "refs/heads/"+branch || git(path, "rev-parse", "HEAD") != head {
		return false
	}
	for _, k := range []string{"GIT_DIR", "GIT_INDEX_FILE", "GIT_WORK_TREE", "GIT_COMMON_DIR"} {
		if os.Getenv(k) != "" {
			return false
		}
	}
	admin := git(path, "rev-parse", "--absolute-git-dir")
	if admin == "" {
		return false
	}
	for _, f := range []string{"locked", "codex-archive.config", "index.lock", "MERGE_HEAD", "rebase-merge", "rebase-apply", "CHERRY_PICK_HEAD", "REVERT_HEAD", "sequencer", "BISECT_START"} {
		if exists(filepath.Join(admin, f)) {
			return false
		}
	}
	origin := git(path, "remote", "get-url", "--all", "origin")
	return origin != "" && hash([]byte(origin)) == pin && git(path, "remote", "get-url", "--push", "--all", "origin") == origin && git(path, "config", "--bool", "remote.origin.mirror") != "true"
}

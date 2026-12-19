package app

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

// Check twice, before changing the map and after moving into private staging.
// Reuse the advertised refs only if the local refs still match exactly.
func purgeCheck(dir, origin, previous string) (string, error) {
	if origin == "" || !originMatches(dir, origin) || projectOrigin(origin) == "" {
		return "", errors.New("purge requires a matching, recorded origin")
	}
	if primaryDir(dir) == "" || !directory(filepath.Join(dir, ".git")) {
		return "", errors.New("purge requires a standalone checkout")
	}
	for _, marker := range []string{"MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD", "BISECT_START", "rebase-merge", "rebase-apply", "sequencer", "index.lock", "modules", "worktrees", "info/sparse-checkout"} {
		if exists(filepath.Join(dir, ".git", marker)) {
			return "", fmt.Errorf("purge blocked by .git/%s", marker)
		}
	}
	state, e := gitResult(dir, "status", "--porcelain", "--ignored=matching", "--untracked-files=all", "--ignore-submodules=none")
	if e != nil || state != "" {
		return "", errors.New("purge blocked by changes, ignored files or unreadable status")
	}
	files, e := gitResult(dir, "ls-files", "-v", "-z")
	if e != nil {
		return "", e
	}
	for _, f := range strings.Split(files, "\x00") {
		if f != "" && !strings.HasPrefix(f, "H ") {
			return "", errors.New("purge blocked by hidden index entries")
		}
	}
	branch, e := gitResult(dir, "symbolic-ref", "HEAD")
	if e != nil || !strings.HasPrefix(branch, "refs/heads/") {
		return "", errors.New("purge requires an attached branch")
	}
	refs, e := gitResult(dir, "for-each-ref", "--format=%(objectname) %(refname)")
	if e != nil || refs == "" {
		return "", errors.New("cannot verify local references")
	}
	proof := hash([]byte(branch + "\n" + refs))
	if previous != "" {
		if previous != proof {
			return "", errors.New("local references changed during removal")
		}
		return proof, nil
	}
	advertised, e := gitResult(dir, "ls-remote", "--refs", "origin", "refs/heads/*", "refs/tags/*")
	if e != nil || advertised == "" {
		return "", errors.New("cannot verify live origin; nothing removed")
	}
	remote := map[string]string{}
	for _, line := range strings.Split(advertised, "\n") {
		oid, ref, _ := strings.Cut(line, "\t")
		remote[ref] = oid
	}
	for _, line := range strings.Split(refs, "\n") {
		oid, ref, _ := strings.Cut(line, " ")
		if strings.HasPrefix(ref, "refs/remotes/") {
			continue
		}
		if !(strings.HasPrefix(ref, "refs/heads/") || strings.HasPrefix(ref, "refs/tags/")) || remote[ref] != oid {
			return "", fmt.Errorf("purge blocked: %s has no identical branch or tag at origin", ref)
		}
	}
	return proof, nil
}

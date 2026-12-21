package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
)

// Authorization is host-local. Neither a project file nor a tracker response can enroll a checkout.
type sweepPolicy struct {
	Digest      string
	Origins     map[string]string
	Pins        map[string]bool
	Checkpoints map[string]string
}
type observationWT struct {
	Fingerprint                      string
	Since                            time.Time
	CheckpointMode, CheckpointResult string
}
type sweepState struct {
	LastFull time.Time
	Seen     map[string]observationWT
	Notice   string
	Report   []Item
}

func (s *Session) sweepPaths() (string, string, string) {
	id := key(s.Root)
	return filepath.Join(location("config"), "worktrees", id+".json"), filepath.Join(location("state"), "worktrees", id+".json"), filepath.Join(location("state"), "schedules", "trees-"+id+".json")
}
func (s *Session) sweepWorktrees(o Options, bad Result) Result {
	a := o.Args[1:]
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		return fail(5, errors.New("worktree maintenance requires macOS or Linux"))
	}
	if len(a) == 0 || o.Apply && o.Dry || a[0] == "tick" && o.Dry {
		return bad
	}
	policy, report, receipt := s.sweepPaths()
	if o.Apply || a[0] == "tick" {
		unlock, e := inputLock(filepath.Dir(report), key(s.Root))
		if e != nil {
			return fail(5, e)
		}
		defer unlock()
	}
	var c sweepPolicy
	if exists(policy) && read(policy, &c) != nil {
		return fail(5, errors.New("invalid worktree policy"))
	}
	write := func() Result {
		if o.Apply {
			if e := save(policy, c); e != nil {
				return fail(1, e)
			}
		}
		return ok(Item{"apply": o.Apply, "policy": policy, "repositories": len(c.Origins), "pins": len(c.Pins), "report": report})
	}
	if c.Pins == nil {
		c.Pins = map[string]bool{}
	}
	if len(a) == 1 && a[0] == "enroll" {
		c.Digest = s.M.Digest
		c.Checkpoints = nil
		c.Origins = map[string]string{}
		for _, p := range s.M.Projects {
			if p.Remote() {
				continue
			}
			root := s.path(p)
			if !exists(filepath.Join(root, ".git")) || s.verifiedTree(p, root) == "" {
				continue
			}
			if h := originPin(root); h != "" && projectOrigin(git(root, "remote", "get-url", "origin")) != "" {
				c.Origins[root] = h
			}
		}
		return write()
	}
	if len(a) == 3 && (a[0] == "pin" || a[0] == "unpin") {
		if s.M.Find(a[1]).ID == "" || a[2] == "" {
			return bad
		}
		id := a[1] + ":" + a[2]
		if a[0] == "pin" {
			c.Pins[id] = true
		} else {
			delete(c.Pins, id)
		}
		return write()
	}
	if len(a) == 1 && a[0] == "unwatch" {
		return scheduleJob(Options{Args: []string{"schedule", "remove"}, Apply: o.Apply}, "wh-trees-"+key(s.Root), s.Root, "trees-"+s.M.Digest, receipt)
	}
	trusted := c.Digest != "" && c.Digest == s.M.Digest
	if !trusted && o.Apply {
		return fail(5, errors.New("review workspace and run wh worktree enroll --apply"))
	}
	if len(a) == 3 && a[0] == "checkpoint" {
		root := s.path(s.M.Find(a[1]))
		if c.Origins[root] == "" || originPin(root) != c.Origins[root] || !slices.Contains([]string{"off", "local", "separate", "task"}, a[2]) {
			return bad
		}
		if c.Checkpoints == nil {
			c.Checkpoints = map[string]string{}
		}
		c.Checkpoints[root] = a[2]
		return write()
	}
	if len(a) == 1 && a[0] == "watch" {
		return scheduleJob(Options{Args: []string{"schedule", "install"}, Apply: o.Apply}, "wh-trees-"+key(s.Root), s.Root, "trees-"+s.M.Digest, receipt)
	}
	event := len(a) == 2 && a[0] == "tick"
	if event {
		var rec scheduleRecord
		if !trusted || read(receipt, &rec) != nil || rec.Token != a[1] || a[1] != "trees-"+s.M.Digest {
			return fail(5, errors.New("maintenance registration changed"))
		}
		o.Apply = true
	} else if len(a) != 1 || a[0] != "sweep" {
		return bad
	}
	var prev sweepState
	if exists(report) && read(report, &prev) != nil {
		return fail(5, errors.New("invalid sweep state"))
	}
	now := time.Now().UTC()
	next := sweepState{Seen: map[string]observationWT{}, LastFull: prev.LastFull}
	daily := !event || now.Sub(prev.LastFull) >= 24*time.Hour || now.Before(prev.LastFull)
	if daily {
		next.LastFull = now
	}
	var notices []string
	r := ok()
	for _, p := range s.M.Projects {
		if p.Remote() {
			continue
		}
		root := s.path(p)
		if !exists(filepath.Join(root, ".git", "worktrees")) {
			continue
		}
		raw, err := gitResult(root, "worktree", "list", "--porcelain", "-z")
		if err != nil || raw == "" {
			issue(&r, p.ID+": inventory unavailable")
			continue
		}
		defaultBranch := strings.TrimPrefix(git(root, "symbolic-ref", "-q", "refs/remotes/origin/HEAD"), "refs/remotes/origin/")
		enrolled := trusted && c.Origins[root] != "" && c.Origins[root] == originPin(root)
		for _, record := range strings.Split(raw, "\x00\x00") {
			fields := strings.Split(record, "\x00")
			path := strings.TrimPrefix(fields[0], "worktree ")
			if path == "" || path == root {
				continue
			}
			branch, head := "", ""
			for _, v := range fields {
				if strings.HasPrefix(v, "branch refs/heads/") {
					branch = strings.TrimPrefix(v, "branch refs/heads/")
				}
				if strings.HasPrefix(v, "HEAD ") {
					head = strings.TrimPrefix(v, "HEAD ")
				}
			}
			item := Item{"id": p.ID, "checkout": path, "branch": branch, "head": head}
			id := key(path + "\x00" + p.ID)
			old := prev.Seen[id]
			status := "unverified"
			switch {
			case c.Pins[p.ID+":"+branch]:
				status = "pinned"
			case !exists(filepath.Join(path, ".git")):
				status = "missing"
			case branch == "":
				status = "detached"
			case protectedWorktree(branch, defaultBranch):
				status = "protected"
			case s.verifiedTree(p, path) == "" || head == "":
				status = "unverified"
			default:
				admin := git(path, "rev-parse", "--absolute-git-dir")
				dirty, err := gitResult(path, "status", "--porcelain", "-z", "--untracked-files=normal", "--ignore-submodules=none")
				ref := mainRef(root)
				remote := git(root, "rev-parse", "--verify", "refs/remotes/origin/"+branch+"^{commit}")
				fingerprint := key(record + "\x00" + dirty + "\x00" + remote + changeTimes(path, dirty))
				if old.Fingerprint != fingerprint || old.Since.IsZero() || old.Since.After(now) {
					old = observationWT{Fingerprint: fingerprint, Since: now}
				}

				idle := now.Sub(old.Since) >= 24*time.Hour
				item["idle"] = idle
				item["since"] = old.Since.Format(time.RFC3339)
				item["remote_head"] = remote
				item["main"] = ref
				switch {
				case err != nil || admin == "":
					status = "unverified"
				case exists(filepath.Join(admin, "locked")):
					status = "locked"
				case dirty != "":
					status = "dirty"
				case exists(filepath.Join(admin, "codex-archive.config")):
					status = "managed"
					if idle && o.Apply && enrolled {
						if !daily && prev.Seen[id].Fingerprint == fingerprint && !prev.Seen[id].Since.Add(24*time.Hour).After(prev.LastFull) {
							for _, v := range prev.Report {
								if v["checkout"] == path && v["status"] == "managed-review" {
									status = "managed-review"
								}
							}
							break
						}
						state := lookupReview(root, branch, head)
						if state != "open" && state != "merged" {
							status = "managed-review"
						}
					}

				case !enrolled:
					status = "not-enrolled"
				case ref == "":
					status = "unknown-base"
				case !o.Apply:
					status = "inspect"
				default:
					// Git metadata changes trigger reconciliation between full daily runs.
					prior := slices.IndexFunc(prev.Report, func(v Item) bool { return v["checkout"] == path })
					if !daily && prior >= 0 && prev.Seen[id].Fingerprint == fingerprint && prev.Report[prior]["main"] == ref && prev.Report[prior]["idle"] == idle && prev.Report[prior]["status"] != "active" && prev.Report[prior]["status"] != "removed" {
						status, _ = prev.Report[prior]["status"].(string)
					} else {
						status = s.disposition(currentChecks(), p, path, branch, head, ref, c.Origins[root], item)
					}
				}
				attention := idle && status != "open" && status != "removed" && status != "locked" && status != "active" && status != "managed"
				item["attention"] = attention
				mode := c.Checkpoints[root]
				if attention && enrolled && o.Apply && old.CheckpointMode != mode && (status == "dirty" || status == "no-matching-review" || status == "open-head-differs") && mode != "" && mode != "off" && inactiveTree(path) {
					old.CheckpointMode = mode
					old.CheckpointResult = checkpoint(path, branch, head, c.Origins[root], mode)
				}
				next.Seen[id] = old
				if old.CheckpointResult != "" {
					item["checkpoint"] = old.CheckpointResult
				}
				if attention {
					notices = append(notices, id+fingerprint+status)
				}
			}
			item["status"] = status
			r.Items = append(r.Items, item)
		}
	}
	if o.Apply {
		next.Report = r.Items
		slices.Sort(notices)
		if len(notices) > 0 {
			sig := key(strings.Join(notices, "\x00"))
			if sig == prev.Notice || desktopNotice(len(notices)) {
				next.Notice = sig
			} else {
				issue(&r, "desktop unavailable; inspect worktree report")
			}
		}
		if e := save(report, next); e != nil {
			return fail(1, e)
		}
	}
	return r
}

func desktopNotice(n int) bool {
	msg := fmt.Sprintf("%d worktrees need attention. See wh worktree report.", n)
	if runtime.GOOS == "darwin" {
		_, ok := probe("osascript", "-e", `display notification "`+msg+`" with title "Workspace Harness"`)
		return ok
	}
	_, ok := probe("notify-send", "Workspace Harness", msg)
	return ok || wslNotice(n)
}
func (s *Session) treeReport() Result {
	_, f, _ := s.sweepPaths()
	var x sweepState
	if read(f, &x) != nil {
		return fail(5, errors.New("run wh worktree sweep --apply first"))
	}
	return ok(x.Report...)
}

func changeTimes(path, status string) string {
	var b strings.Builder
	for _, line := range strings.Split(status, "\x00") {
		if len(line) > 1 && line[1] == ' ' {
			line = " " + line
		}
		if len(line) < 4 || !filepath.IsLocal(line[3:]) {
			continue
		}
		if st, e := os.Lstat(filepath.Join(path, line[3:])); e == nil {
			fmt.Fprintf(&b, "/%d:%d", st.ModTime().UnixNano(), st.Size())
		}
	}
	return b.String()
}

// WSL sessions often have no freedesktop notification daemon. Only a fixed
// message and a numeric count cross the host boundary.
func wslNotice(n int) bool {
	release, err := os.ReadFile("/proc/sys/kernel/osrelease")
	if err != nil || !strings.Contains(strings.ToLower(string(release)), "microsoft") {
		return false
	}
	_, ok := probe("/mnt/c/Windows/System32/WindowsPowerShell/v1.0/powershell.exe", "-NoProfile", "-NonInteractive", "-Command", fmt.Sprintf(`
$ErrorActionPreference='Stop'
[Windows.UI.Notifications.ToastNotificationManager,Windows.UI.Notifications,ContentType=WindowsRuntime] | Out-Null
[Windows.Data.Xml.Dom.XmlDocument,Windows.Data.Xml.Dom.XmlDocument,ContentType=WindowsRuntime] | Out-Null
$xml=New-Object Windows.Data.Xml.Dom.XmlDocument
$xml.LoadXml('<toast><visual><binding template="ToastGeneric"><text>Workspace Harness</text><text>%d worktrees need attention. See wh worktree report.</text></binding></visual></toast>')
$id=(Get-StartApps | Where-Object Name -eq 'Windows PowerShell' | Select-Object -First 1).AppID
if (!$id){exit 1}
[Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier($id).Show([Windows.UI.Notifications.ToastNotification]::new($xml))`, n))
	return ok
}

// Only task branches with a namespace are eligible. Protect conventional
// environment namespaces and the configured remote default independently.
func protectedWorktree(branch, defaultBranch string) bool {
	prefix, _, named := strings.Cut(strings.ToLower(branch), "/")
	if !named || strings.EqualFold(branch, defaultBranch) {
		return true
	}
	switch prefix {
	case "dev", "develop", "development", "production", "production-ready", "prod", "testenv", "stage", "staging", "qa", "uat", "main", "master", "release", "releases", "deploy", "environments", "env", "checkpoint":
		return true
	}
	return false
}

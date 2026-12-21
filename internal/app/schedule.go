package app

import (
	"errors"
	"fmt"
	"html"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
)

type job struct {
	Files       map[string]string
	Start, Stop [][]string
}

func ps(v string) string { return "'" + strings.ReplaceAll(v, "'", "''") + "'" }
func unitArg(v string) string {
	return "\"" + strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "%", "%%", "$", "$$").Replace(v) + "\""
}
func renderJob(platform, name, exe, root, token, base string) job {
	args := []string{exe, "maintenance", token, "--cwd", root}
	trees := strings.HasPrefix(token, "trees-")
	if trees {
		args = []string{exe, "worktree", "tick", token, "--cwd", root}
	}
	j := job{Files: map[string]string{}}
	switch platform {
	case "darwin":
		path := filepath.Join(base, "Library", "LaunchAgents", name+".plist")
		domain := fmt.Sprintf("gui/%d", os.Getuid())
		b := "<plist version=\"1.0\"><dict><key>Label</key><string>" + name + "</string><key>ProgramArguments</key><array>"
		for _, a := range args {
			b += "<string>" + html.EscapeString(a) + "</string>"
		}
		j.Files[path] = b + "</array><key>StartInterval</key><integer>86400</integer></dict></plist>\n"
		j.Start = [][]string{{"launchctl", "bootstrap", domain, path}}
		j.Stop = [][]string{{"launchctl", "bootout", domain, path}}
	case "linux":
		dir := filepath.Join(base, "systemd", "user")
		for i, a := range args {
			args[i] = unitArg(a)
		}
		j.Files[filepath.Join(dir, name+".service")] = "[Service]\nType=oneshot\nExecStart=" + strings.Join(args, " ") + "\n"
		j.Files[filepath.Join(dir, name+".timer")] = "[Timer]\nOnCalendar=daily\nPersistent=true\n[Install]\nWantedBy=timers.target\n"
		j.Start = [][]string{{"systemctl", "--user", "daemon-reload"}, {"systemctl", "--user", "enable", "--now", name + ".timer"}}
		j.Stop = [][]string{{"systemctl", "--user", "disable", "--now", name + ".timer"}}
	case "windows":
		prefix := "$ErrorActionPreference='Stop'; $name=" + ps(name) + "; "
		arg := "maintenance " + token + " --cwd \"" + strings.TrimRight(root, "\\") + "\\.\""
		action := "New-ScheduledTaskAction -Execute " + ps(exe) + " -Argument " + ps(arg)
		j.Start = [][]string{{"powershell.exe", "-NoProfile", "-NonInteractive", "-Command", prefix + "if(Get-ScheduledTask -TaskName $name -ErrorAction SilentlyContinue){throw 'exists'}; Register-ScheduledTask -TaskName $name -Action (" + action + ") -Trigger (New-ScheduledTaskTrigger -Daily -At '03:00')"}}
		j.Stop = [][]string{{"powershell.exe", "-NoProfile", "-NonInteractive", "-Command", prefix + "$a=(Get-ScheduledTask -TaskName $name).Actions; if($a.Count -ne 1 -or $a.Execute -cne " + ps(exe) + " -or $a.Arguments -cne " + ps(arg) + "){throw 'changed'}; Unregister-ScheduledTask -TaskName $name -Confirm:$false"}}
	}
	if trees {
		for path, b := range j.Files {
			b = strings.Replace(b, "<key>StartInterval</key>", "<key>EnvironmentVariables</key><dict><key>PATH</key><string>/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin</string></dict><key>StartInterval</key>", 1)
			b = strings.Replace(b, "Type=oneshot", "Type=oneshot\nTimeoutStartSec=10min\nEnvironment=PATH=%h/.local/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin", 1)
			b = strings.Replace(b, "<integer>86400</integer>", "<integer>900</integer>", 1)
			b = strings.Replace(b, "OnCalendar=daily", "OnCalendar=*:0/15", 1)
			j.Files[path] = b
		}
	}
	return j
}

type scheduleRecord struct {
	Token, Executable string
	Refresh           bool
	Job               job
}

func (s *Session) schedulePath() string {
	return filepath.Join(location("state"), "schedules", key(s.Root)+".json")
}
func (s *Session) maintenance(token string) Result {
	var rec scheduleRecord
	if read(s.schedulePath(), &rec) != nil || token != rec.Token || token != s.M.Digest {
		return fail(5, errors.New("schedule absent or map changed, reinstall after review"))
	}
	items, e := s.scan(true)
	if e != nil {
		return fail(1, e)
	}
	if rec.Refresh {
		return s.transfer(Options{Args: []string{"refresh"}})
	}
	return ok(items...)
}
func (s *Session) schedule(o Options) Result {
	if len(o.Args) != 2 || o.Args[1] != "install" && o.Args[1] != "remove" {
		return fail(2, errors.New("schedule install|remove"))
	}
	return scheduleJob(o, "wh-"+key(s.Root), s.Root, s.M.Digest, s.schedulePath())
}
func scheduleJob(o Options, name, root, token, path string) Result {
	exe, e := os.Executable()
	if e != nil {
		return fail(1, e)
	}
	base := home()
	if runtime.GOOS == "linux" {
		base = filepath.Dir(location("config"))
	}
	if strings.ContainsAny(root+exe+base, "\r\n") {
		return fail(2, errors.New("unsupported path"))
	}

	rec := scheduleRecord{token, exe, o.Refresh, renderJob(runtime.GOOS, name, exe, root, token, base)}
	if len(rec.Job.Start) == 0 {
		return fail(2, errors.New("unsupported scheduler"))
	}
	if o.Apply {
		unlock, e := lock(name)
		if e != nil {
			return fail(5, e)
		}
		defer unlock()
	}
	if o.Args[1] == "remove" && exists(path) {
		var saved scheduleRecord
		if read(path, &saved) != nil || !reflect.DeepEqual(saved.Job, renderJob(runtime.GOOS, name, saved.Executable, root, saved.Token, base)) {
			return fail(5, errors.New("unexpected scheduler receipt"))
		}
		rec = saved
	}
	return manage(path, rec, o.Args[1] == "install", o.Apply, func(command []string) error { return exec.Command(command[0], command[1:]...).Run() })
}
func manage(path string, r scheduleRecord, install, apply bool, run func([]string) error) Result {
	if exists(path) == install {
		if install {
			return fail(5, errors.New("schedule exists, remove first"))
		}
		return ok(Item{"state": "absent"})
	}
	if !install && func() bool {
		var saved scheduleRecord
		return read(path, &saved) != nil || !reflect.DeepEqual(saved, r)
	}() {
		return fail(5, errors.New("invalid schedule receipt"))
	}
	for p, data := range r.Job.Files {
		if install && exists(p) {
			return fail(5, errors.New("existing scheduler file"))
		}
		if !install {
			b, e := os.ReadFile(p)
			if e != nil || string(b) != data {
				return fail(5, errors.New("scheduler file changed"))
			}
		}
	}
	result := ok(Item{"install": install, "apply": apply, "daily": true, "refresh": r.Refresh, "receipt": path, "files": r.Job.Files})
	if !apply {
		return result
	}
	commands := r.Job.Stop
	if install {
		commands = r.Job.Start
		for p, data := range r.Job.Files {
			if e := atomic(p, []byte(data)); e != nil {
				return fail(1, e)
			}
		}
		if e := save(path, r); e != nil {
			return fail(1, e)
		}
	}
	for _, cmd := range commands {
		if e := run(cmd); e != nil {
			return fail(1, fmt.Errorf("scheduler failed, inspect %s before retry: %w", path, e))
		}
	}
	if !install {
		for p := range r.Job.Files {
			if e := os.Remove(p); e != nil {
				return fail(1, e)
			}
		}
		if e := os.Remove(path); e != nil {
			return fail(1, e)
		}
	}
	return result
}

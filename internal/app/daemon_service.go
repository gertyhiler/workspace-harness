package app

import (
	"errors"
	"fmt"
	"html"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// The service owns only the new registration. The operator retains legacy
// receipts and can restore the former timers without changing their authority.
func daemonService(platform, base, exe string) job {
	j := job{Files: map[string]string{}}
	path := filepath.Join(base, ".local/bin") + ":/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"
	switch platform {
	case "darwin":
		file := filepath.Join(base, "Library/LaunchAgents/wh-daemon.plist")
		domain := fmt.Sprintf("gui/%d", os.Getuid())
		j.Files[file] = `<plist version="1.0"><dict><key>Label</key><string>wh-daemon</string><key>ProgramArguments</key><array><string>` + html.EscapeString(exe) + `</string><string>daemon</string><string>run</string></array><key>EnvironmentVariables</key><dict><key>PATH</key><string>` + html.EscapeString(path) + `</string></dict><key>RunAtLoad</key><true/><key>KeepAlive</key><dict><key>SuccessfulExit</key><false/></dict><key>ThrottleInterval</key><integer>30</integer><key>ExitTimeOut</key><integer>600</integer></dict></plist>`
		j.Start = [][]string{{"launchctl", "bootstrap", domain, file}}
		j.Stop = [][]string{{"launchctl", "bootout", domain + "/wh-daemon"}}
	case "linux":
		const name = "wh-daemon.service"
		j.Files[filepath.Join(base, ".config/systemd/user", name)] = "[Unit]\nDescription=Workspace Harness daemon\n[Service]\nEnvironment=" + unitArg("PATH="+path) + "\nExecStart=" + unitArg(exe) + " daemon run\nRestart=on-failure\nRestartSec=30\nTimeoutStopSec=600\nUMask=0077\n[Install]\nWantedBy=default.target\n"
		j.Start = [][]string{{"systemctl", "--user", "daemon-reload"}, {"systemctl", "--user", "enable", "--now", name}}
		j.Stop = [][]string{{"systemctl", "--user", "disable", "--now", name}}
	}
	return j
}
func manageDaemon(install, apply bool) Result {
	exe, e := os.Executable()
	if e != nil {
		return fail(1, e)
	}
	if strings.ContainsAny(exe+home(), "\r\n") || os.Getenv("WH_HOME") != "" || location("config") != filepath.Join(home(), ".config", "workspace-harness") || location("state") != filepath.Join(home(), ".local/state/workspace-harness") {
		return fail(5, errors.New("install from the default WH environment"))
	}
	if install {
		if _, e = loadDaemon(); e != nil {
			return fail(5, e)
		}
	}
	dir := filepath.Join(location("state"), "daemon")
	if apply {
		unlock, err := inputLock(dir, "service")
		if err != nil {
			return fail(5, err)
		}
		defer unlock()
		if install {
			release, err := inputLock(dir, "owner")
			if err != nil {
				return fail(5, err)
			}
			release()
		}
	}
	receipt := filepath.Join(dir, "service.json")
	rec := scheduleRecord{Executable: exe, Job: daemonService(runtime.GOOS, home(), exe)}
	if !install && exists(receipt) {
		var old scheduleRecord
		if read(receipt, &old) != nil {
			return fail(5, errors.New("invalid daemon receipt"))
		}
		rec.Executable = old.Executable
		rec.Job = daemonService(runtime.GOOS, home(), old.Executable)
	}
	r := manage(receipt, rec, install, apply, func(a []string) error {
		return runDaemonService(a, func(args ...string) ([]byte, error) { return exec.Command(args[0], args[1:]...).CombinedOutput() })
	})
	if runtime.GOOS == "linux" && apply && !install && r.Code == 0 && len(r.Items) > 0 && r.Items[0]["receipt"] != nil {
		if err := exec.Command("systemctl", "--user", "daemon-reload").Run(); err != nil {
			return fail(1, err)
		}
	}
	for _, i := range r.Items {
		delete(i, "daily")
		delete(i, "refresh")
	}
	return r
}

func runDaemonService(a []string, run func(...string) ([]byte, error)) error {
	_, err := run(a...)
	if err != nil && len(a) == 3 && a[0] == "launchctl" && a[1] == "bootout" {
		out, probe := run("launchctl", "print", a[2])
		if probe != nil && strings.Contains(string(out), `Could not find service "wh-daemon"`) {
			return nil
		}
	}
	return err
}

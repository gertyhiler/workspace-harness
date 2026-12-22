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

const serviceName = "wh-factory"

func serviceJob(platform, base, exe string) job {
	j := job{Files: map[string]string{}}
	path := filepath.Join(base, ".local/bin") + ":/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"
	switch platform {
	case "linux":
		unit := serviceName + ".service"
		j.Files[filepath.Join(base, ".config/systemd/user", unit)] = "[Unit]\nDescription=WH Factory\n[Service]\nEnvironment=" + unitArg("PATH="+path) + "\nExecStart=" + unitArg(exe) + " factory start --poll 20\nRestart=on-failure\nRestartSec=30\nUMask=0077\n[Install]\nWantedBy=default.target\n"
		j.Start = [][]string{{"systemctl", "--user", "daemon-reload"}, {"systemctl", "--user", "enable", "--now", unit}}
		j.Stop = [][]string{{"systemctl", "--user", "disable", "--now", unit}}
	case "darwin":
		file := filepath.Join(base, "Library/LaunchAgents", serviceName+".plist")
		domain := fmt.Sprintf("gui/%d", os.Getuid())
		j.Files[file] = `<plist version="1.0"><dict><key>Label</key><string>` + serviceName + `</string><key>ProgramArguments</key><array><string>` + html.EscapeString(exe) + `</string><string>factory</string><string>start</string><string>--poll</string><string>30</string></array><key>EnvironmentVariables</key><dict><key>PATH</key><string>` + html.EscapeString(path) + `</string></dict><key>RunAtLoad</key><true/><key>ThrottleInterval</key><integer>30</integer><key>KeepAlive</key><dict><key>SuccessfulExit</key><false/></dict></dict></plist>`
		j.Start = [][]string{{"launchctl", "bootstrap", domain, file}}
		j.Stop = [][]string{{"launchctl", "bootout", domain + "/" + serviceName}}
	}
	return j
}
func factoryService(op string) error {
	if factorySettingsFile() == "github.yaml" {
		return errors.New("use the factory-github unit with wh daemon")
	}
	receipt := filepath.Join(factoryDir(), "service.json")
	if op == "status" {
		fmt.Println("installed =", exists(receipt))
		return factoryCLI([]string{"status"})
	}
	if op != "install" && op != "remove" {
		return errors.New(factoryHelp)
	}
	exe, e := os.Executable()
	if e != nil {
		return e
	}
	if strings.ContainsAny(exe+home(), "\n\r") || os.Getenv("WH_HOME") != "" {
		return errors.New("install from the default WH environment")
	}
	unlock, e := inputLock(factoryDir(), "service")
	if e != nil {
		return e
	}
	defer unlock()
	if op == "install" {
		release, err := inputLock(factoryDir(), "scheduler")
		if err != nil {
			return errors.New("stop foreground scheduler first")
		}
		release()
	}
	rec := scheduleRecord{Executable: exe, Job: serviceJob(runtime.GOOS, home(), exe)}
	res := manage(receipt, rec, op == "install", true, func(cmd []string) error {
		c := exec.Command(cmd[0], cmd[1:]...)
		c.Stderr = os.Stderr
		return c.Run()
	})
	if res.Code != 0 {
		return fmt.Errorf("%s: %v", res.Status, res.Warnings)
	}
	fmt.Println("installed =", exists(receipt))
	return nil
}

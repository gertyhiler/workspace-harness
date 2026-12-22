package app

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestDaemonPlan(t *testing.T) {
	root := fixture(t)
	if runtime.GOOS == "windows" {
		run(t, root, 2, "daemon", "plan")
		return
	}
	p := filepath.Join(location("config"), "daemon.json")
	for _, bad := range []string{`{}`, `{"version":1,"units":[{"kind":"exec"}]}`, `{"version":1,"units":[{"kind":"main","command":"x"}]}`, `{"version":1,"units":[{"kind":"scan","root":"relative"}]}`} {
		write(t, p, bad)
		run(t, root, 5, "daemon", "plan")
	}
	s, e := openSession(root)
	if e != nil {
		t.Fatal(e)
	}
	if e = save(s.schedulePath(), scheduleRecord{Token: s.M.Digest}); e != nil {
		t.Fatal(e)
	}
	unit := daemonUnit{Kind: "scan", Root: root}
	if e = save(p, daemonManifest{1, []daemonUnit{unit, unit}}); e != nil {
		t.Fatal(e)
	}
	run(t, root, 5, "daemon", "plan")
	if e = save(p, daemonManifest{1, []daemonUnit{unit}}); e != nil {
		t.Fatal(e)
	}
	run(t, root, 0, "daemon", "plan")
	run(t, root, 2, "daemon", "run", "--apply")
	tasks, e := loadDaemon()
	if e != nil {
		t.Fatal(e)
	}
	if err := tasks[0].run(context.Background()); err != nil {
		t.Fatal(err)
	}
	write(t, s.schedulePath(), "{}")
	if tasks[0].run(context.Background()) == nil {
		t.Fatal("lost authorization")
	}
	if err := os.Chmod(p, 0644); err != nil {
		t.Fatal(err)
	}
	run(t, root, 5, "daemon", "plan")
}
func TestDaemonLifecycle(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix service")
	}
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := make(chan struct{})
	task := daemonTask{id: "example", run: func(ctx context.Context) error { close(started); <-ctx.Done(); return ctx.Err() }}
	done := make(chan error, 1)
	go func() { done <- serveDaemon(ctx, dir, []daemonTask{task}) }()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("not started")
	}
	other, stop := context.WithCancel(context.Background())
	stop()
	if serveDaemon(other, dir, nil) == nil {
		t.Fatal("duplicate owner")
	}
	cancel()
	if e := <-done; e != nil {
		t.Fatal(e)
	}
	var h daemonHealth
	if read(filepath.Join(dir, "health.json"), &h) != nil || h.PID != 0 {
		t.Fatal(h)
	}
	h.PID = 1
	if !liveDaemon(h, h.Updated) || liveDaemon(h, h.Updated.Add(time.Minute)) {
		t.Fatal("heartbeat")
	}
	if e := serveDaemon(other, dir, nil); e != nil {
		t.Fatal(e)
	}
}
func TestDaemonService(t *testing.T) {
	for _, platform := range []string{"darwin", "linux"} {
		j := daemonService(platform, "/home/demo", "/path with space/a&b")
		if len(j.Files) != 1 || len(j.Start) == 0 || len(j.Stop) == 0 {
			t.Fatal(j)
		}
		for _, body := range j.Files {
			if !strings.Contains(body, "daemon") || !strings.Contains(body, "run") || platform == "darwin" && !strings.Contains(body, "a&amp;b") {
				t.Fatal(body)
			}
		}
	}
}

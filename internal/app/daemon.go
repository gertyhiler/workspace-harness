package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"time"
)

// Workers are compiled into this binary. The local manifest cannot supply commands.
type daemonUnit struct {
	Kind  string `json:"kind"`
	Root  string `json:"root,omitempty"`
	Slots int    `json:"slots,omitempty"`
	Poll  int    `json:"poll,omitempty"`
}
type daemonManifest struct {
	Version int          `json:"version"`
	Units   []daemonUnit `json:"units"`
}
type daemonWorker func(context.Context) error
type daemonExtension func(daemonUnit) (daemonWorker, error)

var daemonExtensions = map[string]daemonExtension{}

type daemonTask struct {
	id       string
	interval time.Duration
	run      daemonWorker
}
type daemonHealth struct {
	PID     int
	Version string
	Updated time.Time
	Changed map[string]time.Time
	Units   map[string]string
}

var unavailableUnit = errors.New("maintenance registration unavailable")

func loadDaemon() ([]daemonTask, error) { return daemonTasks(false) }
func daemonTasks(running bool) ([]daemonTask, error) {
	p := filepath.Join(location("config"), "daemon.json")
	st, err := os.Lstat(p)
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0077 != 0 || st.Size() > 65536 {
		return nil, fmt.Errorf("expected private regular file (0600): %s", p)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	var cfg daemonManifest
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if dec.Decode(&cfg) != nil || dec.Decode(new(any)) != io.EOF || cfg.Version != 1 || len(cfg.Units) == 0 || len(cfg.Units) > 128 {
		return nil, errors.New("invalid daemon manifest")
	}
	seen := map[string]bool{}
	var tasks []daemonTask
	for _, u := range cfg.Units {
		t, err := u.task()
		if running && errors.Is(err, unavailableUnit) {
			t.interval = 0 // Surface missing registration immediately, even with a persisted deadline.
			t.run = func(context.Context) error { return err }
		} else if err != nil {
			return nil, fmt.Errorf("%s: %w", u.Kind, err)
		}
		if seen[t.id] {
			return nil, fmt.Errorf("duplicate unit %s", t.id)
		}
		seen[t.id] = true
		tasks = append(tasks, t)
	}
	return tasks, nil
}
func (u daemonUnit) task() (daemonTask, error) {
	t := daemonTask{id: u.Kind}
	if build, ok := daemonExtensions[u.Kind]; ok {
		if u.Root != "" || u.Slots < 1 || u.Slots > 32 || u.Poll < 10 || u.Poll > 3600 {
			return t, errors.New("expected slots 1..32 and poll 10..3600")
		}
		run, err := build(u)
		t.run = run
		return t, err
	}
	if u.Slots != 0 || u.Poll != 0 {
		return t, errors.New("unexpected scheduler options")
	}
	root := home()
	file := "main"
	t.interval = 24 * time.Hour
	switch u.Kind {
	case "main":
		if u.Root != "" {
			return t, errors.New("main uses its pinned roots")
		}
	case "worktree", "scan":
		if !filepath.IsAbs(u.Root) {
			return t, errors.New("absolute workspace root required")
		}
		t.id += "/" + key(filepath.Clean(u.Root))
		var err error
		root, err = canon(u.Root)
		if err != nil {
			return t, unavailableUnit
		}
		s, err := openSession(root)
		if err != nil || s.Root != root {
			return t, unavailableUnit
		}
		file = key(root)
		t.id = u.Kind + "/" + file
		if u.Kind == "worktree" {
			file = "trees-" + file
			t.interval = 15 * time.Minute
		}
	default:
		return t, errors.New("unsupported daemon unit")
	}
	var rec scheduleRecord
	if read(filepath.Join(location("state"), "schedules", file+".json"), &rec) != nil || rec.Token == "" {
		return t, unavailableUnit
	}
	args := []string{"maintenance", rec.Token}
	if u.Kind == "worktree" {
		args = []string{"worktree", "tick", rec.Token}
	}
	t.run = func(ctx context.Context) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		r := execute(Options{Args: args, Cwd: root})
		if r.Code != 0 || r.Status != "ok" {
			return fmt.Errorf("%s (exit %d)", r.Status, r.Code)
		}
		return nil
	}
	return t, nil
}
func daemonCommand(o Options) Result {
	if len(o.Args) != 2 || runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		return fail(2, errors.New("daemon plan|run|status requires macOS or Linux"))
	}
	if o.Args[1] == "install" || o.Args[1] == "remove" {
		return manageDaemon(o.Args[1] == "install", o.Apply)
	}
	if o.Apply {
		return fail(2, errors.New("only install and remove accept --apply"))
	}
	dir := filepath.Join(location("state"), "daemon")
	if o.Args[1] == "status" {
		var h daemonHealth
		if read(filepath.Join(dir, "health.json"), &h) != nil || !liveDaemon(h, time.Now().UTC()) {
			return fail(5, errors.New("no current daemon heartbeat"))
		}
		return ok(Item{"pid": h.PID, "version": h.Version, "updated": h.Updated, "units": h.Units, "changed": h.Changed})
	}
	tasks, e := daemonTasks(o.Args[1] == "run")
	if e != nil {
		return fail(5, e)
	}
	switch o.Args[1] {
	case "plan":
		r := ok()
		for _, t := range tasks {
			r.Items = append(r.Items, Item{"id": t.id, "interval": t.interval.String()})
		}
		return r
	case "run":
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		if e := serveDaemon(ctx, dir, tasks); e != nil {
			return fail(5, e)
		}
		return ok()
	}
	return fail(2, errors.New("daemon plan|run|status"))
}
func liveDaemon(h daemonHealth, now time.Time) bool {
	return h.PID > 0 && !now.Before(h.Updated) && now.Sub(h.Updated) < 20*time.Second
}

func serveDaemon(ctx context.Context, dir string, tasks []daemonTask) error {
	release, e := inputLock(dir, "owner")
	if e != nil {
		return e
	}
	defer release()
	ctx, cancel := context.WithCancel(ctx)
	var mu sync.Mutex
	var wg sync.WaitGroup
	health := daemonHealth{PID: os.Getpid(), Version: Version, Changed: map[string]time.Time{}, Units: map[string]string{}}
	set := func(id, status string) {
		mu.Lock()
		defer mu.Unlock()
		health.Units[id] = status
		health.Changed[id] = time.Now().UTC()
	}
	publish := func() error {
		mu.Lock()
		defer mu.Unlock()
		health.Updated = time.Now().UTC()
		return save(filepath.Join(dir, "health.json"), health)
	}
	defer func() { cancel(); wg.Wait(); health.PID = 0; _ = publish() }()
	for _, task := range tasks {
		set(task.id, "starting")
		wg.Add(1)
		go func() {
			defer wg.Done()
			task.loop(ctx, dir, func(status string) { set(task.id, status) })
		}()
	}
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for {
		if err := publish(); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
	}
}
func (t daemonTask) loop(ctx context.Context, dir string, set func(string)) {
	path := filepath.Join(dir, key(t.id)+".json")
	var next time.Time
	if t.interval > 0 && read(path, &next) == nil {
		if wait := time.Until(next); wait > 0 && wait <= t.interval {
			set("scheduled")
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
		}
	}
	for ctx.Err() == nil {
		set("running")
		err := t.run(ctx)
		delay := t.interval
		if delay == 0 {
			delay = 30 * time.Second
		}
		if err != nil {
			set("error: " + err.Error())
		} else if t.interval == 0 {
			set("stopped")
			return
		} else if save(path, time.Now().UTC().Add(delay)) != nil {
			set("cannot save schedule")
		} else {
			set("ok")
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
	}
}

package app

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestFactoryDaemon(t *testing.T) {
	r := testRoute(t)
	dir := filepath.Join(t.TempDir(), "queue")
	u := daemonUnit{Kind: "factory", Slots: 1, Poll: 30}
	if _, e := u.task(); e != nil {
		t.Fatal(e)
	}
	q, e := openQueueAt(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer q.Close()
	if e := factoryWorker(u, dir, func(queue) routes { return nil })(context.Background()); e == nil {
		t.Fatal("empty queue started")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r.Triggers = nil
	worker := factoryWorker(u, dir, func(queue) routes { return routes{r.key(): r} })
	done := make(chan error, 1)
	go func() { done <- worker(ctx) }()
	for n := 0; n < 100 && !q.active(); n++ {
		time.Sleep(20 * time.Millisecond)
	}
	if !q.active() {
		t.Fatal("missing factory heartbeat")
	}
	other, stop := context.WithCancel(context.Background())
	stop()
	if err := q.serveIn(other, routes{}, 1, 0, dir); err == nil {
		t.Fatal("duplicate scheduler")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("shutdown")
	}
	if q.active() {
		t.Fatal("stale queue heartbeat")
	}
}

func TestDaemonQueueIsolation(t *testing.T) {
	t.Setenv("WH_HOME", "")
	t.Setenv("WH_FACTORY_PROFILE", "github")
	if factoryDir() == queueDir("config.yaml") {
		t.Fatal("queue collision")
	}
	if _, err := (daemonUnit{Kind: "factory-github", Slots: 2, Poll: 30}).task(); err != nil {
		t.Fatal(err)
	}
	for _, home := range []string{"./test", t.TempDir()} {
		t.Setenv("WH_HOME", home)
		if factoryDir() == queueDir("config.yaml") {
			t.Fatal("cross-profile access")
		}
		if factoryService("status") == nil {
			t.Fatal("shared service accepted")
		}
	}
	t.Setenv("WH_HOME", t.TempDir())
	if _, err := (daemonUnit{Kind: "factory-github", Slots: 2, Poll: 30}).task(); err == nil {
		t.Fatal("ambiguous home")
	}
}

func TestFactoryFailureContained(t *testing.T) {
	if runFactoryTask(func() error { panic("sensitive") }) != errFactoryFailure {
		t.Fatal("task failure not contained")
	}
	dir := t.TempDir()
	q, e := openQueueAt(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer q.Close()
	if _, err := q.Exec("DROP TABLE meta; CREATE TABLE meta (id TEXT PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}
	f := factoryWorker(daemonUnit{Slots: 1, Poll: 30}, dir, func(q queue) routes { q.get("trust"); return nil })
	if err := f(context.Background()); err != errFactoryFailure {
		t.Fatal(err)
	}
}

package app

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestWorkLifecycle(t *testing.T) {
	root := fixture(t)
	q, e := openQueue()
	must(e)
	edit := func(args ...string) {
		t.Helper()
		if e := q.editWork(root, args); e != nil {
			t.Fatal(e)
		}
	}
	edit("new", "launch", "<script>bad()</script>")
	edit("scope", "launch", "Check both clients")
	edit("attach", "launch", "opencode", "managed")
	edit("child", "opencode", "managed", "child")
	if q.editWork(root, []string{"child", "opencode", "stranger", "other"}) == nil {
		t.Fatal("unregistered parent")
	}
	r := route{Root: root, ID: "web"}
	j := factoryJob{Key: "one", Issue: "12", Route: r.key(), Thread: "review-a", Flow: "review", Path: root, MR: 3}
	q.save(j)
	pol := policy{FullReviews: 2}
	must(q.dispatchWork(r, &j, pol))
	edit("link", "launch", j.Key)
	for _, id := range []string{"unmanaged-session-id", "review-a"} {
		b, _ := json.Marshal(Item{"cwd": root, "hook_event_name": "Stop", "session_id": id, "prompt": "never-record-this-prompt"})
		var out bytes.Buffer
		hook("codex", bytes.NewReader(b), &out)
		if out.Len() != 0 {
			t.Fatal("unexpected context")
		}
	}
	for _, id := range []string{"unmanaged-session-id", "review-a", "review-a"} {
		must(q.usage("codex", id, "review", 1, "example", tokenTotals{110, 100, 70, 10}))
	}
	must(q.usage("codex", "review-a", "verify", 2, "example", tokenTotals{130, 115, 80, 15}))
	q.Close()
	q, e = openQueue()
	must(e)
	defer q.Close()
	j.Key = "two"
	j.Thread = "review-b"
	j.Flow = "validation"
	q.save(j)
	must(q.dispatchWork(r, &j, pol))
	if j.Targeted {
		t.Fatal("second review skipped")
	}
	must(q.dispatchWork(r, &j, pol))
	if !j.Targeted {
		t.Fatal("resuming a reviewer reset allowance")
	}
	j.Thread = "review-c"
	must(q.dispatchWork(r, &j, pol))
	if !j.Targeted {
		t.Fatal("third full review")
	}
	edit("state", "launch", "acceptance")
	edit("next", "launch", "Check result")
	must(q.renderWork(root))
	raw, err := os.ReadFile(filepath.Join(root, ".factory", "work", "launch", "workpad.md"))
	must(err)
	pad := string(raw)
	for _, s := range []string{"# Work launch · acceptance", "    <script>bad()</script>", "Check result", "35 / 80 / 15", "Stop", "child", "review-c", "usage unknown"} {
		if !strings.Contains(pad, s) {
			t.Fatal(s, pad)
		}
	}
	if strings.Contains(pad, "unmanaged-session-id") || strings.Contains(pad, "never-record-this-prompt") {
		t.Fatal("unmanaged activity")
	}
	files, err := os.ReadDir(filepath.Join(root, ".factory"))
	must(err)
	if len(files) != 1 || files[0].Name() != "work" {
		t.Fatal("unexpected workpad output", files)
	}
	var count int
	must(q.QueryRow("SELECT count(*) FROM consumption").Scan(&count))
	if count != 2 {
		t.Fatal(count)
	}
	if err := q.editWork(t.TempDir(), []string{"link", "launch", "two"}); err == nil {
		t.Fatal("cross-workspace link")
	}
}
func TestWorkOutputSafety(t *testing.T) {
	q, e := openQueueAt(t.TempDir())
	must(e)
	defer q.Close()
	root := t.TempDir()
	other := t.TempDir()
	must(q.editWork(root, []string{"new", "demo", "Demo"}))
	if q.editWork(root, []string{"new", "../outside", "Demo"}) == nil {
		t.Fatal("invalid path")
	}
	dir := filepath.Join(root, ".factory")
	if e := os.Symlink(other, dir); e != nil {
		t.Skip(e)
	}
	if q.renderWork(root) == nil {
		t.Fatal("followed symlink")
	}
	must(os.Remove(dir))
	p := filepath.Join(dir, "work", "demo", "workpad.md")
	write(t, p, "manual notes")
	if q.renderWork(root) == nil {
		t.Fatal("overwrote notes")
	}
}
func TestWorkChildIdentity(t *testing.T) {
	root := t.TempDir()
	q, e := openQueueAt(root)
	must(e)
	defer q.Close()
	r := route{Root: root, ID: "app"}
	j := factoryJob{Key: "unit", Thread: "parent", Route: r.key(), Issue: "5", Flow: "fix"}
	must(q.dispatchWork(r, &j, policy{}))
	var msg envelope
	msg.Method = "item/completed"
	msg.Params.ThreadID = "parent"
	msg.Params.Item = turnItem{Tool: "spawnAgent", Type: "collabAgentToolCall", Status: "completed", SenderThreadID: "someone", ReceiverThreadIDs: []string{"untrusted"}}
	q.observeChild(root, j, msg)
	msg.Params.Item.SenderThreadID = "parent"
	msg.Params.Item.ReceiverThreadIDs = []string{"real"}
	q.observeChild(root, j, msg)
	msg.Method = "thread/tokenUsage/updated"
	msg.Params.TokenUsage.Total = tokenTotals{100, 95, 55, 5}
	for _, sid := range []string{"untrusted", "real", "real"} {
		msg.Params.ThreadID = sid
		q.observeChild(root, j, msg)
	}
	views, e := q.views(root)
	must(e)
	data := strings.Join(views[0].Usage, " ")
	if strings.Contains(data, "untrusted") || !strings.Contains(data, "real") || !strings.Contains(data, "Observed subtotal · 40 / 55 / 5") {
		t.Fatal(data)
	}
}
func TestWorkNoUnownedRemoval(t *testing.T) {
	for _, b := range [][]byte{nil, []byte(`{"other": true}`), []byte(`{"hooks":{"Stop":[]}}`)} {
		got, e := codexHooks(b, "/usr/bin/wh", false)
		if e != nil || !bytes.Equal(b, got) {
			t.Fatal("unmanaged document changed")
		}
	}
}
func TestWorkIntake(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		for _, args := range [][]string{{"intake", "status"}, {"work", "render"}} {
			if err := factoryCLI(args); err == nil || err.Error() != "Factory pilot supports macOS and Linux" {
				t.Fatalf("unexpected platform response for %v: %v", args, err)
			}
		}
		return
	}
	root := fixture(t)
	must(factoryCLI([]string{"intake", "off", "--cwd", root}))
	q, e := openQueue()
	must(e)
	defer q.Close()
	sub := subscription{route: route{Root: root, ID: "app"}, source: source{Provider: "fixture"}}
	key := "checked:" + sub.key()
	must(q.pollSource(t.Context(), sub))
	if q.get(key) != "" || q.intake(t.TempDir()) != "on" {
		t.Fatal("intake isolation")
	}
	must(factoryCLI([]string{"intake", "on", "--cwd", root}))
	must(q.pollSource(t.Context(), sub))
	if q.get(key) == "" {
		t.Fatal("poll not resumed")
	}
}

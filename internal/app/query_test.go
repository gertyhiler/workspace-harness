package app

import (
	"path/filepath"
	"testing"
)

func TestResolveDiscovery(t *testing.T) {
	root := fixture(t)
	check := func(q string, code int, id, match string) Item {
		t.Helper()
		r := run(t, root, code, "resolve", q)
		if len(r.Items) != 1 || r.Items[0]["id"] != id || r.Items[0]["match"] != match {
			t.Fatalf("%s: %+v", q, r)
		}
		return r.Items[0]
	}
	p := check("OWNS reservation holds and cancellations", 0, "booking", "description")
	if p["dependencies"] == nil || p["worktrees"] == nil {
		t.Fatal(p)
	}
	check("holds reservation", 3, "booking", "words")
	check("invoices", 3, "billing", "words")
	check("bookign", 3, "booking", "typo")
	check("бронироване", 3, "booking", "typo")
	check("invoicse", 3, "billing", "typo")
	if r := run(t, root, 4, "resolve", "reservation"); len(r.Items) != 2 {
		t.Fatal(r)
	}
	for _, q := range []string{"!!!", "xyz", "maik", "invoices nonexistent", "../../booking", "booking booking"} {
		if r := run(t, root, 3, "resolve", q); len(r.Items) != 0 {
			t.Fatal(q, r)
		}
	}
	run(t, root, 3, "resolve", "invoices", "--group", "editorial")
	run(t, root, 3, "context", "invoices")
	run(t, root, 3, "dependencies", "bookign")
	run(t, root, 3, "resolve", "backend", "--group", "editorial")
	if r := run(t, root, 0, "resolve", "booking"); r.Items[0]["id"] != "booking" {
		t.Fatal(r)
	}
}

func TestResolveRemoteDescription(t *testing.T) {
	root := fixture(t)
	write(t, filepath.Join(root, ".workspace-harness", "projects", "edge.yaml"), "id: edge\nname: Edge\npath: services/edge\nrole: gateway\ngroups: [services]\ndescription: Шлюз приложений\ncheckout: remote\norigin: https://example.invalid/edge.git\n")
	r := run(t, root, 0, "resolve", "шлюз приложений")
	if len(r.Items) != 1 || r.Items[0]["exists"] != false || r.Items[0]["origin"] != "https://example.invalid/edge.git" {
		t.Fatal(r)
	}
}

func TestResolveDiscoveryLimits(t *testing.T) {
	root := fixture(t)
	for _, id := range []string{"alpha", "bravo", "delta", "echo"} {
		write(t, filepath.Join(root, ".workspace-harness", "projects", id+".yaml"), "id: "+id+"\nname: "+id+"\npath: services/"+id+"\nrole: worker\ngroups: [services]\ndescription: Message router\n")
	}
	r := run(t, root, 4, "resolve", "message router")
	if len(r.Items) != 3 || len(r.Warnings) == 0 {
		t.Fatal(r)
	}
	for i, id := range []string{"alpha", "bravo", "delta"} {
		if r.Items[i]["id"] != id {
			t.Fatal(r)
		}
	}
	for _, q := range []string{"a", "!!!", "message wrong", "message routre extra"} {
		if r := run(t, root, 3, "resolve", q); len(r.Items) > 0 {
			t.Fatal(q, r)
		}
	}
}

func TestNearWord(t *testing.T) {
	for _, pair := range [][2]string{{"шлюзы", "шлюзз"}, {"router", "routers"}, {"router", "ruter"}, {"router", "rouetr"}} {
		if !nearWord(pair[0], pair[1]) || !nearWord(pair[1], pair[0]) {
			t.Fatal(pair)
		}
	}
	for _, pair := range [][2]string{{"mail", "main"}, {"router", "rotors"}, {"router", "router"}, {"router", "routersx"}} {
		if nearWord(pair[0], pair[1]) {
			t.Fatal(pair)
		}
	}
}

func TestScopedNavigation(t *testing.T) {
	root := fixture(t)
	editor := filepath.Join(root, "apps/magazine")
	write(t, filepath.Join(root, ".workspace-harness/projects/other.yaml"), "id: other\nname: Other\nrole: backend\npath: services/other\ngroups: [editorial]\naliases: [site, сервис, бэк]\ndescription: Prepares invoices for editors\n")
	for _, tc := range []struct{ dir, q, id, scope string }{
		{editor, "фронтенд", "magazine", "group"},
		{editor, "site", "other", "group"},
		{root, "site", "web", "group"},
		{editor, "бэк", "other", "group"},
		{editor, "web", "web", "workspace"},
		{editor, "сайт студии", "web", "workspace"},
		{editor, "frontend travel", "web", "group"},
		{filepath.Join(root, "services/reservations"), "mail", "mail", "dependency"},
	} {
		r := run(t, tc.dir, 0, "resolve", tc.q)
		if r.Items[0]["id"] != tc.id || r.Items[0]["scope"] != tc.scope {
			t.Fatal(tc, r)
		}
	}
	if r := run(t, editor, 3, "resolve", "invoices"); len(r.Items) != 1 || r.Items[0]["id"] != "other" {
		t.Fatal(r)
	}
	run(t, editor, 3, "resolve", "web", "--group", "editorial")
	run(t, editor, 4, "resolve", "бэк", "--group", "travel")
}

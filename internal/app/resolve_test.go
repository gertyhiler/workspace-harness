package app

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestRoleReference(t *testing.T) {
	root := fixture(t)
	for _, q := range []string{"frontend current project", "фронтенд текущего проекта", "этого продукта фронт", "web frontend", "frontend web"} {
		r := run(t, root, 0, "resolve", q)
		if len(r.Items) != 1 || r.Items[0]["id"] != "web" {
			t.Fatal(q, r)
		}
	}
	for _, q := range []string{"magazine frontend", "frontend magazine"} {
		r := run(t, root, 0, "resolve", q)
		if r.Items[0]["id"] != "magazine" {
			t.Fatal(r)
		}
	}
	run(t, root, 3, "resolve", "booking frontend")
	run(t, root, 3, "resolve", "frontend web", "--group", "editorial")
	run(t, root, 3, "resolve", "frontend unknown-project")
	run(t, root, 3, "context", "web frontend")
	r := run(t, root, 4, "resolve", "бэк текущего проекта")
	if len(r.Items) < 2 {
		t.Fatal(r)
	}
}

func TestResolveSummary(t *testing.T) {
	root := fixture(t)
	r := run(t, root, 0, "resolve", "web")
	out := resolveText(r)
	for _, s := range []string{"web", "checkout=local", "exists=", "path=", "worktrees=", "groups="} {
		if !strings.Contains(out, s) {
			t.Fatal(out)
		}
	}
	if strings.Contains(out, "dependencies") || strings.Contains(out, "billing") {
		t.Fatal(out)
	}
}

func TestReferenceGroupUnionAndFilter(t *testing.T) {
	root := fixture(t)
	r := run(t, root, 4, "resolve", "mail frontend")
	if len(r.Items) != 2 || r.Items[0]["scope"] != "group" || r.Items[1]["scope"] != "group" {
		t.Fatal(r)
	}
	r = run(t, root, 0, "resolve", "mail frontend", "--group", "editorial")
	if r.Items[0]["id"] != "magazine" {
		t.Fatal(r)
	}
	r = run(t, root, 4, "resolve", "backend web")
	out := resolveText(r)
	if len(r.Items) != 2 || !strings.Contains(out, "booking") || !strings.Contains(out, "billing") || strings.Contains(out, "path=") {
		t.Fatal(out)
	}
}

func TestResolveRemoteSummary(t *testing.T) {
	r := ok(Item{"id": "remote", "role": "cms", "checkout": "remote", "exists": false, "origin": "https://example.org/project.git"})
	out := resolveText(r)
	if !strings.Contains(out, "exists=false") || !strings.Contains(out, "origin=https://example.org/project.git") {
		t.Fatal(out)
	}
}

func TestLiteralRoleAndNestedQualifier(t *testing.T) {
	root := fixture(t)
	write(t, filepath.Join(root, ".workspace-harness", "projects", "legacy.yaml"), "id: legacy\nname: Legacy\npath: legacy\nrole: back\ngroups: [services]\ndescription: Legacy service\n")
	for _, q := range []string{"back", "back services", "web back"} {
		r := run(t, root, 0, "resolve", q)
		if r.Items[0]["id"] != "legacy" {
			t.Fatal(q, r)
		}
	}
	run(t, root, 0, "context", "back")
	for _, pair := range [][2]string{{"backend services", "travel"}, {"backend services", "services"}, {"backend travel", "services"}} {
		r := run(t, root, 4, "resolve", pair[0], "--group", pair[1])
		if len(r.Items) != 2 {
			t.Fatal(r)
		}
	}
	run(t, root, 3, "resolve", "backend services", "--group", "editorial")
}

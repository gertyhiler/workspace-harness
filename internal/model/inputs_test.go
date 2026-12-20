package model

import (
	"strings"
	"testing"
)

func TestInputs(t *testing.T) {
	in := Input{Kind: "copy", Source: "vault/a", Target: "local"}
	a := Group{Entry: Entry{ID: "a", Inputs: []Input{in}}}
	b := Group{Entry: Entry{ID: "b", Inputs: []Input{in}}, Parent: "a"}
	m := Map{Groups: map[string]Group{"a": a, "b": b}}
	p := Project{Entry: Entry{ID: "p"}, Groups: []string{"b", "a"}}
	if got, e := m.EffectiveInputs(p); e != nil || got["local"].Origin != "a,b" {
		t.Fatal(got, e)
	}
	b.Inputs[0].Source = "vault/b"
	if _, e := m.EffectiveInputs(p); e == nil || !strings.Contains(e.Error(), "a and b") {
		t.Fatal(e)
	}
	p.Exclude = []string{"local"}
	if got, e := m.EffectiveInputs(p); e != nil || len(got) != 0 {
		t.Fatal(got, e)
	}
	p.Exclude = nil
	p.Inputs = []Input{in}
	if got, e := m.EffectiveInputs(p); e != nil || got["local"].Origin != "p" {
		t.Fatal(got, e)
	}
	b.Inputs[0].Target = "local/sub"
	if _, e := m.EffectiveInputs(p); e == nil {
		t.Fatal("overlap")
	}
	for _, path := range []string{"../x", "/etc", "a/.GiT/config", "a//b", "x\\y", "~/.env"} {
		if InputPath(path) {
			t.Fatal(path)
		}
	}
}

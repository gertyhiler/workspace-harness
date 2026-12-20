package model

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

type Input struct {
	Kind   string `json:"kind"`
	Source string `json:"source,omitempty"`
	Target string `json:"target"`
	Mode   string `json:"mode,omitempty"`
}
type Effective struct {
	Input
	Origin string
}

func InputPath(path string) bool {
	if !Portable(path) {
		return false
	}
	for _, part := range strings.Split(Fold(path), "/") {
		if part == ".git" || strings.HasPrefix(part, "git~") || strings.HasPrefix(part, ".git~") {
			return false
		}
	}
	return true
}

func (in Input) Valid() bool {
	if !InputPath(in.Target) {
		return false
	}
	switch in.Kind {
	case "directory":
		_, err := strconv.ParseUint(in.Mode, 8, 9)
		return in.Source == "" && len(in.Mode) == 4 && strings.HasPrefix(in.Mode, "07") && err == nil
	case "copy", "symlink":
		return InputPath(in.Source) && in.Mode == ""
	}
	return false
}

func (m *Map) validateInputs() error {
	entries := []Entry{m.Entry}
	for _, g := range m.Groups {
		entries = append(entries, g.Entry)
	}
	for _, p := range m.Projects {
		entries = append(entries, p.Entry)
		seen := map[string]bool{}
		for _, x := range p.Exclude {
			if !InputPath(x) || seen[Fold(x)] {
				return errors.New("invalid input exclusion")
			}
			seen[Fold(x)] = true
		}
		for _, in := range p.Inputs {
			if seen[Fold(in.Target)] {
				return errors.New("excluded project input")
			}
		}
		if p.WorktreeBase != "" && !Portable(p.WorktreeBase) {
			return errors.New("invalid project base")
		}
	}
	if m.WorktreeBase != "" && !Portable(m.WorktreeBase) {
		return errors.New("invalid workspace base")
	}
	for _, entry := range entries {
		seen := map[string]bool{}
		for _, in := range entry.Inputs {
			if !in.Valid() || seen[Fold(in.Target)] {
				return fmt.Errorf("%s: invalid or duplicate input", entry.ID)
			}
			seen[Fold(in.Target)] = true
		}
	}
	return nil
}

// EffectiveInputs resolves all parents together. Only projects override a target.
func (m *Map) EffectiveInputs(p Project) (map[string]Effective, error) {
	out := map[string]Effective{}
	shadow := map[string]bool{}
	for _, x := range p.Exclude {
		shadow[Fold(x)] = true
	}
	for _, in := range p.Inputs {
		shadow[Fold(in.Target)] = true
		out[in.Target] = Effective{in, p.ID}
	}
	entries := []Entry{m.Entry}
	var groups []string
	for id := range m.Groups {
		if m.Member(p, id) {
			groups = append(groups, id)
		}
	}
	slices.Sort(groups)
	for _, id := range groups {
		entries = append(entries, m.Groups[id].Entry)
	}
	for _, entry := range entries {
		for _, in := range entry.Inputs {
			if shadow[Fold(in.Target)] {
				continue
			}
			origin := entry.ID
			if prev, ok := out[in.Target]; ok {
				if prev.Input != in {
					return nil, fmt.Errorf("%s conflict: %s and %s", in.Target, prev.Origin, origin)
				}
				origin = prev.Origin + "," + origin
			}
			out[in.Target] = Effective{in, origin}
		}
	}
	var paths []string
	for x := range out {
		paths = append(paths, x)
	}
	slices.Sort(paths)
	seen := map[string]Effective{}
	for _, x := range paths {
		k := Fold(x)
		if prev, ok := seen[k]; ok {
			return nil, fmt.Errorf("%s collision: %s and %s", x, prev.Origin, out[x].Origin)
		}
		seen[k] = out[x]
	}
	for _, x := range paths {
		parts := strings.Split(x, "/")
		for i := 1; i < len(parts); i++ {
			parent := strings.Join(parts[:i], "/")
			if prev, ok := seen[Fold(parent)]; ok && (prev.Kind != "directory" || prev.Target != parent) {
				return nil, fmt.Errorf("%s overlaps %s: %s and %s", x, parent, prev.Origin, out[x].Origin)
			}
		}
	}
	return out, nil
}

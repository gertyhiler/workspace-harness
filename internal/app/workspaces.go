package app

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/gertyhiler/workspace-harness/internal/model"
)

// List bindings even when invoked outside any registered workspace. Never
// substitute a parent workspace for a missing nested root.
func workspaces(cwd string) Result {
	regs, err := registry()
	if err != nil {
		return fail(1, err)
	}
	slices.SortFunc(regs, func(a, b Binding) int { return strings.Compare(a.Root, b.Root) })
	// Inventory remains usable even if the current directory cannot be resolved.
	current, _ := openSession(cwd)
	r := ok()
	for _, reg := range regs {
		item := Item{"root": reg.Root}
		status := bindingStatus(reg, item)
		item["status"] = status
		item["current"] = status == "ok" && current != nil && reg.Root == current.Root
		if status != "ok" {
			r.Status = "warning"
		}
		r.Items = append(r.Items, item)
	}
	return r
}

func bindingStatus(b Binding, item Item) string {
	for _, path := range []string{b.Root, b.Dir} {
		if !filepath.IsAbs(path) {
			return "invalid"
		}
		resolved, err := canon(path)
		if err != nil {
			return bindingError(err)
		}
		if !same(resolved, path) {
			return "invalid"
		}
		info, err := os.Stat(path)
		if err != nil {
			return bindingError(err)
		}
		if !info.IsDir() {
			return "invalid"
		}
	}
	m, err := model.Load(b.Dir, b.Root)
	if err != nil {
		return bindingError(err)
	}
	item["id"] = m.ID
	item["name"] = m.Name
	if m.Worktrees != "" {
		item["worktrees"] = filepath.Join(b.Root, m.Worktrees)
	}
	return "ok"
}

func bindingError(err error) string {
	if errors.Is(err, fs.ErrNotExist) {
		return "missing"
	}
	if errors.Is(err, fs.ErrPermission) {
		return "inaccessible"
	}
	return "invalid"
}

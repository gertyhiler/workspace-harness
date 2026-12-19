package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os/exec"
	"slices"
	"strings"
	"text/tabwriter"
	"time"
)

func phAll() Result {
	bindings, err := registry()
	if err != nil {
		return fail(2, err)
	}
	if len(bindings) == 0 {
		return result("outside", 3)
	}
	r := ok()
	for _, b := range bindings {
		s, err := openSession(b.Root)
		if err != nil || s.Root != b.Root {
			r.Warnings = append(r.Warnings, "cannot open workspace "+b.Root)
			r.Code = 1
			continue
		}
		part := s.ph(nil)
		if part.Status == "error" {
			return part
		}
		r.Items = append(r.Items, part.Items...)
		r.Code = max(r.Code, part.Code)
	}
	if r.Code != 0 {
		r.Status = "partial"
	}
	return r
}

func (s *Session) ph(args []string) Result {
	projects := s.M.Projects
	if len(args) > 0 {
		projects = s.M.Match(args[0], "", s.Current)
		if len(projects) == 0 {
			return result("no match", 3)
		}
		if len(projects) > 1 {
			var items []Item
			for _, p := range projects {
				items = append(items, Item{"id": p.ID})
			}
			return result("ambiguous", 4, items...)
		}
	}
	bin, lookupErr := exec.LookPath("ph")
	r := ok()
	for _, p := range projects {
		path := s.path(p)
		item := Item{"workspace": s.M.ID, "id": p.ID, "path": path}
		if p.Remote() {
			item["skipped"] = "remote"
			r.Items = append(r.Items, item)
			continue
		}
		if lookupErr != nil {
			return fail(1, errors.New("Project Harness (ph) required on PATH. Install with brew install gertyhiler/tap/ph or see https://github.com/gertyhiler/project-harness/releases"))
		}
		data, counts, err := inspectPH(bin, path)
		if err != nil {
			item["error"] = err.Error()
			r.Status = "partial"
			r.Code = 1
		} else {
			item["report"] = data
			item["counts"] = counts
		}
		r.Items = append(r.Items, item)
	}
	return r
}

func inspectPH(bin, path string) (json.RawMessage, map[string]int, error) {
	if resolved, err := canon(path); err != nil || !same(path, resolved) || !directory(path) {
		return nil, nil, errors.New("missing or redirected project directory")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	data, err := exec.CommandContext(ctx, bin, "inspect", path, "--format", "json").Output()
	if ctx.Err() != nil {
		return nil, nil, ctx.Err()
	}
	if err != nil {
		return nil, nil, fmt.Errorf("ph inspect: %w", err)
	}
	counts, err := phCounts(data)
	return data, counts, err
}

func phCounts(data []byte) (map[string]int, error) {
	var report struct {
		Schema int
		Audit  []struct{ State string }
	}
	if json.Unmarshal(data, &report) != nil || report.Schema != 1 || report.Audit == nil {
		return nil, errors.New("invalid or unsupported ph report")
	}
	counts := map[string]int{}
	for _, q := range report.Audit {
		if q.State == "" {
			return nil, errors.New("missing PH audit state")
		}
		counts[q.State]++
	}
	return counts, nil
}

func printPH(out io.Writer, items []Item) {
	keys := map[string]bool{}
	for _, item := range items {
		counts, _ := item["counts"].(map[string]int)
		for state := range counts {
			keys[state] = true
		}
	}
	states := slices.Sorted(maps.Keys(keys))
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprint(w, "workspace\tproject")
	for _, state := range states {
		fmt.Fprintf(w, "\t%s", strings.Join(strings.Fields(state), " "))
	}
	fmt.Fprintln(w, "\t")
	for _, item := range items {
		fmt.Fprintf(w, "%s\t%s", item["workspace"], item["id"])
		counts, _ := item["counts"].(map[string]int)
		for _, state := range states {
			if counts == nil {
				fmt.Fprint(w, "\t-")
			} else {
				fmt.Fprintf(w, "\t%d", counts[state])
			}
		}
		fmt.Fprint(w, "\t")
		if reason := item["skipped"]; reason != nil {
			fmt.Fprint(w, "skipped: ", reason)
		} else if err := item["error"]; err != nil {
			fmt.Fprint(w, err)
		}
		fmt.Fprintln(w)
	}
	w.Flush()
}

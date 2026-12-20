package app

import (
	"bufio"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/gertyhiler/workspace-harness/internal/model"
)

type searchEvent struct {
	At       time.Time `json:"at"`
	Session  string    `json:"session,omitempty"`
	Active   string    `json:"active,omitempty"`
	Groups   []string  `json:"groups,omitempty"`
	Explicit string    `json:"explicit_group,omitempty"`
	Command  string    `json:"command"`
	Query    string    `json:"query,omitempty"`
	Status   string    `json:"status"`
	Match    string    `json:"match,omitempty"`
	Scope    string    `json:"scope,omitempty"`
	Count    int       `json:"count"`
	Target   string    `json:"target,omitempty"`
}

func (s *Session) searchDir() string {
	return filepath.Join(location("state"), "search", key(s.Root+"\x00"+s.M.ID))
}

// Log short project terms only. Never copy arbitrary argv, output or environment data.
var projectTerm = regexp.MustCompile(`^[\pL][\pL\pN_-]{0,31}( [\pL\pN][\pL\pN_-]{0,31}){0,5}$`)
var sensitiveTerm = regexp.MustCompile(`(?i)(password|пароль|secret|token|bearer|api[-_ ]?key|gh[pousr]_|github_pat_|glpat-|sk-|akia|xox[baprs]-|[0-9]{6})`)

func logTerm(q string) string {
	if len(q) > 128 || strings.ContainsAny(q, "\r\n\t") {
		return ""
	}
	q = model.Fold(q)
	if !projectTerm.MatchString(q) || sensitiveTerm.MatchString(q) {
		return ""
	}
	return q
}

func (s *Session) recordSearch(o Options, group string, r Result) {
	if os.Getenv("WH_QUERY_LOG") == "0" || (o.Args[0] != "resolve" && o.Args[0] != "context") {
		return
	}
	e := searchEvent{
		At: time.Now().UTC(), Active: s.Current.ID, Groups: s.navigationGroups(),
		Command: o.Args[0], Status: r.Status, Explicit: group,
	}
	if e.Command == "resolve" {
		e.Query = logTerm(o.Args[1])
	}
	session := os.Getenv("WH_SESSION_ID")
	if session == "" {
		session = os.Getenv("CODEX_THREAD_ID")
	}
	if session != "" {
		e.Session = key(session)
	}
	for _, item := range r.Items {
		id, _ := item["id"].(string)
		if id == "" || item["checkout"] == nil {
			continue
		}
		e.Count++
		if item["selected"] == true || e.Command == "resolve" && item["match"] != nil && r.Code == 0 {
			e.Target = id
		}
		if item["match"] != nil {
			e.Match, _ = item["match"].(string)
			e.Scope, _ = item["scope"].(string)
		}
	}
	if r.candidateCount > 0 {
		e.Count = r.candidateCount
	}
	if e.Command == "context" {
		if e.Target == "" {
			return
		}
		e.Count = 1
	}
	// Logging must never change lookup success or write relative to a checkout.
	_ = appendSearch(s.searchDir(), e)
}

const searchDays = 30

// Anchor state operations to directory handles, including retention and reads.
// Reject links at each level below the user-configured state directory.
func searchRoot(dir string, create bool) (*os.Root, error) {
	state := location("state")
	if !filepath.IsAbs(state) || filepath.Dir(dir) != filepath.Join(state, "search") {
		return nil, fs.ErrInvalid
	}
	if create {
		if err := os.MkdirAll(state, 0700); err != nil {
			return nil, err
		}
	}
	info, err := os.Lstat(state)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fs.ErrInvalid
	}
	root, err := os.OpenRoot(state)
	if err != nil {
		return nil, err
	}
	for _, name := range []string{"search", filepath.Base(dir)} {
		if create {
			if err := root.Mkdir(name, 0700); err != nil && !errors.Is(err, fs.ErrExist) {
				root.Close()
				return nil, err
			}
		}
		info, err := root.Lstat(name)
		if err != nil {
			root.Close()
			return nil, err
		}
		if !info.IsDir() {
			root.Close()
			return nil, fs.ErrInvalid
		}
		child, err := root.OpenRoot(name)
		root.Close()
		if err != nil {
			return nil, err
		}
		root = child
	}
	return root, nil
}

func appendSearch(dir string, e searchEvent) error {
	root, err := searchRoot(dir, true)
	if err != nil {
		return err
	}
	defer root.Close()
	name := e.At.Format(time.DateOnly) + ".jsonl"
	if info, err := root.Lstat(name); err == nil && !info.Mode().IsRegular() {
		return fs.ErrInvalid
	}
	f, err := root.OpenFile(name, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	if err = json.NewEncoder(f).Encode(e); err != nil {
		return err
	}
	// Only remove our own dated files, including after a period of inactivity.
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if expiredSearch(entry.Name(), e.At) && entry.Type().IsRegular() {
			_ = root.Remove(entry.Name())
		}
	}
	return nil
}

func expiredSearch(name string, now time.Time) bool {
	day, err := time.Parse("2006-01-02.jsonl", name)
	return err == nil && day.Before(now.UTC().Truncate(24*time.Hour).AddDate(0, 0, 1-searchDays))
}

func readSearch(root *os.Root, path string, visit func(searchEvent)) error {
	info, err := root.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fs.ErrInvalid
	}
	f, err := root.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		var e searchEvent
		if json.Unmarshal(scanner.Bytes(), &e) == nil {
			visit(e)
		}
	}
	return scanner.Err()
}

type searchKey struct{ active, groups, explicit, query string }
type misses struct {
	count   int
	targets map[string]int
}

func (s *Session) relatedSearch(prev, next searchEvent) bool {
	elapsed := next.At.Sub(prev.At)
	if next.Target == "" || prev.Active != next.Active || !slices.Equal(prev.Groups, next.Groups) || elapsed < 0 || elapsed > 5*time.Minute {
		return false
	}
	target := s.M.Find(next.Target)
	return target.ID != "" && (prev.Explicit == "" || s.M.Member(target, prev.Explicit))
}

// Recheck the original scope after a map edit. An accepted alias is no
// longer a suggestion, and a removed project cannot supply its context.
func (s *Session) stillMissing(k searchKey) bool {
	view := *s
	view.Group = ""
	view.Current = s.M.Find(k.active)
	if k.active != "" && view.Current.ID == "" {
		return false
	}
	if k.active == "" && k.groups != "" {
		view.Group = k.groups
	}
	if k.explicit != "" && s.M.Groups[k.explicit].ID == "" {
		return false
	}
	return view.navigate(Options{Args: []string{"resolve", k.query}}, k.explicit).Code == 3
}

func (s *Session) suggestions() Result {
	now := time.Now().UTC()
	stats := map[searchKey]*misses{}
	pending := map[string]searchEvent{}
	eventKey := func(e searchEvent) searchKey {
		return searchKey{e.Active, strings.Join(e.Groups, ","), e.Explicit, e.Query}
	}
	visit := func(e searchEvent) {
		k := eventKey(e)
		if e.Session != "" {
			prev, ok := pending[e.Session]
			delete(pending, e.Session)
			if ok && s.relatedSearch(prev, e) {
				stats[eventKey(prev)].targets[e.Target]++
			}
		}
		if e.Command != "resolve" || e.Query == "" || logTerm(e.Query) != e.Query || (e.Status != "no match" && e.Status != "suggestion") {
			return
		}
		if stats[k] == nil {
			stats[k] = &misses{targets: map[string]int{}}
		}
		stats[k].count++
		if e.Session != "" {
			pending[e.Session] = e
		}
	}
	root, err := searchRoot(s.searchDir(), false)
	if errors.Is(err, fs.ErrNotExist) {
		return ok()
	}
	if err != nil {
		return fail(1, errors.New("cannot read local search history"))
	}
	defer root.Close()
	for i := searchDays - 1; i >= 0; i-- {
		path := now.AddDate(0, 0, -i).Format(time.DateOnly) + ".jsonl"
		if err := readSearch(root, path, visit); err != nil {
			return fail(1, errors.New("cannot read local search history"))
		}
	}
	var items []Item
	for k, m := range stats {
		if m.count < 3 || !s.stillMissing(k) {
			continue
		}
		item := Item{"query": k.query, "misses": m.count, "active": k.active, "groups": k.groups, "explicit_group": k.explicit}
		if len(m.targets) == 1 {
			for id, n := range m.targets {
				item["followups"] = n
				if n >= 2 {
					item["suggested_target"] = id
				}
			}
		} else if len(m.targets) > 1 {
			item["conflicting_targets"] = len(m.targets)
		}
		items = append(items, item)
	}
	slices.SortFunc(items, func(a, b Item) int {
		if diff := b["misses"].(int) - a["misses"].(int); diff != 0 {
			return diff
		}
		return strings.Compare(line(a), line(b))
	})
	return ok(items...)
}

package app

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/gertyhiler/workspace-harness/internal/model"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

const Version = "0.17.0"

type Options struct {
	Cwd, Group, Rollback                        string
	JSON, Apply, Reverse, Dry, Refresh, Startup bool
	Args                                        []string
}
type Result struct {
	Version        int      `json:"version"`
	Status         string   `json:"status"`
	Workspace      string   `json:"workspace"`
	Items          []Item   `json:"items"`
	Warnings       []string `json:"warnings"`
	Code           int      `json:"-"`
	candidateCount int
}

func result(status string, code int, items ...Item) Result {
	if items == nil {
		items = []Item{}
	}
	return Result{Version: 1, Status: status, Items: items, Warnings: []string{}, Code: code}
}
func fail(code int, e error) Result {
	r := result("error", code)
	r.Warnings = []string{e.Error()}
	return r
}
func ok(items ...Item) Result { return result("ok", 0, items...) }
func parse(args []string) (Options, error) {
	var o Options
	o.Cwd = "."
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch a {
		case "--cwd", "--group", "--rollback":
			i++
			if i == len(args) {
				return o, errors.New("missing option value")
			}
			switch a {
			case "--cwd":
				o.Cwd = args[i]
			case "--group":
				o.Group = args[i]
			case "--rollback":
				o.Rollback = args[i]
			}
		case "--json":
			o.JSON = true
		case "--startup":
			o.Startup = true
		case "--refresh":
			o.Refresh = true
		case "--reverse":
			o.Reverse = true
		case "--apply":
			o.Apply = true
		case "--dry-run":
			o.Dry = true
		default:
			if strings.HasPrefix(a, "-") {
				return o, errors.New("unknown flag")
			}
			o.Args = append(o.Args, a)
		}
	}
	if o.Dry && o.Apply {
		return o, errors.New("conflicting flags")
	}
	return o, nil
}

//go:embed wh.fish
var fishCompletion string

func Run(args []string) int {
	if len(args) > 0 && args[0] == "factory" {
		if e := factoryCLI(args[1:]); e != nil {
			fmt.Fprintln(os.Stderr, e)
			return 1
		}
		return 0
	}
	if len(args) == 2 && args[0] == "completion" && args[1] == "fish" {
		fmt.Print(fishCompletion)
		return 0
	}
	if len(args) == 0 || args[0] == "--help" || args[0] == "help" {
		fmt.Println("wh " + Version + " · daemon plan|run|status|install|remove | init ROOT | attach MAP ROOT | workspaces | factory --help | discover | scan | projects | add URL [--workspace ID] [--group ID] [--remote] | remove ID [--purge] [--apply] | completion fish | ph [all|PROJECT] | context [ID] [--startup] | resolve QUERY | suggestions | dependencies ID [--reverse]\nadapter install|remove CLIENT [--apply] | hook CLIENT\nworktree enroll|sweep|watch|unwatch|report | pin|unpin PROJECT BRANCH | checkpoint PROJECT off|local|separate|task [--apply]\nworktree trust | add|remove PROJECT BRANCH | install|uninstall PROJECT [--apply]\nsync [--dry-run|--rollback ID] | fingerprint DIR | launch CLIENT [args]\nclone URL ROOT | bootstrap [--apply] | refresh [ID] | doctor | schedule install|remove [--refresh] [--apply]\nmain [all|pin PATH...|install|remove] [--apply]\nOptions: --cwd PATH --group ID --json")
		return 0
	}
	if len(args) == 2 && args[1] == "--help" && (args[0] == "add" || args[0] == "remove") {
		fmt.Println("wh add URL [--id ID] [--group ID | --new-group ID] [--remote] [--role ROLE] [--description TEXT] [--path RELATIVE]\nwh remove ID [--purge]\nOptions: --workspace ID | --cwd PATH, --apply | --dry-run, --json. Scripts preview unless --apply is set. Purge checks live origin before permanent deletion.")
		return 0
	}
	if args[0] == "--version" {
		fmt.Println(Version)
		return 0
	}
	if args[0] == "launch" {
		return launch(args[1:])
	}
	if args[0] == "hook" {
		if len(args) == 2 {
			hook(args[1], os.Stdin, os.Stdout)
		}
		return 0
	}
	var o Options
	var e error
	var r Result
	if args[0] == "add" || args[0] == "remove" {
		r = projectCommand(args, os.Stdin, os.Stderr)
	} else {
		o, e = parse(args)
		if e != nil {
			r = fail(2, e)
		} else {
			r = execute(o)
		}
	}
	if o.JSON || slices.Contains(args, "--json") {
		json.NewEncoder(os.Stdout).Encode(r)
	} else {
		summary := ""
		if len(o.Args) > 0 && o.Args[0] == "resolve" {
			summary = resolveText(r)
		}
		if summary != "" {
			fmt.Print(summary)
		} else {
			if r.Workspace != "" {
				fmt.Println("#", r.Workspace, "·", r.Status)
			}
			if len(o.Args) > 0 && o.Args[0] == "ph" && len(r.Items) > 0 && r.Items[0]["workspace"] != nil {
				printPH(os.Stdout, r.Items)
			} else {
				for _, i := range r.Items {
					fmt.Println(line(i))
				}
			}
		}
		for _, w := range r.Warnings {
			fmt.Fprintln(os.Stderr, w)
		}
	}
	return r.Code
}
func line(i Item) string {
	var keys []string
	for k := range i {
		if k != "id" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	s := "-"
	if id, ok := i["id"]; ok {
		s += " " + fmt.Sprint(id)
	}
	for _, k := range keys {
		s += " " + k + "=" + strings.Join(strings.Fields(fmt.Sprint(i[k])), " ")
	}
	return s
}
func execute(o Options) Result {
	a := o.Args
	bad := fail(2, errors.New("invalid command or arguments, see wh help"))
	if len(a) == 0 {
		return bad
	}
	if o.Startup && (a[0] != "context" || len(a) != 1) || o.Dry && !slices.Contains([]string{"worktree", "main", "sync", "adapter", "schedule", "bootstrap", "refresh"}, a[0]) ||
		o.Apply && !slices.Contains([]string{"daemon", "worktree", "main", "adapter", "schedule", "bootstrap", "refresh", "sync"}, a[0]) ||
		o.Rollback != "" && a[0] != "sync" ||
		o.Group != "" && !slices.Contains([]string{"projects", "resolve", "dependencies", "context"}, a[0]) ||
		o.Reverse && a[0] != "dependencies" ||
		o.Refresh && (a[0] != "schedule" || len(a) != 2 || a[1] != "install") {
		return bad
	}
	if a[0] == "daemon" {
		return daemonCommand(o)
	}
	if a[0] == "workspaces" {
		if len(a) != 1 || o.Group != "" {
			return bad
		}
		return workspaces(o.Cwd)
	}
	if a[0] == "ph" {
		if len(a) > 2 {
			return bad
		}
		if len(a) == 2 && a[1] == "all" {
			return phAll()
		}
	}
	if a[0] == "main" || a[0] == "maintenance" && len(a) == 2 && strings.HasPrefix(a[1], "main-") {
		return mainCommand(o)
	}
	if len(a) == 3 && (a[0] == "clone" || a[0] == "attach" && model.SafeOrigin(a[1])) {
		return team(a[1], a[2], a[0] == "clone")
	}
	if a[0] == "fingerprint" && len(a) == 2 {
		f, e := readSource(a[1])
		if e != nil {
			return fail(2, e)
		}
		return ok(Item{"sha256": digest(f)})
	}
	if a[0] == "adapter" {
		return adapter(o)
	}
	if a[0] == "init" || a[0] == "attach" {
		var id string
		var e error
		switch {
		case a[0] == "init" && len(a) == 2:
			id, e = initMap(a[1])
		case a[0] == "attach" && len(a) == 3:
			id, e = bind(a[1], a[2])
		default:
			return bad
		}
		if e != nil {
			return fail(2, e)
		}
		return ok(Item{"id": id, "operation": a[0]})
	}
	s, e := openSession(o.Cwd)
	if e != nil {
		if e == fs.ErrNotExist {
			return result("outside", 3)
		}
		return fail(2, e)
	}
	r := s.query(o, bad)
	r.Workspace = s.M.ID
	return r
}
func (s *Session) query(o Options, bad Result) Result {
	a := o.Args
	group := s.Group
	if o.Group != "" {
		var matches []string
		for id, g := range s.M.Groups {
			if g.Matches(model.Fold(o.Group)) {
				matches = append(matches, id)
			}
		}
		if len(matches) == 0 {
			return result("unknown group", 3)
		}
		if len(matches) > 1 {
			return result("ambiguous group", 4)
		}
		group = matches[0]
	}
	switch a[0] {
	case "ph":
		return s.ph(a[1:])
	case "maintenance":
		if len(a) != 2 {
			return bad
		}
		return s.maintenance(a[1])
	case "schedule":
		return s.schedule(o)
	case "bootstrap", "refresh":
		return s.transfer(o)
	case "worktree":
		return s.worktree(o, bad)
	case "doctor":
		if len(a) != 1 {
			return bad
		}
		return s.doctor()
	case "sync":
		if len(a) != 1 {
			return bad
		}
		return s.syncAll(o)
	case "scan", "discover":
		if len(a) != 1 {
			return bad
		}
		items, e := s.scan(a[0] == "scan")
		if e != nil {
			return fail(1, e)
		}
		return ok(items...)
	case "suggestions":
		if len(a) != 1 {
			return bad
		}
		return s.suggestions()
	case "projects":
		var items []Item
		for _, p := range s.M.Projects {
			if group == "" || s.M.Member(p, group) {
				items = append(items, s.item(p))
			}
		}
		return ok(items...)
	case "context", "resolve", "dependencies":
		if len(a) == 1 && a[0] == "context" {
			cur := s.Current
			if o.Group != "" {
				cur = model.Project{}
			}
			return s.context(cur, group, o.Startup)
		}
		if len(a) != 2 {
			return bad
		}
		if o.Group == "" {
			group = ""
		}
		r := s.navigate(o, group)
		s.recordSearch(o, group, r)
		return r
	}
	return bad
}
func (s *Session) item(p model.Project) Item {
	path := s.path(p)
	active := path
	if p.ID == s.Current.ID {
		active = s.Active
	}
	item := Item{"checkout": p.Checkout, "id": p.ID, "name": p.Name, "description": p.Description, "path": active, "canonical": path, "role": p.Role, "groups": p.Groups, "exists": directory(active)}
	if dir := s.worktreePath(p, ""); dir != "" {
		item["worktrees"] = dir
	}
	if p.Remote() {
		item["origin"] = p.Origin
	}
	return item
}
func (s *Session) neighbors(p model.Project, reverse bool) []Item {
	var items []Item
	for _, v := range s.M.Projects {
		a, b := p, v
		if reverse {
			a, b = b, a
		}
		if slices.Contains(a.Dependencies, b.ID) {
			items = append(items, s.item(v))
		}
	}
	return items
}
func (s *Session) worktreePath(p model.Project, group string) string {
	dir, err := s.M.WorktreeRoot(p)
	if err != nil {
		return ""
	} // Load rejects conflicting memberships.
	if p.ID == "" {
		if g := s.M.GroupWorktrees(group); g != "" {
			dir = g
		}
	}
	if dir == "" {
		return ""
	}
	return filepath.Join(s.Root, dir)
}

func (s *Session) context(p model.Project, group string, start bool) Result {
	m := s.M
	root := Item{"id": m.ID, "name": m.Name, "root": s.Root, "default_group": m.Default}
	if dir := s.worktreePath(p, group); dir != "" {
		root["worktrees"] = dir
	}
	if w := s.mainWarnings(p); len(w) > 0 {
		root["main_warnings"] = w
	}
	items := []Item{root}
	seen := map[string]bool{}
	add := func(v model.Entry) {
		for _, pointer := range v.Instructions {
			path := filepath.Join(s.Root, pointer)
			visible := s.allowed(path)
			if p.ID != "" && p.ID == s.Current.ID && s.Active != s.path(p) && model.Inside(s.path(p), path) {
				rel, _ := filepath.Rel(s.path(p), path)
				activePath, e := model.Resolve(s.Active, filepath.ToSlash(rel))
				if e != nil {
					continue
				}
				path = activePath
				visible = true
			}
			if !seen[path] && visible {
				items = append(items, Item{"instructions": path})
				seen[path] = true
			}
		}
		if !start {
			for _, link := range v.Knowledge {
				target := link.URL
				if link.Path != "" {
					target = filepath.Join(s.Root, link.Path)
					if !s.allowed(target) {
						continue
					}
				}
				items = append(items, Item{"knowledge": link.Title, "source": target})
			}
		}
	}
	add(m.Entry)
	var groups []string
	if p.ID != "" {
		groups = p.Groups
	} else if group != "" {
		groups = []string{group}
	}
	for _, id := range groups {
		var chain []model.Group
		for ; id != ""; id = m.Groups[id].Parent {
			chain = append(chain, m.Groups[id])
		}
		slices.Reverse(chain)
		for _, g := range chain {
			add(g.Entry)
		}
	}
	if p.ID != "" {
		item := s.item(p)
		active := item["path"].(string)
		item["current"] = p.ID == s.Current.ID
		item["selected"] = true
		if p.Remote() && item["exists"] == false {
			items = append(items, item)
			entry := p.Entry
			entry.Instructions = nil
			add(entry)
			items = append(items, s.neighbors(p, false)...)
			return ok(items...)
		}
		observed := facts(active, !start)
		if !start {
			stamp := s.observed(p)
			if stamp.When != "" {
				observed["last_contact"] = stamp.When
			}
			if stamp.Failed {
				observed["last_transfer_failed"] = true
			}
		}
		item["git"] = observed
		items = append(items, item)
		add(p.Entry)
		for _, rel := range []string{"AGENTS.md", ".agents/AGENTS.md"} {
			if f, e := model.Resolve(active, rel); e == nil && exists(f) && !seen[f] {
				items = append(items, Item{"instructions": f})
				seen[f] = true
			}
		}
		items = append(items, s.neighbors(p, false)...)
	} else {
		var ids []string
		for k := range m.Groups {
			ids = append(ids, k)
		}
		sort.Strings(ids)
		if start && group == "" && m.Default != "" {
			ids = append([]string{m.Default}, slices.DeleteFunc(ids, func(id string) bool { return id == m.Default })...)
			for _, v := range m.Projects {
				if m.Member(v, m.Default) {
					i := s.item(v)
					i["aliases"] = v.Aliases
					items = append(items, i)
				}
			}
		}
		for _, id := range ids {
			g := m.Groups[id]
			if group != "" && !m.Member(model.Project{Groups: []string{id}}, group) {
				continue
			}
			items = append(items, Item{"id": id, "group": g.Name, "aliases": g.Aliases, "default_project": g.Default})
		}
		for _, v := range m.Projects {
			if start && group == "" && m.Default != "" && m.Member(v, m.Default) {
				continue
			}
			if group == "" || m.Member(v, group) {
				i := s.item(v)
				i["aliases"] = v.Aliases
				items = append(items, i)
			}
		}
	}
	return ok(items...)
}

package app

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/gertyhiler/workspace-harness/internal/model"
)

var sshRepo = regexp.MustCompile(`^git@([A-Za-z0-9][A-Za-z0-9.-]*):([A-Za-z0-9._/-]+)$`)
var repoURL = regexp.MustCompile(`^https://[A-Za-z0-9][A-Za-z0-9.-]*(:[0-9]+)?/([A-Za-z0-9._/-]+)$`)

func projectOrigin(input string) string {
	if m := sshRepo.FindStringSubmatch(input); m != nil {
		input = "https://" + m[1] + "/" + m[2]
	}
	m := repoURL.FindStringSubmatch(input)
	if m == nil || !model.SafeOrigin(input) || !model.Portable(m[2]) {
		return ""
	}
	return input
}

type wizard struct {
	input *bufio.Reader
	out   io.Writer
	err   error
}

func (w *wizard) ask(label, def string) string {
	if w == nil || w.err != nil {
		return def
	}
	fmt.Fprintf(w.out, "%s [%s]: ", label, def)
	line, err := w.input.ReadString('\n')
	if err != nil {
		w.err = errors.New("cancelled")
		return def
	}
	if v := strings.TrimSpace(line); v != "" {
		return v
	}
	return def
}
func (w *wizard) choose(label string, keys []string, def string) string {
	if def == "" && len(keys) > 0 && (w != nil || len(keys) == 1) {
		def = keys[0]
	}
	if w == nil {
		return def
	}
	for i, k := range keys {
		fmt.Fprintf(w.out, "  %d. %s\n", i+1, k)
	}
	v := w.ask(label, def)
	if i, e := strconv.Atoi(v); e == nil && i > 0 && i <= len(keys) {
		return keys[i-1]
	}
	return v
}

func chooseWorkspace(cwd, id string, w *wizard) (*Session, error) {
	if id == "" {
		if s, e := openSession(cwd); e == nil {
			return s, nil
		} else if !errors.Is(e, os.ErrNotExist) {
			return nil, e
		}
	}
	bindings, e := registry()
	if e != nil {
		return nil, e
	}
	byID := map[string]*Session{}
	for _, b := range bindings {
		s, e := openSession(b.Root)
		if e != nil || s.Root != b.Root {
			continue
		}
		if _, ok := byID[s.M.ID]; ok {
			return nil, errors.New("duplicate workspace ID; use --cwd")
		}
		byID[s.M.ID] = s
	}
	if id == "" {
		id = w.choose("Workspace", slices.Sorted(maps.Keys(byID)), "")
	}
	if s := byID[id]; s != nil {
		return s, nil
	}
	return nil, errors.New("select a registered --workspace ID or --cwd PATH")
}

func projectCommand(args []string, in *os.File, out io.Writer) Result {
	add := args[0] == "add"
	fs := flag.NewFlagSet(args[0], flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	cwd := fs.String("cwd", ".", "")
	workspace := fs.String("workspace", "", "")
	apply := fs.Bool("apply", false, "")
	dry := fs.Bool("dry-run", false, "")
	machine := fs.Bool("json", false, "")
	var id, group, groupName, role, desc, dest string
	var remote, purge bool
	if !add {
		fs.BoolVar(&purge, "purge", false, "")
	}
	if add {
		fs.StringVar(&id, "id", "", "")
		fs.StringVar(&group, "group", "", "")
		fs.StringVar(&groupName, "new-group", "", "")
		fs.StringVar(&role, "role", "service", "")
		fs.StringVar(&desc, "description", "", "")
		fs.StringVar(&dest, "path", "", "")
		fs.BoolVar(&remote, "remote", false, "")
	}
	rest := args[1:]
	if len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
		rest = append(slices.Clone(rest[1:]), rest[0])
	}
	if err := fs.Parse(rest); err != nil || fs.NArg() != 1 || (*apply && *dry) {
		return fail(2, errors.New("expected add URL or remove ID with valid options; see wh help"))
	}
	arg := fs.Arg(0)
	var w *wizard
	if stat, e := in.Stat(); e == nil && stat.Mode()&os.ModeCharDevice != 0 && !*machine && !*apply && !*dry {
		w = &wizard{input: bufio.NewReader(in), out: out}
	}
	s, e := chooseWorkspace(*cwd, *workspace, w)
	if e != nil {
		return fail(3, e)
	}
	plan := projectEdit{s: s, add: add, source: arg, purge: purge}
	if add {
		origin := projectOrigin(arg)
		if origin == "" {
			return fail(2, errors.New("expected credential-free HTTPS or git@host:owner/repo.git"))
		}
		name := strings.TrimSuffix(path.Base(origin), ".git")
		if id == "" {
			id = strings.Trim(regexp.MustCompile("[^a-z0-9]+").ReplaceAllString(strings.ToLower(name), "-"), "-")
			if !model.ValidID(id) {
				id = "project-" + id
			}
		}
		id = w.ask("Project ID", id)
		if group == "" && groupName == "" {
			def := s.Group
			if def == "" && len(s.Current.Groups) == 1 {
				def = s.Current.Groups[0]
			}
			if def == "" {
				def = s.M.Default
			}
			keys := slices.Sorted(maps.Keys(s.M.Groups))
			if w != nil {
				keys = append(keys, "+ new group")
			}
			group = w.choose("Group", keys, def)
			if group == "+ new group" {
				groupName = w.ask("New group ID", "")
				group = ""
			}
		}
		if groupName != "" {
			if group != "" || !model.ValidID(groupName) || s.M.Groups[groupName].ID != "" {
				return fail(2, errors.New("invalid or existing new group"))
			}
			plan.newGroup = groupName
			group = groupName
		} else if s.M.Groups[group].ID == "" {
			return fail(2, errors.New("specify --group ID or --new-group ID"))
		}
		mode := "local"
		if remote {
			mode = "remote"
		} else {
			mode = w.choose("Checkout", []string{"local", "remote"}, "local")
		}
		if dest == "" {
			dest = name
		}
		if desc == "" {
			desc = name
		}
		plan.p = model.Project{Entry: model.Entry{ID: id, Name: name}, Groups: []string{group}, Path: w.ask("Destination relative to "+s.Root, dest), Role: w.ask("Role", role), Description: w.ask("Description", desc), Origin: origin, Checkout: mode}
	} else {
		plan.p = s.M.Find(arg)
		if plan.p.ID == "" {
			return result("no match", 3)
		}
	}
	if w != nil && w.err != nil {
		return fail(1, w.err)
	}
	r := plan.run(w, *apply)
	r.Workspace = s.M.ID
	return r
}

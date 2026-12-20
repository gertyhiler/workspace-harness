package app

import (
	"slices"
	"strings"

	"github.com/gertyhiler/workspace-harness/internal/model"
)

func (s *Session) navigationGroups() []string {
	if s.Group != "" {
		return []string{s.Group}
	}
	if s.Current.ID != "" {
		return s.Current.Groups
	}
	if s.M.Default != "" {
		return []string{s.M.Default}
	}
	return nil
}

func (s *Session) projectScope(p model.Project) string {
	for _, g := range s.navigationGroups() {
		if s.M.Member(p, g) {
			return "group"
		}
	}
	if slices.Contains(s.Current.Dependencies, p.ID) {
		return "dependency"
	}
	return "workspace"
}

func roleTerm(q string) string {
	switch q {
	case "бек", "бэк", "бэкенд", "бекенд", "back":
		return "backend"
	case "фронт", "фронтенд", "фронтэнд", "front":
		return "frontend"
	}
	return q
}

type roleReference struct{ role, ref string }

// A qualifier may precede or follow the role.
func (s *Session) roleReferences(q string) []roleReference {
	terms := strings.Fields(q)
	if len(terms) < 2 {
		return nil
	}
	var refs []roleReference
	for _, i := range []int{0, len(terms) - 1} {
		role := roleTerm(terms[i])
		if !slices.ContainsFunc(s.M.Projects, func(p model.Project) bool { return p.Role == role || p.Role == terms[i] }) {
			continue
		}
		ref := terms[:i]
		if i == 0 {
			ref = terms[1:]
		}
		refs = append(refs, roleReference{terms[i], strings.Join(ref, " ")})
	}
	return refs
}

func (s *Session) qualifiedRole(refs []roleReference) (string, []string) {
	for _, r := range refs {
		var groups []string
		for id, g := range s.M.Groups {
			if g.Matches(r.ref) {
				groups = append(groups, id)
			}
		}
		if len(groups) > 0 {
			return r.role, groups
		}
	}
	return "", nil
}

func (s *Session) navigate(o Options, explicit string) Result {
	cmd := o.Args[0]
	q := model.Fold(o.Args[1])
	if q == "" {
		return noProject()
	}
	if p := s.M.Find(q); p.ID != "" {
		if explicit != "" && !s.M.Member(p, explicit) {
			return noProject()
		}
		return s.matched(o, []model.Project{p}, "id", explicit)
	}
	refs := s.roleReferences(q)
	if role, groups := s.qualifiedRole(refs); len(groups) > 0 {
		if len(groups) > 1 {
			return result("ambiguous group", 4)
		}
		group := groups[0]
		if explicit != "" {
			switch {
			case s.M.Member(model.Project{Groups: []string{explicit}}, group):
				group = explicit
			case !s.M.Member(model.Project{Groups: []string{group}}, explicit):
				return noProject()
			}
		}
		explicit, q = group, role
		refs = nil
	} else if explicit == "" && cmd == "resolve" {
		var selected string
		for id, g := range s.M.Groups {
			if g.Matches(q) {
				if selected != "" {
					return result("ambiguous group", 4)
				}
				selected = id
			}
		}
		if selected != "" {
			return s.context(model.Project{}, selected, false)
		}
	}
	if cmd == "resolve" {
		if r, ok := s.relativeRole(o, refs, explicit); ok {
			return r
		}
	}
	role := roleTerm(q)
	terms := discoveryTerms(q)
	if cmd != "resolve" || slices.ContainsFunc(s.M.Projects, func(p model.Project) bool { return p.Role == role || p.Role == q }) {
		terms = nil
	}
	var hints []model.Project
	for _, scope := range []string{"group", "dependency", "workspace"} {
		var names, literal, roles, descriptions, keywords, typos []model.Project
		for _, p := range s.M.Projects {
			if explicit != "" {
				if !s.M.Member(p, explicit) {
					continue
				}
			} else if s.projectScope(p) != scope {
				continue
			}
			switch {
			case p.Matches(q):
				names = append(names, p)
			case p.Role == q:
				literal = append(literal, p)
			case p.Role == role:
				roles = append(roles, p)
			case len(terms) > 0:
				if slices.Equal(words(model.Fold(p.Description)), terms) {
					descriptions = append(descriptions, p)
					continue
				}
				switch projectWords(p, terms) {
				case "words":
					keywords = append(keywords, p)
				case "typo":
					typos = append(typos, p)
				}
			}
		}
		switch {
		case len(names) > 0:
			return s.matched(o, names, "exact", explicit)
		case len(literal) > 0:
			return s.matched(o, literal, "role", explicit)
		case len(roles) > 0:
			return s.matched(o, roles, "role", explicit)
		case len(descriptions) > 0:
			return s.matched(o, descriptions, "description", explicit)
		case len(keywords) > 0:
			return s.candidates(keywords, "words", explicit)
		}
		if len(hints) == 0 {
			hints = typos
		}
		if explicit != "" {
			break
		}
	}
	if len(hints) > 0 {
		return s.candidates(hints, "typo", explicit)
	}
	return noProject()
}

func noProject() Result {
	r := result("no match", 3)
	r.Warnings = []string{"No matching project in the workspace map. Continue with standard repository discovery."}
	return r
}

func (s *Session) matched(o Options, projects []model.Project, kind, explicit string) Result {
	if len(projects) > 1 {
		return s.candidates(projects, kind, explicit)
	}
	p := projects[0]
	switch o.Args[0] {
	case "context":
		return s.context(p, explicit, false)
	case "dependencies":
		return ok(s.neighbors(p, o.Reverse)...)
	}
	return ok(s.queryItem(p, kind, explicit))
}

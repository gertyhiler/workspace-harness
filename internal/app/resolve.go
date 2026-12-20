package app

import (
	"fmt"
	"slices"
	"strings"

	"github.com/gertyhiler/workspace-harness/internal/model"
)

// Only resolve accepts project-relative phrases. Restrict role matches to the
// reference's groups, including descendants, without switching active checkout.
func (s *Session) relativeRole(o Options, refs []roleReference, explicit string) (Result, bool) {
	for _, r := range refs {
		var groups []string
		switch r.ref {
		case "current project", "this project", "current product", "this product", "текущего проекта", "этого проекта", "текущего продукта", "этого продукта":
			groups = s.navigationGroups()
		default:
			anchor := s.M.Find(r.ref)
			if anchor.ID == "" {
				continue
			}
			groups = anchor.Groups
		}
		var hits, fallback []model.Project
		for _, p := range s.M.Projects {
			if explicit != "" && !s.M.Member(p, explicit) {
				continue
			}
			if slices.ContainsFunc(groups, func(g string) bool { return s.M.Member(p, g) }) {
				switch p.Role {
				case r.role:
					hits = append(hits, p)
				case roleTerm(r.role):
					fallback = append(fallback, p)
				}
			}
		}
		if len(hits) == 0 {
			hits = fallback
		}
		if len(hits) == 0 {
			return noProject(), true
		}
		// The shared result builder uses a nonempty qualifier to mark group scope.
		return s.matched(o, hits, "role", groups[0]), true
	}
	return Result{}, false
}

func resolveText(r Result) string {
	var ps []Item
	var group string
	for _, p := range r.Items {
		if name, ok := p["group"].(string); ok && group == "" {
			group = strings.Join(strings.Fields(name), " ")
		}
		if p["role"] != nil {
			ps = append(ps, p)
		}
	}
	if len(ps) == 0 {
		return ""
	}
	var b strings.Builder
	if len(ps) > 1 || group != "" {
		if group == "" {
			group = fmt.Sprintf("Matches in %v", ps[0]["scope"])
		}
		fmt.Fprintf(&b, "%s (%d)\n", group, len(ps))
		for _, p := range ps {
			fmt.Fprintf(&b, "%v  %v  checkout=%v exists=%v  %v\n", p["id"], p["role"], p["checkout"], p["exists"], strings.Join(strings.Fields(fmt.Sprint(p["description"])), " "))
		}
	} else {
		fmt.Fprintln(&b, r.Status)
		card := Item{}
		for _, key := range []string{"id", "role", "groups", "description", "scope", "match", "checkout", "exists", "path", "origin", "worktrees"} {
			if value, ok := ps[0][key]; ok {
				card[key] = value
			}
		}
		fmt.Fprintln(&b, line(card))
	}
	return b.String()
}

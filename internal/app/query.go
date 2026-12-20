package app

import (
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/gertyhiler/workspace-harness/internal/model"
)

func discoveryTerms(q string) []string {
	if len(q) > 512 || strings.ContainsAny(q, "/\\") {
		return nil
	}
	terms := words(q)
	if len(terms) > 12 || len(terms) == 1 && len([]rune(terms[0])) < 3 {
		return nil
	}
	for i, t := range terms {
		if slices.Contains(terms[:i], t) {
			return nil
		}
	}
	return terms
}

// Match in a single field. Never combine unrelated alias fragments.
func projectWords(p model.Project, terms []string) string {
	hint := ""
fields:
	for _, field := range append([]string{p.ID, p.Name, p.Description}, p.Aliases...) {
		tokens := words(model.Fold(field))
		if len(tokens) < len(terms) {
			continue
		}
		missing := ""
		for _, t := range terms {
			if slices.Contains(tokens, t) {
				continue
			}
			if missing != "" {
				continue fields
			}
			missing = t
		}
		if missing == "" {
			return "words"
		}
		if slices.ContainsFunc(tokens, func(v string) bool { return !slices.Contains(terms, v) && nearWord(missing, v) }) {
			hint = "typo"
		}
	}
	return hint
}

func (s *Session) candidates(projects []model.Project, kind, explicit string) Result {
	r := result("ambiguous", 4)
	if len(projects) == 1 {
		r = result("suggestion", 3)
	}
	r.candidateCount = len(projects)
	limit := len(projects)
	if kind == "words" || kind == "typo" || kind == "description" {
		limit = min(3, limit)
	}
	for _, p := range projects[:limit] {
		r.Items = append(r.Items, s.queryItem(p, kind, explicit))
	}
	if len(projects) > limit {
		r.Warnings = append(r.Warnings, "Showing first 3 candidates. Narrow the query or use --group.")
	}
	return r
}

func (s *Session) queryItem(p model.Project, kind, explicit string) Item {
	item := s.item(p)
	item["match"] = kind
	item["scope"] = s.projectScope(p)
	if explicit != "" {
		item["scope"] = "group"
	}
	if len(p.Dependencies) > 0 {
		item["dependencies"] = p.Dependencies
	}
	if s.M.Worktrees != "" {
		item["worktrees"] = filepath.Join(s.Root, s.M.Worktrees)
	}
	return item
}

func words(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) })
}

// Allow a single inserted, dropped, substituted or transposed character.
// Deliberately exclude short identifiers.
func nearWord(a, b string) bool {
	x, y := []rune(a), []rune(b)
	if len(x) > len(y) {
		x, y = y, x
	}
	if len(x) < 5 || len(y) > len(x)+1 {
		return false
	}
	for i := range x {
		if x[i] == y[i] {
			continue
		}
		if len(x) < len(y) {
			return slices.Equal(x[i:], y[i+1:])
		}
		return slices.Equal(x[i+1:], y[i+1:]) ||
			i+1 < len(x) && x[i] == y[i+1] && x[i+1] == y[i] && slices.Equal(x[i+2:], y[i+2:])
	}
	return len(x) < len(y)
}

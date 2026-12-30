package durable

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
)

func groupFor(name string) string {
	switch name {
	case "apply_patch", "workspace":
		return "workspace"
	case "code":
		return "code"
	}
	for _, g := range []string{"computer", "mcp", "git"} {
		if strings.HasPrefix(name, g+"_") {
			return g
		}
	}
	return ""
}

func sortedStringKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func selectToolGroups(all map[string]agent.Tool, isChild bool, role, query string) (names, groups, availableGroups []string) {
	q := strings.ToLower(strings.TrimSpace(query))
	norm := strings.NewReplacer(" ", "_", "-", "_").Replace(q)
	nameSet := map[string]bool{}
	groupSet := map[string]bool{}
	availSet := map[string]bool{}
	allowed := make(map[string]agent.Tool, len(all))
	for name, t := range all {
		group := groupFor(name)
		if group == "" {
			continue
		}
		if isChild && !roleAllowsTool(role, name) {
			continue
		}
		allowed[name] = t
		availSet[group] = true
	}
	if q == "*" {
		for name := range allowed {
			nameSet[name] = true
			groupSet[groupFor(name)] = true
		}
		return sortedStringKeys(nameSet), sortedStringKeys(groupSet), sortedStringKeys(availSet)
	}

	for name := range allowed {
		g := groupFor(name)
		if q == "" {
			continue
		}
		if norm == g || q == g || strings.Contains(name, q) || strings.Contains(name, norm) {
			nameSet[name] = true
			groupSet[g] = true
		}
	}
	if len(nameSet) == 0 {
		var terms []string
		for _, t := range strings.FieldsFunc(norm, func(r rune) bool {
			return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9')
		}) {
			if len(t) >= 2 {
				terms = append(terms, t)
			}
		}
		if len(terms) > 0 {
			for name, tool := range allowed {
				hay := strings.ToLower(name + " " + tool.Schema.Description)
				allHit := true
				for _, term := range terms {
					if !strings.Contains(hay, term) {
						allHit = false
						break
					}
				}
				if allHit {
					nameSet[name] = true
					groupSet[groupFor(name)] = true
				}
			}
		}
	}
	return sortedStringKeys(nameSet), sortedStringKeys(groupSet), sortedStringKeys(availSet)
}

func (r *Runtime) loadGroup(ctx context.Context, s step, query string) (string, error) {
	q := strings.ToLower(strings.TrimSpace(query))
	names, groups, avail := selectToolGroups(r.cfg.Engine.Tools, s.isChild, s.childRole, query)
	if q == "*" {
		return "Available on demand: " + strings.Join(names, ", "), nil
	}
	if len(names) == 0 || len(groups) == 0 {
		if len(avail) == 0 {
			return "", errors.New("no matching enabled tools (optional tool groups are disabled)")
		}
		return "", fmt.Errorf("no matching enabled tools for %q (available groups: %s; use a group name or \"*\" for all names)", query, strings.Join(avail, ", "))
	}
	e := r.tx(ctx, func(t *sql.Tx) error {
		for _, g := range groups {
			if err := s.event(t, "tools.loaded", g); err != nil {
				return err
			}
		}
		return nil
	})
	return "Loaded for next turn: " + strings.Join(names, ", "), e
}

func (r *Runtime) schemas(s step) []ai.Tool {
	var out []ai.Tool
	for _, t := range r.toolListForStep(s) {
		out = append(out, ai.Tool{Type: "function", Function: t.Schema})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Function.Name < out[j].Function.Name })
	return out
}

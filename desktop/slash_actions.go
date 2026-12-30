package desktop

import (
	"strings"
	"time"
	"unicode"

	dcomp "github.com/QinYangWang/brus/desktop/components"
	"github.com/QinYangWang/brus/durable"
)

func (a *app) composerSlashActions() []dcomp.ComposerAction {
	items := a.composerActions()
	if !a.rt.loaded && !a.rt.loading && time.Since(a.rt.lastLoadAttempt) > 30*time.Second {
		a.loadRuntimeSettings(false)
	}
	seenTpl := map[string]bool{}
	for _, tmpl := range a.rt.view.Templates {
		if tmpl.Name == "" || seenTpl[tmpl.Name] {
			continue
		}
		if tmpl.Workspace != "" && tmpl.Workspace != a.currentWorkspaceName() {
			continue
		}
		seenTpl[tmpl.Name] = true
		desc := tmpl.Description
		if desc == "" {
			desc = tmpl.Name
		}
		items = append(items, dcomp.ComposerAction{ID: "tpl:" + tmpl.Name, Label: "/" + tmpl.Name, Description: desc})
	}
	seenSkill := map[string]bool{}
	for _, sk := range a.rt.view.Skills {
		if sk.Name == "" || seenSkill[sk.Name] {
			continue
		}
		if sk.Workspace != "" && sk.Workspace != a.currentWorkspaceName() {
			continue
		}
		seenSkill[sk.Name] = true
		desc := sk.Description
		if desc == "" {
			desc = sk.Name
		}
		items = append(items, dcomp.ComposerAction{ID: "sk:" + sk.Name, Label: "/skill:" + sk.Name, Description: desc})
	}
	return items
}

func stripLeadingSlashToken(s string) string {
	r := []rune(s)
	start := 0
	for start < len(r) && unicode.IsSpace(r[start]) {
		start++
	}
	if start >= len(r) || r[start] != '/' {
		return s
	}
	end := start + 1
	for end < len(r) && !unicode.IsSpace(r[end]) {
		end++
	}
	return strings.TrimSpace(string(r[end:]))
}

func (a *app) findComposerTemplate(name string) (durable.PromptTemplate, bool) {
	var result durable.PromptTemplate
	found := false
	for _, t := range a.rt.view.Templates {
		if t.Name != name || (t.Workspace != "" && t.Workspace != a.currentWorkspaceName()) {
			continue
		}
		if !found || t.Workspace != "" {
			result, found = t, true
		}
	}
	return result, found
}

func (a *app) slashComposerInsertText(id, current string) (string, bool) {
	isTpl := strings.HasPrefix(id, "tpl:")
	isSkill := strings.HasPrefix(id, "sk:")
	if !isTpl && !isSkill {
		return "", false
	}
	rest := strings.TrimSpace(stripLeadingSlashToken(current))
	var next string
	if isTpl {
		t, ok := a.findComposerTemplate(strings.TrimPrefix(id, "tpl:"))
		if !ok {
			return "", false
		}
		next = applyTemplate(t.Body, rest)
	} else {
		name := strings.TrimPrefix(id, "sk:")
		if name == "" {
			return "", false
		}
		next = "@skill:" + name + " " + rest
	}
	return next, true
}

func (a *app) applySlashComposerAction(id string) bool {
	isTpl := strings.HasPrefix(id, "tpl:")
	isSkill := strings.HasPrefix(id, "sk:")
	if !isTpl && !isSkill {
		return false
	}
	current := a.input
	if a.inputSig != nil {
		current = a.inputSig.Peek()
	}
	next, ok := a.slashComposerInsertText(id, current)
	if !ok {
		return true
	}
	a.input = next
	setSig(a.inputSig, next)
	a.rememberDraft(a.currentDraftLocation())
	a.bump()
	return true
}

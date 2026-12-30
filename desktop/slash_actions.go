package desktop

import (
	"strings"
	"time"
	"unicode"

	"github.com/QinYangWang/brus/components"
	"github.com/QinYangWang/brus/components/lucide"
)

func (a *app) composerSlashActions() []components.ComposerAction {
	builtinGroup := a.localText("Built-in commands", "系统内置命令")
	base := a.composerActions()
	items := make([]components.ComposerAction, 0, len(base)+len(a.rt.view.Skills)+len(a.rt.view.MCPTools))
	for _, it := range base {
		it.Group = builtinGroup
		it.Icon = lucide.Terminal
		items = append(items, it)
	}
	if !a.rt.loaded && !a.rt.loading && time.Since(a.rt.lastLoadAttempt) > 30*time.Second {
		a.loadRuntimeSettings(false)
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
		items = append(items, components.ComposerAction{
			ID: "sk:" + sk.Name, Label: "/skill:" + sk.Name, Description: desc,
			Group: "Skills", Icon: lucide.Sparkles,
		})
	}
	seenMCP := map[string]bool{}
	for _, mcp := range a.rt.view.MCPTools {
		if mcp.Name == "" || seenMCP[mcp.Name] {
			continue
		}
		seenMCP[mcp.Name] = true
		desc := mcp.Description
		if desc == "" {
			desc = mcp.Name
		}
		items = append(items, components.ComposerAction{
			ID: "mcp:" + mcp.Name, Label: "/mcp:" + strings.TrimPrefix(mcp.Name, "mcp_"), Description: desc,
			Group: "MCP", Icon: lucide.Plug,
		})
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

func (a *app) slashComposerInsertText(id, current string) (string, bool) {
	var token string
	switch {
	case strings.HasPrefix(id, "sk:"):
		name := strings.TrimPrefix(id, "sk:")
		if name == "" {
			return "", false
		}
		token = "@skill:" + name
	case strings.HasPrefix(id, "mcp:"):
		name := strings.TrimPrefix(id, "mcp:")
		if name == "" {
			return "", false
		}
		token = name
	default:
		return "", false
	}
	rest := strings.TrimSpace(stripLeadingSlashToken(current))
	next := token + " "
	if rest != "" {
		next += rest
	}
	return next, true
}

func (a *app) applySlashComposerAction(id string) bool {
	if !strings.HasPrefix(id, "sk:") && !strings.HasPrefix(id, "mcp:") {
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

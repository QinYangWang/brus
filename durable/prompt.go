package durable

import (
	"path/filepath"
	"sort"
	"strings"

	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
)

// systemPromptBlocks builds cache-ordered system prompt blocks outside any transaction.
// Block 0 is global and CWD-independent; Block 1 is workspace-scoped.
// Child sessions filter tools according to their assigned role.
func (r *Runtime) systemPromptBlocks(s step) []string {
	cwd := r.effectiveWorkdir(s.workspace, s.workdir)
	cfgSkills, cfgPreamble, cfgAppend := r.promptSettings()
	skillDirs := append([]string(nil), cfgSkills...)
	skillDirs = append(skillDirs, r.defaultGlobalSkillDirs()...)
	if cwd != "" {
		skillDirs = append(skillDirs, filepath.Join(cwd, ".brus", "skills"), filepath.Join(cwd, ".agents", "skills"))
	}
	skillDirs = uniqueCleanDirs(skillDirs...)
	promptCfg := r.cfg.Prompt
	if cfgPreamble != "" {
		promptCfg.Preamble = cfgPreamble
	}
	if cfgAppend != "" {
		promptCfg.Append = cfgAppend
	}
	opt := agent.PromptOptions{
		PromptConfig: promptCfg,
		Tools:        r.toolListForStep(s),
		Model:        s.model,
		Cwd:          cwd,
	}
	if len(opt.ContextFiles) > 0 {
		opt.ContextFiles = append([]agent.ContextFile(nil), opt.ContextFiles...)
	}
	if len(opt.Skills) == 0 {
		opt.Skills = agent.DiscoverSkills(skillDirs...)
	}
	ws := agent.LoadWorkspacePrompt(cwd)
	if ws.Preamble != "" {
		opt.Preamble = ws.Preamble
	}
	if ws.Append != "" {
		opt.Append = ws.Append
	}
	if ws.ContextFile != nil {
		opt.ContextFiles = append(opt.ContextFiles, *ws.ContextFile)
	}
	if extra := roleAddendum(cwd, s); extra != "" {
		if strings.TrimSpace(opt.Append) != "" {
			opt.Append = strings.TrimSpace(opt.Append) + "\n\n" + extra
		} else {
			opt.Append = extra
		}
	}
	return agent.BuildPromptBlocks(opt)
}

func roleAddendum(cwd string, s step) string {
	if s.isChild {
		if spec, ok := resolveSubagentSpec(cwd, s.childRole); ok || spec.Addendum != "" {
			return spec.Addendum
		}
		return ""
	}
	return ""
}

func (r *Runtime) toolListForStep(s step) []agent.Tool {
	out := make([]agent.Tool, 0, len(r.tools)+1)
	for name, t := range r.tools {
		if s.isChild {
			spec, ok := resolveBuiltinSubagent(s.childRole)
			if !ok {
				spec = subagentSpec{Name: s.childRole, ReadOnly: true}
			}
			if s.childReadOnly != nil {
				spec.ReadOnly = *s.childReadOnly
			}
			if !subagentAllowsTool(spec, name) {
				continue
			}
		}
		if g := groupFor(name); s.groups != nil && g != "" && !s.groups[g] {
			continue
		}
		out = append(out, t)
	}

	return out
}

// withSystemBlocks prepends cache-ordered system prompt blocks unless history
// already starts with a system message.
func withSystemBlocks(messages []ai.ChatMessage, blocks []string) ([]ai.ChatMessage, int) {
	if len(blocks) == 0 || len(messages) > 0 && messageRole(messages[0]) == "system" {
		return messages, 0
	}
	out := make([]ai.ChatMessage, 0, len(messages)+len(blocks))
	added := 0
	for _, b := range blocks {
		if b == "" {
			continue
		}
		out = append(out, ai.SystemMessage{Role: "system", Content: b})
		added++
	}
	return append(out, messages...), added
}

// orderToolResults restores assistant tool-call order for concurrent tool tasks,
// since their result entries commit in completion order.
func orderToolResults(messages []ai.ChatMessage) []ai.ChatMessage {
	out := make([]ai.ChatMessage, 0, len(messages))
	for i := 0; i < len(messages); {
		calls := assistantToolCalls(messages[i])
		if messageRole(messages[i]) != "assistant" || len(calls) == 0 {
			out = append(out, messages[i])
			i++
			continue
		}
		order := make(map[string]int, len(calls))
		for idx, c := range calls {
			order[c.ID] = idx
		}
		out = append(out, messages[i])
		j := i + 1
		for j < len(messages) && messageRole(messages[j]) == "toolResult" {
			j++
		}
		if j-i-1 > 1 {
			group := append([]ai.ChatMessage(nil), messages[i+1:j]...)
			sort.SliceStable(group, func(a, b int) bool {
				ta, _ := ai.AsToolResult(group[a])
				tb, _ := ai.AsToolResult(group[b])
				ia, oka := order[ta.ToolCallID]
				ib, okb := order[tb.ToolCallID]
				if oka && okb {
					return ia < ib
				}
				if oka != okb {
					return oka
				}
				return false
			})
			out = append(out, group...)
		} else {
			out = append(out, messages[i+1:j]...)
		}
		answered := make(map[string]bool, j-i-1)
		for _, m := range messages[i+1 : j] {
			if tr, ok := ai.AsToolResult(m); ok {
				answered[tr.ToolCallID] = true
			}
		}
		for _, c := range calls {
			if c.ID != "" && !answered[c.ID] {
				out = append(out, toolResultMessage(c.ID, c.Name, "No result provided", false))
				answered[c.ID] = true
			}
		}
		i = j
	}
	return out
}

func flattenToolMessagesForDisabledTools(msgs []ai.ChatMessage) []ai.ChatMessage {
	hasTools := false
	callNames := map[string]string{}
	for _, m := range msgs {
		for _, c := range assistantToolCalls(m) {
			if c.ID != "" && c.Name != "" {
				callNames[c.ID] = c.Name
			}
		}
		if len(assistantToolCalls(m)) > 0 || messageRole(m) == "toolResult" {
			hasTools = true
		}
	}
	if !hasTools {
		return msgs
	}
	out := make([]ai.ChatMessage, 0, len(msgs))
	appendUser := func(content string, images []ai.ImageContent) {
		if len(out) > 0 && messageRole(out[len(out)-1]) == "user" {
			um, _ := ai.AsUser(out[len(out)-1])
			if um != nil {
				cp := *um
				if content != "" {
					old := ai.MessageText(cp)
					if old != "" {
						cp.Content = append(textBlocks(old+"\n\n"+content), nonTextBlocks(cp.Content)...)
					} else {
						cp.Content = append(textBlocks(content), nonTextBlocks(cp.Content)...)
					}
				}
				for _, im := range images {
					if im.Type == "" {
						im.Type = "image"
					}
					cp.Content = append(cp.Content, im)
				}
				out[len(out)-1] = cp
				return
			}
		}
		out = append(out, userTextMessage(content, images...))
	}
	for _, m := range msgs {
		switch messageRole(m) {
		case "toolResult":
			tr, _ := ai.AsToolResult(m)
			callID, name, text := "", "", ai.MessageText(m)
			imgs := messageImages(m)
			if tr != nil {
				callID, name = tr.ToolCallID, tr.ToolName
			}
			if name == "" {
				name = callNames[callID]
			}
			header := "[Tool result]"
			if name != "" {
				header = "[Tool result (" + name + ")]"
			}
			content := header
			if text != "" {
				content += "\n" + text
			}
			appendUser(content, imgs)
		case "user":
			appendUser(ai.MessageText(m), messageImages(m))
		case "assistant":
			calls := assistantToolCalls(m)
			if len(calls) > 0 {
				names := make([]string, 0, len(calls))
				for _, c := range calls {
					if c.Name != "" {
						names = append(names, c.Name)
					}
				}
				note := "[Called tools]"
				if len(names) > 0 {
					note = "[Called tools: " + strings.Join(names, ", ") + "]"
				}
				text := ai.MessageText(m)
				if text != "" {
					text += "\n\n" + note
				} else {
					text = note
				}
				out = append(out, assistantTextMessage(text))
			} else {
				out = append(out, m)
			}
		default:
			out = append(out, m)
		}
	}
	return out
}

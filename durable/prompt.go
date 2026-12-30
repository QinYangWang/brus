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
	out := make([]agent.Tool, 0, len(r.cfg.Engine.Tools)+1)
	for name, t := range r.cfg.Engine.Tools {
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
func withSystemBlocks(messages []ai.Message, blocks []string) ([]ai.Message, int) {
	if len(blocks) == 0 || len(messages) > 0 && messages[0].Role == "system" {
		return messages, 0
	}
	out := make([]ai.Message, 0, len(messages)+len(blocks))
	added := 0
	for _, b := range blocks {
		if b == "" {
			continue
		}
		out = append(out, ai.Message{Role: "system", Content: b})
		added++
	}
	return append(out, messages...), added
}

// orderToolResults restores assistant tool-call order for concurrent tool tasks,
// since their result entries commit in completion order.
func orderToolResults(messages []ai.Message) []ai.Message {
	out := make([]ai.Message, 0, len(messages))
	for i := 0; i < len(messages); {
		if messages[i].Role != "assistant" || len(messages[i].Calls) == 0 {
			out = append(out, messages[i])
			i++
			continue
		}
		calls := messages[i].Calls
		order := make(map[string]int, len(calls))
		for idx, c := range calls {
			order[c.ID] = idx
		}
		out = append(out, messages[i])
		j := i + 1
		for j < len(messages) && messages[j].Role == "tool" {
			j++
		}
		if j-i-1 > 1 {
			group := append([]ai.Message(nil), messages[i+1:j]...)
			sort.SliceStable(group, func(a, b int) bool {
				ia, oka := order[group[a].CallID]
				ib, okb := order[group[b].CallID]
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
			answered[m.CallID] = true
		}
		for _, c := range calls {
			if c.ID != "" && !answered[c.ID] {
				out = append(out, ai.Message{Role: "tool", CallID: c.ID, Content: "No result provided"})
				answered[c.ID] = true
			}
		}
		i = j
	}
	return out
}

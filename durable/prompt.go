package durable

import (
	"path/filepath"
	"sort"
	"strings"

	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/tools"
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
		if r.useBuiltinSkills() {
			opt.Skills = agent.DiscoverSkillsWithBuiltins(skillDirs...)
		} else {
			opt.Skills = agent.DiscoverSkills(skillDirs...)
		}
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
	if extra := roleAddendum(s); extra != "" {
		if strings.TrimSpace(opt.Append) != "" {
			opt.Append = strings.TrimSpace(opt.Append) + "\n\n" + extra
		} else {
			opt.Append = extra
		}
	}
	return agent.BuildPromptBlocks(opt)
}

func roleAddendum(s step) string {
	if s.isChild {
		switch s.childRole {
		case "verifier":
			return "Role: independent verifier. Read @skills/verify/SKILL.md. Do NOT modify files. Run real checks against the current workspace and end with a strict fenced JSON object containing verdict (\"pass\" or \"fail\"), summary, checks, and blocking_issues."
		case "reviewer":
			return "Role: adversarial reviewer. Read @skills/interrogate/SKILL.md and @skills/deslop/SKILL.md. Do NOT modify files. Report concrete findings ranked by severity with file paths and minimal fixes."
		case "implementer":
			return "Role: focused implementer. Implement only the assigned scope and tests inside your working directory. Do not push or create PRs."
		}
		return ""
	}
	if s.deliveryActive {
		return "Autonomous shipping mode is active (default autonomy: autopilot via local authenticated gh CLI). Read @skills/brus-ship/SKILL.md and @skills/brus-ship/principles.md, track progress with update_plan, obtain a fresh verifier PASS via delegate(role=\"verifier\"), commit with ship_commit, open/update PR with ship_pr, inspect CI with ship_ci_status/ship_ci_logs, schedule ship_babysit while checks are pending, and merge with ship_merge once green (autopilot)."
	}
	return ""
}

func (r *Runtime) toolListForStep(s step) []agent.Tool {
	out := make([]agent.Tool, 0, len(r.cfg.Engine.Tools)+1)
	hasDelegate := false
	for name, t := range r.cfg.Engine.Tools {
		if s.isChild && !roleAllowsTool(s.childRole, name) {
			continue
		}
		if name == "delegate" {
			hasDelegate = true
		}
		out = append(out, t)
	}
	if !s.isChild && s.deliveryActive && !hasDelegate {
		out = append(out, tools.Delegate())
	}
	return out
}

func (r *Runtime) deliveryTools() []ai.Tool {
	out := make([]ai.Tool, 0, len(r.cfg.Engine.Tools)+1)
	hasDelegate := false
	for name, t := range r.cfg.Engine.Tools {
		if name == "delegate" {
			hasDelegate = true
		}
		out = append(out, ai.Tool{Type: "function", Function: t.Schema})
	}
	if !hasDelegate {
		d := tools.Delegate()
		out = append(out, ai.Tool{Type: "function", Function: d.Schema})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Function.Name < out[j].Function.Name })
	return out
}

func (r *Runtime) childTools() []ai.Tool {
	return r.childToolsForRole("researcher")
}

func (r *Runtime) childToolsForRole(role string) []ai.Tool {
	out := make([]ai.Tool, 0, len(r.cfg.Engine.Tools))
	for name, t := range r.cfg.Engine.Tools {
		if !roleAllowsTool(role, name) {
			continue
		}
		out = append(out, ai.Tool{Type: "function", Function: t.Schema})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Function.Name < out[j].Function.Name })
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
	out := append([]ai.Message(nil), messages...)
	for i := 0; i < len(out); {
		if out[i].Role != "assistant" || len(out[i].Calls) == 0 {
			i++
			continue
		}
		order := make(map[string]int, len(out[i].Calls))
		for idx, c := range out[i].Calls {
			order[c.ID] = idx
		}
		j := i + 1
		for j < len(out) && out[j].Role == "tool" {
			j++
		}
		if j-i > 2 {
			group := out[i+1 : j]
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
		}
		i = j
	}
	return out
}

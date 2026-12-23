package durable

import (
	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
	"sort"
)

// systemPrompt builds this request's system prompt outside any transaction.
// Host configuration is used unless the workspace supplies its own preamble or
// append file; project context files are added after host context files.
func (r *Runtime) systemPrompt(s step) string {
	opt := agent.PromptOptions{
		PromptConfig: r.cfg.Prompt,
		Tools:        r.toolList(),
		Model:        s.model,
		Cwd:          r.workspaceRoot(s.workspace),
	}
	if len(opt.ContextFiles) > 0 {
		opt.ContextFiles = append([]agent.ContextFile(nil), opt.ContextFiles...)
	}
	ws := agent.LoadWorkspacePrompt(opt.Cwd)
	if ws.Preamble != "" {
		opt.Preamble = ws.Preamble
	}
	if ws.Append != "" {
		opt.Append = ws.Append
	}
	if ws.ContextFile != nil {
		opt.ContextFiles = append(opt.ContextFiles, *ws.ContextFile)
	}
	return agent.BuildSystemPrompt(opt)
}

func (r *Runtime) toolList() []agent.Tool {
	out := make([]agent.Tool, 0, len(r.cfg.Engine.Tools))
	for _, t := range r.cfg.Engine.Tools {
		out = append(out, t)
	}
	return out
}

// withSystemPrompt puts the prompt first unless history already starts with one.
func withSystemPrompt(messages []ai.Message, prompt string) []ai.Message {
	if prompt == "" || len(messages) > 0 && messages[0].Role == "system" {
		return messages
	}
	out := make([]ai.Message, 0, len(messages)+1)
	out = append(out, ai.Message{Role: "system", Content: prompt})
	return append(out, messages...)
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

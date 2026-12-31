package tools

import (
	"encoding/json"
	"testing"

	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
)

func TestBuiltinPromptBudget(t *testing.T) {
	var list []agent.Tool
	var defs []ai.Tool
	for _, tool := range Builtins(Options{}) {
		list = append(list, tool)
		defs = append(defs, tool.Definition())
	}
	data, err := json.Marshal(defs)
	if err != nil {
		t.Fatal(err)
	}
	extra := len(agent.BuildSystemPrompt(agent.PromptOptions{Tools: list})) - len(agent.BuildSystemPrompt(agent.PromptOptions{}))
	t.Logf("definitions=%d prompt delta=%d total=%d bytes", len(data), extra, len(data)+extra)
	if len(data)+extra > 3400 {
		t.Fatal("built-in prompt exceeds 3400-byte budget")
	}
}

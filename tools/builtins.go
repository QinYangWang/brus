package tools

import (
	"time"

	"github.com/QinYangWang/brus/agent"
)

type Options struct {
	WorkspaceRoot  string
	SkillsDirs     []string
	DefaultTimeout time.Duration
	MaxTimeout     time.Duration
}

func Builtins(opts Options) map[string]agent.Tool {
	return map[string]agent.Tool{
		"Read":     readTool(opts),
		"Write":    writeTool(),
		"Edit":     editTool(),
		"Grep":     grepTool(),
		"Glob":     findTool(),
		"Bash":     bashTool(opts),
		"WebFetch": WebFetch(),
	}
}

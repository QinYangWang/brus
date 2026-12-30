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
		"read":      readTool(opts),
		"write":     writeTool(),
		"edit":      editTool(),
		"grep":      grepTool(),
		"find":      findTool(),
		"ls":        lsTool(),
		"bash":      bashTool(opts),
		"web_fetch": WebFetch(),
	}
}

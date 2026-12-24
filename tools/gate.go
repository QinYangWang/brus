package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"path"
	"path/filepath"
	"strings"

	"github.com/QinYangWang/brus/agent"
	"github.com/bmatcuk/doublestar/v4"
)

var allowedEnvTemplates = map[string]bool{
	".env.example":  true,
	".env.sample":   true,
	".env.template": true,
}

// ProtectedPathsGate guards write and edit calls against modifying sensitive
// repository metadata, credentials, or caller-configured extra patterns.
func ProtectedPathsGate(extra ...string) agent.ToolGate {
	var patterns []string
	for _, p := range extra {
		p = strings.TrimSpace(filepath.ToSlash(p))
		if p != "" {
			patterns = append(patterns, p)
		}
	}
	return func(_ context.Context, in agent.ToolGateInput) agent.ToolGateResult {
		if in.ToolName != "write" && in.ToolName != "edit" {
			return agent.ToolGateResult{Decision: agent.GateAllow}
		}
		var a struct {
			Path string `json:"path"`
		}
		if err := json.Unmarshal([]byte(in.Arguments), &a); err != nil || a.Path == "" {
			return agent.ToolGateResult{Decision: agent.GateAllow}
		}
		clean := path.Clean(filepath.ToSlash(a.Path))
		base := strings.ToLower(path.Base(clean))

		if clean == ".git" || strings.HasPrefix(clean, ".git/") ||
			clean == ".brus" || strings.HasPrefix(clean, ".brus/") ||
			strings.HasSuffix(base, ".secrets") ||
			base == "id_rsa" || base == "id_ed25519" {
			return agent.ToolGateResult{
				Decision: agent.GateBlock,
				Risk:     1.0,
				Source:   "protected-path",
				Reason:   fmt.Sprintf("protected path %q cannot be modified", clean),
			}
		}

		if (base == ".env" || strings.HasPrefix(base, ".env.")) && !allowedEnvTemplates[base] {
			return agent.ToolGateResult{
				Decision: agent.GateAsk,
				Risk:     0.8,
				Source:   "protected-path",
				Reason:   fmt.Sprintf("modifying environment file %q requires confirmation", clean),
			}
		}

		for _, pat := range patterns {
			if ok, _ := doublestar.Match(pat, clean); ok {
				return agent.ToolGateResult{
					Decision: agent.GateAsk,
					Risk:     0.7,
					Source:   "protected-path",
					Reason:   fmt.Sprintf("path %q matches protected pattern %q", clean, pat),
				}
			}
			if ok, _ := doublestar.Match(pat, path.Base(clean)); ok {
				return agent.ToolGateResult{
					Decision: agent.GateAsk,
					Risk:     0.7,
					Source:   "protected-path",
					Reason:   fmt.Sprintf("path %q matches protected pattern %q", clean, pat),
				}
			}
		}
		return agent.ToolGateResult{Decision: agent.GateAllow}
	}
}

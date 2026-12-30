package durable

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/QinYangWang/brus/agent"
)

const (
	maxChildReportBytes = 4 << 10
	maxChildTurnLimit   = 24
)

var validAgentName = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,56}$`)

type subagentSpec struct {
	Name      string
	ReadOnly  bool
	Worktree  bool
	Model     string
	Effort    string
	MaxTurns  int
	Addendum  string
	ChildMode string
}

var builtinSubagentSpecs = map[string]subagentSpec{
	"researcher": {
		Name:     "researcher",
		ReadOnly: true,
		MaxTurns: 10,
		Addendum: "Role: focused read-only researcher. Do NOT modify files. Return a concise conclusions-first summary (<=4 KiB) with key file paths and line numbers; omit raw logs.",
	},
	"reviewer": {
		Name:     "reviewer",
		ReadOnly: true,
		MaxTurns: 10,
		Addendum: "Role: adversarial reviewer. Do NOT modify files. Report concrete findings ranked by severity with file paths and minimal fixes (<=4 KiB).",
	},
	"verifier": {
		Name:      "verifier",
		ReadOnly:  true,
		MaxTurns:  12,
		ChildMode: "write", // Allows read-only checks and tests in bash sandbox while stripping write/edit.
		Addendum:  "Role: independent verifier. Do NOT modify files. Run real checks against the current workspace and report whether they pass or fail, with concise evidence and any blocking issues.",
	},
	"implementer": {
		Name:     "implementer",
		ReadOnly: false,
		MaxTurns: 16,
		Addendum: "Role: focused implementer. Implement only the assigned scope and tests inside your working directory. Do not push or create PRs. Return a concise summary (<=4 KiB).",
	},
}

func normalizeSubagentName(name string) string {
	n := strings.ToLower(strings.TrimSpace(name))
	if n == "" {
		return "researcher"
	}
	if n == "explore" {
		return "researcher"
	}
	return n
}

// resolveBuiltinSubagent resolves a preset strictly in memory (safe inside SQLite tx).
func resolveBuiltinSubagent(name string) (subagentSpec, bool) {
	raw := strings.ToLower(strings.TrimSpace(name))
	if raw == "" {
		return builtinSubagentSpecs["researcher"], true
	}
	if spec, ok := builtinSubagentSpecs[normalizeSubagentName(raw)]; ok {
		return spec, true
	}
	return subagentSpec{}, false
}

func parseSubagentBool(v string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes":
		return true, true
	case "0", "false", "no":
		return false, true
	default:
		return false, false
	}
}

// loadWorkspaceSubagent reads .brus/agents/<name>.md via os.Root (call outside SQLite tx).
func loadWorkspaceSubagent(root, name string) (subagentSpec, bool) {
	raw := strings.ToLower(strings.TrimSpace(name))
	if root == "" || !validAgentName.MatchString(raw) {
		return subagentSpec{}, false
	}
	r, err := os.OpenRoot(root)
	if err != nil {
		return subagentSpec{}, false
	}
	defer r.Close()
	rel := filepath.Join(".brus", "agents", raw+".md")
	st, err := r.Stat(rel)
	if err != nil || !st.Mode().IsRegular() || st.Size() > agent.MaxPromptFile {
		return subagentSpec{}, false
	}
	f, err := r.Open(rel)
	if err != nil {
		return subagentSpec{}, false
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, agent.MaxPromptFile+1))
	if err != nil || len(data) > agent.MaxPromptFile {
		return subagentSpec{}, false
	}
	fields, body := agent.ParseFrontmatter(string(data))
	base, hasBase := resolveBuiltinSubagent(raw)
	if !hasBase {
		base = subagentSpec{Name: raw, ReadOnly: true, MaxTurns: defaultChildMaxTurns}
	}
	if v := strings.ToLower(strings.TrimSpace(fields["name"])); v != "" && validAgentName.MatchString(v) {
		base.Name = v
	}
	if b, ok := parseSubagentBool(fields["readonly"]); ok {
		base.ReadOnly = b
	}
	if b, ok := parseSubagentBool(fields["worktree"]); ok {
		base.Worktree = b
	}
	if m := strings.TrimSpace(fields["model"]); m != "" {
		base.Model = m
	}
	if e := strings.TrimSpace(fields["effort"]); e == "low" || e == "medium" || e == "high" {
		base.Effort = e
	}
	if mt := strings.TrimSpace(fields["max_turns"]); mt != "" {
		if n, perr := strconv.Atoi(mt); perr == nil && n >= 1 && n <= maxChildTurnLimit {
			base.MaxTurns = n
		}
	}
	if trimmed := strings.TrimSpace(body); trimmed != "" {
		base.Addendum = trimmed
	}
	return base, true
}

// resolveSubagentSpec merges .brus/agents/<name>.md over built-in presets (call outside tx).
func resolveSubagentSpec(root, name string) (subagentSpec, bool) {
	if custom, ok := loadWorkspaceSubagent(root, name); ok {
		return custom, true
	}
	if base, ok := resolveBuiltinSubagent(name); ok {
		return base, true
	}
	return subagentSpec{Name: normalizeSubagentName(name), ReadOnly: true, MaxTurns: defaultChildMaxTurns}, false
}

func subagentAllowsTool(spec subagentSpec, toolName string) bool {
	if toolName == "delegate" {
		return false
	}
	if spec.ReadOnly {
		return !isMutatingTool(toolName)
	}
	return true
}

func isMutatingTool(name string) bool {
	return multiTool(name) || name == "write" || name == "edit" ||
		(strings.HasPrefix(name, "git_") && name != "git_status" && name != "git_diff")
}

func roleAllowsTool(role, toolName string) bool {
	spec, ok := resolveBuiltinSubagent(role)
	if !ok {
		spec = subagentSpec{Name: role, ReadOnly: true}
	}
	return subagentAllowsTool(spec, toolName)
}

func clipChildReport(out, childSessionID string) string {
	if len(out) <= maxChildReportBytes {
		return out
	}
	kept := clipText(out, maxChildReportBytes)
	dropped := len(out) - len(strings.TrimSuffix(kept, "…"))
	if dropped < 0 {
		dropped = 0
	}
	return fmt.Sprintf("%s\n[truncated %d bytes; full transcript in child session %s]", kept, dropped, childSessionID)
}

func parseChildOverrides(rawCall string) (readOnly *bool, maxTurns int) {
	if strings.TrimSpace(rawCall) == "" {
		return nil, 0
	}
	var c struct {
		Function struct {
			Arguments string `json:"arguments"`
		} `json:"function"`
	}
	if json.Unmarshal([]byte(rawCall), &c) != nil {
		return nil, 0
	}
	var a struct {
		ReadOnly *bool `json:"readonly"`
		MaxTurns int   `json:"max_turns"`
	}
	if json.Unmarshal([]byte(c.Function.Arguments), &a) != nil {
		return nil, 0
	}
	mt := 0
	if a.MaxTurns > 0 {
		mt = min(a.MaxTurns, maxChildTurnLimit)
	}
	return a.ReadOnly, mt
}

type resolvedSkill struct {
	Meta agent.SkillMeta
	Body string
	Rest string
}

func (r *Runtime) resolveSkill(cwd, name, rest string) *resolvedSkill {
	if !validAgentName.MatchString(name) {
		return nil
	}
	cfgSkills, _, _ := r.promptSettings()
	var dirs []string
	if cwd != "" {
		dirs = append(dirs, filepath.Join(cwd, ".brus", "skills"), filepath.Join(cwd, ".agents", "skills"))
	}
	dirs = append(dirs, cfgSkills...)
	dirs = append(dirs, r.defaultGlobalSkillDirs()...)
	dirs = uniqueCleanDirs(dirs...)

	for _, dir := range dirs {
		root, err := os.OpenRoot(dir)
		if err != nil {
			continue
		}
		rel := filepath.Join(name, "SKILL.md")
		st, serr := root.Stat(rel)
		if serr != nil || !st.Mode().IsRegular() || st.Size() > agent.MaxPromptFile {
			root.Close()
			continue
		}
		f, oerr := root.Open(rel)
		if oerr != nil {
			root.Close()
			continue
		}
		data, rerr := io.ReadAll(io.LimitReader(f, agent.MaxPromptFile+1))
		f.Close()
		root.Close()
		if rerr != nil || len(data) > agent.MaxPromptFile {
			continue
		}
		fields, body := agent.ParseFrontmatter(string(data))
		meta := agent.SkillMeta{
			Name:                   name,
			Description:            fields["description"],
			Path:                   "@skills/" + name + "/SKILL.md",
			DisableModelInvocation: fields["disable-model-invocation"] == "true" || fields["disable-model-invocation"] == "1" || fields["disable-model-invocation"] == "yes",
			Model:                  strings.TrimSpace(fields["model"]),
		}
		if strings.ToLower(strings.TrimSpace(fields["context"])) == "fork" {
			meta.Context = "fork"
		}
		if ro, ok := parseSubagentBool(fields["readonly"]); ok {
			meta.ReadOnly = ro
		}
		return &resolvedSkill{Meta: meta, Body: strings.TrimSpace(body), Rest: strings.TrimSpace(rest)}
	}

	return nil
}

func (sk *resolvedSkill) expandedContent() string {
	var b strings.Builder
	fmt.Fprintf(&b, "<skill name=%q>\n%s\n</skill>", sk.Meta.Name, sk.Body)
	if sk.Rest != "" {
		b.WriteString("\n\n")
		b.WriteString(sk.Rest)
	}
	return b.String()
}

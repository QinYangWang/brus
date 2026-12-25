package agent

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// MaxPromptFile is the largest instruction or context file read into a system prompt.
const MaxPromptFile = 64 << 10

// ContextFile is a project instruction file included in the system prompt.
type ContextFile struct {
	Path    string
	Content string
}

// PromptConfig holds host-level system prompt customization. Workspace files
// (.brus/SYSTEM.md, .brus/APPEND_SYSTEM.md, and a context file) take precedence.
type PromptConfig struct {
	Preamble     string
	Append       string
	Guidelines   []string
	ContextFiles []ContextFile
}

// PromptOptions are the inputs used to build one request's system prompt.
type PromptOptions struct {
	PromptConfig
	Tools []Tool
	Model string
	Cwd   string
}

// PromptSection is one named section of the rendered system prompt. The
// preamble is untagged; every other section is wrapped in a tag of its name.
type PromptSection struct {
	Name    string
	Content string
}

// WorkspacePrompt contains optional instruction files found in a workspace.
type WorkspacePrompt struct {
	Preamble    string
	Append      string
	ContextFile *ContextFile
}

var contextFileNames = []string{"AGENTS.override.md", "AGENTS.md", "AGENTS.MD", "CLAUDE.md", "CLAUDE.MD"}

// BuildPromptSections constructs the ordered sections of the system prompt.
func BuildPromptSections(o PromptOptions) []PromptSection {
	preamble := strings.TrimSpace(o.Preamble)
	if preamble == "" {
		preamble = "You are a coding assistant running inside Brus, a local-first coding agent harness. Help users inspect files, run commands, and modify code."
	}
	tools := append([]Tool(nil), o.Tools...)
	sort.SliceStable(tools, func(i, j int) bool { return tools[i].Schema.Name < tools[j].Schema.Name })

	var sections []PromptSection
	sections = append(sections, PromptSection{Name: "preamble", Content: preamble})

	var toolLines strings.Builder
	names := make(map[string]bool, len(tools))
	for _, t := range tools {
		name := t.Schema.Name
		if name == "" {
			continue
		}
		names[name] = true
		desc := strings.Join(strings.Fields(t.Schema.Description), " ")
		if desc == "" {
			fmt.Fprintf(&toolLines, "- %s\n", name)
		} else {
			fmt.Fprintf(&toolLines, "- %s: %s\n", name, desc)
		}
	}
	if toolLines.Len() == 0 {
		toolLines.WriteString("(none)\n")
	}
	toolLines.WriteString("\nAdditional tools may be available.")
	sections = append(sections, PromptSection{Name: "tools", Content: toolLines.String()})

	var rules []string
	seen := map[string]bool{}
	addRule := func(rule string) {
		rule = strings.TrimSpace(rule)
		if rule == "" || seen[rule] {
			return
		}
		seen[rule] = true
		rules = append(rules, rule)
	}
	if names["read"] {
		addRule("Use read to examine files instead of cat or sed.")
	}
	if names["list"] || names["glob"] || names["grep"] {
		addRule("Use list, glob, and grep for file operations like listing, searching, and finding files.")
	}
	if names["write"] || names["edit"] {
		addRule("Use write or edit to change files, and read a file before editing it.")
	}
	if names["shell"] {
		addRule("shell runs commands in a sandboxed workspace without network access (read-only inspection commands run automatically; mutating or unsandboxed commands require approval).")
	}
	if names["delegate"] {
		addRule("Investigate and make changes directly yourself by default; use delegate only when the user asks for sub-agents or an independent read-only investigation clearly benefits from running in parallel.")
	}
	if names["ask_user"] {
		addRule("Use ask_user when acceptance criteria are ambiguous, multiple conflicting approaches exist, or a constraint conflict needs a user decision before making changes.")
	}
	hasSkill := false
	for name := range names {
		if strings.HasPrefix(name, "skill_") {
			hasSkill = true
			break
		}
	}
	if hasSkill {
		addRule("Skills are read-only tools; load a skill's instructions when the task matches its description.")
	}
	for name := range names {
		if strings.HasPrefix(name, "mcp_") {
			addRule("mcp_ tools call external MCP services and require approval on every call.")
			break
		}
	}
	for _, t := range tools {
		for _, g := range t.Guidelines {
			addRule(g)
		}
	}
	for _, g := range o.Guidelines {
		addRule(g)
	}
	addRule("Be concise in your responses")
	addRule("Show file paths clearly when working with files")
	if len(rules) > 0 {
		var b strings.Builder
		for _, r := range rules {
			b.WriteString("- ")
			b.WriteString(r)
			b.WriteByte('\n')
		}
		sections = append(sections, PromptSection{Name: "rules", Content: strings.TrimRight(b.String(), "\n")})
	}

	if s := strings.TrimSpace(o.Append); s != "" {
		sections = append(sections, PromptSection{Name: "addendum", Content: s})
	}
	if len(o.ContextFiles) > 0 {
		var b strings.Builder
		b.WriteString("Project-specific instructions and guidelines:")
		for _, f := range o.ContextFiles {
			if strings.TrimSpace(f.Content) == "" {
				continue
			}
			fmt.Fprintf(&b, "\n\n<project_instructions path=\"%s\">\n%s\n</project_instructions>", f.Path, strings.TrimSpace(f.Content))
		}
		if strings.Contains(b.String(), "<project_instructions") {
			sections = append(sections, PromptSection{Name: "project_context", Content: b.String()})
		}
	}
	if m := strings.TrimSpace(o.Model); m != "" {
		sections = append(sections, PromptSection{Name: "model", Content: "You are powered by the model " + m + "."})
	}
	if cwd := strings.TrimSpace(o.Cwd); cwd != "" {
		sections = append(sections, PromptSection{Name: "cwd", Content: strings.ReplaceAll(cwd, "\\", "/")})
	}
	return sections
}

// BuildSystemPrompt renders the complete system prompt for one request.
func BuildSystemPrompt(o PromptOptions) string {
	sections := BuildPromptSections(o)
	parts := make([]string, 0, len(sections))
	for _, s := range sections {
		if s.Name == "preamble" {
			parts = append(parts, s.Content)
			continue
		}
		parts = append(parts, fmt.Sprintf("<%s>\n%s\n</%s>", s.Name, s.Content, s.Name))
	}
	return strings.Join(parts, "\n\n")
}

// LoadWorkspacePrompt reads optional instructions from a workspace root. Files
// are read through os.Root so symlinks cannot escape the workspace.
func LoadWorkspacePrompt(root string) WorkspacePrompt {
	r, err := os.OpenRoot(root)
	if err != nil {
		return WorkspacePrompt{}
	}
	defer r.Close()
	var w WorkspacePrompt
	if s, ok := readRootFile(r, filepath.Join(".brus", "SYSTEM.md")); ok {
		w.Preamble = s
	}
	if s, ok := readRootFile(r, filepath.Join(".brus", "APPEND_SYSTEM.md")); ok {
		w.Append = s
	}
	if f, ok := contextFileFromRoot(r, root); ok {
		w.ContextFile = &f
	}
	return w
}

// LoadAgentPrompt reads optional host-level instructions from dir: SYSTEM.md,
// APPEND_SYSTEM.md, and the first context file (AGENTS.override.md, AGENTS.md,
// AGENTS.MD, CLAUDE.md, or CLAUDE.MD).
func LoadAgentPrompt(dir string) PromptConfig {
	var cfg PromptConfig
	r, err := os.OpenRoot(dir)
	if err != nil {
		return cfg
	}
	defer r.Close()
	if s, ok := readRootFile(r, "SYSTEM.md"); ok {
		cfg.Preamble = s
	}
	if s, ok := readRootFile(r, "APPEND_SYSTEM.md"); ok {
		cfg.Append = s
	}
	if f, ok := contextFileFromRoot(r, dir); ok {
		cfg.ContextFiles = append(cfg.ContextFiles, f)
	}
	return cfg
}

// LoadContextFile reads the first context file in dir, if present.
func LoadContextFile(dir string) (ContextFile, bool) {
	r, err := os.OpenRoot(dir)
	if err != nil {
		return ContextFile{}, false
	}
	defer r.Close()
	return contextFileFromRoot(r, dir)
}

func contextFileFromRoot(r *os.Root, dir string) (ContextFile, bool) {
	for _, name := range contextFileNames {
		st, err := r.Stat(name)
		if err != nil || !st.Mode().IsRegular() {
			continue
		}
		content, ok := readRootFile(r, name)
		if !ok {
			continue
		}
		return ContextFile{Path: filepath.Join(dir, name), Content: content}, true
	}
	return ContextFile{}, false
}

func readRootFile(r *os.Root, name string) (string, bool) {
	if !filepath.IsLocal(name) {
		return "", false
	}
	st, err := r.Stat(name)
	if err != nil || !st.Mode().IsRegular() || st.Size() > MaxPromptFile {
		return "", false
	}
	f, err := r.Open(name)
	if err != nil {
		return "", false
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, MaxPromptFile+1))
	if err != nil || len(b) > MaxPromptFile {
		return "", false
	}
	s := strings.TrimPrefix(string(b), "\ufeff")
	if strings.TrimSpace(s) == "" {
		return "", false
	}
	return s, true
}

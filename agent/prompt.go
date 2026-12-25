package agent

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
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

// SkillMeta describes a discoverable skill for progressive disclosure.
// The full SKILL.md is read on demand via the read tool at Path.
type SkillMeta struct {
	Name        string
	Description string
	Path        string
}

// PromptConfig holds host-level system prompt customization. Workspace files
// (.brus/SYSTEM.md, .brus/APPEND_SYSTEM.md, and a context file) take precedence.
type PromptConfig struct {
	Preamble     string
	Append       string
	Guidelines   []string
	ContextFiles []ContextFile
	Skills       []SkillMeta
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

var (
	contextFileNames = []string{"AGENTS.override.md", "AGENTS.md", "AGENTS.MD", "CLAUDE.md", "CLAUDE.MD"}
	validSkillName   = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,56}$`)
)

// DiscoverSkills scans directories for <skill>/SKILL.md files and extracts only
// compact frontmatter metadata for progressive disclosure. Symlinks escaping
// each root and oversized files are skipped.
func DiscoverSkills(dirs ...string) []SkillMeta {
	seen := map[string]bool{}
	var out []SkillMeta
	for _, dir := range dirs {
		if strings.TrimSpace(dir) == "" {
			continue
		}
		root, err := os.OpenRoot(dir)
		if err != nil {
			continue
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			root.Close()
			continue
		}
		for _, entry := range entries {
			name := entry.Name()
			if !entry.IsDir() || !validSkillName.MatchString(name) || seen[name] {
				continue
			}
			rel := filepath.Join(name, "SKILL.md")
			content, ok := readRootFile(root, rel)
			if !ok {
				continue
			}
			skillName, desc := parseSkillMeta(name, content)
			if seen[skillName] {
				continue
			}
			seen[name] = true
			seen[skillName] = true
			out = append(out, SkillMeta{
				Name:        skillName,
				Description: desc,
				Path:        "@skills/" + name + "/SKILL.md",
			})
		}
		root.Close()
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func parseSkillMeta(dirName, content string) (string, string) {
	name := dirName
	desc := ""
	body := content
	if rest, ok := strings.CutPrefix(content, "---\n"); ok {
		if end := strings.Index(rest, "\n---"); end >= 0 {
			fm := rest[:end]
			body = strings.TrimLeft(rest[end+4:], "\r\n")
			for _, line := range strings.Split(fm, "\n") {
				k, v, ok := strings.Cut(line, ":")
				if !ok {
					continue
				}
				k = strings.ToLower(strings.TrimSpace(k))
				v = strings.Trim(strings.TrimSpace(v), `"'`)
				switch k {
				case "name":
					if v != "" && validSkillName.MatchString(v) {
						name = v
					}
				case "description":
					if v != "" {
						desc = v
					}
				}
			}
		}
	}
	if desc == "" {
		for _, line := range strings.Split(body, "\n") {
			t := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(line), "#"))
			if t != "" {
				desc = t
				break
			}
		}
	}
	desc = strings.Join(strings.Fields(desc), " ")
	if r := []rune(desc); len(r) > 120 {
		desc = string(r[:120]) + "…"
	}
	return name, desc
}

// BuildPromptSections constructs the ordered sections of the system prompt:
// global CWD-independent sections first (Block 0), then workspace-scoped
// project_context (Block 1) to maximize prompt caching.
func BuildPromptSections(o PromptOptions) []PromptSection {
	preamble := strings.TrimSpace(o.Preamble)
	if preamble == "" {
		preamble = "You are Brus, a coding assistant inside a coding agent harness. Inspect files, run commands, and edit code accurately with minimal steps."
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
		toolLines.WriteString("(none)")
	}
	sections = append(sections, PromptSection{Name: "tools", Content: strings.TrimRight(toolLines.String(), "\n")})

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
	addRule("For questions, inspect only what is needed and stop.")
	shellName := ""
	if names["bash"] {
		shellName = "bash"
	} else if names["shell"] {
		shellName = "shell"
	}
	hasSearchTools := names["list"] || names["glob"] || names["grep"]
	if names["read"] && shellName != "" && !hasSearchTools {
		addRule("Use " + shellName + " for discovery, search, snippets, git, builds, and tests (ls, rg, find, head, sed). Use read for dirs or files to edit.")
	} else {
		if names["read"] {
			addRule("Use read for files instead of cat or sed.")
		}
		if hasSearchTools {
			addRule("Use list, glob, and grep for searching and listing.")
		}
		if shellName != "" {
			addRule(shellName + " runs sandboxed without network unless bypass_sandbox is approved.")
		}
	}
	if names["write"] || names["edit"] {
		addRule("Read before editing. Use edit for targeted changes (batch disjoint edits in one call); use write only for new files or rewrites.")
	}
	if names["delegate"] {
		addRule("Investigate and make changes directly yourself by default; use delegate only for independent read-only work that would bloat context or run in parallel.")
	}
	if names["ask_user"] {
		addRule("Use ask_user when ambiguous or conflicting requirements need user input.")
	}
	hasSkillTool := false
	for name := range names {
		if strings.HasPrefix(name, "skill_") {
			hasSkillTool = true
			break
		}
	}
	if len(o.Skills) > 0 || hasSkillTool {
		addRule("When a skill matches, read its SKILL.md first.")
	}
	for name := range names {
		if strings.HasPrefix(name, "mcp_") {
			addRule("mcp_ tools call external services and require approval each call.")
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
	addRule("Be concise and cite file paths clearly.")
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

	var ctxParts []string
	if m := strings.TrimSpace(o.Model); m != "" {
		ctxParts = append(ctxParts, fmt.Sprintf("<model>\nYou are powered by the model %s.\n</model>", m))
	}
	if cwd := strings.TrimSpace(o.Cwd); cwd != "" {
		ctxParts = append(ctxParts, fmt.Sprintf("<cwd>\n%s\n</cwd>", strings.ReplaceAll(cwd, "\\", "/")))
	}
	var inst strings.Builder
	for _, f := range o.ContextFiles {
		if strings.TrimSpace(f.Content) == "" {
			continue
		}
		fmt.Fprintf(&inst, "\n\n<project_instructions path=\"%s\">\n%s\n</project_instructions>", f.Path, strings.TrimSpace(f.Content))
	}
	if inst.Len() > 0 {
		ctxParts = append(ctxParts, "Apply edit, test, and commit conventions in project instructions only when modifying code."+inst.String())
	}
	if len(o.Skills) > 0 {
		var sb strings.Builder
		sb.WriteString("<available_skills>")
		for _, sk := range o.Skills {
			if sk.Description != "" {
				fmt.Fprintf(&sb, "\n- %s: %s -> read %s", sk.Name, sk.Description, sk.Path)
			} else {
				fmt.Fprintf(&sb, "\n- %s -> read %s", sk.Name, sk.Path)
			}
		}
		sb.WriteString("\n</available_skills>")
		ctxParts = append(ctxParts, sb.String())
	}
	if len(ctxParts) > 0 {
		sections = append(sections, PromptSection{Name: "project_context", Content: strings.Join(ctxParts, "\n\n")})
	}
	return sections
}

// BuildPromptBlocks returns cache-ordered system prompt blocks:
//   - Block 0: global static CWD-independent prefix (shared across projects/sessions)
//   - Block 1: workspace-scoped static suffix (shared across sessions/branches/subagents)
func BuildPromptBlocks(o PromptOptions) []string {
	sections := BuildPromptSections(o)
	var globalParts, wsParts []string
	for _, s := range sections {
		var rendered string
		if s.Name == "preamble" {
			rendered = s.Content
		} else {
			rendered = fmt.Sprintf("<%s>\n%s\n</%s>", s.Name, s.Content, s.Name)
		}
		if s.Name == "project_context" {
			wsParts = append(wsParts, rendered)
		} else {
			globalParts = append(globalParts, rendered)
		}
	}
	var blocks []string
	if len(globalParts) > 0 {
		blocks = append(blocks, strings.Join(globalParts, "\n\n"))
	}
	if len(wsParts) > 0 {
		blocks = append(blocks, strings.Join(wsParts, "\n\n"))
	}
	return blocks
}

// BuildSystemPrompt renders the complete system prompt for one request.
func BuildSystemPrompt(o PromptOptions) string {
	return strings.Join(BuildPromptBlocks(o), "\n\n")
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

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
	Name                   string
	Description            string
	Path                   string
	DisableModelInvocation bool
	Context                string // "" or "fork"
	Model                  string
	ReadOnly               bool
}

const maxAvailableSkillsBytes = 1600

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
			meta := parseSkillMeta(name, content)
			if seen[meta.Name] {
				continue
			}
			seen[name] = true
			seen[meta.Name] = true
			meta.Path = "@skills/" + name + "/SKILL.md"
			out = append(out, meta)
		}
		root.Close()
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// ParseFrontmatter extracts simple YAML key:value headers from a leading --- block
// along with the remaining Markdown body.
func ParseFrontmatter(content string) (map[string]string, string) {
	normalized := strings.ReplaceAll(strings.TrimPrefix(content, "\ufeff"), "\r\n", "\n")
	rest, ok := strings.CutPrefix(normalized, "---\n")
	if !ok {
		return nil, normalized
	}
	end := strings.Index(rest, "\n---")
	if end < 0 {
		return nil, normalized
	}
	fm := rest[:end]
	body := strings.TrimLeft(rest[end+4:], "\n")
	fields := make(map[string]string)
	for _, line := range strings.Split(fm, "\n") {
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		k = strings.ToLower(strings.TrimSpace(k))
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		if k != "" && v != "" {
			fields[k] = v
		}
	}
	return fields, body
}

func parseFrontmatterBool(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes":
		return true
	default:
		return false
	}
}

func parseSkillMeta(dirName, content string) SkillMeta {
	meta := SkillMeta{Name: dirName}
	fields, body := ParseFrontmatter(content)
	if v := fields["name"]; v != "" && validSkillName.MatchString(v) {
		meta.Name = v
	}
	meta.Description = fields["description"]
	meta.DisableModelInvocation = parseFrontmatterBool(fields["disable-model-invocation"])
	if ctx := strings.ToLower(strings.TrimSpace(fields["context"])); ctx == "fork" {
		meta.Context = "fork"
	}
	meta.Model = strings.TrimSpace(fields["model"])
	meta.ReadOnly = parseFrontmatterBool(fields["readonly"])
	if meta.Description == "" {
		for _, line := range strings.Split(body, "\n") {
			t := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(line), "#"))
			if t != "" {
				meta.Description = t
				break
			}
		}
	}
	desc := strings.Join(strings.Fields(meta.Description), " ")
	if r := []rune(desc); len(r) > 120 {
		desc = string(r[:120]) + "…"
	}
	meta.Description = desc
	return meta
}

// BuildPromptSections constructs the ordered sections of the system prompt:
// global CWD-independent sections first (Block 0), then workspace-scoped
// project_context (Block 1) to maximize prompt caching.
func BuildPromptSections(o PromptOptions) []PromptSection {
	preamble := strings.TrimSpace(o.Preamble)
	if preamble == "" {
		preamble = "You are Brus. Solve coding tasks directly in minimal steps."
	}
	tools := append([]Tool(nil), o.Tools...)
	sort.SliceStable(tools, func(i, j int) bool { return tools[i].Schema.Name < tools[j].Schema.Name })

	var sections []PromptSection
	sections = append(sections, PromptSection{Name: "preamble", Content: preamble})

	var toolLines strings.Builder
	names := make(map[string]bool, len(tools))
	// Schemas already carry detailed descriptions. Keep the shared prefix small.
	labels := map[string]string{
		"read": "Files and directories", "write": "Create or replace", "edit": "Targeted replacements",
		"bash": "Run shell commands", "web_fetch": "Fetch web page text", "glob": "Find paths", "grep": "Search text",
		"output": "Retrieve saved output", "process": "Manage jobs", "context": "Budget and history",
		"tools_search": "Load optional tools",
	}
	for _, t := range tools {
		name := t.Schema.Name
		if name == "" {
			continue
		}
		names[name] = true
		desc := strings.Join(strings.Fields(t.Schema.Description), " ")
		if label := labels[name]; label != "" {
			desc = label
		}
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
	addRule("Inspect only what is needed; answer directly when possible.")
	shellName := ""
	if names["bash"] {
		shellName = "bash"
	} else if names["shell"] {
		shellName = "shell"
	}
	hasSearchTools := names["list"] || names["glob"] || names["grep"]
	if names["read"] && shellName != "" && !hasSearchTools {
		addRule("Use " + shellName + " for search, git, builds, and tests (rg, find, ls, git; chain with &&, never ; before rm).")
		addRule("Read before editing; batch independent calls in one turn.")
	} else {
		if names["read"] && hasSearchTools {
			addRule("Start at named files or symbols; batch independent lookups in one turn.")
		} else if names["read"] {
			addRule("Use read (path/offset/limit) for files instead of cat or sed.")
		} else if hasSearchTools {
			addRule("Prefer native search tools.")
		}
		if shellName != "" {
			addRule(shellName + " runs commands directly in the workspace (chain with &&, never ; before rm).")
		}
	}
	if names["write"] || names["edit"] {
		addRule("Make targeted changes with edit (batch multiple hunks/files per turn, never python/sed). Verify affected behavior.")
		addRule("For multi-file refactors, start editing incrementally after a quick inventory instead of reading every file upfront.")
	}
	if names["web_fetch"] {
		addRule("Use web_fetch to read HTTP/HTTPS URLs instead of curl.")
	}
	if names["delegate"] {
		addRule("Investigate and make changes directly yourself by default; use delegate only for independent read-only work that would bloat context or run in parallel.")
	}
	if names["ask_user"] {
		addRule("Use ask_user when ambiguous or conflicting requirements need user input.")
	}
	var visibleSkills []SkillMeta
	for _, sk := range o.Skills {
		if !sk.DisableModelInvocation {
			visibleSkills = append(visibleSkills, sk)
		}
	}
	if len(visibleSkills) > 0 {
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
	if len(visibleSkills) > 0 {
		var sb strings.Builder
		sb.WriteString("<available_skills>")
		for i, sk := range visibleSkills {
			var line string
			if sk.Description != "" {
				line = fmt.Sprintf("\n- %s: %s -> read %s", sk.Name, sk.Description, sk.Path)
			} else {
				line = fmt.Sprintf("\n- %s -> read %s", sk.Name, sk.Path)
			}
			if sb.Len()+len(line)+len("\n</available_skills>") > maxAvailableSkillsBytes {
				fmt.Fprintf(&sb, "\n- ... (+%d more; invoke explicitly with /<name>)", len(visibleSkills)-i)
				break
			}
			sb.WriteString(line)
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

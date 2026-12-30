package agent_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/tools"
)

func TestBuildSystemPromptSections(t *testing.T) {
	root := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(".brus/SYSTEM.md", "\ufeffproject rules")
	write(".brus/APPEND_SYSTEM.md", "extra instruction")
	write("AGENTS.md", "always write tests")
	write("AGENTS.override.md", "override instruction")

	wp := agent.LoadWorkspacePrompt(root)
	if wp.Preamble != "project rules" || wp.Append != "extra instruction" {
		t.Fatalf("unexpected workspace prompt: %+v", wp)
	}
	if wp.ContextFile == nil || wp.ContextFile.Content != "override instruction" || !strings.HasSuffix(wp.ContextFile.Path, "AGENTS.override.md") {
		t.Fatalf("override context file not selected: %+v", wp.ContextFile)
	}

	files := tools.Files()
	files["snap"] = agent.Tool{Schema: ai.Schema{Name: "snap", Description: "Take a snapshot"}, Guidelines: []string{"Use snap before edits."}}
	list := make([]agent.Tool, 0, len(files))
	for _, tool := range files {
		list = append(list, tool)
	}
	opts := agent.PromptOptions{
		PromptConfig: agent.PromptConfig{
			Preamble:     "custom preamble",
			Append:       "host append",
			Guidelines:   []string{"Keep answers short."},
			ContextFiles: []agent.ContextFile{{Path: "/host/AGENTS.md", Content: "host context"}},
			Skills:       []agent.SkillMeta{{Name: "go-test", Description: "Run Go tests", Path: "@skills/go-test/SKILL.md"}},
		},
		Tools: list,
		Model: "test-model",
		Cwd:   "/tmp/work",
	}
	opts.ContextFiles = append(opts.ContextFiles, *wp.ContextFile)
	blocks := agent.BuildPromptBlocks(opts)
	if len(blocks) != 2 {
		t.Fatalf("expected 2 cache blocks (global + workspace), got %d", len(blocks))
	}
	prompt := agent.BuildSystemPrompt(opts)
	for _, want := range []string{
		"custom preamble",
		"<tools>\n- edit:",
		"- snap: Take a snapshot",
		"<rules>",
		"Use snap before edits.",
		"Keep answers short.",
		"<addendum>\nhost append\n</addendum>",
		"<project_context>",
		"<project_instructions path=\"/host/AGENTS.md\">\nhost context\n</project_instructions>",
		"<project_instructions path=\"" + wp.ContextFile.Path + "\">\noverride instruction\n</project_instructions>",
		"<model>\nYou are powered by the model test-model.\n</model>",
		"<cwd>\n/tmp/work\n</cwd>",
		"<available_skills>",
		"@skills/go-test/SKILL.md",
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt missing %q:\n%s", want, prompt)
		}
	}
	if strings.Index(prompt, "<tools>") > strings.Index(prompt, "<rules>") || strings.Index(prompt, "<rules>") > strings.Index(prompt, "<project_context>") {
		t.Fatalf("section order changed:\n%s", prompt)
	}
	if strings.Contains(blocks[0], "/tmp/work") || strings.Contains(blocks[0], "override instruction") {
		t.Fatalf("global block 0 must remain CWD-independent:\n%s", blocks[0])
	}
}

func TestDefaultBlock0MinimalNoLocalFirst(t *testing.T) {
	core := tools.Core(tools.CoreOptions{})
	var list []agent.Tool
	for _, tool := range core {
		list = append(list, tool)
	}
	blocks := agent.BuildPromptBlocks(agent.PromptOptions{
		Tools: list,
		Model: "demo",
		Cwd:   "/repo",
	})
	if len(blocks) != 2 {
		t.Fatalf("expected 2 blocks, got %d", len(blocks))
	}
	words := len(strings.Fields(blocks[0]))
	if words >= 150 {
		t.Fatalf("default Block 0 has %d words (must be < 150):\n%s", words, blocks[0])
	}
	if strings.Contains(strings.ToLower(blocks[0]), "local-first") {
		t.Fatalf("prompt must not emphasize local-first:\n%s", blocks[0])
	}
	for _, want := range []string{"minimal steps", "targeted changes", "cite file paths"} {
		if !strings.Contains(strings.ToLower(blocks[0]), want) {
			t.Fatalf("Block 0 missing %q:\n%s", want, blocks[0])
		}
	}
}

func TestDiscoverSkillsAndBounds(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "design"), 0700)
	os.WriteFile(filepath.Join(dir, "design", "SKILL.md"), []byte("---\nname: ui-design\ndescription: Design clean interfaces\n---\n# Body\n"), 0600)
	outside := filepath.Join(t.TempDir(), "SKILL.md")
	os.WriteFile(outside, []byte("secret"), 0600)
	os.MkdirAll(filepath.Join(dir, "escape"), 0700)
	_ = os.Symlink(outside, filepath.Join(dir, "escape", "SKILL.md"))

	skills := agent.DiscoverSkills(dir)
	if len(skills) != 1 || skills[0].Name != "ui-design" || skills[0].Description != "Design clean interfaces" || skills[0].Path != "@skills/design/SKILL.md" {
		t.Fatalf("unexpected skills: %+v", skills)
	}
}

func TestLoadAgentPromptAndBounds(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "SYSTEM.md"), []byte("host system"), 0600)
	os.WriteFile(filepath.Join(dir, "APPEND_SYSTEM.md"), []byte("host append"), 0600)
	os.WriteFile(filepath.Join(dir, "CLAUDE.md"), []byte("claude context"), 0600)
	cfg := agent.LoadAgentPrompt(dir)
	if cfg.Preamble != "host system" || cfg.Append != "host append" || len(cfg.ContextFiles) != 1 || cfg.ContextFiles[0].Content != "claude context" {
		t.Fatalf("unexpected host prompt: %+v", cfg)
	}

	empty := t.TempDir()
	os.WriteFile(filepath.Join(empty, "SYSTEM.md"), []byte("   "), 0600)
	os.WriteFile(filepath.Join(empty, "APPEND_SYSTEM.md"), []byte(strings.Repeat("x", agent.MaxPromptFile+1)), 0600)
	os.WriteFile(filepath.Join(empty, "AGENTS.md"), []byte(strings.Repeat("y", agent.MaxPromptFile+1)), 0600)
	cfg = agent.LoadAgentPrompt(empty)
	if cfg.Preamble != "" || cfg.Append != "" || len(cfg.ContextFiles) != 0 {
		t.Fatalf("blank and oversized files must be skipped: %+v", cfg)
	}

	outside := filepath.Join(t.TempDir(), "secret.md")
	os.WriteFile(outside, []byte("secret"), 0600)
	root := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "AGENTS.md")); err != nil {
		t.Skip(err)
	}
	if wp := agent.LoadWorkspacePrompt(root); wp.ContextFile != nil {
		t.Fatalf("symlink escaped workspace: %+v", wp.ContextFile)
	}
}

func TestDelegatePromptDiscouragesDefaultDelegation(t *testing.T) {
	p := agent.BuildSystemPrompt(agent.PromptOptions{
		Tools: []agent.Tool{tools.Delegate()},
	})
	if !strings.Contains(p, "Investigate and make changes directly yourself by default") {
		t.Fatalf("expected conservative delegate guideline, got:\n%s", p)
	}
}

func TestPromptShellRuleNoSandbox(t *testing.T) {
	prompt := agent.BuildSystemPrompt(agent.PromptOptions{
		Tools: []agent.Tool{{Schema: ai.Schema{Name: "bash", Description: "run"}}},
	})
	if !strings.Contains(prompt, "bash runs commands directly in the workspace") {
		t.Fatalf("system prompt missing bash rule:\n%s", prompt)
	}
	if strings.Contains(prompt, "bypass_sandbox") {
		t.Fatalf("system prompt should not mention bypass_sandbox:\n%s", prompt)
	}
}

func TestSkillFrontmatterDisableModelInvocationForkAndBudget(t *testing.T) {
	dir := t.TempDir()
	writeSkill := func(name, content string) {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(p, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p, "SKILL.md"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeSkill("manual-only", "---\nname: manual-only\ndescription: High-risk release workflow\ndisable-model-invocation: true\ncontext: fork\nmodel: fast-model\nreadonly: true\n---\nRelease steps\n")
	writeSkill("auto-skill", "---\nname: auto-skill\ndescription: Normal auto-discoverable helper\n---\nHelper steps\n")

	skills := agent.DiscoverSkills(dir)
	if len(skills) != 2 {
		t.Fatalf("expected 2 skills, got %+v", skills)
	}
	var manual agent.SkillMeta
	for _, sk := range skills {
		if sk.Name == "manual-only" {
			manual = sk
		}
	}
	if !manual.DisableModelInvocation || manual.Context != "fork" || manual.Model != "fast-model" || !manual.ReadOnly {
		t.Fatalf("unexpected manual-only frontmatter: %+v", manual)
	}

	prompt := agent.BuildSystemPrompt(agent.PromptOptions{
		Tools:  []agent.Tool{{Schema: ai.Schema{Name: "read", Description: "read"}}},
		Skills: skills,
	})
	if strings.Contains(prompt, "manual-only") {
		t.Fatalf("disable-model-invocation skill leaked into system prompt:\n%s", prompt)
	}
	if !strings.Contains(prompt, "auto-skill") {
		t.Fatalf("auto-skill missing from system prompt:\n%s", prompt)
	}

	// Verify hard byte budget on <available_skills>.
	var many []agent.SkillMeta
	for i := range 30 {
		many = append(many, agent.SkillMeta{
			Name:        strings.Repeat("s", 1) + string(rune('a'+(i%26))) + "_skill",
			Description: strings.Repeat("description text ", 6),
			Path:        "@skills/demo/SKILL.md",
		})
	}
	budgetPrompt := agent.BuildSystemPrompt(agent.PromptOptions{Skills: many})
	if !strings.Contains(budgetPrompt, "invoke explicitly with /<name>") {
		t.Fatalf("expected <available_skills> truncation notice:\n%s", budgetPrompt)
	}
	start := strings.Index(budgetPrompt, "<available_skills>")
	end := strings.Index(budgetPrompt, "</available_skills>") + len("</available_skills>")
	if start < 0 || end-start > 1650 {
		t.Fatalf("<available_skills> exceeded byte budget: len=%d", end-start)
	}
}

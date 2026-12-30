package desktop

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/client"
	"github.com/QinYangWang/brus/durable"
	"github.com/egoist/mygo/ui"
)

func seedTempPromptAndSkillFiles(t *testing.T) ([]durable.PromptTemplate, []durable.DiscoveredSkill) {
	t.Helper()
	dir := t.TempDir()
	promptDir := filepath.Join(dir, "prompts")
	skillDir := filepath.Join(dir, "skills", "lint")
	if err := os.MkdirAll(promptDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(skillDir, 0o700); err != nil {
		t.Fatal(err)
	}
	tmplRaw := "---\ndescription: Review code changes\n---\nReview $ARGUMENTS carefully.\n"
	if err := os.WriteFile(filepath.Join(promptDir, "review.md"), []byte(tmplRaw), 0o600); err != nil {
		t.Fatal(err)
	}
	skillRaw := "---\nname: lint\ndescription: Run linters on Go code\n---\nLint instructions.\n"
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(skillRaw), 0o600); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(filepath.Join(promptDir, "review.md"))
	if err != nil {
		t.Fatal(err)
	}
	meta, body := agent.ParseFrontmatter(string(data))
	tpls := []durable.PromptTemplate{{Name: "review", Description: meta["description"], Body: strings.TrimSpace(body), Workspace: "demo"}}
	var skills []durable.DiscoveredSkill
	for _, sk := range agent.DiscoverSkills(filepath.Join(dir, "skills")) {
		skills = append(skills, durable.DiscoveredSkill{Name: sk.Name, Description: sk.Description, Path: sk.Path, Workspace: "demo"})
	}
	return tpls, skills
}

func TestSlashActionsGroupsAndInsert(t *testing.T) {
	tpls, skills := seedTempPromptAndSkillFiles(t)
	a := &app{
		lang:   1,
		chosen: true,
		info:   durable.Info{Models: []string{"m1"}, Workspaces: []string{"demo"}},
		rt: runtimeSettingsState{loaded: true, view: durable.SettingsView{
			Templates: tpls, Skills: skills,
			MCPTools: []durable.DiscoveredMCPTool{{Name: "mcp_echo", Description: "Echo via MCP"}},
		}},
	}
	a.init()
	opts := a.promptOptions()
	items := opts.ActionsFunc()
	var foundBuiltin, foundSkill, foundMCP bool
	for _, it := range items {
		switch it.ID {
		case "compact":
			foundBuiltin = it.Label == "/compact" && it.Group == "Built-in commands" && it.Icon != nil
		case "sk:lint":
			foundSkill = it.Label == "/skill:lint" && it.Group == "Skills" && strings.Contains(it.Description, "linters")
		case "mcp:mcp_echo":
			foundMCP = it.Label == "/mcp:echo" && it.Group == "MCP" && strings.Contains(it.Description, "Echo")
		default:
			if strings.HasPrefix(it.ID, "tpl:") {
				t.Fatalf("templates must not be mixed into slash menu: %+v", it)
			}
		}
	}
	if !foundBuiltin || !foundSkill || !foundMCP {
		t.Fatalf("slash groups incomplete: builtin=%v skill=%v mcp=%v", foundBuiltin, foundSkill, foundMCP)
	}

	_, _, rows := a.actionOptions("templates", "review")
	if len(rows) != 1 {
		t.Fatalf("templates dialog rows = %d", len(rows))
	}
	rows[0].Run()
	if got := a.inputSig.Peek(); !strings.Contains(got, "Review") || !strings.Contains(got, "carefully.") {
		t.Fatalf("template dialog expansion empty: %q", got)
	}

	a.input = "/ski"
	setSig(a.inputSig, "/ski")
	opts.OnAction("sk:lint")
	if got := a.inputSig.Peek(); got != "@skill:lint " {
		t.Fatalf("skill insertion = %q", got)
	}
	a.input = "/mcp:ec"
	setSig(a.inputSig, "/mcp:ec")
	opts.OnAction("mcp:mcp_echo")
	if got := a.inputSig.Peek(); got != "mcp_echo " {
		t.Fatalf("mcp insertion = %q", got)
	}
}

func TestInlineSlashTypingSelectsSkillAndMCP(t *testing.T) {
	tpls, skills := seedTempPromptAndSkillFiles(t)
	_ = tpls
	a := &app{
		lang:      1,
		chosen:    true,
		info:      durable.Info{Models: []string{"m1"}, Workspaces: []string{"demo"}},
		rt:        runtimeSettingsState{loaded: true, view: durable.SettingsView{Skills: skills, MCPTools: []durable.DiscoveredMCPTool{{Name: "mcp_echo", Description: "Echo"}}}},
		host:      "Local",
		shortcuts: defaultShortcuts(),
	}
	v := ui.NewTester(a.view, 1150, 820)
	v.SetLocale("en")
	v.Frame()
	if err := v.Click(a.tr("msgLabel")); err != nil {
		t.Fatalf("focus composer: %v", err)
	}
	v.Type("/lint")
	v.Frame()
	if !v.HasText("Skills") || !v.HasText("/skill:lint") {
		t.Fatalf("typing /lint did not surface Skills group: %v", v.Texts())
	}
	v.Key(0, ui.KeyEnter)
	v.Frame()
	if got := a.inputSig.Peek(); got != "@skill:lint " {
		t.Fatalf("inline skill Enter produced %q", got)
	}

	a.clearDraft()
	v.Frame()
	v.Click(a.tr("msgLabel"))
	v.Type("/mcp:echo")
	v.Frame()
	if !v.HasText("/mcp:echo") {
		t.Fatalf("typing /mcp:echo did not surface MCP tool: %v", v.Texts())
	}
	v.Key(0, ui.KeyEnter)
	v.Frame()
	if got := a.inputSig.Peek(); got != "mcp_echo " {
		t.Fatalf("inline mcp Enter produced %q", got)
	}
}

type slashSettingsClient struct {
	client.Client
	view  durable.SettingsView
	calls atomic.Int32
}

func (s *slashSettingsClient) Settings(context.Context) (durable.SettingsView, error) {
	s.calls.Add(1)
	return s.view, nil
}

func (s *slashSettingsClient) UpdateSettings(context.Context, durable.RuntimeSettings) (durable.SettingsView, error) {
	return s.view, nil
}

func TestSlashActionsLoadSettingsOnceNotPerKeystroke(t *testing.T) {
	tpls, skills := seedTempPromptAndSkillFiles(t)
	sc := &slashSettingsClient{view: durable.SettingsView{Templates: tpls, Skills: skills}}
	queue := make(chan func(), 32)
	a := &app{ctx: t.Context(), c: sc, lang: 1, info: durable.Info{Workspaces: []string{"demo"}}, dispatch: func(fn func()) { queue <- fn }}
	for i := 0; i < 8; i++ {
		a.composerSlashActions()
	}
	deadline := time.Now().Add(2 * time.Second)
	for sc.calls.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if got := sc.calls.Load(); got != 1 {
		t.Fatalf("Settings called %d times during keystrokes, want 1", got)
	}
	for a.rt.loading && time.Now().Before(deadline) {
		select {
		case fn := <-queue:
			fn()
		case <-time.After(5 * time.Millisecond):
		}
	}
	for i := 0; i < 4; i++ {
		select {
		case fn := <-queue:
			fn()
		default:
		}
	}
	if got := sc.calls.Load(); got != 1 {
		t.Fatalf("Settings called %d times after load, want 1", got)
	}
}

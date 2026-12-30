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

func TestSlashActionsIncludeTemplatesAndSkills(t *testing.T) {
	tpls, skills := seedTempPromptAndSkillFiles(t)
	a := &app{
		lang:   1,
		chosen: true,
		info:   durable.Info{Models: []string{"m1"}, Workspaces: []string{"demo"}},
		rt:     runtimeSettingsState{loaded: true, view: durable.SettingsView{Templates: tpls, Skills: skills}},
	}
	a.init()
	opts := a.promptOptions()
	items := opts.ActionsFunc()
	var foundTpl, foundSkill bool
	for _, it := range items {
		if it.ID == "tpl:review" {
			foundTpl = true
			if it.Label != "/review" || it.Description != "Review code changes" {
				t.Fatalf("unexpected template action: %+v", it)
			}
		}
		if it.ID == "sk:lint" {
			foundSkill = true
			if it.Label != "/skill:lint" || !strings.Contains(it.Description, "linters") {
				t.Fatalf("unexpected skill action: %+v", it)
			}
		}
	}
	if !foundTpl || !foundSkill {
		t.Fatalf("template or skill missing from ActionsFunc: tpl=%v skill=%v", foundTpl, foundSkill)
	}
	a.input = "src/main.go"
	setSig(a.inputSig, "src/main.go")
	opts.OnAction("tpl:review")
	if got := a.inputSig.Peek(); got != "Review src/main.go carefully." {
		t.Fatalf("expanded template (pre-stripped) = %q", got)
	}

	a.input = "/review pkg/agent extra"
	setSig(a.inputSig, "/review pkg/agent extra")
	opts.OnAction("tpl:review")
	if got := a.inputSig.Peek(); got != "Review pkg/agent extra carefully." || strings.Contains(got, "/review") {
		t.Fatalf("expanded template (token left) = %q", got)
	}

	a.input = "/sk pkg/agent extra"
	setSig(a.inputSig, "/sk pkg/agent extra")
	opts.OnAction("sk:lint")
	if got := a.inputSig.Peek(); got != "@skill:lint pkg/agent extra" {
		t.Fatalf("skill expansion with remaining draft = %q", got)
	}
	a.input = "/ski"
	setSig(a.inputSig, "/ski")
	opts.OnAction("sk:lint")
	got := a.inputSig.Peek()
	if got != "@skill:lint " {
		t.Fatalf("skill insertion = %q", got)
	}
	name, _ := extractSkill(got)
	if name != "lint" {
		t.Fatalf("extractSkill on inserted skill = %q, want lint", name)
	}
}

func TestInlineSlashTypingSelectsTemplateAndSkill(t *testing.T) {
	tpls, skills := seedTempPromptAndSkillFiles(t)
	a := &app{
		lang:      1,
		chosen:    true,
		info:      durable.Info{Models: []string{"m1"}, Workspaces: []string{"demo"}},
		rt:        runtimeSettingsState{loaded: true, view: durable.SettingsView{Templates: tpls, Skills: skills}},
		host:      "Local",
		shortcuts: defaultShortcuts(),
	}
	v := ui.NewTester(a.view, 1150, 820)
	v.SetLocale("en")
	v.Frame()
	if err := v.Click(a.tr("msgLabel")); err != nil {
		t.Fatalf("focus composer: %v", err)
	}
	v.Type("/review")
	v.Frame()
	if !v.HasText("/review") {
		t.Fatalf("inline slash menu did not list /review: %v", v.Texts())
	}
	v.Key(0, ui.KeyEnter)
	v.Frame()
	if got := a.inputSig.Peek(); got != "Review  carefully." || strings.Contains(got, "/review") {
		t.Fatalf("inline selection left token or wrong expansion: %q (a.input=%q)", got, a.input)
	}

	a.input = ""
	setSig(a.inputSig, "")
	v.Frame()
	if err := v.Click(a.tr("msgLabel")); err != nil {
		t.Fatal(err)
	}
	v.Type("/lint")
	v.Frame()
	if !v.HasText("/skill:lint") {
		t.Fatalf("typing /lint did not surface /skill:lint: %v", v.Texts())
	}
	v.Key(0, ui.KeyEnter)
	v.Frame()
	if got := a.inputSig.Peek(); got != "@skill:lint " {
		t.Fatalf("inline skill Enter produced %q", got)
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

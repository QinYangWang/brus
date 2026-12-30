package desktop

import (
	"context"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/QinYangWang/brus/client"
	"github.com/QinYangWang/brus/durable"
	"github.com/egoist/mygo/ui"
)

func seedSettingsGroupPages(a *app, page string) {
	a.host = "Local"
	a.page = page
	a.lang = 1
	a.connection = "Connected"
	a.info = durable.Info{
		Workspaces: []string{"brus", "magpie", "bruno"},
		Models:     []string{"gpt-4.1", "claude-sonnet-4", "deepseek-v3.2", "qwen3-coder-plus"},
	}
	a.targets = []Target{{Name: "Local"}, {Name: "Studio PC"}}
	a.prov.loaded = true
	a.prov.catalog, _ = durable.SubscriptionCatalog(context.Background())
	a.prov.items = []durable.ProviderSpec{
		{ID: "p1", Name: "OpenAI", Kind: "api", Detail: "API key", Models: []string{"gpt-4.1", "gpt-4o-mini"}, AvailableModels: []string{"gpt-4.1", "gpt-4o-mini"}, QuotaPct: -1},
		{ID: "p2", Name: "Claude", SubType: "claude", Kind: "subscription", Email: "dev@example.com", Plan: "Pro", Models: []string{"claude-sonnet-4"}, AvailableModels: []string{"claude-sonnet-4"}, QuotaPct: 68},
		{ID: "p3", Name: "DeepSeek", Kind: "api", Detail: "https://api.deepseek.com", Models: []string{"deepseek-chat", "deepseek-reasoner"}, AvailableModels: []string{"deepseek-chat", "deepseek-reasoner"}, QuotaPct: -1},
	}
	a.sessions = []durable.Session{
		{ID: "s1", Workspace: "brus", Status: "completed"},
		{ID: "s2", Workspace: "brus", Status: "completed"},
		{ID: "s3", Workspace: "brus", Status: "running"},
		{ID: "s4", Workspace: "magpie", Status: "completed"},
	}
}

func settingsPageTester(a *app, dark bool) *ui.Tester {
	if dark {
		a.theme = 2
	} else {
		a.theme = 1
	}
	v := ui.NewTester(a.view, 1600, 900)
	v.SetLocale("en")
	v.SetTitleBar(ui.TitleBar{Height: 40, Left: 0, Right: 138, Bottom: 40})
	v.SetDark(dark)
	v.SetScale(2)
	for range 4 {
		v.Frame()
	}
	return v
}

func TestProviderSettingsPagesRedesign(t *testing.T) {
	a := &app{}
	seedSettingsGroupPages(a, "providers")
	v := settingsPageTester(a, false)
	if !v.HasText("OpenAI") || !v.HasText("Add provider") {
		t.Fatal("providers list missing", v.Texts())
	}
	saveSettingsShot(t, "settings-providers-light", false, "providers", "")

	// Add popover opens and choosing a preset switches to a focused form (list replaced).
	if err := v.Click("Add provider"); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		v.Frame()
	}
	if !a.prov.popoverOpen {
		t.Fatal("add provider popover did not open")
	}
	if err := v.Click("Anthropic"); err != nil {
		// Subscription catalog contains Claude; API presets include Anthropic key preset.
		if err2 := v.Click("OpenAI"); err2 != nil {
			t.Fatal(err, err2)
		}
	}
	for range 3 {
		v.Frame()
	}
	if a.prov.mode == "" {
		t.Fatal("preset click did not open provider form")
	}
	if countAccessButton(v.AccessAll(), "Add provider") != 0 {
		t.Fatal("Add provider button should hide while the add form is open")
	}

	saveSettingsShot(t, "settings-provider-form-light", false, "providers", "api")
}

type mockSettingsClient struct {
	client.Client
	view    durable.SettingsView
	updated chan durable.RuntimeSettings
}

func (m *mockSettingsClient) Settings(context.Context) (durable.SettingsView, error) {
	return m.view, nil
}

func (m *mockSettingsClient) UpdateSettings(_ context.Context, s durable.RuntimeSettings) (durable.SettingsView, error) {
	m.view.Settings = s
	if !s.Beagle.Enabled {
		m.view.BeagleStatus = "disabled"
	} else {
		m.view.BeagleStatus = "rules"
	}
	if m.updated != nil {
		m.updated <- s
	}
	return m.view, nil
}

func TestSecuritySettingsPageRenderAndSave(t *testing.T) {
	def := durable.DefaultRuntimeSettings()
	mc := &mockSettingsClient{
		view: durable.SettingsView{
			Settings:     def,
			ConfigPath:   "/Users/demo/.brus/config.json",
			BeagleStatus: "rules",
			BeagleDetail: "/Users/demo/.brus/models/beagle.brusm",
		},
		updated: make(chan durable.RuntimeSettings, 1),
	}
	posted := make(chan func(), 4)
	a := &app{c: mc}
	a.dispatch = func(fn func()) {
		posted <- fn
	}
	seedSettingsGroupPages(a, "security")
	a.lang = 1
	a.theme = 1
	a.rt.applyView(mc.view)
	a.rt.loaded = true
	v := ui.NewTester(a.view, 1600, 1800)
	v.SetLocale("en")
	v.SetTitleBar(ui.TitleBar{Height: 40, Left: 0, Right: 138, Bottom: 40})
	v.SetScale(2)
	for range 4 {
		v.Frame()
	}

	for _, want := range []string{"Security & Config", "Beagle Guard", "Built-in rules active", "Enable Beagle checks", "Block dangerous operations", "Save config"} {
		if !v.HasText(want) {
			t.Fatalf("security page missing %q: %v", want, v.Texts())
		}
	}
	for _, forbidden := range []string{"Read-only", "Skills directories", "MCP endpoint URL", "Run local Beagle checks before tool calls execute."} {
		if v.HasText(forbidden) {
			t.Fatalf("security page should not contain %q: %v", forbidden, v.Texts())
		}
	}

	a.rt.beagleModelSig.Set("/tmp/custom-beagle.brusm")
	a.rt.beagleBlockSig.Set(false)
	if err := v.Click("Save config"); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-mc.updated:
		if got.Beagle.ModelPath != "/tmp/custom-beagle.brusm" || got.Beagle.BlockDangerous {
			t.Fatalf("unexpected saved settings: %+v", got)
		}
	case <-t.Context().Done():
		t.Fatal("timed out waiting for UpdateSettings")
	}
	(<-posted)()
	v.Frame()
	if !v.HasText("Settings saved and applied.") {
		t.Fatalf("expected save confirmation text, got %v", v.Texts())
	}
}

func saveSettingsShot(t *testing.T, name string, dark bool, page, mode string) {
	t.Helper()
	dir := os.Getenv("BRUS_PREVIEW_DIR")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	a := &app{}
	seedSettingsGroupPages(a, page)
	if mode == "api" {
		a.prov.mode = "api"
		a.prov.selectedPreset = 1
		a.prov.formModels = []string{"claude-sonnet-4", "claude-opus-4"}
		a.prov.formModelsAvail = append([]string(nil), a.prov.formModels...)
	}
	v := settingsPageTester(a, dark)
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, v.Image()); err != nil {
		t.Fatal(err)
	}
}

func seedMagpieHeavyModels(a *app, page string) {
	seedSettingsGroupPages(a, page)
	a.info.Models = []string{
		"codex/gpt-5.6-luna", "codex/gpt-6-astra", "codex/gpt-6-luna", "codex/gpt-6-sol", "codex/gpt-6.1-sol",
		"codex/gpt-6.1-terra", "codex/gpt-6.2-astra", "codex/gpt-6.2-sol", "remote-magpie/kimi/k3.1-pro",
		"remote-magpie/kimi/k3.2-flash", "remote-magpie/kimi/k3.1-pro-highspeed", "remote-magpie/openrouter/nvidia/nemotron-3.5-super-vl:free",
		"remote-magpie/openrouter/openrouter/free", "remote-magpie/google/models/gemini-4-neon", "remote-magpie/google/models/gemini-4-argon",
	}
	models := []string{
		"remote-magpie/kimi/k3.1-pro", "remote-magpie/kimi/k3.2-flash", "remote-magpie/kimi/k3.1-pro-highspeed",
		"remote-magpie/openrouter/nvidia/nemotron-3.5-super-vl:free", "remote-magpie/openrouter/nvidia/nemotron-3-nano-omni:free",
		"remote-magpie/openrouter/openrouter/free", "remote-magpie/openrouter/google/gemma-4-31b:free",
		"remote-magpie/openrouter/google/gemma-4-26b:free", "remote-magpie/google/models/gemini-4-carbon",
	}
	a.prov.items = []durable.ProviderSpec{{
		ID: "mp", Name: "magpie-local", Kind: "api", Detail: "API key", Models: models, AvailableModels: models, QuotaPct: -1,
	}}
}

func TestModelDropdownLongRoutesNoClippingOrDupes(t *testing.T) {
	a := &app{}
	seedMagpieHeavyModels(a, "providers")
	v := settingsPageTester(a, false)
	v.SetScale(1)

	// Even a pathological long notice stays capped and dismissible rather than a giant text wall.
	a.prov.providerNotice = "magpie models: " + strings.Repeat("remote-magpie/openrouter/nvidia/nemotron-3.5-super-vl:free, ", 30)
	a.bump()
	v.Frame()
	// Dismiss button present for notice.
	dismissCount := 0
	for _, info := range v.AccessAll() {
		if info.Name == "Close" && info.Role == ui.RoleButton {
			dismissCount++
		}
	}
	if dismissCount == 0 {
		t.Fatal("long notice has no dismiss button")
	}
	for _, info := range v.AccessAll() {
		if strings.HasPrefix(info.Name, "magpie models: ") && info.Bounds.H > 0 && info.Bounds.H > 44 {
			t.Fatalf("long notice not capped to 2 lines: height=%.1f", info.Bounds.H)
		}
	}
	a.prov.providerNotice = ""
	a.bump()
	v.Frame()

	// Open the model dropdown via trigger.
	if err := v.Click(testTr(a, "modelsListPrefix") + "magpie-local"); err != nil {
		if err2 := v.Click(testTr(a, "modelsListPrefix") + "magpie-local"); err2 != nil {
			t.Fatal(err, err2)
		}
	}
	for range 3 {
		v.Frame()
	}
	// Every visible option row is full 44px height (none half-clipped at the bottom).
	options := 0
	for _, info := range v.AccessAll() {
		if info.Role != ui.RoleListItem {
			continue
		}
		if info.Bounds.W == 0 || info.Bounds.H == 0 {
			continue
		}
		options++
		if info.Bounds.H < 43 || info.Bounds.H > 45 {
			t.Fatalf("partially visible option row is clipped: %+v (unclipped %+v)", info.Bounds, info.UnclippedBounds)
		}
	}
	if options != 6 {
		t.Fatalf("expected exactly 6 fully visible option rows, got %d", options)
	}
	for _, short := range []string{"k3.1-pro", "k3.2-flash", "nemotron-3.5-super-vl:free", "nemotron-3-nano-omni:free"} {
		if !v.HasText(short) {
			t.Fatalf("short model name %q not visible", short)
		}
	}

	// Save preview of open dropdown over providers list.
	saveDropdownPreview(t, a, v)
}

func saveDropdownPreview(t *testing.T, a *app, v *ui.Tester) {
	t.Helper()
	dir := os.Getenv("BRUS_PREVIEW_DIR")
	if dir == "" {
		return
	}
	os.MkdirAll(dir, 0755)
	v.SetScale(2)
	for range 3 {
		v.Frame()
	}
	f, err := os.Create(filepath.Join(dir, "settings-provider-dropdown-open.png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	png.Encode(f, v.Image())
}

func TestPluginsPageSkillsAndMCP(t *testing.T) {
	def := durable.DefaultRuntimeSettings()
	def.SkillsDirs = []string{"/Users/demo/.agents/skills"}
	mc := &mockSettingsClient{
		view: durable.SettingsView{
			Settings:     def,
			BeagleStatus: "rules",
			Skills: []durable.DiscoveredSkill{
				{Name: "elyx", Description: "Design tool with local AI-friendly .elyx files", Path: "@skills/elyx/SKILL.md", Scope: "global", SourceDir: "/Users/demo/.agents/skills"},
				{Name: "product-design-rules", Description: "Design, redesign, audit, and implement polished UIs", Path: "@skills/product-design-rules/SKILL.md", Scope: "global", SourceDir: "/Users/demo/.agents/skills"},
				{Name: "go-docs", Description: "Generate Go architecture docs", Path: "@skills/go-docs/SKILL.md", Scope: "global", SourceDir: "/Users/demo/.brus/skills"},
				{Name: "brus-release", Description: "Release checklist and smoke tests for brus", Path: "@skills/brus-release/SKILL.md", Scope: "project", Workspace: "brus", SourceDir: "/repo/brus/.brus/skills"},
			},
			MCPTools: []durable.DiscoveredMCPTool{
				{Name: "mcp_github_search", Description: "Search repositories and issues on GitHub"},
				{Name: "mcp_linear_issue", Description: "Read and update Linear issues"},
			},
		},
		updated: make(chan durable.RuntimeSettings, 1),
	}
	posted := make(chan func(), 4)
	a := &app{c: mc, dispatch: func(fn func()) { posted <- fn }}
	seedSettingsGroupPages(a, "plugins")
	a.lang = 2
	a.theme = 1
	a.rt.applyView(mc.view)
	a.rt.loaded = true
	v := ui.NewTester(a.view, 1280, 820)
	v.SetLocale("zh-Hans")
	v.SetTitleBar(ui.TitleBar{Height: 40, Left: 0, Right: 138, Bottom: 40})
	v.SetScale(2)
	for range 4 {
		v.Frame()
	}

	for _, want := range []string{testTr(a, "pagePlugins"), testTr(a, "tabSkills"), "MCP", testTr(a, "skillsGlobal"), testTr(a, "projects"), "Elyx", "Product Design Rules", "Go Docs", "Brus Release", "brus"} {
		if !v.HasText(want) {
			t.Fatalf("plugins skills tab missing %q: %v", want, v.Texts())
		}
	}
	if dir := os.Getenv("BRUS_PREVIEW_DIR"); dir != "" {
		os.MkdirAll(dir, 0o755)
		f, _ := os.Create(filepath.Join(dir, "plugins-skills-light.png"))
		png.Encode(f, v.Image())
		f.Close()

		a.theme = 2
		setSig(a.themeSig, 2)
		v.SetDark(true)
		a.bump()
		for range 4 {
			v.Frame()
		}
		fd, _ := os.Create(filepath.Join(dir, "plugins-skills-dark.png"))
		png.Encode(fd, v.Image())
		fd.Close()

		a.theme = 1
		setSig(a.themeSig, 1)
		v.SetDark(false)
		a.bump()
		for range 3 {
			v.Frame()
		}
	}

	// Switch to MCP tab and verify tools and endpoint save.
	if err := v.Click("MCP"); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		v.Frame()
	}
	for _, want := range []string{"Github Search", "Linear Issue"} {
		if !v.HasText(want) {
			t.Fatalf("plugins MCP tab missing %q: %v", want, v.Texts())
		}
	}
	if dir := os.Getenv("BRUS_PREVIEW_DIR"); dir != "" {
		f, _ := os.Create(filepath.Join(dir, "plugins-mcp-light.png"))
		png.Encode(f, v.Image())
		f.Close()
	}
	a.rt.mcpEndpointSig.Set("http://127.0.0.1:8080/mcp")
	if err := v.Click(testTr(a, "pluginSave")); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-mc.updated:
		if got.MCPEndpoint != "http://127.0.0.1:8080/mcp" {
			t.Fatalf("unexpected saved MCP endpoint: %q", got.MCPEndpoint)
		}
	case <-t.Context().Done():
		t.Fatal("timed out waiting for UpdateSettings")
	}
	(<-posted)()
	v.Frame()

	// Switch back to Skills tab and filter by search query.
	if err := v.Click(testTr(a, "tabSkills")); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	a.plugins.querySig.Set("elyx")
	a.bump()
	v.Frame()
	if !v.HasText("Elyx") || v.HasText("Go Docs") {
		t.Fatalf("skills search filter failed: %v", v.Texts())
	}
}

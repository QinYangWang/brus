package desktop

import (
	"context"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/QinYangWang/brus/durable"
	"github.com/egoist/mygo/ui"
)

func seedSettingsGroupPages(a *app, page string) {
	a.host = "Local"
	a.page = page
	a.lang = 1
	a.connection = "已连接"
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

func TestDeviceSettingsPageRedesign(t *testing.T) {
	a := &app{}
	seedSettingsGroupPages(a, "devices")
	v := settingsPageTester(a, false)

	for _, want := range []string{"Local", "Switch device", "Studio PC", "brus", "gpt-4.1", "Read-only", "Add provider", "OpenAI"} {
		if !v.HasText(want) {
			t.Fatalf("devices page missing %q: %v", want, v.Texts())
		}
	}
	// The draft-loss switch hint appears once (top intro), not repeated below the switcher.
	hintCount := 0
	for _, txt := range v.Texts() {
		if txt == a.tr("switchDeviceHint") {
			hintCount++
		}
	}
	if hintCount != 1 {
		t.Fatalf("switch hint count = %d, want 1", hintCount)
	}
	// Clicking another device row switches target and resets host state cleanly.
	if err := v.Click("Studio PC"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if a.host != "Studio PC" {
		t.Fatalf("device switch did not update host: %q", a.host)
	}

	saveSettingsShot(t, "settings-devices-light", false, "devices", "")
	saveSettingsShot(t, "settings-devices-dark", true, "devices", "")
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

func TestProjectsSettingsPageRedesign(t *testing.T) {
	a := &app{}
	seedSettingsGroupPages(a, "projects")
	v := settingsPageTester(a, false)
	for _, want := range []string{"brus", "3 chats", "1 chat", "0 chats", "Current", "Add project"} {
		if !v.HasText(want) {
			t.Fatalf("projects page missing %q: %v", want, v.Texts())
		}
	}
	if v.HasText("1 chats") {
		t.Fatal("bad singular pluralization on project chat count")
	}
	saveSettingsShot(t, "settings-projects-light", false, "projects", "")
	saveSettingsShot(t, "settings-projects-dark", true, "projects", "")

	// Clicking a project still starts a new chat in that project and leaves settings.
	if err := v.Click("magpie"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if a.page != "" || !a.chosen || a.workspace != 1 {
		t.Fatalf("project click did not start new chat: page=%q chosen=%v ws=%d", a.page, a.chosen, a.workspace)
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
		ID: "mp", Name: "magpie（本机）", Kind: "api", Detail: "API key", Models: models, AvailableModels: models, QuotaPct: -1,
	}}
}

func TestModelDropdownLongRoutesNoClippingOrDupes(t *testing.T) {
	a := &app{}
	seedMagpieHeavyModels(a, "providers")
	v := settingsPageTester(a, false)
	v.SetScale(1)

	// Even a pathological long notice stays capped and dismissible rather than a giant text wall.
	a.prov.providerNotice = "magpie 模型：" + strings.Repeat("remote-magpie/openrouter/nvidia/nemotron-3.5-super-vl:free, ", 30)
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
		if strings.HasPrefix(info.Name, "magpie 模型：") && info.Bounds.H > 0 && info.Bounds.H > 44 {
			t.Fatalf("long notice not capped to 2 lines: height=%.1f", info.Bounds.H)
		}
	}
	a.prov.providerNotice = ""
	a.bump()
	v.Frame()

	// Open the model dropdown via trigger.
	if err := v.Click(a.tr("modelsListPrefix") + "magpie（本机）"); err != nil {
		if err2 := v.Click("Models magpie（本机）"); err2 != nil {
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

func TestDevicesModelChipExpandInline(t *testing.T) {
	a := &app{}
	seedMagpieHeavyModels(a, "devices")
	v := settingsPageTester(a, false)
	v.SetScale(1)

	wantPlus := fmt.Sprintf("+%d", len(a.info.Models)-4)
	plus, ok := v.Find(wantPlus)
	if !ok {
		t.Fatalf("%s chip missing: %v", wantPlus, v.Texts())
	}
	// The +N chip must sit on the same horizontal row as the last visible model chip.
	chipR, okChip := v.Find("codex/gpt-6-sol")
	plusMidY := plus.Y + plus.H/2
	if !okChip || plus.X <= chipR.X || plusMidY < chipR.Y-4 || plusMidY > chipR.Y+chipR.H+4 {
		t.Fatalf("+N chip not inline with model chips: plus=%+v chip=%+v", plus, chipR)
	}
	if err := v.Click(wantPlus); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if !v.HasText("nemotron-3.5-super-vl:free") || !v.HasText("Show less") {
		t.Fatal("expanding +7 did not reveal remaining models or Show less")
	}
	saveDevicesExpandPreview(t)
}

func saveDevicesExpandPreview(t *testing.T) {
	t.Helper()
	dir := os.Getenv("BRUS_PREVIEW_DIR")
	if dir == "" {
		return
	}
	os.MkdirAll(dir, 0755)
	a := &app{}
	seedMagpieHeavyModels(a, "devices")
	v := settingsPageTester(a, false)
	f, err := os.Create(filepath.Join(dir, "settings-devices-magpie-models.png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	png.Encode(f, v.Image())
}

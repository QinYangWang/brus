package desktop

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QinYangWang/brus/client"
	"github.com/QinYangWang/brus/durable"
	"github.com/egoist/mygo/ui"
)

func waitForPreferences(t *testing.T, state *preferencesState, path, theme, effort string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		if state.idle() {
			if data, err := os.ReadFile(path); err == nil {
				var saved savedPreferences
				if json.Unmarshal(data, &saved) == nil && saved.Theme == theme && saved.Effort == effort {
					return
				}
			}
		}
		if time.Now().After(deadline) {
			data, _ := os.ReadFile(path)
			t.Fatalf("preferences not saved: %s", data)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestPreferencesPersistOnlyThemeAndEffort(t *testing.T) {
	path := filepath.Join(t.TempDir(), "brus", "preferences.json")
	a := &app{preferencesState: preferencesState{path: path}}
	a.restorePreferences()
	if a.theme != 0 || a.effort != 0 {
		t.Fatal(a.theme, a.effort)
	}

	a.theme, a.effort, a.mode, a.model = 2, 3, 2, 1
	a.savePreferences()
	waitForPreferences(t, &a.preferencesState, path, "dark", "high")

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err = json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	if len(fields) != 2 || fields["theme"] != "dark" || fields["effort"] != "high" {
		t.Fatalf("unexpected saved fields: %v", fields)
	}

	b := &app{preferencesState: preferencesState{path: path}, model: 1, mode: 2}
	b.restorePreferences()
	if b.theme != 2 || b.effort != 3 || b.model != 1 || b.mode != 2 {
		t.Fatal(b.theme, b.effort, b.model, b.mode)
	}
}

func TestRestorePreferencesIgnoresInvalidValues(t *testing.T) {
	path := filepath.Join(t.TempDir(), "preferences.json")
	if err := os.WriteFile(path, []byte(`{"theme":"dark","effort":"impossible","mode":"write"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	a := &app{preferencesState: preferencesState{path: path}, model: 1, mode: 2}
	a.restorePreferences()
	if a.theme != 2 || a.effort != 0 || a.model != 1 || a.mode != 2 {
		t.Fatal(a.theme, a.effort, a.model, a.mode)
	}
}

func TestPreferencesWritesCoalesceWithoutRaces(t *testing.T) {
	path := filepath.Join(t.TempDir(), "preferences.json")
	state := preferencesState{path: path}
	var group sync.WaitGroup
	for i := range 48 {
		group.Add(1)
		go func() {
			defer group.Done()
			state.save(savedPreferences{Theme: preferenceThemes[i%3], Effort: preferenceEfforts[i%4]})
		}()
	}
	group.Wait()
	state.save(savedPreferences{Theme: "dark", Effort: "high"})
	waitForPreferences(t, &state, path, "dark", "high")
}

type preferencesClient struct {
	client.Client
	info  durable.Info
	calls atomic.Int32
}

func (c *preferencesClient) Info(context.Context) (durable.Info, error) {
	c.calls.Add(1)
	return c.info, nil
}

func (c *preferencesClient) List(context.Context) ([]durable.Session, error) {
	return nil, nil
}

func TestSettingsPagesUseCurrentClientAndPreferences(t *testing.T) {
	path := filepath.Join(t.TempDir(), "preferences.json")
	info := durable.Info{Workspaces: []string{"demo", "service"}, Models: []string{"test-model", "deepseek"}}
	backend := &preferencesClient{info: info}
	a := &app{
		host: "Local", connection: "Connected", c: backend, ctx: t.Context(), info: info,
		targets:          []Target{{Name: "Local", Client: backend}},
		page:             "general",
		preferencesState: preferencesState{path: path},
	}
	a.restorePreferences()
	v := ui.NewTester(a.view, 1000, 700)
	v.Frame()
	if v.HasText(testTr(a, "groupDevice")) || v.HasText(testTr(a, "projects")) && v.HasText(testTr(a, "settings")) && canonicalPage(a.page) == "devices" {
		t.Fatalf("devices settings page should be removed: %v", v.Texts())
	}
	for _, text := range []string{testTr(a, "defaultModel"), testTr(a, "availableModels"), "test-model", "deepseek"} {
		if !v.HasText(text) {
			t.Fatal(text, v.Texts())
		}
	}
	if err := v.Click("test-model"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if err := v.Click("deepseek"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if a.model != 1 {
		t.Fatal(a.model)
	}
	if err := v.Click(testTr(a, "effortHigh")); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if v.HasText(testTr(a, "modeLabel")) {
		t.Fatalf("file permission setting should be removed: %v", v.Texts())
	}
	if a.effort != 3 {
		t.Fatal(a.effort)
	}

	a.page = testTr(a, "pageAppearance")
	a.syncState()
	v.Frame()
	if err := v.Click(testTr(a, "themeDark")); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	waitForPreferences(t, &a.preferencesState, path, "dark", "high")

	reloaded := &app{preferencesState: preferencesState{path: path}}
	reloaded.restorePreferences()
	if reloaded.theme != 2 || reloaded.effort != 3 || reloaded.model != 0 || reloaded.mode != 0 {
		t.Fatal(reloaded.theme, reloaded.effort, reloaded.model, reloaded.mode)
	}

	a.page = testTr(a, "pageShortcuts")
	a.syncState()
	v.Frame()
	for _, text := range []string{testTr(a, "newChat"), testTr(a, "actSearch"), testTr(a, "actForward"), testTr(a, "actBack"), testTr(a, "send"), testTr(a, "newline")} {
		if !v.HasText(text) {
			t.Fatal(text, v.Texts())
		}
	}
}

func TestAppearanceAndShortcutControls(t *testing.T) {
	path := filepath.Join(t.TempDir(), "preferences.json")
	a := &app{preferencesState: preferencesState{path: path}}
	a.page = testTr(a, "pageAppearance")
	v := ui.NewTester(a.view, 960, 760)
	v.Frame()
	click := func(label string) {
		t.Helper()
		if err := v.Click(label); err != nil {
			t.Fatal(err, v.Texts())
		}
		v.Frame()
	}
	if v.HasText("Search settings") {
		t.Fatal("unexpected settings search")
	}
	if v.HasText("Contrast") {
		t.Fatal("contrast setting should be removed")
	}
	click(testTr(a, "optVerbose"))
	click("14px")
	click("16px")
	click(testTr(a, "fontSystem"))
	click(fontOptions()[1])
	if v.HasText("Seasonal accents") {
		t.Fatal("seasonal accent should be removed")
	}
	if !a.Verbose || a.Size != 16 || a.Font != fontOptions()[1] {
		t.Fatal(a.appearanceOptions)
	}
	click(testTr(a, "pageShortcuts"))
	click(testTr(a, "addShortcutPrefix") + testTr(a, "actSidebar") + testTr(a, "addShortcutSuffix"))
	v.Key(ui.Cmd, ui.KeyK)
	v.Frame()
	if a.open || a.shortcutError == "" {
		t.Fatal("shortcut conflict was ignored")
	}
	v.Key(ui.Cmd|ui.Shift, ui.KeyB)
	v.Frame()
	if a.recording != "" || !v.HasText(bindingLabel("Shift+B")) {
		t.Fatal(v.Texts())
	}
	click(testTr(a, "deleteShortcut") + testTr(a, "actSearch") + " " + bindingLabel("K"))
	waitForPreferences(t, &a.preferencesState, path, "system", "default")
	b := &app{preferencesState: preferencesState{path: path}}
	b.restorePreferences()
	if b.appearanceOptions != a.appearanceOptions || len(b.shortcuts["search"]) != 0 || len(b.shortcuts["sidebar"]) != 1 {
		t.Fatal(b.appearanceOptions, b.shortcuts)
	}
	w := ui.NewTester(b.view, 900, 700)
	w.Frame()
	w.Key(ui.Cmd, ui.KeyK)
	w.Frame()
	if b.open {
		t.Fatal("removed shortcut still active")
	}
	w.Key(ui.Cmd|ui.Shift, ui.KeyB)
	w.Frame()
	if !b.hidden {
		t.Fatal("saved shortcut inactive")
	}
	click(testTr(a, "searchShortcutsLbl"))
	v.Type(testTr(a, "actSidebar"))
	v.Frame()
	if !v.HasText(testTr(a, "actSidebar")) || v.HasText(testTr(a, "actSearch")) {
		t.Fatal(v.Texts())
	}
	click(testTr(a, "resetShortcuts"))
	waitForPreferences(t, &a.preferencesState, path, "system", "default")
	if len(a.shortcuts["search"]) != 1 || len(a.shortcuts["sidebar"]) != 0 {
		t.Fatal(a.shortcuts)
	}
}

func TestSettingsWithoutModelsOpensProviders(t *testing.T) {
	a := &app{page: "general"}
	v := ui.NewTester(a.view, 700, 610)
	v.Frame()
	if err := v.Click(testTr(a, "configureProviders")); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if canonicalPage(a.page) != "providers" || !v.HasText(testTr(a, "noProviders")) {
		t.Fatal(v.Texts())
	}
}

func TestThemeSwitchingSystemLightDark(t *testing.T) {
	path := filepath.Join(t.TempDir(), "preferences.json")
	a := &app{page: "appearance", preferencesState: preferencesState{path: path}}
	t.Cleanup(func() {
		deadline := time.Now().Add(2 * time.Second)
		for !a.preferencesState.idle() && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
		}
	})
	var isDark bool
	v := ui.NewTester(func() {
		a.view()
		ui.Text(func() string {
			isDark = ui.Current().Theme().Dark
			if isDark {
				return "dark"
			}
			return "light"
		})
	}, 900, 680)
	v.SetDark(false)
	v.Frame()
	if isDark {
		t.Fatal("System mode should be light when OS is light")
	}
	v.SetDark(true)
	v.Frame()
	if !isDark {
		t.Fatal("System mode should follow OS dark appearance")
	}
	if err := v.Click(testTr(a, "themeLight")); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if a.theme != 1 || isDark {
		t.Fatalf("explicit Light failed: mode=%d dark=%v", a.theme, isDark)
	}
	if err := v.Click(testTr(a, "themeDark")); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if a.theme != 2 || !isDark {
		t.Fatalf("explicit Dark failed: mode=%d dark=%v", a.theme, isDark)
	}
	v.SetDark(false)
	v.Frame()
	if !isDark {
		t.Fatal("explicit Dark should ignore OS change")
	}
	if err := v.Click(testTr(a, "themeSystem")); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if a.theme != 0 || isDark {
		t.Fatalf("returning to System should follow OS light: mode=%d dark=%v", a.theme, isDark)
	}
	v.SetDark(true)
	v.Frame()
	if !isDark {
		t.Fatal("returning to System should follow OS dark")
	}
}

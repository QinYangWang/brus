package desktop

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/durable"
	"github.com/egoist/mygo/ui"
)

func TestMatchSupportedLocale(t *testing.T) {
	for _, tc := range []struct {
		in, want string
	}{
		{"en", "en"},
		{"en-US", "en"},
		{"zh", "zh-Hans"},
		{"zh-CN", "zh-Hans"},
		{"zh_CN.UTF-8", "zh-Hans"},
		{"zh-Hans", "zh-Hans"},
		{"fr-FR", "en"},
		{"", "en"},
	} {
		if got := matchSupportedLocale(tc.in); got != tc.want {
			t.Fatalf("matchSupportedLocale(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestDesktopEnglishAndChineseUI(t *testing.T) {
	a := &app{host: "Local", info: durable.Info{Workspaces: []string{"demo"}, Models: []string{"test-model"}}}
	v := ui.NewTester(a.view, 1150, 780)
	t.Cleanup(func() { v.SetLocale("") })

	v.SetLocale("en")
	v.Frame()
	for _, want := range []string{"What would you like to do?", "New chat", "Projects", "Settings"} {
		if !v.HasText(want) {
			t.Fatalf("expected English text %q in %v", want, v.Texts())
		}
	}

	v.SetLocale("zh-CN")
	v.Frame()
	for _, want := range []string{"今天想做什么？", "新建对话", "项目", "设置"} {
		if !v.HasText(want) {
			t.Fatalf("expected Chinese text %q in %v", want, v.Texts())
		}
	}

	v.SetLocale("fr-FR")
	v.Frame()
	if !v.HasText("What would you like to do?") {
		t.Fatalf("expected English fallback for fr-FR, got %v", v.Texts())
	}

	// Verify conversation approval card and summary translate cleanly.
	a.chosen = true
	a.snap = durable.Snapshot{
		Session:  durable.Session{ID: "s1", Workspace: "demo", Status: "waiting", Model: "test-model"},
		Approval: "t1",
		Entries:  []durable.Entry{{ID: 1, RunID: "r1", Created: time.Now().Unix(), Message: ai.Message{Role: "assistant", Content: "Ready"}}},
	}
	a.summaryOpen = true
	a.syncState()
	v.SetLocale("en")
	v.Frame()
	for _, want := range []string{"Send", "Approve once", "Reject", "Summary", "Overview", "Review"} {
		if !v.HasText(want) {
			t.Fatalf("expected English conversation text %q in %v", want, v.Texts())
		}
	}
	a.snap.Session.Status = "running"
	a.snap.Approval = ""
	a.syncState()
	v.Frame()
	if !v.HasText("Stop") {
		t.Fatalf("expected Stop while run is executing, got %v", v.Texts())
	}
	a.snap.Session.Status = "waiting"
	a.snap.Approval = "t1"
	a.syncState()
	v.Frame()
	a.snap.Session.Status = "completed"
	a.snap.Approval = ""
	a.syncState()
	v.Frame()
	if !v.HasText("Send") {
		t.Fatalf("expected English Send button after approval cleared, got %v", v.Texts())
	}
}

func TestLanguageSwitchAndPersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "preferences.json")
	a := &app{
		host:             "Local",
		page:             "general",
		info:             durable.Info{Workspaces: []string{"demo"}, Models: []string{"test-model"}},
		preferencesState: preferencesState{path: path},
	}
	v := ui.NewTester(a.view, 1000, 760)
	v.Frame()
	if !v.HasText("语言") {
		t.Fatalf("expected default Chinese general page, got %v", v.Texts())
	}
	if err := v.Click("自动"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if err := v.Click("English"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if a.lang != 1 || !v.HasText("Language") || !v.HasText("General") {
		t.Fatalf("expected live switch to English (lang=%d), texts=%v", a.lang, v.Texts())
	}
	deadline := time.Now().Add(2 * time.Second)
	for !a.preferencesState.idle() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	if raw["language"] != "en" {
		t.Fatalf("expected language=en in preferences.json, got %s", data)
	}

	b := &app{preferencesState: preferencesState{path: path}}
	b.restorePreferences()
	if b.lang != 1 {
		t.Fatalf("expected restored lang=1, got %d", b.lang)
	}

	// Switching back to System omits "language" from preferences.json.
	b.setLanguage(0)
	deadline = time.Now().Add(2 * time.Second)
	for !b.preferencesState.idle() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	data, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	raw = nil
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	if _, exists := raw["language"]; exists {
		t.Fatalf("expected language omitted when set to system, got %s", data)
	}
}

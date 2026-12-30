package desktop

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/internal/config"
	"github.com/egoist/mygo/ui"
)

// TestMagpieConversation is opt-in. Only a disposable workspace is visible
// to the real model, even when the developer has other integrations enabled.
func TestMagpieConversation(t *testing.T) {
	model := os.Getenv("BRUS_TEST_MAGPIE_MODEL")
	if model == "" {
		t.Skip("set BRUS_TEST_MAGPIE_MODEL to run live")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "probe.txt"), []byte("ORCHID_720_BRUS"), 0600); err != nil {
		t.Fatal(err)
	}
	roots, _ := json.Marshal(map[string]string{"demo": dir})
	for _, key := range []string{"BRUS_ENDPOINT", "BRUS_SKILLS", "BRUS_MCP", "BRUS_URL"} {
		t.Setenv(key, "")
	}
	t.Setenv("BRUS_DB", filepath.Join(t.TempDir(), "test.db"))
	t.Setenv("BRUS_ROOTS", string(roots))
	t.Setenv("BRUS_API", "magpie")
	t.Setenv("BRUS_MODEL", model)
	backend, closeClient, err := config.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer closeClient()
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	updates := make(chan func(), 64)
	a := &app{host: "Local", ctx: ctx, c: backend, dispatch: func(fn func()) {
		select {
		case updates <- fn:
		case <-ctx.Done():
		}
	}}
	v := ui.NewTester(a.view, 1150, 780)
	wait := func(until func() bool) {
		t.Helper()
		for !until() {
			select {
			case fn := <-updates:
				fn()
				v.Frame()
				if a.notice != "" {
					t.Fatalf("model request: %s", a.notice)
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		}
	}
	a.load("", "", nil)
	wait(func() bool { return !a.busy })
	if len(a.info.Models) != 1 || a.info.Models[0] != model {
		t.Fatal("unexpected provider")
	}
	for _, name := range []string{testTr(a, "newChat"), testTr(a, "msgLabel")} {
		if err := v.Click(name); err != nil {
			t.Fatal(err)
		}
	}
	v.Type("Use the read tool on probe.txt. Reply with its exact contents only.")
	v.Key(0, ui.KeyEnter)
	wait(func() bool { return a.snap.Session.Status == "completed" })
	var read, reply bool
	for _, e := range a.snap.Entries {
		m := e.Message
		if m == nil {
			continue
		}
		if m.GetRole() == "toolResult" && strings.Contains(ai.MessageText(m), "ORCHID_720_BRUS") {
			read = true
		}
		if m.GetRole() == "assistant" && strings.Contains(ai.MessageText(m), "ORCHID_720_BRUS") {
			reply = true
		}
	}
	if !read || !reply || a.snap.Session.Model != model {
		t.Fatal("missing tool result or final reply")
	}
	t.Logf("verified read and response, %d entries, %d input and %d output tokens", len(a.snap.Entries), a.snap.Usage.Input, a.snap.Usage.Output)
}

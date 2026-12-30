package desktop

import (
	"context"
	"github.com/QinYangWang/brus/internal/testutil"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/client"
	"github.com/QinYangWang/brus/durable"
	"github.com/QinYangWang/brus/server"
	"github.com/QinYangWang/brus/tools"
	"github.com/egoist/mygo/ui"
)

// Exercise the production view, callbacks, subscriptions and approval path.
// The test event queue replaces only the operating system window dispatcher.
func TestReviewEndToEnd(t *testing.T) {
	for _, mode := range []string{"local", "remote"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "example.txt")
			if err := os.WriteFile(path, []byte("before"), 0600); err != nil {
				t.Fatal(err)
			}
			r, err := durable.Open(durable.Config{
				Path:  filepath.Join(t.TempDir(), "test.db"),
				Roots: map[string]string{"demo": root},
				Tools: tools.Builtins(tools.Options{}),
				Models: map[string]durable.ModelEndpoint{
					"test-model": {Model: ai.Model{ID: "test-model", Name: "test-model", API: ai.APIOpenAICompletions}, Stream: testutil.Offline{}.Stream},
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			var backend client.Client = r
			if mode == "remote" {
				h := httptest.NewServer(server.Handler(r, "operator", ""))
				defer h.Close()
				backend = client.Remote{URL: h.URL, Token: "operator"}
			}
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			queue := make(chan func(), 64)
			a := &app{c: backend, ctx: ctx, host: mode, dispatch: func(fn func()) {
				select {
				case queue <- fn:
				case <-ctx.Done():
				}
			}}
			v := ui.NewTester(a.view, 1150, 780)
			wait := func(ready func() bool) {
				t.Helper()
				for !ready() {
					select {
					case fn := <-queue:
						fn()
						v.Frame()
						if a.notice != "" {
							t.Fatal(a.notice)
						}
					case <-ctx.Done():
						t.Fatalf("timeout %s %v", a.snap.Session.Status, v.Texts())
					}
				}
			}
			a.load("", "", nil)
			wait(func() bool { return !a.busy })
			if err := v.Click(testTr(a, "newChat")); err != nil {
				t.Fatal(err)
			}
			if v.HasText("Trust project folder?") {
				t.Fatalf("project trust prompt should not appear: %v", v.Texts())
			}
			a.input = "write example.txt default exec"
			a.syncState()
			v.Frame()
			if err = v.Click(testTr(a, "send")); err != nil {
				t.Fatal(err)
			}
			wait(func() bool { return a.snap.Session.Status == "completed" && !a.busy })
			if a.snap.Approval != "" || a.snap.Session.Mode != "trust" {
				t.Fatalf("new desktop chat should auto-execute in trust mode: approval=%q mode=%q", a.snap.Approval, a.snap.Session.Mode)
			}
			if b, e := os.ReadFile(path); e != nil || string(b) != "default exec" {
				t.Fatalf("expected default trust write, got %q err=%v", string(b), e)
			}

			// Exercise diff review & approval UI on an explicit ask-mode session.
			askID, err := backend.Create(ctx, durable.Session{Workspace: "demo", Model: "test-model", Mode: "ask", Title: "Approval test"})
			if err != nil {
				t.Fatal(err)
			}
			a.load(askID, "", nil)
			wait(func() bool { return !a.busy && a.snap.Session.ID == askID })
			a.input = "write example.txt hello"
			a.syncState()
			v.Frame()
			if err = v.Click(testTr(a, "send")); err != nil {
				t.Fatal(err)
			}
			wait(func() bool { return a.snap.Approval != "" })
			if !a.sideOpen || canonicalSideTab(a.sideTab) != "review" || a.panel != 0 || a.snap.Change == nil || a.snap.Change.Original != "default exec" || a.snap.Change.Proposed != "hello" {
				t.Fatal(a.snap.Change)
			}
			if b, e := os.ReadFile(path); e != nil || string(b) != "default exec" {
				t.Fatal("effect before approval")
			}
			if e := v.Click(testTr(a, "approveOnce")); e != nil {
				t.Fatal(e)
			}
			wait(func() bool { return a.snap.Session.Status == "completed" })
			if b, e := os.ReadFile(path); e != nil || string(b) != "hello" || len(a.snap.Entries) != 4 {
				t.Fatal(string(b), e, a.snap.Session)
			}
			// Exercise attachment serialization and keyboard submission over both clients.
			a.files, err = readAttachments([]string{path})
			if err != nil {
				t.Fatal(err)
			}
			v.Frame()
			if err = v.Click(testTr(a, "msgLabel")); err != nil {
				t.Fatal(err)
			}
			v.Type("check attachment")
			v.Key(0, ui.KeyEnter)
			wait(func() bool { return len(a.snap.Entries) >= 5 && a.snap.Session.Status == "completed" && !a.busy })
			content := ai.MessageText(a.snap.Entries[4].Message)
			if !strings.Contains(content, "hello") || !strings.Contains(content, "example.txt") || !strings.Contains(content, "check attachment") || strings.Contains(content, root) || a.input != "" || len(a.files) > 0 {
				t.Fatal("attachment submission or draft reset failed")
			}

			// Change effort from the unified composer on an existing session and verify persistence.
			a.model = 0
			if err = v.Click(testTr(a, "pickerTriggerLabel")); err != nil {
				t.Fatal(err)
			}
			v.Frame()
			if err = v.Click(testTr(a, "pickerEffortTitle")); err != nil {
				t.Fatal(err)
			}
			v.Frame()
			if err = v.Click("High"); err != nil {
				t.Fatal(err)
			}
			v.Frame()
			if err = v.Click(testTr(a, "msgLabel")); err != nil {
				t.Fatal(err)
			}
			v.Type("read example.txt")
			v.Key(0, ui.KeyEnter)
			wait(func() bool { return a.snap.Session.Status == "completed" && !a.busy && a.snap.Session.Effort == "high" })

		})
	}
}

package desktop

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/QinYangWang/brus/agent"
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
			r, err := durable.Open(durable.Config{Path: filepath.Join(t.TempDir(), "test.db"), Roots: map[string]string{"demo": root}, Engine: agent.Engine{Providers: map[string]ai.Provider{"fake": ai.Fake{}}, Tools: tools.Files()}})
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
			a := &app{c: backend, ctx: ctx, inspect: true, host: mode, dispatch: func(fn func()) {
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
			a.input = "write example.txt 你好"
			v.Frame()
			if err = v.Click("Send"); err != nil {
				t.Fatal(err)
			}
			wait(func() bool { return a.snap.Approval != "" })
			if a.panel != 1 || a.snap.Change == nil || a.snap.Change.Original != "before" || a.snap.Change.Proposed != "你好" {
				t.Fatal(a.snap.Change)
			}
			if b, e := os.ReadFile(path); e != nil || string(b) != "before" {
				t.Fatal("effect before approval")
			}
			if e := v.Click("Approve once"); e != nil {
				t.Fatal(e)
			}
			wait(func() bool { return a.snap.Session.Status == "completed" })
			if b, e := os.ReadFile(path); e != nil || string(b) != "你好" || len(a.snap.Entries) != 4 {
				t.Fatal(string(b), e, a.snap.Session)
			}
		})
	}
}

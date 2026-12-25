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
			r, err := durable.Open(durable.Config{Path: filepath.Join(t.TempDir(), "test.db"), Roots: map[string]string{"demo": root}, Engine: agent.Engine{Providers: map[string]ai.Provider{"test-model": testutil.Offline{}}, Tools: tools.Files()}})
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
			if err := v.Click("新建对话"); err != nil {
				t.Fatal(err)
			}
			if v.HasText("信任项目文件夹？") {
				t.Fatalf("project trust prompt should not appear: %v", v.Texts())
			}
			a.input = "write example.txt 默认执行"
			a.syncState()
			v.Frame()
			if err = v.Click("发送"); err != nil {
				t.Fatal(err)
			}
			wait(func() bool { return a.snap.Session.Status == "completed" && !a.busy })
			if a.snap.Approval != "" || a.snap.Session.Mode != "trust" {
				t.Fatalf("new desktop chat should auto-execute in trust mode: approval=%q mode=%q", a.snap.Approval, a.snap.Session.Mode)
			}
			if b, e := os.ReadFile(path); e != nil || string(b) != "默认执行" {
				t.Fatalf("expected default trust write, got %q err=%v", string(b), e)
			}

			// Exercise diff review & approval UI on an explicit ask-mode session.
			askID, err := backend.Create(ctx, durable.Session{Workspace: "demo", Model: "test-model", Mode: "ask", Title: "审批测试"})
			if err != nil {
				t.Fatal(err)
			}
			a.load(askID, "", nil)
			wait(func() bool { return !a.busy && a.snap.Session.ID == askID })
			a.input = "write example.txt 你好"
			a.syncState()
			v.Frame()
			if err = v.Click("发送"); err != nil {
				t.Fatal(err)
			}
			wait(func() bool { return a.snap.Approval != "" })
			if !a.sideOpen || canonicalSideTab(a.sideTab) != "files" || a.panel != 0 || a.snap.Change == nil || a.snap.Change.Original != "默认执行" || a.snap.Change.Proposed != "你好" {
				t.Fatal(a.snap.Change)
			}
			if b, e := os.ReadFile(path); e != nil || string(b) != "默认执行" {
				t.Fatal("effect before approval")
			}
			if e := v.Click("仅批准一次"); e != nil {
				t.Fatal(e)
			}
			wait(func() bool { return a.snap.Session.Status == "completed" })
			if b, e := os.ReadFile(path); e != nil || string(b) != "你好" || len(a.snap.Entries) != 4 {
				t.Fatal(string(b), e, a.snap.Session)
			}
			// Exercise attachment serialization and keyboard submission over both clients.
			a.files, err = readAttachments([]string{path})
			if err != nil {
				t.Fatal(err)
			}
			v.Frame()
			if err = v.Click("消息"); err != nil {
				t.Fatal(err)
			}
			v.Type("检查附件")
			v.Key(0, ui.KeyEnter)
			wait(func() bool { return len(a.snap.Entries) >= 5 && a.snap.Session.Status == "completed" && !a.busy })
			content := a.snap.Entries[4].Message.Content
			if !strings.Contains(content, "你好") || !strings.Contains(content, "example.txt") || !strings.Contains(content, "检查附件") || strings.Contains(content, root) || a.input != "" || len(a.files) > 0 {
				t.Fatal("attachment submission or draft reset failed")
			}

			// Change effort from the unified composer on an existing session and verify persistence.
			a.model = 0
			if err = v.Click("选择模型与思考等级"); err != nil {
				t.Fatal(err)
			}
			v.Frame()
			if err = v.Click("思考等级滑动条"); err != nil {
				t.Fatal(err)
			}
			v.Frame()
			v.Key(0, ui.KeyEnd)
			v.Frame()
			if err = v.Click("选择模型与思考等级"); err != nil {
				t.Fatal(err)
			}
			v.Frame()
			if err = v.Click("消息"); err != nil {
				t.Fatal(err)
			}
			v.Type("read example.txt")
			v.Key(0, ui.KeyEnter)
			wait(func() bool { return a.snap.Session.Status == "completed" && !a.busy && a.snap.Session.Effort == "high" })

		})
	}
}

package desktop

import (
	"context"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/client"
	"github.com/QinYangWang/brus/durable"
	"github.com/QinYangWang/brus/internal/testutil"
	"github.com/QinYangWang/brus/server"
	"github.com/QinYangWang/brus/tools"
	"github.com/egoist/mygo/ui"
)

func TestComposerGraphicalActions(t *testing.T) {
	a := &app{chosen: true, lang: 1, input: "unfinished", info: durable.Info{Models: []string{"one", "two"}, Workspaces: []string{"demo"}}}
	v := ui.NewTester(a.view, 1150, 800)
	v.Frame()
	if _, ok := v.Find("Actions"); ok {
		t.Fatalf("quick actions toolbar button must be removed: %v", v.Texts())
	}
	a.clearDraft()
	v.Frame()
	v.Click(a.tr("msgLabel"))
	v.Type("/model")
	v.Frame()
	v.Frame()
	if err := v.Click("/model"); err != nil {
		t.Fatalf("model slash item: %v, %v", err, v.Texts())
	}
	v.Frame()
	if !v.HasText("two") || a.inputSig.Peek() != "" {
		t.Fatalf("lost selector or input %v %q", v.Texts(), a.inputSig.Peek())
	}
}

func TestSessionActionsEndToEnd(t *testing.T) {
	for _, remote := range []bool{false, true} {
		t.Run(map[bool]string{true: "remote", false: "embedded"}[remote], func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
			r, e := durable.Open(durable.Config{
				Path:  filepath.Join(t.TempDir(), "brus.db"),
				Roots: map[string]string{"demo": t.TempDir()},
				Tools: tools.Builtins(tools.Options{}),
				Models: map[string]durable.ModelEndpoint{
					"test": {Model: ai.Model{ID: "test", Name: "test", API: ai.APIOpenAICompletions}, Stream: testutil.Offline{}.Stream},
				},
			})
			if e != nil {
				cancel()
				t.Fatal(e)
			}
			defer r.Close()
			var c client.Client = r
			if remote {
				h := httptest.NewServer(server.Handler(r, "owner", "viewer"))
				defer h.Close()
				c = client.Remote{URL: h.URL, Token: "owner"}
				viewer := client.Remote{URL: h.URL, Token: "viewer"}
				if _, err := viewer.QueuedInput(ctx, "private", durable.QueueRequest{Action: "take"}); err == nil {
					t.Fatal("observer changed queue")
				}
			}
			defer cancel()
			id, e := c.Create(ctx, durable.Session{Workspace: "demo", Model: "test", Title: "case"})
			if e != nil {
				t.Fatal(e)
			}
			updates := make(chan func(), 64)
			a := &app{ctx: ctx, c: c, chosen: true, lang: 1, input: "draft", images: []imageAttachment{{name: "draft.png", data: []byte("not for sending")}}, dispatch: func(fn func()) {
				select {
				case updates <- fn:
				case <-ctx.Done():
				}
			}}
			v := ui.NewTester(a.view, 1100, 760)
			wait := func(ready func() bool) {
				t.Helper()
				for !ready() {
					select {
					case f := <-updates:
						f()
						v.Frame()
						if a.notice != "" {
							t.Fatal(a.notice)
						}
					case <-ctx.Done():
						t.Fatalf("timed out: %+v %q", a.snap.Session, a.notice)
					}
				}
			}
			a.load(id, "", nil)
			wait(func() bool { return !a.busy })
			if a.snap.Session.Run != "" || len(a.images) != 1 || a.input != "draft" {
				t.Fatalf("navigation submitted draft: %+v", a.snap.Session)
			}
			a.clearDraft()
			a.load(id, "read go.mod", nil)
			wait(func() bool { return !a.busy && a.snap.Session.Status == "completed" })
			a.invokeAction("tree")
			wait(func() bool { return !a.busy && a.open })
			if len(a.actionEntries) == 0 {
				t.Fatal("empty tree")
			}
			a.open = false
			a.syncState()
			a.invokeAction("clone")
			wait(func() bool { return !a.busy && a.snap.Session.ID != "" && a.snap.Session.ID != id })
			if len(a.snap.Entries) == 0 {
				t.Fatal("empty clone")
			}
			result, err := c.(client.SessionActions).SessionAction(ctx, id, durable.SessionActionRequest{Action: "export"})
			if err != nil || result.Text == "" {
				t.Fatal("export", err)
			}
		})
	}
}

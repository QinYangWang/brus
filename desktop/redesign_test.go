package desktop

import (
	"bytes"
	"image/png"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/components"
	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/overlay"
	"github.com/QinYangWang/brus/components/theme"
	"github.com/QinYangWang/brus/durable"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func seedRedesignShell(a *app) {
	a.lang = 1
	a.info = durable.Info{
		Workspaces: []string{"brus", "magpie"},
		Models:     []string{"openai/gpt-4.1", "anthropic/claude-sonnet-4", "local/qwen3-coder"},
		ModelProviders: map[string]string{
			"openai/gpt-4.1":            "OpenAI",
			"anthropic/claude-sonnet-4": "Anthropic",
			"local/qwen3-coder":         "Ollama",
		},
	}
	a.model, a.effort = 0, 3
	a.sessions = []durable.Session{
		{ID: "s1", Workspace: "brus", Title: "Fix retry backoff in HTTP client", Status: "waiting", Model: a.info.Models[0]},
		{ID: "s2", Workspace: "brus", Title: "Add session fork shortcut", Status: "completed", Model: a.info.Models[0]},
		{ID: "s3", Workspace: "brus", Title: "SSE reconnect test", Status: "running", Model: a.info.Models[0]},
		{ID: "s4", Workspace: "magpie", Title: "Stream idle timeout handling", Status: "waiting", Model: a.info.Models[0]},
		{ID: "sub1", Parent: "s1", Workspace: "brus", Title: "Retry policy audit", Status: "completed", Model: a.info.Models[0]},
		{ID: "sub2", Parent: "s1", Workspace: "brus", Title: "Backoff unit tests", Status: "running", Model: a.info.Models[0]},
	}
}

func seedRedesignReview(a *app) {
	now := time.Date(2026, 12, 23, 20, 30, 0, 0, time.Local).Unix()
	orig := "package client\n\nimport (\n\t\"context\"\n\t\"net/http\"\n\t\"time\"\n)\n\nfunc (c *Client) do(ctx context.Context, req *http.Request) (*http.Response, error) {\n\tfor attempt := 0; ; attempt++ {\n\t\tresp, err := c.http.Do(req)\n\t\tif err == nil && resp.StatusCode != http.StatusBadGateway {\n\t\t\treturn resp, nil\n\t\t}\n\t\tif attempt >= 5 {\n\t\t\treturn resp, err\n\t\t}\n\t\ttime.Sleep(time.Second)\n\t}\n}\n"
	prop := "package client\n\nimport (\n\t\"context\"\n\t\"math/rand/v2\"\n\t\"net/http\"\n\t\"time\"\n)\n\nfunc (c *Client) do(ctx context.Context, req *http.Request) (*http.Response, error) {\n\tfor attempt := 0; ; attempt++ {\n\t\tresp, err := c.http.Do(req)\n\t\tif err == nil && resp.StatusCode != http.StatusBadGateway {\n\t\t\treturn resp, nil\n\t\t}\n\t\tif attempt >= 5 {\n\t\t\treturn resp, err\n\t\t}\n\t\tdelay := min(time.Second<<min(attempt, 5), 30*time.Second)\n\t\ttimer := time.NewTimer(delay/2 + time.Duration(rand.Int64N(int64(delay/2))))\n\t\tselect {\n\t\tcase <-ctx.Done():\n\t\t\ttimer.Stop()\n\t\t\treturn nil, ctx.Err()\n\t\tcase <-timer.C:\n\t\t}\n\t}\n}\n"
	a.diff = &editor.DiffState{Old: editor.NewBuffer(orig), New: editor.NewBuffer(prop), Layout: editor.DiffUnified}
	a.code = &editor.State{Buffer: a.diff.New, ReadOnly: true}
	a.snap = durable.Snapshot{
		Session:   durable.Session{ID: "s1", Workspace: "brus", Title: "Fix retry backoff in HTTP client", Status: "waiting", Model: a.info.Models[0], Run: "r2", Effort: "high", Mode: "ask"},
		Approval:  "task-2",
		Arguments: `{"path":"client/client.go","edits":[{"oldText":"time.Sleep(time.Second)","newText":"delay := min(time.Second, 30*time.Second)"}]}`,
		Change:    &durable.Change{Path: "client/client.go", Task: "task-2", Original: orig, Proposed: prop},
		Usage:     ai.Usage{Input: 18420, Output: 2130},
		Tasks: []durable.Task{
			{ID: "t1", Kind: "tool", State: "done", Path: "client/client.go"},
			{ID: "t2", Kind: "tool", State: "waiting", Path: "client/retry_test.go"},
		},
		Entries: []durable.Entry{
			{ID: 1, RunID: "r1", Status: "completed", Created: now - 900, Finished: now - 878, Message: ai.NewUserMessage("Find where HTTP retries happen in our client and explain why 502s are retried immediately.")},
			{ID: 2, RunID: "r1", Status: "completed", Created: now - 898, Finished: now - 880, Message: assistantMsg("", callMsg("r1c1", "Grep", `{"pattern":"retry","path":"client"}`))},
			{ID: 3, RunID: "r1", Status: "completed", Created: now - 879, Finished: now - 878, Message: assistantMsg("Retries are handled in `do` inside `client/client.go` with a fixed one-second sleep and no backoff.")},
			{ID: 4, RunID: "r2", Status: "waiting", Created: now - 32, Message: ai.NewUserMessage("Add capped exponential backoff with full jitter, respect context cancellation, and cap at 5 attempts.")},
			{ID: 5, RunID: "r2", Status: "waiting", Created: now - 30, Message: assistantMsg("", callMsg("c1", "Read", `{"path":"client/client.go"}`), callMsg("c2", "Grep", `{"pattern":"do(ctx","path":"client"}`), callMsg("c3", "Edit", `{"path":"client/client.go","edits":[{"oldText":"time.Sleep(time.Second)","newText":"delay := min(time.Second<<min(attempt, 5), 30*time.Second)\n\ttimer := time.NewTimer(delay/2)\n\tselect {\n\tcase <-ctx.Done():\n\tcase <-timer.C:\n\t}"}]}`))},
			{ID: 6, RunID: "r2", Status: "waiting", Created: now - 28, Message: toolMsg("c1", "package client ...")},
			{ID: 7, RunID: "r2", Status: "waiting", Created: now - 26, Message: assistantMsg("I replaced the fixed sleep with exponential backoff capped at 30s and full jitter, using a timer so cancellation stops the wait cleanly.\n\n- Backoff starts at 1s and never exceeds 30s.\n- Context cancellation returns `ctx.Err()` immediately.\n\nThe edit to `client/client.go` is ready for review.")},
		},
	}
}

func newDesktopTester(a *app, dark bool) *ui.Tester {
	a.theme = 1
	if dark {
		a.theme = 2
	}
	v := ui.NewTester(a.view, 1600, 900)
	v.SetLocale("en")
	v.SetTitleBar(ui.TitleBar{Height: 40, Left: 72, Bottom: 27})
	v.SetDark(dark)
	for range 4 {
		v.Frame()
	}
	return v
}

func saveDesktopPreview(t *testing.T, name string, view func() *ui.Tester) {
	t.Helper()
	dir := os.Getenv("BRUS_PREVIEW_DIR")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	v := view()
	for range 3 {
		v.Frame()
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, v.Image()); err != nil {
		t.Fatal(err)
	}
}

func accessButton(infos []ui.AccessInfo, name string) (ui.AccessInfo, bool) {
	for _, info := range infos {
		if info.Role == ui.RoleButton && info.Name == name {
			return info, true
		}
	}
	return ui.AccessInfo{}, false
}

func countAccessButton(infos []ui.AccessInfo, name string) int {
	n := 0
	for _, info := range infos {
		if info.Role == ui.RoleButton && info.Name == name {
			n++
		}
	}
	return n
}

func TestNewTaskScreenRedesign(t *testing.T) {
	a := &app{host: "Local", chosen: true}
	seedRedesignShell(a)
	v := newDesktopTester(a, false)

	if v.HasText("What would you like to do?") || v.HasText("Map project structure and entrypoints") || v.HasText("Customize avatar") {
		t.Fatal("new-task hero and starters should be removed", v.Texts())
	}
	send, ok := accessButton(v.AccessAll(), "Send")
	if !ok || !send.Disabled {
		t.Fatalf("empty composer should have disabled send: %+v ok=%v", send, ok)
	}
	v.Click(testTr(a, "msgLabel"))
	v.Type("hello")
	v.Frame()
	send, ok = accessButton(v.AccessAll(), "Send")
	if !ok || send.Disabled {
		t.Fatalf("populated composer should enable send: %+v ok=%v", send, ok)
	}
	send, ok = accessButton(v.AccessAll(), "Send")
	if !ok || send.Disabled {
		t.Fatalf("populated composer should enable send: %+v ok=%v", send, ok)
	}

	// New chats default straight to trust mode with no file permission selector or project trust prompt.
	if v.HasText("File permissions") || v.HasText("Trust project folder?") {
		t.Fatalf("expected neither file permissions UI nor project trust prompt: %v", v.Texts())
	}
	if got := a.submissionProfile().Mode; got != "trust" {
		t.Fatalf("expected default submission mode trust, got %q", got)
	}

	saveDesktopPreview(t, "screen-1-new-task", func() *ui.Tester {
		b := &app{host: "Local", chosen: true}
		seedRedesignShell(b)
		pv := newDesktopTester(b, false)
		pv.SetScale(2)
		return pv
	})
	saveDesktopPreview(t, "screen-1-new-task-dark", func() *ui.Tester {
		b := &app{host: "Local", chosen: true}
		seedRedesignShell(b)
		pv := newDesktopTester(b, true)
		pv.SetScale(2)
		return pv
	})
}

func TestWorkingReviewScreenRedesign(t *testing.T) {
	a := &app{host: "Local", chosen: true, sideOpen: true, sideTab: translate(localeZhHans, "kindChange"), sideTabs: []string{translate(localeZhHans, "kindChange")}, panel: 0}
	seedRedesignShell(a)
	seedRedesignReview(a)
	v := newDesktopTester(a, false)

	for _, want := range []string{"client/client.go", "+6", "is ready for review", "Approve once", "Reject"} {
		if !v.HasText(want) {
			t.Fatalf("working review missing %q: %v", want, v.Texts())
		}
	}
	// The pending diff shows in the Diff tab (not plain proposal code), with one approval CTA.
	if a.diff == nil || !strings.Contains(a.diff.New.String(), "math/rand/v2") || a.panelSig.Peek() != 0 {
		t.Fatal("unified diff content or Diff tab missing")
	}
	if n := countAccessButton(v.AccessAll(), "Approve once"); n != 1 {
		t.Fatalf("want exactly one approval CTA, got %d", n)
	}
	if err := v.Click("Proposal"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if a.panelSig.Peek() != 1 {
		t.Fatalf("Proposal tab not selected: %d", a.panelSig.Peek())
	}
	if err := v.Click("Diff"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if a.panelSig.Peek() != 0 {
		t.Fatalf("Diff tab not selected: %d", a.panelSig.Peek())
	}

	// Closing the side pane surfaces a single inline approval strip instead of duplicates.
	a.sideOpen = false
	a.syncState()
	v.Frame()
	if n := countAccessButton(v.AccessAll(), "Approve once"); n != 1 {
		t.Fatalf("inline approval CTA count = %d, want 1", n)
	}

	saveDesktopPreview(t, "screen-2-changes-review", func() *ui.Tester {
		b := &app{host: "Local", chosen: true, sideOpen: true, sideTab: "review", sideTabs: []string{"review"}, panel: 0}
		seedRedesignShell(b)
		seedRedesignReview(b)
		pv := newDesktopTester(b, false)
		pv.SetScale(2)
		return pv
	})
	saveDesktopPreview(t, "screen-2-changes-review-dark", func() *ui.Tester {
		b := &app{host: "Local", chosen: true, sideOpen: true, sideTab: "review", sideTabs: []string{"review"}, panel: 0}
		seedRedesignShell(b)
		seedRedesignReview(b)
		pv := newDesktopTester(b, true)
		pv.SetScale(2)
		return pv
	})
	saveDesktopPreview(t, "screen-3-summary", func() *ui.Tester {
		b := &app{host: "Local", chosen: true, summaryOpen: true}
		seedRedesignShell(b)
		seedRedesignReview(b)
		pv := newDesktopTester(b, false)
		pv.SetScale(2)
		return pv
	})
	saveDesktopPreview(t, "screen-3-summary-dark", func() *ui.Tester {
		b := &app{host: "Local", chosen: true, summaryOpen: true}
		seedRedesignShell(b)
		seedRedesignReview(b)
		pv := newDesktopTester(b, true)
		pv.SetScale(2)
		return pv
	})
	saveDesktopPreview(t, "screen-4-terminal", func() *ui.Tester {
		b := &app{host: "Local", chosen: true, sideOpen: true, sideTab: "terminal", sideTabs: []string{"files", "terminal"}, newTerminal: func(dir string) (*components.TerminalSession, error) {
			return components.NewMockTerminalSession("zsh — brus", dir, "Ghostty terminal ready (mocked in headless test).", nil), nil
		}}
		seedRedesignShell(b)
		seedRedesignReview(b)
		pv := newDesktopTester(b, false)
		pv.SetScale(2)
		return pv
	})
}

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestRedesignNoUnboundSignalWarnings(t *testing.T) {
	buf := &lockedBuffer{}
	prev := log.Writer()
	log.SetOutput(buf)
	defer log.SetOutput(prev)

	a := &app{host: "Local", chosen: true, sideOpen: true, sideTab: translate(localeZhHans, "kindChange"), sideTabs: []string{translate(localeZhHans, "kindChange")}}
	seedRedesignShell(a)
	seedRedesignReview(a)
	v := newDesktopTester(a, false)
	for _, mode := range []int{1, 2, 0} {
		a.modeSig.Set(mode)
		a.syncState()
		v.Frame()
	}
	a.page = "appearance"
	a.syncState()
	v.Frame()
	a.page = ""
	a.summaryOpen = true
	a.syncState()
	v.Frame()
	a.summaryOpen = false
	a.sideOpen = true
	a.newTerminal = func(dir string) (*components.TerminalSession, error) {
		return components.NewMockTerminalSession("zsh", dir, "", nil), nil
	}
	a.setSideTab("terminal")
	a.syncState()
	v.Frame()
	a.squadDialogOpen = true
	a.squadPickerOpen = true
	a.syncState()
	v.Frame()
	a.avatarOpen = true
	a.syncState()
	v.Frame()
	if out := buf.String(); strings.Contains(out, "reads a signal outside any binding") {
		t.Fatalf("unbound signal reads logged:\n%s", out)
	}
}

func TestWindowsTitleBarAndRightPaneClearance(t *testing.T) {
	for _, paneOpen := range []bool{true, false} {
		a := &app{host: "Local", chosen: true, sideOpen: paneOpen}
		if paneOpen {
			a.sideTab, a.sideTabs = testTr(a, "kindChange"), []string{testTr(a, "kindChange")}
		}
		seedRedesignShell(a)
		seedRedesignReview(a)
		v := ui.NewTester(a.view, 1240, 820)
		v.SetLocale("en")
		// Windows TitleBarHidden metrics: 40px tall, 3×46px caption buttons on the right.
		v.SetTitleBar(ui.TitleBar{Height: 40, Right: 138, Bottom: 40})
		for range 3 {
			v.Frame()
		}
		const captionLeft = float32(1240 - 138)
		if paneOpen {
			for _, label := range []string{"New tab", "Collapse right sidebar"} {
				r, ok := v.Find(label)
				if !ok || r.X+r.W > captionLeft-4 {
					t.Fatalf("%s overlaps Windows caption buttons: %+v ok=%v", label, r, ok)
				}
			}
			// Center toolbar buttons sit next to the right pane, not 146px away from it.
			sum, ok := v.Find("Summary")
			if !ok {
				t.Fatal("Summary toggle missing")
			}
			paneLeft := float32(1240) - min(float32(920), max(float32(620), float32(1240)*0.5))
			if sum.X+sum.W > paneLeft-2 || paneLeft-(sum.X+sum.W) > 16 {
				t.Fatalf("center toolbar right gap wrong: summaryRight=%.1f paneLeft=%.1f", sum.X+sum.W, paneLeft)
			}
		} else {
			sum, ok := v.Find("Summary")
			if !ok || sum.X+sum.W > captionLeft-4 {
				t.Fatalf("center Summary button overlaps caption buttons: %+v ok=%v", sum, ok)
			}
		}
	}
}

func TestSideTabsDeduplicateCanonicalIDs(t *testing.T) {
	a := &app{lang: 2}
	a.setSideTab(testTr(a, "kindChange"))
	a.setSideTab("changes")
	a.setSideTab(testTr(a, "tabFiles"))
	a.setSideTab("files")
	a.setSideTab("files-changes")
	a.setSideTab("审查")
	a.setSideTab(testTr(a, "tabNew"))
	a.setSideTab("new")
	a.setSideTab(testTr(a, "tabTerminal"))
	a.setSideTab("terminal")
	if len(a.sideTabs) != 4 {
		t.Fatalf("canonical duplicate tabs created: %v", a.sideTabs)
	}
	if canonicalSideTab("files-changes") != "files" || canonicalSideTab("文件与变更") != "files" || canonicalSideTab("files") != "files" {
		t.Fatal("files aliases must canonicalize to files")
	}
	if canonicalSideTab("review") != "review" || canonicalSideTab("审查") != "review" || canonicalSideTab("changes") != "review" {
		t.Fatal("review aliases must canonicalize to review")
	}
	if a.sideTabLabel("files") != a.tr("tabFiles") || a.sideTabLabel("review") != a.tr("review") || a.sideTabLabel("files") == a.sideTabLabel("review") {
		t.Fatalf("unexpected files/review labels: %q %q", a.sideTabLabel("files"), a.sideTabLabel("review"))
	}
}

func TestSummaryExpandKeepsHeaderButtonAndTitleSize(t *testing.T) {
	a := &app{host: "Local", chosen: true}
	seedRedesignShell(a)
	seedRedesignReview(a)
	a.summaryOpen = false
	a.sideOpen = false
	v := newDesktopTester(a, false)

	before, ok := v.Find("Summary")
	if !ok || before.W != 28 || before.H != 28 {
		t.Fatalf("topbar Summary button before expand = %+v", before)
	}
	if err := v.Click("Summary"); err != nil {
		t.Fatal(err)
	}
	a.syncState()
	for range 3 {
		v.Frame()
	}
	if !a.summaryOpen {
		t.Fatal("Summary did not open")
	}
	closeR, ok1 := v.Find("Close summary")
	sideR, ok2 := v.Find("Right sidebar")
	if !ok1 || !ok2 || closeR.W != before.W || closeR.H != before.H || sideR.W != before.W || sideR.H != before.H {
		t.Fatalf("expanded header buttons changed size: close=%+v side=%+v want %v", closeR, sideR, before)
	}
	// Reopening via close restores the exact original topbar button size.
	if err := v.Click("Close summary"); err != nil {
		t.Fatal(err)
	}
	a.syncState()
	for range 3 {
		v.Frame()
	}
	after, ok := v.Find("Summary")
	if !ok || after.W != before.W || after.H != before.H {
		t.Fatalf("topbar Summary button after collapse = %+v, want %+v", after, before)
	}
}

func TestMenuHoverBackgroundIsTranslucentGray(t *testing.T) {
	for _, dark := range []bool{false, true} {
		v := ui.NewTester(func() {
			theme.Apply(theme.Light)
			if dark {
				theme.Apply(theme.Dark)
			}
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(40)).Children(func() {
				action.Button("Hover menu test", action.ButtonProps{Variant: action.Tertiary, Size: action.SizeLG}).Menu(func(m *ui.Menu) {
					overlay.StyleMenu(m)
					m.Item(translate(localeZhHans, "pinProject")).OnClick(func() {})
					m.Item("Local project settings").OnClick(func() {})
				})
			})
		}, 480, 360)
		v.SetLocale("zh-Hans")
		for range 3 {
			v.Frame()
		}
		if err := v.Click("Hover menu test"); err != nil {
			t.Fatal(err)
		}
		v.Frame()
		if err := v.Hover("Local project settings"); err != nil {
			t.Fatal(err)
		}
		v.Frame()
		r, ok := v.Find("Local project settings")
		if !ok {
			t.Fatal("menu item missing")
		}
		// Sample inside the right side of the hovered menu row away from text glyphs.
		px := int(r.X + r.W - 8)
		py := int(r.Y + r.H/2)
		bg := v.Image().RGBAAt(px, py)
		if !dark && (bg.R <= 210 || bg.R >= 252) {
			t.Fatalf("light menu hover should be translucent gray, got %+v at (%d,%d)", bg, px, py)
		}
		if dark && (bg.R <= 25 || bg.R >= 85) {
			t.Fatalf("dark menu hover should be translucent gray, got %+v at (%d,%d)", bg, px, py)
		}
	}
}

func TestMenuFollowsWindowThemeAndClosesWithoutGhost(t *testing.T) {
	for _, dark := range []bool{false, true} {
		clicked := 0
		v := ui.NewTester(func() {
			theme.Apply(theme.Light)
			if dark {
				theme.Apply(theme.Dark)
			}
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(40)).Children(func() {
				action.Button("More actions test", action.ButtonProps{Variant: action.Tertiary, Size: action.SizeLG}).Menu(func(m *ui.Menu) {
					overlay.StyleMenu(m)
					m.Item("Copy menu item").OnClick(func() { clicked++ })
					m.Item("Delete menu item").Danger().OnClick(func() {})
				})
			})
		}, 480, 360)
		v.SetLocale("zh-Hans")
		for range 3 {
			v.Frame()
		}
		bgBefore := v.Image().RGBAAt(200, 200)
		if err := v.Click("More actions test"); err != nil {
			t.Fatal(err)
		}
		v.Frame()
		v.Frame()
		if v.SystemMenu() != nil {
			t.Fatal("menu opened as native system menu instead of window-drawn menu")
		}
		r, ok := v.Find("Copy menu item")
		if !ok {
			t.Fatal("drawn menu item not visible")
		}
		// Sample panel interior away from hovered text and highlight: bottom padding strip of panel.
		img := v.Image()
		panelBg := img.RGBAAt(int(r.X+6), int(r.Y+r.H)+8)
		if !dark && (panelBg.R < 235 || panelBg.G < 235 || panelBg.B < 235) {
			t.Fatalf("light theme menu has dark background: %+v", panelBg)
		}
		if dark && (panelBg.R > 60 || panelBg.G > 60 || panelBg.B > 60) {
			t.Fatalf("dark theme menu has light background: %+v", panelBg)
		}
		// Click item: menu must disappear completely and leave zero rectangle behind.
		if err := v.Click("Copy menu item"); err != nil {
			t.Fatal(err)
		}
		for range 6 {
			v.Frame()
		}
		if clicked != 1 || v.HasText("Copy menu item") {
			t.Fatalf("menu click failed or menu still open: clicked=%d", clicked)
		}
		bgAfter := v.Image().RGBAAt(int(r.X+6), int(r.Y+r.H)+8)
		if bgAfter != bgBefore {
			t.Fatalf("ghost rectangle left after menu close: before=%+v after=%+v", bgBefore, bgAfter)
		}
	}
}

func TestSessionMenuStaysOpenOffRowAndFollowsTheme(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := &app{lang: 2, host: "Local", chosen: true, sessions: []durable.Session{{ID: "s1", Workspace: "brus", Title: "Fix retry backoff", Status: "completed"}}, info: durable.Info{Workspaces: []string{"brus"}}}
		v := ui.NewTester(a.view, 900, 600)
		v.SetLocale("zh-Hans")
		if dark {
			a.theme = 2
		}
		v.SetDark(dark)
		v.SetTitleBar(ui.TitleBar{Height: 40, Left: 0, Right: 138, Bottom: 40})
		for range 3 {
			v.Frame()
		}
		if err := v.Hover("Fix retry backoff"); err != nil {
			t.Fatal(err)
		}
		v.Frame()
		if err := v.Click(testTr(a, "moreActions") + " Fix retry backoff"); err != nil {
			t.Fatal(err, v.Texts())
		}
		for range 3 {
			v.Frame()
		}
		if v.SystemMenu() != nil || !v.HasText(testTr(a, "rename")) {
			t.Fatalf("expected window-drawn session menu, system=%v texts=%v", v.SystemMenu() != nil, v.Texts())
		}
		// Moving pointer away from the sidebar row must NOT dismiss the open menu.
		v.MoveTo(ui.Point{X: 450, Y: 500})
		v.Frame()
		if !v.HasText(testTr(a, "rename")) {
			t.Fatal("session menu closed when pointer left sidebar row")
		}
		item, ok := v.Find(testTr(a, "rename"))
		if !ok {
			t.Fatal("rename item missing")
		}
		bg := v.Image().RGBAAt(int(item.X+4), int(item.Y-3))
		if !dark && bg.R < 235 {
			t.Fatalf("light theme menu background not light: %+v", bg)
		}
		if dark && bg.R > 60 {
			t.Fatalf("dark theme menu background not dark: %+v", bg)
		}
		// Escape closes menu cleanly without leftover layer nodes.
		v.Key(0, ui.KeyEscape)
		for range 5 {
			v.Frame()
		}
		if v.HasText(testTr(a, "rename")) {
			t.Fatal("menu did not close on Escape")
		}
	}
}

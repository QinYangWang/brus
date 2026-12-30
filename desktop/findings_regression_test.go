package desktop

import (
	"context"
	"errors"
	"fmt"
	"image/png"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/client"
	dcomp "github.com/QinYangWang/brus/desktop/components"
	"github.com/QinYangWang/brus/durable"
	"github.com/QinYangWang/brus/server"
	"github.com/QinYangWang/brus/tools"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func drainTestUpdates(ch <-chan func()) {
	for {
		select {
		case fn := <-ch:
			fn()
		default:
			return
		}
	}
}

type bangStubClient struct {
	client.Client
	mu          sync.Mutex
	subs        []durable.Submission
	sessionIDs  []string
	createCalls int
}

func (c *bangStubClient) Create(context.Context, durable.Session) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.createCalls++
	return "created-shell-session", nil
}

func (c *bangStubClient) Schedule(_ context.Context, id string, sub durable.Submission) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.subs = append(c.subs, sub)
	c.sessionIDs = append(c.sessionIDs, id)
	return "run-shell", nil
}

func (c *bangStubClient) Info(context.Context) (durable.Info, error) {
	return durable.Info{Workspaces: []string{"demo"}, Models: []string{"m1"}}, nil
}

func (c *bangStubClient) List(context.Context) ([]durable.Session, error) { return nil, nil }

func (c *bangStubClient) Snapshot(_ context.Context, id string, _ int64) (durable.Snapshot, error) {
	return durable.Snapshot{Session: durable.Session{ID: id, Workspace: "demo", Model: "m1", Status: "completed"}}, nil
}

func (c *bangStubClient) Watch(ctx context.Context, _ string, _ int64, _ func(durable.Event) error) error {
	<-ctx.Done()
	return ctx.Err()
}

func (c *bangStubClient) snapshotSubs() ([]durable.Submission, []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]durable.Submission(nil), c.subs...), append([]string(nil), c.sessionIDs...)
}

func TestComposerBangShellIncludeExclude(t *testing.T) {
	for _, tc := range []struct {
		input   string
		command string
		prompt  string
	}{
		{input: "!git status", command: "include", prompt: "git status"},
		{input: "!!secret-command", command: "exclude", prompt: "secret-command"},
		{input: "   !git status", command: "include", prompt: "git status"},
		{input: "  !! secret-command ", command: "exclude", prompt: "secret-command"},
	} {
		t.Run(tc.input, func(t *testing.T) {
			bc := &bangStubClient{}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			pref := filepath.Join(t.TempDir(), "cfg", "preferences.json")
			updates := make(chan func(), 64)
			a := &app{
				ctx: ctx, c: bc, host: "Local", chosen: true, lang: 1,
				info:             durable.Info{Models: []string{"m1"}, Workspaces: []string{"demo"}},
				snap:             durable.Snapshot{Session: durable.Session{ID: "s1", Workspace: "demo", Model: "m1", Status: "completed"}},
				preferencesState: preferencesState{path: pref},
				dispatch:         func(fn func()) { updates <- fn },
			}
			a.restoreDrafts()
			a.init()
			a.bindSignals()
			a.input = tc.input
			setSig(a.inputSig, tc.input)
			a.rememberDraft(a.currentDraftLocation())
			a.flushDrafts()
			if m, _ := readDraftDiskMap(t, pref); m["Local|s1"] == "" {
				t.Fatal("expected persisted draft before bang submit")
			}

			a.promptOptions().Submit(tc.input)
			if a.input != "" || a.inputSig.Peek() != "" {
				t.Fatalf("bang input not cleared: a.input=%q sig=%q", a.input, a.inputSig.Peek())
			}
			if m, _ := readDraftDiskMap(t, pref); m["Local|s1"] != "" {
				t.Fatalf("persisted draft not cleared: %v", m)
			}
			deadline := time.Now().Add(2 * time.Second)
			var subs []durable.Submission
			for time.Now().Before(deadline) {
				drainTestUpdates(updates)
				subs, _ = bc.snapshotSubs()
				if len(subs) > 0 {
					break
				}
				time.Sleep(5 * time.Millisecond)
			}
			if len(subs) != 1 {
				t.Fatalf("Schedule calls = %d, want 1", len(subs))
			}
			sub := subs[0]
			if sub.Command != tc.command || sub.Prompt != tc.prompt {
				t.Fatalf("Submission = %+v, want Command=%q Prompt=%q", sub, tc.command, tc.prompt)
			}
			if strings.HasPrefix(sub.Prompt, "!") {
				t.Fatalf("bang marker leaked into shell command prompt: %q", sub.Prompt)
			}
			cancel()
			waitDraftsIdle(t, a)
		})
	}

	t.Run("bare bang leaves draft without model or shell", func(t *testing.T) {
		for _, bare := range []string{"!", "!!", "  !  ", " !! "} {
			bc := &bangStubClient{}
			ctx, cancel := context.WithCancel(t.Context())
			a := &app{
				ctx: ctx, c: bc, host: "Local", chosen: true, lang: 1,
				info: durable.Info{Models: []string{"m1"}, Workspaces: []string{"demo"}},
				snap: durable.Snapshot{Session: durable.Session{ID: "s1", Status: "completed"}},
				preferencesState: preferencesState{
					path: filepath.Join(t.TempDir(), "preferences.json"),
				},
				dispatch: func(fn func()) { fn() },
			}
			a.init()
			a.input = bare
			setSig(a.inputSig, bare)
			a.promptOptions().Submit(bare)
			cancel()
			if a.inputSig.Peek() != bare || a.notice == "" {
				t.Fatalf("bare %q: input=%q notice=%q", bare, a.inputSig.Peek(), a.notice)
			}
			subs, _ := bc.snapshotSubs()
			if len(subs) != 0 {
				t.Fatalf("bare %q scheduled submissions: %+v", bare, subs)
			}
		}
	})

	t.Run("fresh chat creates session for shell", func(t *testing.T) {
		bc := &bangStubClient{}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		updates := make(chan func(), 64)
		a := &app{
			ctx: ctx, c: bc, host: "Local", chosen: true, lang: 1,
			info:             durable.Info{Models: []string{"m1"}, Workspaces: []string{"demo"}},
			preferencesState: preferencesState{path: filepath.Join(t.TempDir(), "preferences.json")},
			dispatch:         func(fn func()) { updates <- fn },
		}
		a.init()
		a.input = "!git status"
		setSig(a.inputSig, a.input)
		a.promptOptions().Submit(a.input)
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			drainTestUpdates(updates)
			_, ids := bc.snapshotSubs()
			if len(ids) == 1 {
				if ids[0] != "created-shell-session" {
					t.Fatalf("fresh shell scheduled on wrong session ID %q", ids[0])
				}
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatal("fresh chat shell did not Schedule after Create")
	})

	t.Run("busy and nil client surface notice without prompt fallback", func(t *testing.T) {
		bc := &bangStubClient{}
		a := &app{ctx: t.Context(), c: bc, host: "Local", lang: 1, busy: true, info: durable.Info{Models: []string{"m1"}, Workspaces: []string{"demo"}}}
		a.init()
		a.input = "!git status"
		setSig(a.inputSig, a.input)
		a.promptOptions().Submit(a.input)
		if a.notice == "" || a.inputSig.Peek() != "!git status" {
			t.Fatalf("busy shell fell back or hid notice: notice=%q input=%q", a.notice, a.inputSig.Peek())
		}
		a.busy = false
		a.c = nil
		a.notice = ""
		a.promptOptions().Submit(a.input)
		if a.notice == "" || a.inputSig.Peek() != "!git status" {
			t.Fatalf("nil client shell fell back or hid notice: notice=%q input=%q", a.notice, a.inputSig.Peek())
		}
		subs, _ := bc.snapshotSubs()
		if len(subs) != 0 {
			t.Fatalf("busy/nil client scheduled submissions: %+v", subs)
		}
	})
}

type countingModelProvider struct{ calls atomic.Int32 }

func (p *countingModelProvider) Stream(context.Context, ai.Request, ai.Emit) (ai.Result, error) {
	p.calls.Add(1)
	return ai.Result{Message: ai.Message{Role: "assistant", Content: "model answer"}, Stop: "stop"}, nil
}

func TestBangShellEndToEndEmbeddedAndRemote(t *testing.T) {
	for _, remote := range []bool{false, true} {
		t.Run(map[bool]string{false: "embedded", true: "remote"}[remote], func(t *testing.T) {
			ws := t.TempDir()
			model := &countingModelProvider{}
			r, err := durable.Open(durable.Config{
				Path:  filepath.Join(t.TempDir(), "brus.db"),
				Roots: map[string]string{"demo": ws},
				Engine: agent.Engine{
					Tools:     map[string]agent.Tool{"bash": tools.Bash()},
					Providers: map[string]ai.Provider{"m1": model},
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			var c client.Client = r
			if remote {
				h := httptest.NewServer(server.Handler(r, "owner", "viewer"))
				defer h.Close()
				c = client.Remote{URL: h.URL, Token: "owner"}
			}
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()

			id, err := c.Create(ctx, durable.Session{Workspace: "demo", Model: "m1", Mode: "trust", Title: "Shell session"})
			if err != nil {
				t.Fatal(err)
			}
			updates := make(chan func(), 256)
			a := &app{
				ctx: ctx, c: c, host: "Local", chosen: true, lang: 1,
				preferencesState: preferencesState{path: filepath.Join(t.TempDir(), "preferences.json")},
				dispatch:         func(fn func()) { updates <- fn },
			}
			waitApp := func(cond func() bool) {
				t.Helper()
				deadline := time.After(10 * time.Second)
				for !cond() {
					select {
					case fn := <-updates:
						fn()
					case <-deadline:
						t.Fatalf("timed out waiting shell run: status=%q busy=%v notice=%q", a.snap.Session.Status, a.busy, a.notice)
					}
				}
			}
			a.load(id, "", nil)
			waitApp(func() bool { return !a.busy && a.snap.Session.ID == id && len(a.info.Workspaces) > 0 })

			a.input = "!printf include-shell-ok"
			setSig(a.inputSig, a.input)
			a.rememberDraft(a.currentDraftLocation())
			a.promptOptions().Submit(a.input)
			waitApp(func() bool {
				if a.busy || a.snap.Session.Status != "completed" {
					return false
				}
				for _, e := range a.snap.Entries {
					if e.Kind == "command" && strings.Contains(e.Message.Content, "include-shell-ok") {
						return true
					}
				}
				return false
			})
			if a.inputSig.Peek() != "" || a.draftStore.get("Local|"+id) != "" {
				t.Fatalf("include shell left draft: %q", a.inputSig.Peek())
			}

			a.input = "!!printf exclude-shell-secret"
			setSig(a.inputSig, a.input)
			a.promptOptions().Submit(a.input)
			waitApp(func() bool {
				if a.busy || a.snap.Session.Status != "completed" {
					return false
				}
				for _, task := range a.snap.Tasks {
					if strings.Contains(task.Output, "exclude-shell-secret") {
						return true
					}
				}
				return false
			})
			for _, e := range a.snap.Entries {
				if strings.Contains(e.Message.Content, "exclude-shell-secret") {
					t.Fatalf("exclude shell leaked into conversation/model context: %+v", e)
				}
			}

			// Fresh chat shell path creates a session first.
			freshUpdates := make(chan func(), 256)
			fa := &app{
				ctx: ctx, c: c, host: "Local", chosen: true, lang: 1,
				info:             a.info,
				preferencesState: preferencesState{path: filepath.Join(t.TempDir(), "fresh-prefs.json")},
				dispatch:         func(fn func()) { freshUpdates <- fn },
			}
			fa.init()
			fa.input = "!printf fresh-shell-ok"
			setSig(fa.inputSig, fa.input)
			fa.promptOptions().Submit(fa.input)
			freshDeadline := time.After(10 * time.Second)
			for {
				freshSessions, err := c.List(ctx)
				if err == nil {
					for _, s := range freshSessions {
						if strings.Contains(s.Title, "printf fresh-shell-ok") {
							snap, err := c.Snapshot(ctx, s.ID, 0)
							if err == nil && snap.Session.Status == "completed" {
								for _, task := range snap.Tasks {
									if strings.Contains(task.Output, "fresh-shell-ok") {
										goto freshDone
									}
								}
							}
						}
					}
				}
				select {
				case fn := <-freshUpdates:
					fn()
				case <-freshDeadline:
					t.Fatal("fresh chat shell run did not complete on created session")
				case <-time.After(25 * time.Millisecond):
				}
			}
		freshDone:
			if model.calls.Load() != 0 {
				t.Fatalf("bang shell invoked model provider %d times", model.calls.Load())
			}
		})
	}
}

func TestSlashPickThenTypeAppendsAtCaret(t *testing.T) {
	tpls := []durable.PromptTemplate{
		{Name: "clean", Description: "Clean review", Body: "Review carefully.", Workspace: "demo"},
		{Name: "review", Description: "Review args", Body: "Review $ARGUMENTS carefully.", Workspace: "demo"},
	}
	skills := []durable.DiscoveredSkill{{Name: "lint", Description: "Lint", Workspace: "demo"}}

	newApp := func() *app {
		return &app{
			lang: 1, chosen: true, host: "Local",
			preferencesState: preferencesState{path: filepath.Join(t.TempDir(), "preferences.json")},
			info:             durable.Info{Models: []string{"m1"}, Workspaces: []string{"demo"}},
			rt:               runtimeSettingsState{loaded: true, view: durable.SettingsView{Templates: tpls, Skills: skills}},
		}
	}

	t.Run("template then type X", func(t *testing.T) {
		a := newApp()
		v := ui.NewTester(a.view, 1150, 820)
		v.SetLocale("en")
		t.Cleanup(func() { v.SetLocale("") })
		v.Frame()
		if err := v.Click(a.tr("msgLabel")); err != nil {
			t.Fatal(err)
		}
		v.Type("/clean")
		v.Key(0, ui.KeyEnter)
		v.Frame()
		if got := a.inputSig.Peek(); got != "Review carefully." {
			t.Fatalf("after pick = %q", got)
		}
		v.Type("X")
		v.Frame()
		if got := a.inputSig.Peek(); got != "Review carefully.X" {
			t.Fatalf("after typing X = %q, want %q", got, "Review carefully.X")
		}
	})

	t.Run("template with arguments placeholder then type", func(t *testing.T) {
		a := newApp()
		v := ui.NewTester(a.view, 1150, 820)
		v.SetLocale("en")
		t.Cleanup(func() { v.SetLocale("") })
		v.Frame()
		v.Click(a.tr("msgLabel"))
		v.Type("/review")
		v.Key(0, ui.KeyEnter)
		v.Frame()
		v.Type("X")
		v.Frame()
		if got := a.inputSig.Peek(); got != "Review  carefully.X" {
			t.Fatalf("expanded template typing X produced %q", got)
		}
	})

	t.Run("skill then type pkg", func(t *testing.T) {
		a := newApp()
		v := ui.NewTester(a.view, 1150, 820)
		v.SetLocale("en")
		t.Cleanup(func() { v.SetLocale("") })
		v.Frame()
		v.Click(a.tr("msgLabel"))
		v.Type("/lint")
		v.Key(0, ui.KeyEnter)
		v.Frame()
		v.Type("pkg")
		v.Frame()
		after := a.inputSig.Peek()
		name, _ := extractSkill(after)
		if after != "@skill:lint pkg" || name != "lint" {
			t.Fatalf("skill insertion = %q extractSkill=%q", after, name)
		}
	})

	t.Run("toolbar menu template and skill insert with caret at end", func(t *testing.T) {
		a := newApp()
		v := ui.NewTester(a.view, 1150, 820)
		v.SetLocale("en")
		t.Cleanup(func() { v.SetLocale("") })
		v.Frame()
		if err := v.Click("Actions"); err != nil {
			t.Fatal(err)
		}
		v.Frame()
		if err := v.Click("Search actions"); err != nil {
			t.Fatal(err)
		}
		v.Type("clean")
		v.Frame()
		if err := v.Click("/clean"); err != nil {
			t.Fatalf("pick template from toolbar menu: %v", err)
		}
		v.Frame()
		v.Type("Z")
		v.Frame()
		if got := a.inputSig.Peek(); got != "Review carefully.Z" {
			t.Fatalf("toolbar template pick then type = %q", got)
		}
		a.clearDraft()
		v.Frame()
		if err := v.Click("Actions"); err != nil {
			t.Fatal(err)
		}
		v.Frame()
		if err := v.Click("Search actions"); err != nil {
			t.Fatal(err)
		}
		v.Type("lint")
		v.Frame()
		if err := v.Click("/skill:lint"); err != nil {
			t.Fatalf("pick skill from toolbar menu: %v", err)
		}
		v.Frame()
		v.Type("pkg")
		v.Frame()
		got := a.inputSig.Peek()
		name, _ := extractSkill(got)
		if got != "@skill:lint pkg" || name != "lint" {
			t.Fatalf("toolbar skill insertion after typing pkg = %q (skill=%q)", got, name)
		}
	})
}

func TestInlineSlashEnterAndPopoverPlacementRules(t *testing.T) {
	t.Run("full app zero match Enter submits text and closes menu", func(t *testing.T) {
		bc := &bangStubClient{}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		updates := make(chan func(), 64)
		a := &app{
			ctx: ctx, c: bc, lang: 1, chosen: true, host: "Local",
			preferencesState: preferencesState{path: filepath.Join(t.TempDir(), "preferences.json")},
			info:             durable.Info{Models: []string{"m1"}, Workspaces: []string{"demo"}},
			snap:             durable.Snapshot{Session: durable.Session{ID: "s1", Workspace: "demo", Model: "m1", Status: "completed"}},
			dispatch:         func(fn func()) { updates <- fn },
		}
		v := ui.NewTester(a.view, 1150, 820)
		v.SetLocale("en")
		t.Cleanup(func() { v.SetLocale("") })
		v.Frame()
		if err := v.Click(a.tr("msgLabel")); err != nil {
			t.Fatal(err)
		}
		v.Type("/zzzz")
		v.Frame()
		v.Key(0, ui.KeyEnter)
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			drainTestUpdates(updates)
			subs, _ := bc.snapshotSubs()
			if len(subs) > 0 {
				if subs[0].Prompt != "/zzzz" || subs[0].Command != "" {
					t.Fatalf("zero-match Enter scheduled wrong submission: %+v", subs[0])
				}
				cancel()
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("/zzzz Enter did not submit to model; input=%q", a.inputSig.Peek())
	})

	t.Run("popover anchored above input with matching width", func(t *testing.T) {
		draft := ui.NewSignal("")
		st := &dcomp.ComposerActionsState{}
		opts := dcomp.PromptOptions{
			Label: "Message", SendLabel: "Send", ActionsState: st,
			Actions:  []dcomp.ComposerAction{{ID: "compact", Label: "Compact", Description: "Compact context"}},
			OnAction: func(string) {},
			Submit:   func(string) {},
		}
		v := ui.NewTester(func() {
			ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
				ui.Spacer()
				dcomp.PromptInput(draft, opts)
			})
		}, 860, 560)
		v.Frame()
		if err := v.Click("Message"); err != nil {
			t.Fatal(err)
		}
		v.Type("/com")
		v.Frame()
		v.Frame()
		inputRect, ok := v.Find("Message")
		if !ok {
			t.Fatal("composer input not found")
		}
		rowRect, ok := v.Find("Compact")
		if !ok {
			t.Fatalf("inline popover row missing: %v", v.Texts())
		}
		if rowRect.Y+rowRect.H > inputRect.Y-4 {
			t.Fatalf("popover row overlaps composer input: row=%v input=%v", rowRect, inputRect)
		}
		if rowRect.W < inputRect.W {
			t.Fatalf("inline popover narrower than input text area: row=%v input=%v", rowRect, inputRect)
		}
	})
}

func TestDraftBackNavigationUsesCurrentStoredDraft(t *testing.T) {
	pref := filepath.Join(t.TempDir(), "brus", "preferences.json")
	a := newDraftTestApp(t, pref, "Local")
	a.bindSignals()
	a.openSession("s1")
	a.input = "first draft for s1"
	setSig(a.inputSig, a.input)
	a.openSession("s2")
	a.input = "draft for s2"
	setSig(a.inputSig, a.input)
	a.openSession("s1")
	a.input = "SECOND NEWER draft for s1"
	setSig(a.inputSig, a.input)
	a.draftStore.flushSync()

	a.goBack()
	if a.input != "draft for s2" {
		t.Fatalf("back 1 input = %q", a.input)
	}
	a.goBack()
	if a.location().session != "s1" || a.input != "SECOND NEWER draft for s1" {
		t.Fatalf("back navigation overwrote newer draft: loc=%+v input=%q", a.location(), a.input)
	}
	if got := a.draftStore.get("Local|s1"); got != "SECOND NEWER draft for s1" {
		t.Fatalf("disk/memory draft clobbered by stale snapshot: %q", got)
	}
}

func TestFreshDraftWorkspaceIsolationInMemoryAndDisk(t *testing.T) {
	pref := filepath.Join(t.TempDir(), "cfg", "preferences.json")
	a := newDraftTestApp(t, pref, "Local")
	a.chosen = true
	a.workspace = 0
	a.applyLocation(a.location(), draftState{})
	a.input = "draft only for workspace demo"
	setSig(a.inputSig, a.input)
	a.rememberDraft(a.location())
	a.flushDrafts()

	if got := a.draftFor(navLocation{fresh: true, workspace: "other"}).input; got != "" {
		t.Fatalf("in-memory fresh draft leaked to other workspace: %q", got)
	}
	otherLoc := a.normalizeDraftLocation(navLocation{fresh: true, workspace: "other"})
	a.applyLocation(otherLoc, a.draftFor(otherLoc))
	if a.input != "" || a.draftFor(a.location()).input != "" {
		t.Fatalf("draftFor location leaked across workspace switch: %q", a.input)
	}
	a.applyLocation(a.normalizeDraftLocation(navLocation{fresh: true, workspace: "demo"}), a.draftFor(navLocation{fresh: true, workspace: "demo"}))
	if got := a.draftFor(a.location()).input; got != "draft only for workspace demo" {
		t.Fatalf("workspace A fresh draft lost in process: %q", got)
	}

	b := newDraftTestApp(t, pref, "Local")
	b.chosen = true
	b.workspace = 1
	b.applyLocation(b.location(), b.draftFor(b.location()))
	if b.input != "" {
		t.Fatalf("workspace B inherited workspace A fresh draft after restart: %q", b.input)
	}
	if got := b.persistedDraftText(navLocation{fresh: true, workspace: "demo"}); got != "draft only for workspace demo" {
		t.Fatalf("workspace A persisted draft missing: %q", got)
	}
}

func TestDraftCapKeepsNewestWrittenKey(t *testing.T) {
	s := &draftsState{path: filepath.Join(t.TempDir(), "drafts.json")}
	for i := 0; i < maxPersistedDrafts; i++ {
		s.set(fmt.Sprintf("a-key-%03d", i), "value")
	}
	s.set("zzz-newest-session", "brand new draft")
	if s.get("zzz-newest-session") != "brand new draft" {
		t.Fatal("200-entry cap discarded the newly written draft")
	}
	if len(s.data) > maxPersistedDrafts {
		t.Fatalf("draft count %d exceeds cap", len(s.data))
	}
	if s.idle() {
		s.flushSync()
	}
}

func TestWriteDraftFileTightensExistingDirPermission(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "cfg")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeDraftFile(filepath.Join(dir, "drafts.json"), map[string]string{"k": "v"}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o700 {
		t.Fatalf("config directory mode = %o, want 700", info.Mode().Perm())
	}
}

func TestExpandAllKeepsNewlyStreamedToolOpen(t *testing.T) {
	now := time.Now().Unix()
	a := &app{
		host: "Local", chosen: true, lang: 1,
		preferencesState: preferencesState{path: filepath.Join(t.TempDir(), "preferences.json")},
		info:             durable.Info{Workspaces: []string{"demo"}, Models: []string{"m1"}},
		snap: durable.Snapshot{
			Session: durable.Session{ID: "s1", Workspace: "demo", Model: "m1", Status: "running", Run: "r1"},
			Entries: []durable.Entry{
				{ID: 1, RunID: "r1", Status: "running", Created: now, Message: ai.Message{Role: "user", Content: "run tools"}},
				{ID: 2, RunID: "r1", Status: "running", Created: now + 1, Message: ai.Message{Role: "assistant", Calls: []ai.Call{{ID: "c0", Function: ai.Function{Name: "bash", Arguments: `{"command":"sleep 1"}`}}}}},
			},
		},
	}
	a.init()
	v := ui.NewTester(a.view, 1200, 860)
	v.SetLocale("en")
	t.Cleanup(func() { v.SetLocale("") })
	for range 4 {
		v.Frame()
	}
	cs := ensureTraceMaps(a)
	a.setToolsExpanded(true)
	v.Frame()

	a.snap.Entries = append(a.snap.Entries, durable.Entry{ID: 3, RunID: "r1", Status: "running", Created: now + 2, Message: ai.Message{Role: "assistant", Calls: []ai.Call{{ID: "c2", Function: ai.Function{Name: "read", Arguments: `{"path":"x.go"}`}}}}})
	a.bump()
	for range 4 {
		v.Frame()
	}
	k2 := "trace:r1:call:c2:drawer"
	if cs.expanded[k2] == nil || !cs.expanded[k2].Peek() {
		t.Fatal("new tool did not start expanded after expand-all")
	}
	a.snap.Entries = append(a.snap.Entries, durable.Entry{ID: 4, RunID: "r1", Status: "completed", Created: now + 3, Finished: now + 4, Message: ai.Message{Role: "tool", CallID: "c2", Content: "contents of x.go"}})
	a.bump()
	for range 6 {
		v.Frame()
	}
	if !cs.expanded[k2].Peek() {
		t.Error("new tool drawer auto-closed on completion despite expand-all mode")
	}

	a.setToolsExpanded(false)
	a.snap.Entries = append(a.snap.Entries, durable.Entry{ID: 5, RunID: "r1", Status: "running", Created: now + 5, Message: ai.Message{Role: "assistant", Calls: []ai.Call{{ID: "c3", Function: ai.Function{Name: "read", Arguments: `{"path":"y.go"}`}}}}})
	a.bump()
	for range 4 {
		v.Frame()
	}
	k3 := "trace:r1:call:c3:drawer"
	if cs.expanded[k3] == nil || cs.expanded[k3].Peek() {
		t.Error("new tool drawer opened despite collapse-all mode")
	}
}

func TestFindExtraOutputRevealLiveTextAndHighlightBounds(t *testing.T) {
	a := seededFindApp()
	a.snap.Entries = append(a.snap.Entries, durable.Entry{ID: 50, RunID: "r2", Message: ai.Message{Role: "tool", CallID: "missing-call", Content: "orphan needle output"}})
	a.rev.Set(a.rev.Peek() + 1)
	a.turnsCacheValid = false
	a.openFindBar()
	a.findQuery = "orphan needle"
	setSig(a.findQuerySig, a.findQuery)
	matches := a.cachedFindMatches()
	if len(matches) != 1 {
		t.Fatalf("expected 1 extra output match, got %+v", matches)
	}
	itemKey := "trace:" + matches[0].RunID + ":" + matches[0].PartID
	extraOpen := stateBool(a, itemKey, false)
	a.revealFindMatch(matches[0])
	if !extraOpen.Peek() {
		t.Fatal("find match in extra tool output did not expand its row")
	}

	b := seededFindApp()
	b.snap.Session.Status = "running"
	b.snap.Session.Run = "r1"
	b.liveToolOut = map[string]string{"task-live": "livestreamed-secret-needle"}
	b.snap.Tasks = []durable.Task{{ID: "task-live", Kind: "tool", CallID: "c1", Output: "livestreamed-secret-needle", State: "running"}}
	b.snap.Entries = append(b.snap.Entries, durable.Entry{ID: 60, RunID: "r1", Message: ai.Message{Role: "assistant", Calls: []ai.Call{{ID: "c1", Function: ai.Function{Name: "bash", Arguments: `{"command":"ls"}`}}}}})
	b.thinkingSig.Set("live reasoning needle tokens")
	b.turnsCacheValid = false
	b.rev.Set(b.rev.Peek() + 1)
	b.openFindBar()
	b.findQuery = "livestreamed-secret-needle"
	setSig(b.findQuerySig, b.findQuery)
	if got := len(b.computeFindMatches()); got != 1 {
		t.Fatalf("live tool output matches = %d, want 1", got)
	}
	b.findQuery = "live reasoning needle"
	setSig(b.findQuerySig, b.findQuery)
	liveReason := b.computeFindMatches()
	if len(liveReason) != 1 || liveReason[0].Kind != "reasoning" {
		t.Fatalf("streaming reasoning match = %+v", liveReason)
	}
	b.revealFindMatch(liveReason[0])
	thinkKey := "trace:" + liveReason[0].RunID + ":" + liveReason[0].PartID + ":think"
	if sig := stateBool(b, thinkKey, false); !sig.Peek() {
		t.Fatalf("live reasoning reveal did not open %s", thinkKey)
	}

	// Highlighted bubble must not paint a colored strip past its right edge.
	h := seededFindApp()
	h.snap.Entries[0].Message.Content = "Review parser changes"
	h.snap.Entries[1].Message.Content = "Reviewed parser changes"
	v := ui.NewTester(h.view, 1280, 860)
	v.SetLocale("en")
	t.Cleanup(func() { v.SetLocale("") })
	for range 3 {
		v.Frame()
	}
	h.openFindBar()
	h.findQuerySig.Set("Review")
	for range 4 {
		v.Frame()
	}
	rect, ok := v.Find("Review parser changes")
	if !ok {
		t.Fatal("user bubble text not found")
	}
	img := v.Image()
	sz := img.Bounds()
	sx := rect.X + rect.W + 28
	if sx >= float32(sz.Max.X) {
		t.Fatalf("sample point out of bounds: %v vs %v", sx, sz)
	}
	sy := rect.Y + rect.H/2
	gr, gg, gb, ga := img.At(int(sx), int(sy)).RGBA()
	br, bg, bb, ba := img.At(sz.Max.X-8, int(sy)).RGBA()
	got := [4]uint32{gr, gg, gb, ga}
	bgCol := [4]uint32{br, bg, bb, ba}
	if got != bgCol {
		t.Fatalf("find highlight paints beyond bubble: sample=%v bg=%v", got, bgCol)
	}
}

type strictManualProviderClient struct {
	stubProvidersClient
	mu       sync.Mutex
	added    []durable.ProviderInput
	rejected int
}

func (c *strictManualProviderClient) AddProvider(_ context.Context, in durable.ProviderInput) ([]durable.ProviderSpec, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if in.API == "azure" && len(in.Models) == 0 {
		c.rejected++
		return nil, errors.New("azure provider requires at least one model")
	}
	c.added = append(c.added, in)
	return c.items, nil
}

func (c *strictManualProviderClient) FetchProviderModels(context.Context, string, string) ([]string, error) {
	return nil, errors.New("network model fetch unavailable")
}

func (c *strictManualProviderClient) counts() (int, int, []durable.ProviderInput) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.added), c.rejected, append([]durable.ProviderInput(nil), c.added...)
}

func TestProviderManualModelFormEndToEnd(t *testing.T) {
	t.Run("Azure manual Add Enter remove and Save", func(t *testing.T) {
		pc := &strictManualProviderClient{}
		azURL := "https://my-resource.openai.azure.com/openai/deployments/my-deploy/responses?api-version=2025-04-01-preview"
		var a *app
		var v *ui.Tester
		queue := make(chan func(), 64)
		a = &app{
			host: "Local", lang: 1, page: "providers", c: pc, ctx: t.Context(),
			dispatch: func(fn func()) { queue <- fn }, connection: "Connected",
		}
		a.prov.loaded = true
		a.prov.catalog, _ = durable.SubscriptionCatalog(t.Context())
		v = ui.NewTester(a.preferences, 1280, 1180)
		v.SetLocale("en")
		t.Cleanup(func() { v.SetLocale("") })
		drain := func() {
			for i := 0; i < 20; i++ {
				select {
				case fn := <-queue:
					fn()
				default:
					return
				}
			}
		}
		drainAsync := func(cond func() bool) {
			t.Helper()
			deadline := time.Now().Add(3 * time.Second)
			for time.Now().Before(deadline) {
				drain()
				v.Frame()
				if cond() {
					return
				}
				time.Sleep(5 * time.Millisecond)
			}
			drain()
			t.Fatalf("provider task timeout: err=%q loading=%v", a.prov.providerError, a.prov.loading)
		}
		v.Frame()
		v.Frame()
		if err := v.Click(testTr(a, "addProvider")); err != nil {
			t.Fatal(err)
		}
		v.Frame()
		v.Frame()
		if err := v.Click(testTr(a, "searchProvider")); err != nil {
			t.Fatal(err)
		}
		v.Frame()
		v.Type("OpenAI")
		v.Frame()
		v.Frame()
		if err := v.Click("OpenAI"); err != nil {
			t.Fatal(err)
		}
		v.Frame()
		v.Frame()
		if err := v.Click("Azure Responses"); err != nil {
			t.Fatalf("click Azure Responses: %v (%v)", err, v.Texts())
		}
		v.Frame()
		if err := v.Click(testTr(a, "endpointURLAzure")); err != nil {
			t.Fatal(err)
		}
		v.Key(ui.Cmd, ui.KeyA)
		v.Type(azURL)
		v.Frame()

		// Negative control: strict backend rejects empty Models for Azure.
		if err := v.Click(testTr(a, "saveProvider")); err != nil {
			t.Fatal(err)
		}
		drainAsync(func() bool { _, rej, _ := pc.counts(); return rej == 1 })
		drainAsync(func() bool { return !a.prov.loading })
		if a.prov.providerError == "" {
			t.Fatal("expected provider error notice after rejected empty Azure submit")
		}

		// Type and click Add.
		if err := v.Click(testTr(a, "manualModelLabel")); err != nil {
			t.Fatal(err)
		}
		v.Type("my-gpt4o-deploy")
		v.Frame()
		if err := v.Click(testTr(a, "addModel")); err != nil {
			t.Fatal(err)
		}
		v.Frame()
		if !slices.Contains(a.prov.formModels, "my-gpt4o-deploy") || !v.HasText("my-gpt4o-deploy") {
			t.Fatalf("manual model not added via Add button: models=%v texts=%v", a.prov.formModels, v.Texts())
		}

		// Type and press Enter.
		if err := v.Click(testTr(a, "manualModelLabel")); err != nil {
			t.Fatal(err)
		}
		v.Type("my-gpt4o-mini")
		v.Frame()
		v.Key(0, ui.KeyEnter)
		v.Frame()
		if !slices.Contains(a.prov.formModels, "my-gpt4o-mini") {
			t.Fatalf("manual model not added via Enter: %v", a.prov.formModels)
		}

		// Remove chip for mini, then re-add via Enter.
		if err := v.Click(testTr(a, "removePrefix") + "my-gpt4o-mini"); err != nil {
			t.Fatalf("remove model chip: %v", err)
		}
		v.Frame()
		if slices.Contains(a.prov.formModels, "my-gpt4o-mini") {
			t.Fatalf("remove chip did not remove model: %v", a.prov.formModels)
		}
		if err := v.Click(testTr(a, "manualModelLabel")); err != nil {
			t.Fatal(err)
		}
		v.Type("my-gpt4o-mini")
		v.Frame()
		v.Key(0, ui.KeyEnter)
		v.Frame()

		if err := v.Click(testTr(a, "saveProvider")); err != nil {
			t.Fatal(err)
		}
		drainAsync(func() bool { n, _, _ := pc.counts(); return n == 1 })
		drainAsync(func() bool { return !a.prov.loading })
		_, _, added := pc.counts()
		if len(added) != 1 || added[0].API != "azure" {
			t.Fatalf("unexpected AddProvider calls: %+v", added)
		}
		if !slices.Contains(added[0].Models, "my-gpt4o-deploy") || !slices.Contains(added[0].Models, "my-gpt4o-mini") || added[0].BaseURL != azURL {
			t.Fatalf("ProviderInput.Models missing manual models: %+v", added[0])
		}
		if a.prov.providerError != "" {
			t.Fatalf("manual model submit surfaced error: %s", a.prov.providerError)
		}
	})

	t.Run("Gemini Native manual model works without fetch", func(t *testing.T) {
		pc := &strictManualProviderClient{}
		queue := make(chan func(), 64)
		a := &app{
			host: "Local", lang: 1, page: "providers", c: pc, ctx: t.Context(),
			dispatch: func(fn func()) { queue <- fn }, connection: "Connected",
		}
		a.prov.loaded = true
		a.prov.catalog, _ = durable.SubscriptionCatalog(t.Context())
		v := ui.NewTester(a.preferences, 1280, 1180)
		v.SetLocale("en")
		t.Cleanup(func() { v.SetLocale("") })
		drainAsync := func(cond func() bool) {
			deadline := time.Now().Add(3 * time.Second)
			for time.Now().Before(deadline) {
				for i := 0; i < 20; i++ {
					select {
					case fn := <-queue:
						fn()
					default:
						goto drained
					}
				}
			drained:
				v.Frame()
				if cond() {
					return
				}
				time.Sleep(5 * time.Millisecond)
			}
			t.Fatal("gemini manual provider task timed out")
		}
		v.Frame()
		v.Frame()
		v.Click(testTr(a, "addProvider"))
		v.Frame()
		v.Frame()
		v.Click(testTr(a, "searchProvider"))
		v.Frame()
		v.Type("Google Gemini Native")
		v.Frame()
		v.Frame()
		v.Click("Google Gemini Native")
		v.Frame()
		v.Frame()
		v.Click(testTr(a, "manualModelLabel"))
		v.Type("gemini-2.5-flash")
		v.Frame()
		v.Key(0, ui.KeyEnter)
		v.Frame()
		if err := v.Click(testTr(a, "saveProvider")); err != nil {
			t.Fatal(err)
		}
		drainAsync(func() bool { n, _, _ := pc.counts(); return n == 1 })
		drainAsync(func() bool { return !a.prov.loading })
		_, _, added := pc.counts()
		if len(added) != 1 || added[0].API != "gemini" || !slices.Equal(added[0].Models, []string{"gemini-2.5-flash"}) {
			t.Fatalf("Gemini manual ProviderInput = %+v", added)
		}
	})
}

func TestPreviewComposerSlashAndFindFixes(t *testing.T) {
	dir := os.Getenv("BRUS_PREVIEW_DIR")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	save := func(name string, v *ui.Tester) {
		t.Helper()
		v.SetScale(2)
		for range 3 {
			v.Frame()
		}
		f, err := os.Create(filepath.Join(dir, name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		png.Encode(f, v.Image())
		f.Close()
		v.SetScale(1)
	}

	a := &app{
		host: "Local", chosen: true, lang: 1,
		info: durable.Info{Workspaces: []string{"brus"}, Models: []string{"openai/gpt-4.1"}},
		rt: runtimeSettingsState{loaded: true, view: durable.SettingsView{
			Templates: []durable.PromptTemplate{{Name: "review", Description: "Review current changes", Body: "Review $ARGUMENTS"}},
			Skills:    []durable.DiscoveredSkill{{Name: "review-skill", Description: "Review with skill", Workspace: "brus"}},
		}},
	}
	a.snap = durable.Snapshot{
		Session: durable.Session{ID: "s1", Workspace: "brus", Model: "openai/gpt-4.1", Title: "Composer verification", Status: "completed"},
		Entries: []durable.Entry{
			{ID: 1, RunID: "r1", Message: ai.Message{Role: "user", Content: "Review parser changes"}},
			{ID: 2, RunID: "r1", Message: ai.Message{Role: "assistant", Content: "Reviewed parser changes and tests"}},
		},
	}
	v := ui.NewTester(a.view, 1280, 860)
	v.SetLocale("en")
	t.Cleanup(func() { v.SetLocale("") })
	for range 3 {
		v.Frame()
	}
	v.Click("Message")
	v.Type("/rev")
	for range 3 {
		v.Frame()
	}
	save("fix-inline-slash-above-composer", v)
	v.Key(0, ui.KeyEscape)
	v.Frame()
	a.openFindBar()
	a.findQuerySig.Set("review")
	for range 3 {
		v.Frame()
	}
	save("fix-find-highlight-bounded", v)
}

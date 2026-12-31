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
	"github.com/QinYangWang/brus/components"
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

func (p *countingModelProvider) Stream(context.Context, ai.Model, ai.TranscriptContext, ai.StreamOptions) *ai.AssistantEventStream {
	p.calls.Add(1)
	return ai.NewImmediateAssistantStream(ai.AssistantMessage{
		Role:       "assistant",
		Content:    []ai.ContentBlock{ai.TextBlock("model answer")},
		StopReason: ai.StopStop,
	}, nil)
}

func TestBangShellEndToEndEmbeddedAndRemote(t *testing.T) {
	for _, remote := range []bool{false, true} {
		t.Run(map[bool]string{false: "embedded", true: "remote"}[remote], func(t *testing.T) {
			ws := t.TempDir()
			model := &countingModelProvider{}
			r, err := durable.Open(durable.Config{
				Path:  filepath.Join(t.TempDir(), "brus.db"),
				Roots: map[string]string{"demo": ws},
				Tools: map[string]agent.Tool{"Bash": tools.Builtins(tools.Options{})["Bash"]},
				Models: map[string]durable.ModelEndpoint{
					"m1": {Model: ai.Model{ID: "m1", Name: "m1", API: ai.APIOpenAICompletions}, Stream: model.Stream},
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
					if e.Kind == "command" && strings.Contains(ai.MessageText(e.Message), "include-shell-ok") {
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
				if strings.Contains(ai.MessageText(e.Message), "exclude-shell-secret") {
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
	skills := []durable.DiscoveredSkill{{Name: "lint", Description: "Lint", Workspace: "demo"}}
	mcps := []durable.DiscoveredMCPTool{{Name: "mcp_echo", Description: "Echo via MCP"}}

	newApp := func() *app {
		return &app{
			lang: 1, chosen: true, host: "Local",
			preferencesState: preferencesState{path: filepath.Join(t.TempDir(), "preferences.json")},
			info:             durable.Info{Models: []string{"m1"}, Workspaces: []string{"demo"}},
			rt:               runtimeSettingsState{loaded: true, view: durable.SettingsView{Skills: skills, MCPTools: mcps}},
		}
	}

	t.Run("no toolbar quick actions button", func(t *testing.T) {
		a := newApp()
		v := ui.NewTester(a.view, 1150, 820)
		v.SetLocale("en")
		t.Cleanup(func() { v.SetLocale("") })
		v.Frame()
		for _, label := range []string{"Actions", a.tr("fileRefTrigger") + " extra"} {
			if _, ok := v.Find(label); ok {
				t.Fatalf("unexpected toolbar button %q", label)
			}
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

	t.Run("mcp slash insert then type", func(t *testing.T) {
		a := newApp()
		v := ui.NewTester(a.view, 1150, 820)
		v.SetLocale("en")
		t.Cleanup(func() { v.SetLocale("") })
		v.Frame()
		v.Click(a.tr("msgLabel"))
		v.Type("/mcp:echo")
		v.Frame()
		if !v.HasText("MCP") {
			t.Fatalf("MCP group missing from slash menu: %v", v.Texts())
		}
		v.Key(0, ui.KeyEnter)
		v.Frame()
		v.Type("hello")
		v.Frame()
		if got := a.inputSig.Peek(); got != "mcp_echo hello" {
			t.Fatalf("mcp insertion after typing = %q", got)
		}
	})

	t.Run("inline skill keeps trailing args without duplication", func(t *testing.T) {
		a := newApp()
		a.init()
		opts := a.promptOptions()
		a.input = "/sk extra"
		setSig(a.inputSig, "/sk extra")
		text, ok := opts.OnInlineInsert("sk:lint")
		if !ok || text != "@skill:lint extra" {
			t.Fatalf("OnInlineInsert full draft = %q ok=%v", text, ok)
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
		st := &components.ComposerActionsState{}
		opts := components.PromptOptions{
			Label: "Message", SendLabel: "Send", ActionsState: st,
			Actions:  []components.ComposerAction{{ID: "compact", Label: "Compact", Description: "Compact context"}},
			OnAction: func(string) {},
			Submit:   func(string) {},
		}
		v := ui.NewTester(func() {
			ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
				ui.Spacer()
				components.PromptInput(draft, opts)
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
			{ID: 1, RunID: "r1", Message: ai.NewUserMessage("Review parser changes")},
			{ID: 2, RunID: "r1", Message: assistantMsg("Reviewed parser changes and tests")},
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
}

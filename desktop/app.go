// Package desktop renders the same client in embedded and remote modes.
package desktop

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"github.com/QinYangWang/brus/ai"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/QinYangWang/brus/client"
	"github.com/QinYangWang/brus/components"
	"github.com/QinYangWang/brus/components/dogart"
	"github.com/QinYangWang/brus/components/layout"
	"github.com/QinYangWang/brus/durable"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

type Target struct {
	Name   string
	Client client.Client
}

type app struct {
	composerState
	promptState components.PromptState
	prov        providersUIState
	rt          runtimeSettingsState
	plugins     pluginsState
	preferencesState
	appearanceOptions
	botAvatarState
	squadState
	shortcuts                map[string][]string
	recording, shortcutError string
	conversationState
	draftStore     draftsState
	restoringDraft bool
	window         *mygo.Window
	files          []attachment
	images         []imageAttachment
	picking        bool
	fileRefCache   []string
	fileRefRoot    string
	fileRefAt      time.Time
	draftID        int
	navigation
	targets                    []Target
	theme, effort, mode, panel int
	lang                       int
	diff                       *editor.DiffState
	code                       *editor.State
	connection                 string
	liveToolOut                map[string]string

	c                      client.Client
	dispatch               func(func())
	ctx                    context.Context
	cancel                 context.CancelFunc
	info                   durable.Info
	sessions               []durable.Session
	snap                   durable.Snapshot
	listScroll             *ui.ScrollState
	sidebarScroll          *ui.ScrollState
	input, notice, host    string
	workspace, model       int
	busy                   bool
	summaryOpen            bool
	sideOpen               bool
	sideTabs               []string
	sideTab, sideQuery     string
	sideURL                string
	sideView               *editor.State
	sideSelectedFile       string
	sideDiffPath           string
	sideFileDiff           *editor.DiffState
	sideFileCode           *editor.State
	sideFileOrig           string
	sideFileProposed       string
	sideGit                *durable.GitStatus
	sideGitDiffs           map[string]durable.GitFileChange
	sideGitAutoKey         string
	sideGitScope           [2]string
	sideGitGeneration      int
	sideGitLoading         bool
	sideGitPending         bool
	sideGitBusy            bool
	sideGitErr             string
	sideGitNotice          string
	sideGitSeq             int
	sideTreeSeq            int
	sideDiffReqSeq         int
	sideFileReqSeq         int
	sideDiffLoading        bool
	sideDiffBinary         bool
	sideWorkspaceCollapsed map[string]bool
	sideReviewCollapsed    map[string]bool
	sideCommitMsgSig       *ui.Signal[string]
	sideTerms              map[string]*components.TerminalSession
	newTerminal            func(dir string) (*components.TerminalSession, error)
	promptFocus            bool
	machineMenu            components.MenuPickerState
	projectMenu            components.MenuPickerState
	epoch                  int
	collapsedProjects      map[string]bool
	pinnedProjects         []string
	sessionSort            int // 0: recent, 1: name
	sessionFilter          int // 0: all, 1: running, 2: waiting
	archivedSessions       []string
	pinnedSessions         []string
	createProjOpen         bool
	newProjName            string
	newProjPath            string
	newProjTarget          int
	newProjError           string
	newProjBusy            bool
	newProjPicking         bool
	removeProjOpen         bool
	removeProjName         string
	removeProjError        string
	removeProjBusy         bool
	renameOpen             bool
	renameSessionID        string
	renameTitle            string
	renameError            string
	renameBusy             bool
	questionInput          string
	questionSelected       map[string]bool
	questionTaskID         string

	// MyGo 1.0 retained-mode signals (lazily initialized by init()).
	rev                   *ui.Signal[int]
	inputSig              *ui.Signal[string]
	modeSig               *ui.Signal[int]
	effortSig             *ui.Signal[int]
	themeSig              *ui.Signal[int]
	langSig               *ui.Signal[int]
	panelSig              *ui.Signal[int]
	openSig               *ui.Signal[bool]
	querySig              *ui.Signal[string]
	projectFilterSig      *ui.Signal[string]
	shortcutFilterSig     *ui.Signal[string]
	sideQuerySig          *ui.Signal[string]
	sideWorkspaceQuerySig *ui.Signal[string]
	sideReviewQuerySig    *ui.Signal[string]
	partialSig            *ui.Signal[string]
	thinkingSig           *ui.Signal[string]
	thinkingActiveSig     *ui.Signal[bool]
	liveToolSigs          map[string]*ui.Signal[string]
	streamDoneSig         *ui.Signal[bool]
	hiddenSig             *ui.Signal[bool]
	createProjOpenSig     *ui.Signal[bool]
	newProjNameSig        *ui.Signal[string]
	newProjPathSig        *ui.Signal[string]
	removeProjOpenSig     *ui.Signal[bool]
	renameOpenSig         *ui.Signal[bool]
	renameTitleSig        *ui.Signal[string]
	questionInputSig      *ui.Signal[string]
	composerFocusSig      *ui.Signal[int]
	summaryTasksOpen      *ui.Signal[bool]
	summarySubagentsOpen  *ui.Signal[bool]
	subagentCapsuleOpen   *ui.Signal[bool]
	subagentClock         *ui.Signal[int64]
	signalsBound          bool

	turnsCache        []turnTrace
	turnsCacheRev     int
	turnsCachePartial string
	turnsCacheValid   bool
}

func (a *app) init() {
	if a.rev != nil {
		return
	}
	a.rev = ui.NewSignal(0)
	a.inputSig = ui.NewSignal(a.input)
	a.modeSig = ui.NewSignal(a.mode)
	a.effortSig = ui.NewSignal(a.effort)
	a.themeSig = ui.NewSignal(a.theme)
	a.langSig = ui.NewSignal(a.lang)
	a.panelSig = ui.NewSignal(a.panel)
	a.openSig = ui.NewSignal(a.open)
	a.querySig = ui.NewSignal(a.query)
	a.projectFilterSig = ui.NewSignal(a.projectFilter)
	a.shortcutFilterSig = ui.NewSignal(a.shortcutFilter)
	a.sideQuerySig = ui.NewSignal(a.sideQuery)
	a.partialSig = ui.NewSignal(a.snap.Partial)
	a.thinkingSig = ui.NewSignal(strings.TrimSpace(a.snap.PartialThinking))
	a.thinkingActiveSig = ui.NewSignal(strings.TrimSpace(a.snap.PartialThinking) != "")
	a.liveToolSigs = map[string]*ui.Signal[string]{}
	a.syncLiveToolSigs()
	a.streamDoneSig = ui.NewSignal(!liveSessionStatus(a.snap.Session.Status))
	a.hiddenSig = ui.NewSignal(a.hidden)
	a.createProjOpenSig = ui.NewSignal(a.createProjOpen)
	a.newProjNameSig = ui.NewSignal(a.newProjName)
	a.newProjPathSig = ui.NewSignal(a.newProjPath)
	a.removeProjOpenSig = ui.NewSignal(a.removeProjOpen)
	a.renameOpenSig = ui.NewSignal(a.renameOpen)
	a.renameTitleSig = ui.NewSignal(a.renameTitle)
	a.questionInputSig = ui.NewSignal(a.questionInput)
	a.composerFocusSig = ui.NewSignal(0)
	a.summaryTasksOpen = ui.NewSignal(true)
	a.summarySubagentsOpen = ui.NewSignal(true)
	a.subagentCapsuleOpen = ui.NewSignal(false)
	a.subagentClock = ui.NewSignal(time.Now().Unix())
	if a.listScroll == nil {
		a.listScroll = ui.NewScrollState()
	}
	if a.sidebarScroll == nil {
		a.sidebarScroll = ui.NewScrollState()
	}
	a.prov.init()
	a.initAvatar()
	a.initSquad()
}

func liveSessionStatus(status string) bool {
	return status == "running" || status == "children"
}

func setSig[T comparable](sig *ui.Signal[T], v T) {
	if sig != nil && sig.Peek() != v {
		sig.Set(v)
	}
}

func (a *app) bump() {
	a.init()
	a.rev.Set(a.rev.Peek() + 1)
}

// syncState pushes plain struct fields into their corresponding signals and
// bumps rev so retained-mode views reflect updates from goroutines or tests.
func (a *app) syncState() {
	a.init()
	setSig(a.inputSig, a.input)
	setSig(a.modeSig, a.mode)
	setSig(a.effortSig, a.effort)
	setSig(a.themeSig, a.theme)
	setSig(a.langSig, a.lang)
	setSig(a.panelSig, a.panel)
	setSig(a.openSig, a.open)
	setSig(a.querySig, a.query)
	setSig(a.projectFilterSig, a.projectFilter)
	setSig(a.shortcutFilterSig, a.shortcutFilter)
	setSig(a.sideQuerySig, a.sideQuery)
	// Invalidate turnsCache before updating any streaming signals so synchronous
	// reactive readers (e.g. ui.For partKeys) never observe stale entries.
	a.turnsCacheValid = false
	setSig(a.partialSig, a.snap.Partial)
	trimmedThinking := strings.TrimSpace(a.snap.PartialThinking)
	setSig(a.thinkingSig, trimmedThinking)
	setSig(a.thinkingActiveSig, trimmedThinking != "")
	a.syncLiveToolSigs()
	setSig(a.streamDoneSig, !liveSessionStatus(a.snap.Session.Status))
	setSig(a.hiddenSig, a.hidden)
	setSig(a.createProjOpenSig, a.createProjOpen)
	setSig(a.newProjNameSig, a.newProjName)
	setSig(a.newProjPathSig, a.newProjPath)
	setSig(a.removeProjOpenSig, a.removeProjOpen)
	setSig(a.renameOpenSig, a.renameOpen)
	setSig(a.renameTitleSig, a.renameTitle)
	setSig(a.questionInputSig, a.questionInput)
	a.prov.sync()
	setSig(a.avatarOpenSig, a.avatarOpen)
	a.syncSquad()
	a.turnsCacheValid = false
	a.rev.Set(a.rev.Peek() + 1)
}

func (a *app) liveToolSignal(callID string) *ui.Signal[string] {
	a.init()
	if a.liveToolSigs == nil {
		a.liveToolSigs = map[string]*ui.Signal[string]{}
	}
	if sig := a.liveToolSigs[callID]; sig != nil {
		return sig
	}
	sig := ui.NewSignal("")
	a.liveToolSigs[callID] = sig
	return sig
}

func (a *app) syncLiveToolSigs() {
	if a.liveToolSigs == nil {
		a.liveToolSigs = map[string]*ui.Signal[string]{}
	}
	active := map[string]string{}
	for _, task := range a.snap.Tasks {
		if task.Kind != "tool" || task.CallID == "" {
			continue
		}
		out := task.Output
		if out == "" && a.liveToolOut != nil {
			out = a.liveToolOut[task.ID]
		}
		if out != "" {
			active[task.CallID] = out
		}
	}
	for callID, sig := range a.liveToolSigs {
		setSig(sig, active[callID])
	}
	for callID, out := range active {
		if _, exists := a.liveToolSigs[callID]; !exists {
			a.liveToolSigs[callID] = ui.NewSignal(out)
		}
	}
}

func (a *app) hasTurnRun(runID string) bool {
	if runID == "" {
		return false
	}
	for i := len(a.snap.Entries) - 1; i >= 0; i-- {
		if a.snap.Entries[i].RunID == runID {
			return true
		}
	}
	return false
}

// bindSignals installs one-time Watchers so edits made directly by widgets
// stay mirrored into plain struct fields.
func (a *app) bindSignals() {
	a.init()
	if a.signalsBound {
		return
	}
	a.signalsBound = true
	ui.Watch(a.inputSig.Get, func(v, _ string) {
		a.input = v
		if !a.restoringDraft {
			a.rememberDraft(a.currentDraftLocation())
		}
	})
	ui.Watch(a.modeSig.Get, func(v, _ int) { a.mode = v })
	ui.Watch(a.effortSig.Get, func(v, prev int) {
		if v != prev && a.effort != v {
			a.effort = v
			a.savePreferences()
		}
	})
	ui.Watch(a.themeSig.Get, func(v, _ int) { a.theme = v })
	ui.Watch(a.panelSig.Get, func(v, _ int) { a.panel = v })
	ui.Watch(a.langSig.Get, func(v, prev int) {
		if v != prev && a.lang != v {
			a.setLanguage(v)
		}
	})
	ui.Watch(a.openSig.Get, func(v, _ bool) { a.open = v })
	ui.Watch(a.querySig.Get, func(v, _ string) { a.query = v })
	ui.Watch(a.projectFilterSig.Get, func(v, _ string) { a.projectFilter = v })
	ui.Watch(a.shortcutFilterSig.Get, func(v, _ string) { a.shortcutFilter = v })
	ui.Watch(a.sideQuerySig.Get, func(v, _ string) { a.sideQuery = v })
	ui.Watch(a.hiddenSig.Get, func(v, _ bool) { a.hidden = v })
	ui.Watch(a.createProjOpenSig.Get, func(v, _ bool) { a.createProjOpen = v })
	ui.Watch(a.newProjNameSig.Get, func(v, _ string) { a.newProjName = v })
	ui.Watch(a.newProjPathSig.Get, func(v, _ string) { a.newProjPath = v })
	ui.Watch(a.removeProjOpenSig.Get, func(v, _ bool) { a.removeProjOpen = v })
	ui.Watch(a.renameOpenSig.Get, func(v, _ bool) { a.renameOpen = v })
	ui.Watch(a.renameTitleSig.Get, func(v, _ string) { a.renameTitle = v })
	ui.Watch(a.questionInputSig.Get, func(v, _ string) { a.questionInput = v })
	a.prov.bind()
	ui.Watch(a.avatarOpenSig.Get, func(v, _ bool) { a.avatarOpen = v })
	a.bindSquad()
}

func Run(c client.Client, host string) error {
	return RunTargets([]Target{{host, c}})
}

func RunTargets(targets []Target) error {
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	a := &app{ctx: ctx, c: targets[0].Client, host: targets[0].Name, targets: targets}
	a.restorePreferences()
	a.restoreDrafts()
	a.init()
	if text := a.persistedDraftText(a.location()); text != "" && a.input == "" {
		a.input = text
		setSig(a.inputSig, text)
	}
	mygo.App.SetName("Brus")
	mygo.App.SetLanguages(supportedLocales...)
	if a.lang > 0 && a.lang < len(preferenceLanguages) {
		mygo.App.SetLocale(preferenceLanguages[a.lang])
	}
	mygo.App.WhenReady(func() {
		icon := dogart.AppIconPNG()
		if len(icon) > 0 {
			_ = mygo.App.Dock.SetIcon(icon)
		}
		win := mygo.NewWindow(windowOptions(a.view))
		if len(icon) > 0 {
			_ = win.SetIcon(icon)
		}
		a.window = win
		win.OnClosed(func() {
			a.flushDrafts()
			a.closeAllTerminals()
		})
		a.syncWindowButtonTheme(win)
		a.dispatch = func(fn func()) {
			win.Update(func() {
				fn()
				a.syncState()
			})
		}
		if a.c != nil {
			a.load("", "", nil)
		}
	})
	return mygo.App.Run()
}

func (a *app) modelError(s string) string {
	if strings.Contains(s, "model HTTP 429") {
		return a.tr("err429")
	}
	if strings.Contains(s, "model HTTP 401") {
		return a.tr("err401")
	}
	return s
}

func modelError(s string) string {
	if strings.Contains(s, "model HTTP 429") {
		return translate(localeZhHans, "err429")
	}
	if strings.Contains(s, "model HTTP 401") {
		return translate(localeZhHans, "err401")
	}
	return s
}

// Each selection owns exactly one watch. Ignore callbacks queued for an older selection.
func (a *app) load(id, prompt string, action func(context.Context) error) {
	a.loadRequest(id, prompt, action, false)
}

func (a *app) loadRequest(id, prompt string, action func(context.Context) error, steer bool) {
	var sessionAction func(context.Context, *string) error
	if action != nil {
		sessionAction = func(ctx context.Context, _ *string) error { return action(ctx) }
	}
	a.loadRequestSession(id, prompt, sessionAction, steer)
}

func (a *app) loadRequestSession(id, prompt string, action func(context.Context, *string) error, steer bool) {
	if a.busy {
		return
	}
	a.init()
	var imgs []ai.ImageContent
	if prompt != "" {
		for _, im := range a.images {
			imgs = append(imgs, ai.ImageContent{Type: "image", MimeType: http.DetectContentType(im.data), Data: base64.StdEncoding.EncodeToString(im.data)})
		}
	}
	hasPrompt := prompt != ""
	skill := ""
	if hasPrompt {
		skill, prompt = extractSkill(prompt)
	}
	a.busy = true
	a.notice = ""
	a.liveToolOut = nil
	a.epoch++
	epoch := a.epoch
	if a.cancel != nil {
		a.cancel()
	}
	baseCtx := a.ctx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	ctx, cancel := context.WithCancel(baseCtx)
	a.cancel = cancel
	var spec durable.Session
	var profile durable.SubmissionProfile
	if hasPrompt && !steer {
		profile = a.submissionProfile()
	}
	if hasPrompt && id == "" {
		title := prompt
		if len(a.files) > 0 {
			title = a.input
			if title == "" {
				title = a.files[0].name
			}
		}
		if title == "" && len(a.images) > 0 {
			title = a.images[0].name
		}
		spec = durable.Session{Mode: profile.Mode, Effort: profile.Effort, Workspace: a.info.Workspaces[a.workspace], Model: profile.Model, Title: string([]rune(title)[:min(25, len([]rune(title)))])}
	}
	a.syncState()
	backend := a.c
	go func() {
		update := func(fn func()) {
			if ctx.Err() == nil {
				a.dispatch(func() {
					if epoch == a.epoch {
						fn()
						a.syncState()
					}
				})
			}
		}
		streamUpdate := func(fn func() bool) {
			if ctx.Err() == nil {
				a.dispatch(func() {
					if epoch == a.epoch {
						if fn() {
							a.syncState()
						}
					}
				})
			}
		}
		if remote, ok := backend.(client.Remote); ok {
			remote.Status = func(status string) { update(func() { a.connection = status }) }
			backend = remote
		}
		fail := func(e error) {
			update(func() { a.notice = e.Error(); a.busy = false; a.connection = "Connection error" })
		}
		if action != nil {
			if e := action(ctx, &id); e != nil {
				fail(e)
				return
			}
		}
		if hasPrompt {
			var e error
			if id == "" {
				id, e = backend.Create(ctx, spec)
				if e != nil {
					fail(e)
					return
				}
			}
			sub := durable.Submission{Key: rand.Text(), Prompt: prompt, Steer: steer, Images: imgs, Skill: skill}
			if !steer {
				sub.Profile = &profile
			}
			_, e = backend.Schedule(ctx, id, sub)
			if e != nil {
				fail(e)
				return
			}
			update(a.clearDraft)
		}
		info, e := backend.Info(ctx)
		if e != nil {
			fail(e)
			return
		}
		freshDraftRestored := false
		refresh := func() (int64, error) {
			var snap durable.Snapshot
			var e error
			if id != "" {
				snap, e = backend.Snapshot(ctx, id, 0)
				if e != nil {
					return 0, e
				}
			}
			sessions, e := backend.List(ctx)
			if e != nil {
				return 0, e
			}
			seq := snap.Sequence
			openChange := snap.Approval != "" && snap.Change != nil && snap.Approval == snap.Change.Task
			update(func() {
				prevChangeTask := ""
				if a.snap.Change != nil {
					prevChangeTask = a.snap.Change.Task
				}
				if a.snap.Session.ID != id {
					a.listScroll = ui.NewScrollState()
					a.conversationState = conversationState{}
					a.liveToolSigs = map[string]*ui.Signal[string]{}
				}
				a.info = info
				a.sessions = sessions
				if snap.Change == nil {
					a.diff = nil
					a.code = nil
					a.panel = 0
				} else if a.snap.Change == nil || a.snap.Change.Task != snap.Change.Task {
					a.diff = &editor.DiffState{Old: editor.NewBuffer(snap.Change.Original), New: editor.NewBuffer(snap.Change.Proposed), Layout: editor.DiffUnified}
					a.code = &editor.State{Buffer: a.diff.New, ReadOnly: true}
					a.panel = 0
				}
				a.snap = snap
				a.liveToolOut = nil
				a.connection = "Connected"
				a.busy = false
				if openChange && (prevChangeTask != snap.Change.Task || canonicalSideTab(a.sideTab) != "review") {
					a.sideOpen = true
					a.summaryOpen = false
					a.sideDiffPath = ""
					a.sideFileDiff = nil
					a.sideFileCode = nil
					a.sideDiffBinary = false
					a.sideDiffLoading = false
					a.sideDiffReqSeq++
					a.setSideTab("review")
				}
				if a.workspace >= len(info.Workspaces) {
					a.workspace = 0
				}
				if snap.Session.Workspace != "" {
					if wi := slices.Index(info.Workspaces, snap.Session.Workspace); wi >= 0 {
						a.workspace = wi
					}
				}
				if !freshDraftRestored && id == "" && snap.Session.ID == "" {
					freshDraftRestored = true
					if a.input == "" && (a.inputSig == nil || a.inputSig.Peek() == "") {
						if text := a.persistedDraftText(navLocation{fresh: true, workspace: a.draftWorkspace()}); text != "" {
							a.input = text
							setSig(a.inputSig, text)
						}
					}
				}
				if a.model >= len(info.Models) {
					a.model = 0
				}
				if id != "" {
					if mi := slices.Index(info.Models, snap.Session.Model); mi >= 0 {
						a.model = mi
					}
					switch snap.Session.Effort {
					case "low":
						a.effort = 1
					case "medium":
						a.effort = 2
					case "high":
						a.effort = 3
					default:
						a.effort = 0
					}
					a.mode = modeIndexFromName(snap.Session.Mode)
				} else {
					a.mode = modeTrust
				}
			})
			return seq, nil
		}
		seq, e := refresh()
		if e != nil {
			fail(e)
			return
		}
		if id == "" {
			return
		}
		e = backend.Watch(ctx, id, seq, func(v durable.Event) error {
			if v.Sequence <= seq {
				return nil
			}
			switch v.Type {
			case "message.delta":
				streamUpdate(func() bool {
					a.snap.Partial += v.Data
					a.turnsCacheValid = false
					setSig(a.partialSig, a.snap.Partial)
					return false
				})
			case "thinking.delta":
				streamUpdate(func() bool {
					a.snap.PartialThinking = appendTailUTF8(a.snap.PartialThinking, v.Data, 32768)
					trimmed := strings.TrimSpace(a.snap.PartialThinking)
					a.turnsCacheValid = false
					setSig(a.thinkingSig, trimmed)
					setSig(a.thinkingActiveSig, trimmed != "")
					return false
				})
			case "thinking.completed":
				// Keep PartialThinking until message.completed refreshes persisted Reasoning.
			case "tool.output":
				streamUpdate(func() bool {
					for i := range a.snap.Tasks {
						if a.snap.Tasks[i].ID == v.Task {
							out := appendTailUTF8(a.snap.Tasks[i].Output, v.Data, 16384)
							a.snap.Tasks[i].Output = out
							if a.snap.Tasks[i].CallID != "" {
								setSig(a.liveToolSignal(a.snap.Tasks[i].CallID), out)
							}
							return !a.hasTurnRun(a.snap.Session.Run)
						}
					}
					if v.Task != "" {
						if a.liveToolOut == nil {
							a.liveToolOut = map[string]string{}
						}
						a.liveToolOut[v.Task] = appendTailUTF8(a.liveToolOut[v.Task], v.Data, 16384)
					}
					return true
				})
			case "submission.queue_updated", "submission.steered", "submission.queued", "child.started", "child.updated", "child.completed", "process.started", "process.completed", "process.stopped", "process.timed_out", "process.failed", "process.interrupted", "message.started", "message.completed", "run.started", "run.completed", "run.cancelled", "run.failed", "tool.completed", "tool.failed", "approval.requested", "tool.unknown", "approval.resolved", "session.renamed", "session.profile", "question.asked", "question.answered", "worktree.created":
				var err error
				seq, err = refresh()
				if err != nil {
					return err
				}
				switch v.Type {
				case "tool.completed", "approval.resolved", "run.completed", "run.cancelled", "run.failed", "worktree.created", "child.completed", "process.completed", "process.stopped", "process.timed_out", "process.failed", "process.interrupted":
					update(a.invalidateWorkspaceGit)
				}
			}
			if v.Kind() == durable.RunFailed {
				update(func() { a.notice = a.modelError(v.Data) })
			}
			return nil
		})
		if e != nil {
			fail(e)
		}
	}()
}

func (a *app) chat() { a.conversation() }

// Fetch older entries only on demand. Discard a page if a new run arrived.
func (a *app) earlier() {
	id, seq, before := a.snap.Session.ID, a.snap.Sequence, a.snap.Entries[0].ID
	epoch := a.epoch
	a.busy = true
	a.bump()
	go func() {
		page, err := a.c.Snapshot(a.ctx, id, before)
		a.dispatch(func() {
			if epoch != a.epoch {
				return
			}
			a.busy = false
			if err != nil {
				a.notice = err.Error()
				a.bump()
				return
			}
			if seq != a.snap.Sequence {
				a.bump()
				return
			}
			if len(page.Entries) == 0 {
				a.notice = a.tr("reachedStart")
				a.bump()
				return
			}
			a.snap.Entries = append(page.Entries, a.snap.Entries...)
			if a.listScroll != nil {
				a.listScroll.ScrollTo(0, 0)
			}
			a.bump()
		})
	}()
}

func (a *app) roleName(role string) string {
	switch role {
	case "assistant":
		return "Brus"
	case "user":
		return a.tr("roleUser")
	case "tool":
		return a.tr("roleTool")
	default:
		return role
	}
}

func roleName(role string) string {
	switch role {
	case "assistant":
		return "Brus"
	case "user":
		return translate(localeZhHans, "roleUser")
	case "tool":
		return translate(localeZhHans, "roleTool")
	default:
		return role
	}
}

func windowOptions(view func()) mygo.WindowOptions {
	return mygo.WindowOptions{
		Title: "Brus", Width: 1240, Height: 820, MinWidth: 820, MinHeight: 620,
		BackgroundColor: "light-dark(#ffffff, #121212)",
		TitleBarStyle:   mygo.TitleBarHidden, TitleBarHeight: layout.ToolbarHeight,
		// macOS derives the bar height from the native 14-point buttons and their inset.
		TrafficLightPosition: &mygo.Point{X: 12, Y: (layout.ToolbarHeight - 14) / 2},
		Content:              ui.View(view),
	}
}

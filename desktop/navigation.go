package desktop

import (
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/QinYangWang/brus/components"
	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/display"
	"github.com/QinYangWang/brus/components/dogart"
	"github.com/QinYangWang/brus/components/layout"
	"github.com/QinYangWang/brus/components/lucide"
	"github.com/QinYangWang/brus/components/nav"
	"github.com/QinYangWang/brus/components/overlay"
	"github.com/QinYangWang/brus/durable"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var modifier = "⌘"

func init() {
	if runtime.GOOS != "darwin" {
		modifier = "Ctrl+"
	}
}

type navigation struct {
	hidden, chosen, open, focus                                 bool
	page, forward, dialog, query, shortcutFilter, projectFilter string
	added                                                       []string
	sessionProject                                              string
	history, future                                             []navEntry
	observed                                                    navLocation
	tracking                                                    bool
	drafts                                                      map[navLocation]draftState
}

type navLocation struct {
	page, session string
	workspace     string
	fresh         bool
}

type draftState struct {
	input  string
	files  []attachment
	images []imageAttachment
}

type navEntry struct {
	location navLocation
	draft    draftState
}

func (a *app) show(name string) {
	a.dialog, a.query, a.open, a.focus = name, "", true, true
	a.syncState()
}

func (a *app) settings(page string) {
	if page == "" {
		a.returnToConversation()
		a.syncState()
		return
	}
	a.syncNavigation()
	a.navigate(navLocation{page: page}, false)
	a.hidden = false
	a.shortcutFilter = ""
	a.syncState()
}

func (a *app) newChat() {
	if a.busy {
		return
	}
	if len(a.info.Workspaces) == 0 {
		a.page = ""
		a.openCreateProjectDialog()
		return
	}
	a.syncNavigation()
	target := navLocation{fresh: true, workspace: a.draftWorkspace()}
	current := a.location()
	if current != target {
		a.rememberDraft(current)
		a.history = append(a.history, navEntry{location: current, draft: a.draftFor(current)})
		a.future = nil
	}
	if a.drafts != nil {
		delete(a.drafts, target)
	}
	a.draftStore.set(a.draftKey(target), "")
	a.applyLocation(target, draftState{})
	a.syncState()
}

func (a *app) switchTarget(target Target) {
	if a.host == target.Name || a.busy {
		return
	}
	a.machineMenu.Close()
	a.projectMenu.Close()
	a.flushDrafts()
	a.c, a.host = target.Client, target.Name
	a.connection = "Connecting…"
	a.panel, a.model, a.workspace, a.mode = 0, 0, 0, modeTrust
	a.diff, a.code = nil, nil
	a.sideGit, a.sideGitDiffs = nil, nil
	a.sideGitAutoKey, a.sideGitLoading, a.sideGitPending = "", false, false
	a.sideDiffPath, a.sideFileDiff, a.sideFileCode = "", nil, nil
	a.sideDiffLoading, a.sideDiffBinary = false, false
	a.sideGitSeq++
	a.sideTreeSeq++
	a.sideDiffReqSeq++
	a.sideFileReqSeq++
	a.snap, a.info = durable.Snapshot{}, durable.Info{}
	a.sessions, a.added = nil, nil
	a.rt = runtimeSettingsState{}
	a.applyDraftFields(draftState{})
	a.projectFilter = ""
	a.sessionProject = ""
	a.chosen = false
	if a.sidebarScroll != nil {
		a.sidebarScroll.ScrollTo(0, 0)
	}
	a.resetNavigation()
	draft := a.draftFor(a.location())
	a.applyDraftFields(draft)
	a.storeDraft(a.location(), draft)
	a.syncState()
	if a.c != nil {
		a.load("", "", nil)
	}
}

func (a *app) resetNavigation() {
	a.history, a.future = nil, nil
	a.observed = navLocation{}
	a.tracking = false
	a.drafts = nil
	a.forward = ""
}

func (a *app) location() navLocation {
	if a.page != "" {
		return navLocation{page: a.page}
	}
	if a.snap.Session.ID != "" {
		return navLocation{session: a.snap.Session.ID}
	}
	return navLocation{fresh: a.chosen, workspace: a.draftWorkspace()}
}

func (a *app) normalizeDraftLocation(location navLocation) navLocation {
	if location.page == "" && location.session == "" && location.workspace == "" {
		location.workspace = a.draftWorkspace()
	}
	return location
}

func (a *app) snapshotDraft() draftState {
	return draftState{input: a.input, files: slices.Clone(a.files), images: slices.Clone(a.images)}
}

func (a *app) rememberDraft(location navLocation) {
	if location.page != "" {
		return
	}
	location = a.normalizeDraftLocation(location)
	a.storeDraft(location, a.snapshotDraft())
}

func (a *app) draftFor(location navLocation) draftState {
	if location.page != "" {
		return draftState{}
	}
	location = a.normalizeDraftLocation(location)
	if draft, ok := a.drafts[location]; ok {
		return draftState{input: draft.input, files: slices.Clone(draft.files), images: slices.Clone(draft.images)}
	}
	if text := a.persistedDraftText(location); text != "" {
		return draftState{input: text}
	}
	if a.location() == location {
		return a.snapshotDraft()
	}
	return draftState{}
}

func (a *app) applyLocation(target navLocation, draft draftState) {
	target = a.normalizeDraftLocation(target)
	a.page = target.page
	a.observed = target
	a.tracking = true
	if target.page == "" {
		a.applyDraftFields(draft)
		a.storeDraft(target, draft)
		if target.session != "" {
			a.chosen = true
			for _, sess := range a.sessions {
				if sess.ID == target.session {
					if sess.Workspace != "" {
						if wi := slices.Index(a.info.Workspaces, sess.Workspace); wi >= 0 {
							a.workspace = wi
						}
					}
					if mi := slices.Index(a.info.Models, sess.Model); mi >= 0 {
						a.model = mi
					}
					a.effort = effortIndexFromName(sess.Effort)
					a.mode = modeIndexFromName(sess.Mode)
					break
				}
			}
			if a.snap.Session.ID != target.session {
				if a.c != nil && !a.busy {
					a.load(target.session, "", nil)
				} else {
					a.setSession(target.session)
				}
			}
		} else {
			a.chosen = target.fresh
			a.mode = modeTrust
			if target.workspace != "" {
				if wi := slices.Index(a.info.Workspaces, target.workspace); wi >= 0 {
					a.workspace = wi
				}
			}
			if a.snap.Session.ID != "" {
				a.snap = durable.Snapshot{}
				if a.c != nil && !a.busy {
					a.load("", "", nil)
				}
			}
		}
	}
	a.observed = target
	a.tracking = true
}

func (a *app) setSession(id string) {
	for _, session := range a.sessions {
		if session.ID == id {
			a.snap = durable.Snapshot{Session: session}
			return
		}
	}
	a.snap = durable.Snapshot{Session: durable.Session{ID: id}}
}

func (a *app) navigate(target navLocation, keepFuture bool) {
	a.syncNavigation()
	current := a.location()
	if current == target {
		return
	}
	a.rememberDraft(current)
	if !keepFuture {
		a.future = nil
	}
	a.history = append(a.history, navEntry{location: current, draft: a.draftFor(current)})
	a.applyLocation(target, a.draftFor(target))
}

func (a *app) syncNavigation() {
	if a.busy {
		return
	}
	location := a.location()
	if !a.tracking {
		a.observed, a.tracking = location, true
		a.rememberDraft(location)
		return
	}
	if location == a.observed {
		a.rememberDraft(location)
		return
	}
	old := a.observed
	a.observed = location
	created := old.page == "" && old.fresh && old.session == "" && location.page == "" && location.session != ""
	if !created {
		a.history = append(a.history, navEntry{location: old, draft: a.draftFor(old)})
		a.future = nil
	}
	if location.page == "" {
		a.applyDraft(location, a.draftFor(location))
	}
}

func (a *app) applyDraft(location navLocation, draft draftState) {
	a.applyDraftFields(draft)
	a.storeDraft(location, draft)
}

func (a *app) canGoBack() bool {
	return len(a.history) > 0 || a.page != ""
}

func (a *app) canGoForward() bool {
	return len(a.future) > 0
}

func (a *app) goBack() {
	a.syncNavigation()
	current := a.location()
	a.rememberDraft(current)
	if len(a.history) == 0 {
		if a.page != "" {
			a.returnToConversation()
			a.syncState()
		}
		return
	}
	index := len(a.history) - 1
	previous := a.history[index]
	a.history = a.history[:index]
	a.future = append(a.future, navEntry{location: current, draft: a.draftFor(current)})
	a.applyLocation(previous.location, a.draftFor(previous.location))
	a.syncState()
}

func (a *app) goForward() {
	a.syncNavigation()
	if len(a.future) == 0 {
		return
	}
	current := a.location()
	a.rememberDraft(current)
	index := len(a.future) - 1
	next := a.future[index]
	a.future = a.future[:index]
	a.history = append(a.history, navEntry{location: current, draft: a.draftFor(current)})
	a.applyLocation(next.location, a.draftFor(next.location))
	a.syncState()
}

func (a *app) returnToConversation() {
	a.syncNavigation()
	if a.page == "" {
		return
	}
	current := a.location()
	for len(a.history) > 0 {
		index := len(a.history) - 1
		entry := a.history[index]
		a.history = a.history[:index]
		if entry.location.page == "" {
			a.future = []navEntry{{location: current}}
			a.applyLocation(entry.location, a.draftFor(entry.location))
			return
		}
	}
	a.page = ""
	a.chosen = a.chosen || a.snap.Session.ID != ""
	a.future = []navEntry{{location: current}}
	a.observed = a.location()
	a.tracking = true
}

func (a *app) openSession(id string) {
	if id == "" || a.busy {
		return
	}
	if a.subagentCapsuleOpen != nil {
		a.subagentCapsuleOpen.Set(false)
	}
	a.syncNavigation()
	current := a.location()
	target := navLocation{session: id}
	if current == target {
		return
	}
	a.rememberDraft(current)
	a.history = append(a.history, navEntry{location: current, draft: a.draftFor(current)})
	a.future = nil
	a.applyLocation(target, a.draftFor(target))
	a.syncState()
}

func (a *app) view() {
	c := ui.Current()
	a.init()
	a.bindSignals()
	a.syncNavigation()

	type appearanceKey struct {
		theme int
		font  string
	}
	ui.Watch(func() appearanceKey {
		a.rev.Get()
		return appearanceKey{theme: a.themeSig.Get(), font: a.Font}
	}, func(_, _ appearanceKey) {
		a.applyAppearance()
		a.syncWindowButtonTheme(a.window)
	})

	size := c.Size()

	sidebarWidth := func() float32 { return min(float32(260), size.Get().Width*0.27) }
	showSidebar := func() bool { return !a.hiddenSig.Get() }

	a.handleShortcuts()

	layout.SidebarShell(sidebarWidth, showSidebar, func() {
		brusLogoMark(22)
		ui.Spacer()
		ui.DynamicOn(func() struct {
			page     string
			searchOn bool
			busy     bool
			lang     int
		} {
			a.rev.Get()
			return struct {
				page     string
				searchOn bool
				busy     bool
				lang     int
			}{a.page, a.openSig.Get() && canonicalDialog(a.dialog) == "search", a.busy, a.langSig.Get()}
		}, func(_ struct {
			page     string
			searchOn bool
			busy     bool
			lang     int
		}) {
			if a.page == "" {
				action.IconButton(lucide.Search, a.tr("search"), action.ButtonProps{Variant: action.Transparent, Size: action.SizeMD, Selected: a.openSig.Get() && canonicalDialog(a.dialog) == "search"}).Style(style.Width(28), style.Height(28), style.Padding(0)).OnClick(func() {
					a.show("search")
				})
				action.IconButton(lucide.Compose, a.tr("newChat"), action.ButtonProps{Variant: action.Transparent, Size: action.SizeMD, Tooltip: a.tr("newChat")}).Style(style.Width(28), style.Height(28), style.Padding(0)).Disabled(a.busy).OnClick(a.newChat)
			}
			action.IconButton(lucide.Side, a.tr("collapseSidebar"), action.ButtonProps{Variant: action.Transparent, Size: action.SizeMD}).Style(style.Width(28), style.Height(28), style.Padding(0)).OnClick(func() {
				a.hidden = true
				setSig(a.hiddenSig, true)
				a.bump()
			})
		})
	}, func() {
		ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Padding(8, 7, 0)).Children(func() {
			ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Gap(2)).Children(func() {
				ui.Show(func() bool {
					a.rev.Get()
					return a.page == ""
				}, a.sessionNav, a.settingsNav)
			})
		})
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Padding(6, 8)).Children(func() {
			ui.DynamicOn(func() struct {
				page string
				lang int
			} {
				a.rev.Get()
				return struct {
					page string
					lang int
				}{a.page, a.langSig.Get()}
			}, func(_ struct {
				page string
				lang int
			}) {
				layout.NavItem(layout.Item{Icon: lucide.Gear, Label: a.tr("settings"), Selected: false}, func() {
					if a.page == "" {
						a.settings("general")
					} else {
						a.settings("")
					}
				})
			})
		})
	}, func() {
		ui.Show(func() bool { return !showSidebar() }, func() {
			ui.DynamicOn(func() int { return a.langSig.Get() }, func(int) {
				action.IconButton(lucide.Side, a.tr("expandSidebar"), action.ButtonProps{Variant: action.Transparent, Size: action.SizeMD}).Style(style.Width(28), style.Height(28), style.Padding(0)).OnClick(func() {
					a.hidden = false
					setSig(a.hiddenSig, false)
					a.bump()
				})
			})
		})
		ui.Show(func() bool {
			a.rev.Get()
			return a.page == "" && (a.chosen || a.snap.Session.ID != "")
		}, func() {
			title := func() string {
				a.rev.Get()
				return a.conversationTitle()
			}
			nav.TabTitle(title, nil)
		})
		ui.Spacer()
		ui.DynamicOn(func() struct {
			page    string
			summary bool
			side    bool
			lang    int
		} {
			a.rev.Get()
			return struct {
				page    string
				summary bool
				side    bool
				lang    int
			}{a.page, a.summaryOpen, a.sideOpen, a.langSig.Get()}
		}, func(_ struct {
			page    string
			summary bool
			side    bool
			lang    int
		}) {
			if a.page != "" {
				action.IconButton(lucide.Close, a.tr("closeSettings")).OnClick(func() { a.settings("") })
				return
			}
			if !a.summaryOpen {
				action.IconButton(lucide.Summary, a.tr("summary"), action.ButtonProps{Variant: action.Transparent, Size: action.SizeMD}).Style(style.Width(28), style.Height(28), style.Padding(0)).OnClick(func() {
					a.toggleSummary()
					a.bump()
				})
			}
			if !a.summaryOpen && !a.sideOpen {
				action.IconButton(lucide.Details, a.tr("rightSidebar"), action.ButtonProps{Variant: action.Transparent, Size: action.SizeMD}).Style(style.Width(28), style.Height(28), style.Padding(0)).OnClick(func() {
					a.toggleSide()
					a.bump()
				})
			}
		})
	}, func() {
		layout.ContentPanel().Children(func() {
			pageKind := ui.NewMemo(func() int {
				a.rev.Get()
				if a.page != "" {
					return 1
				}
				if !a.chosen && a.snap.Session.ID == "" && len(a.info.Workspaces) == 0 {
					return 2
				}
				return 0
			})
			ui.DynamicOn(pageKind.Get, func(kind int) {
				switch kind {
				case 1:
					a.preferences()
				case 2:
					ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Padding(0, 0, 38, 0)).Children(func() {
						ui.Dynamic(func() {
							a.rev.Get()
							a.empty(true)
						})
					})
				default:
					a.chat()
				}
			})
			ui.Show(func() bool {
				a.rev.Get()
				return a.notice != "" && (a.page != "" || (!a.chosen && a.snap.Session.ID == ""))
			}, func() {
				display.Text(func() string {
					a.rev.Get()
					return a.notice
				}).Selectable().Style(style.TextColor(style.Palette.Danger), style.Padding(12))
			})
		})
	}, func() {
		rightKind := ui.NewMemo(func() int {
			a.rev.Get()
			if a.page != "" {
				return 0
			}
			if a.summaryOpen {
				return 1
			}
			if a.sideOpen {
				return 2
			}
			return 0
		})
		ui.DynamicOn(rightKind.Get, func(kind int) {
			switch kind {
			case 1:
				a.summaryPanel()
			case 2:
				a.sidePanel(func() float32 { return min(float32(920), max(float32(620), size.Get().Width*0.5)) })
			}
		})
	}, func() bool {
		a.rev.Get()
		return a.page == "" && (a.summaryOpen || a.sideOpen)
	})
	a.palette()
	a.createProjectDialog()
	a.removeProjectDialog()
	a.renameSessionDialog()
	a.squadDialog()
	a.botAvatarDialog()
}

func (a *app) hostName(host string) string {
	switch host {
	case "Local":
		return a.tr("hostLocal")
	case "Remote":
		return a.tr("hostRemote")
	}
	return host
}

func hostName(host string) string {
	switch host {
	case "Local":
		return translate(localeZhHans, "hostLocal")
	case "Remote":
		return translate(localeZhHans, "hostRemote")
	}
	return host
}

func (a *app) conversationTitle() string {
	title := a.snap.Session.Title
	if title == "" {
		title = a.snap.Session.Workspace
	}
	if title == "" {
		title = a.tr("newConversation")
	}
	if a.snap.Session.Parent != "" {
		return firstNonEmpty(cleanChildSessionTitle(title), title)
	}
	return title
}

func (a *app) sessionNav() {
	a.init()
	layout.ScrollArea().TrackScroll(a.sidebarScroll).Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.Gap(12), style.Padding(2, 0, 16, 0)).Children(func() {
			// Structural keys only change when rows are added/removed/reordered or
			// language changes; streaming deltas bumping a.rev never remount rows.
			squadKey := ui.NewMemo(func() string {
				a.rev.Get()
				parts := []string{strconv.Itoa(a.langSig.Get()), a.tr("squad"), a.tr("newSquadMember"), a.activeSquadID}
				if len(a.squad) == 0 {
					parts = append(parts, "empty")
				}
				for _, member := range a.squad {
					parts = append(parts, member.ID, member.Name)
				}
				return strings.Join(parts, "\x1f")
			})
			ui.DynamicOn(squadKey.Get, func(string) {
				ui.Column().Style(style.Width(style.Fill), style.Gap(2)).Children(func() {
					components.SidebarSectionHeader(a.tr("squad"), func() {
						action.IconButton(lucide.Plus, a.tr("newSquadMember"), action.ButtonProps{
							Variant: action.Transparent,
							Size:    action.SizeIconSM,
							Tooltip: a.tr("newSquadMember"),
						}).Disabled(func() bool { a.rev.Get(); return a.busy }).OnClick(a.openNewSquadDialog)
						action.IconButton(lucide.MoreHorizontal, a.tr("squadOptions"), action.ButtonProps{
							Variant: action.Transparent,
							Size:    action.SizeIconSM,
							Tooltip: a.tr("squadOptions"),
						}).Menu(func(m *ui.Menu) {
							overlay.StyleMenu(m)
							m.Item(a.tr("newSquadMember")).OnClick(a.openNewSquadDialog)
						})
					})
					if len(a.squad) == 0 {
						components.SquadRow(components.SquadRowProps{
							Avatar:   dogart.DefaultAvatar(),
							Title:    a.tr("newSquadMember"),
							Subtitle: a.tr("newSquadMemberSub"),
							Disabled: a.busy,
							OnClick:  a.openNewSquadDialog,
						}).Key("squad:new")
					} else {
						for _, member := range a.squad {
							member := member
							components.SquadRow(components.SquadRowProps{
								Avatar:   member.Avatar,
								Title:    member.Name,
								Subtitle: a.squadMemberSubtitle(member),
								Selected: a.activeSquadID == member.ID,
								Disabled: a.busy,
								OnClick:  func() { a.activateSquadMember(member) },
								HoverTrailing: func() {
									action.IconButton(lucide.MoreVertical, a.tr("moreActions")+" "+member.Name, action.ButtonProps{
										Variant: action.Transparent,
										Size:    action.SizeIconSM,
										Tooltip: a.tr("moreActions"),
									}).Menu(func(m *ui.Menu) { a.buildSquadMenu(m, member) })
								},
							}).Key("squad:" + member.ID)
						}
					}
				})
			})

			projKey := ui.NewMemo(func() string {
				a.rev.Get()
				parts := []string{strconv.Itoa(a.langSig.Get())}
				if a.allProjectsCollapsed() {
					parts = append(parts, "collapsedAll")
				}
				groups := a.projectGroups()
				for _, proj := range groups {
					parts = append(parts, "p", proj)
					if a.collapsedProjects[proj] {
						parts = append(parts, "c")
						continue
					}
					for _, item := range a.sessionsForProject(proj) {
						parts = append(parts, item.ID)
					}
				}
				return strings.Join(parts, "\x1f")
			})
			ui.DynamicOn(projKey.Get, func(string) {
				ui.Column().Style(style.Width(style.Fill), style.Gap(2)).Children(func() {
					components.ProjectsSectionHeader(a.tr("projects"), a.allProjectsCollapsed(), a.toggleCollapseAllProjects, func() {
						action.IconButton(lucide.Sliders, a.tr("projectOptions"), action.ButtonProps{
							Variant: action.Transparent,
							Size:    action.SizeIconSM,
							Tooltip: a.tr("projectOptions"),
						}).Menu(a.buildProjectsHeaderMenu)
						action.IconButton(lucide.Plus, a.tr("createProject"), action.ButtonProps{
							Variant: action.Transparent,
							Size:    action.SizeIconSM,
							Tooltip: a.tr("createProject"),
						}).Disabled(func() bool { a.rev.Get(); return a.busy }).OnClick(a.openCreateProjectDialog)
					})
					groups := a.projectGroups()
					if len(groups) == 0 {
						display.Text(a.tr("emptyProjTitle")).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Padding(8, 10, 6))
						return
					}
					for _, proj := range groups {
						proj := proj
						layout.ProjectRow(layout.ProjectRowProps{
							Icon:         lucide.Folder,
							Label:        proj,
							PinnedFunc:   func() bool { a.rev.Get(); return a.isProjectPinned(proj) },
							DisabledFunc: func() bool { a.rev.Get(); return a.busy },
							OnClick:      func() { a.toggleProject(proj) },
							HoverTrailing: func() {
								action.IconButton(lucide.MoreHorizontal, a.tr("moreActions")+" "+proj, action.ButtonProps{
									Variant: action.Transparent,
									Size:    action.SizeIconSM,
									Tooltip: a.tr("moreActions"),
								}).Menu(func(m *ui.Menu) { a.buildProjectMenu(m, proj) })
								action.IconButton(lucide.Compose, a.tr("newChat")+" "+proj, action.ButtonProps{
									Variant: action.Transparent,
									Size:    action.SizeIconSM,
									Tooltip: a.tr("newChat"),
								}).Disabled(func() bool { a.rev.Get(); return a.busy }).OnClick(func() { a.choose(proj, false) })
							},
						}).Key("project:" + proj)
						if a.collapsedProjects[proj] {
							continue
						}
						for _, item := range a.sessionsForProject(proj) {
							id := item.ID
							label := item.Title
							if label == "" {
								label = item.Workspace
							}
							sessionByID := func() durable.Session {
								for _, sess := range a.sessions {
									if sess.ID == id {
										return sess
									}
								}
								return item
							}
							layout.SessionRow(layout.SessionRowProps{
								Label: label,
								LabelFunc: func() string {
									a.rev.Get()
									sess := sessionByID()
									l := sess.Title
									if l == "" {
										l = sess.Workspace
									}
									if l == "" {
										l = label
									}
									return l
								},
								Indent:       24,
								DotColorFunc: func() style.Color { a.rev.Get(); return sessionAttentionColor(sessionByID().Status) },
								SelectedFunc: func() bool { a.rev.Get(); return a.snap.Session.ID == id },
								RunningFunc:  func() bool { a.rev.Get(); return sessionByID().Status == "running" },
								PinnedFunc:   func() bool { a.rev.Get(); return a.isPinned(id) },
								DisabledFunc: func() bool { a.rev.Get(); return a.busy },
								OnClick:      func() { a.openSession(id) },
								HoverTrailing: func() {
									action.IconButton(lucide.Archive, a.tr("archive")+" "+label, action.ButtonProps{
										Variant: action.Transparent,
										Size:    action.SizeIconSM,
										Tooltip: a.tr("archive"),
									}).OnClick(func() { a.archiveSession(id) })
									action.IconButton(lucide.MoreVertical, a.tr("moreActions")+" "+label, action.ButtonProps{
										Variant: action.Transparent,
										Size:    action.SizeIconSM,
										Tooltip: a.tr("moreActions"),
									}).Menu(func(m *ui.Menu) { a.buildSessionMenu(m, sessionByID()) })
								},
							}).Key(id)
						}
					}
				})
			})
		})
	})
}

func sessionAttentionColor(status string) style.Color {
	switch status {
	case "waiting", "children":
		return style.Palette.Warning
	case "failed", "unknown":
		return style.Palette.Danger
	default:
		return style.Color{}
	}
}

func (a *app) filterProject(name string) {
	if name != "" && !slices.Contains(a.info.Workspaces, name) {
		return
	}
	a.sessionProject = name
	if a.sidebarScroll != nil {
		a.sidebarScroll.ScrollTo(0, 0)
	}
	if i := slices.Index(a.info.Workspaces, name); i >= 0 {
		a.workspace = i
	}
	a.bump()
}

func (a *app) visibleSessions() []durable.Session {
	if a.sessionProject == "" {
		return a.sessions
	}
	out := make([]durable.Session, 0, len(a.sessions))
	for _, session := range a.sessions {
		if session.Workspace == a.sessionProject {
			out = append(out, session)
		}
	}
	return out
}

func (a *app) empty(home bool) {
	size, title, sub := float32(36), a.tr("emptyProjTitle"), a.tr("emptyProjSub")
	if home {
		size, title, sub = 44, a.tr("emptyHomeTitle"), a.tr("emptyHomeSub")
	}
	act := layout.Item{Label: a.tr("addProject"), Disabled: a.busy}
	if home {
		act.Icon = lucide.Plus
	}
	layout.EmptyState(lucide.Folder, size, title, sub, act, func() {
		a.openCreateProjectDialog()
	})
}

func matches(s, q string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(strings.TrimSpace(q)))
}

func (a *app) projects() []string {
	return slices.Clone(a.info.Workspaces)
}

func (a *app) choose(name string, keepDraft bool) {
	i := slices.Index(a.info.Workspaces, name)
	if i < 0 || a.busy {
		return
	}
	a.workspace = i
	a.sessionProject = name
	if !slices.Contains(a.added, name) {
		a.added = append(a.added, name)
	}
	if !keepDraft {
		a.newChat()
		return
	}
	a.bump()
}

func (a *app) statusName(status string) string {
	switch status {
	case "completed":
		return a.tr("statusCompleted")
	case "running":
		return a.tr("statusRunning")
	case "waiting":
		return a.tr("statusWaiting")
	case "children":
		return a.tr("statusChildren")
	case "failed":
		return a.tr("statusFailed")
	case "cancelled":
		return a.tr("statusCancelled")
	case "unknown":
		return a.tr("statusUnknown")
	default:
		return status
	}
}

func statusName(status string) string {
	switch status {
	case "completed":
		return translate(localeZhHans, "statusCompleted")
	case "running":
		return translate(localeZhHans, "statusRunning")
	case "waiting":
		return translate(localeZhHans, "statusWaiting")
	case "children":
		return translate(localeZhHans, "statusChildren")
	case "failed":
		return translate(localeZhHans, "statusFailed")
	case "cancelled":
		return translate(localeZhHans, "statusCancelled")
	case "unknown":
		return translate(localeZhHans, "statusUnknown")
	default:
		return status
	}
}

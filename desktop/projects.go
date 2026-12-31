package desktop

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/QinYangWang/brus/client"
	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/display"
	"github.com/QinYangWang/brus/components/feedback"
	"github.com/QinYangWang/brus/components/field"
	"github.com/QinYangWang/brus/components/lucide"
	"github.com/QinYangWang/brus/components/overlay"
	"github.com/QinYangWang/brus/durable"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	menuIconMu    sync.Mutex
	menuIconCache = map[*ui.SVG]ui.MenuIcon{}
)

func menuIcon(svg *ui.SVG) ui.MenuIcon {
	if svg == nil {
		return nil
	}
	menuIconMu.Lock()
	defer menuIconMu.Unlock()
	if cached, ok := menuIconCache[svg]; ok {
		return cached
	}
	ic, err := mygo.NewMenuIconSVG(svg, true)
	if err != nil {
		return nil
	}
	menuIconCache[svg] = ic
	return ic
}

func (a *app) toggleProject(name string) {
	if a.collapsedProjects == nil {
		a.collapsedProjects = map[string]bool{}
	}
	a.collapsedProjects[name] = !a.collapsedProjects[name]
	if i := slices.Index(a.info.Workspaces, name); i >= 0 {
		a.workspace = i
	}
	a.bump()
}

func (a *app) isProjectPinned(name string) bool {
	return slices.Contains(a.pinnedProjects, name)
}

func (a *app) togglePinProject(name string) {
	if name == "" {
		return
	}
	if a.isProjectPinned(name) {
		a.pinnedProjects = slices.DeleteFunc(a.pinnedProjects, func(x string) bool { return x == name })
	} else {
		a.pinnedProjects = append(a.pinnedProjects, name)
	}
	a.savePreferences()
	a.bump()
}

func (a *app) archiveProjectSessions(project string) {
	changed := false
	for _, sess := range a.sessions {
		if sess.Workspace == project && !a.isArchived(sess.ID) {
			a.archivedSessions = append(a.archivedSessions, sess.ID)
			a.pinnedSessions = slices.DeleteFunc(a.pinnedSessions, func(x string) bool { return x == sess.ID })
			if a.snap.Session.ID == sess.ID {
				a.snap = durable.Snapshot{}
				a.chosen = false
				a.clearDraft()
			}
			changed = true
		}
	}
	if changed {
		a.savePreferences()
		a.syncState()
	}
}

func (a *app) allProjectsCollapsed() bool {
	groups := a.projectGroups()
	if len(groups) == 0 {
		return false
	}
	for _, proj := range groups {
		if !a.collapsedProjects[proj] {
			return false
		}
	}
	return true
}

func (a *app) toggleCollapseAllProjects() {
	groups := a.projectGroups()
	if len(groups) == 0 {
		return
	}
	next := !a.allProjectsCollapsed()
	if a.collapsedProjects == nil {
		a.collapsedProjects = map[string]bool{}
	}
	for _, proj := range groups {
		a.collapsedProjects[proj] = next
	}
	a.bump()
}

func (a *app) projectGroups() []string {
	seen := map[string]bool{}
	var pinned, rest []string
	add := func(name string) {
		if name == "" || seen[name] {
			return
		}
		seen[name] = true
		if a.isProjectPinned(name) {
			pinned = append(pinned, name)
		} else {
			rest = append(rest, name)
		}
	}
	for _, name := range a.info.Workspaces {
		add(name)
	}
	for _, sess := range a.sessions {
		if a.isArchived(sess.ID) {
			continue
		}
		add(sess.Workspace)
	}
	return append(pinned, rest...)
}

func (a *app) matchesSessionFilter(sess durable.Session) bool {
	switch a.sessionFilter {
	case 1:
		return sess.Status == "running" || sess.Status == "children"
	case 2:
		return sess.Status == "waiting" || sess.Status == "unknown"
	default:
		return true
	}
}

func (a *app) sessionsForProject(project string) []durable.Session {
	var pinned, rest []durable.Session
	for _, sess := range a.sessions {
		if sess.Workspace != project || sess.Parent != "" || a.isArchived(sess.ID) || !a.matchesSessionFilter(sess) {
			continue
		}
		if a.isPinned(sess.ID) {
			pinned = append(pinned, sess)
		} else {
			rest = append(rest, sess)
		}
	}
	if a.sessionSort == 1 {
		cmp := func(x, y durable.Session) int {
			lx, ly := x.Title, y.Title
			if lx == "" {
				lx = x.Workspace
			}
			if ly == "" {
				ly = y.Workspace
			}
			return strings.Compare(strings.ToLower(lx), strings.ToLower(ly))
		}
		slices.SortFunc(pinned, cmp)
		slices.SortFunc(rest, cmp)
	}
	return append(pinned, rest...)
}

func (a *app) buildProjectMenu(m *ui.Menu, proj string) {
	overlay.StyleMenu(m)
	item := func(text string, svg *ui.SVG) *ui.MenuItem {
		it := m.Item(text)
		if ic := menuIcon(svg); ic != nil {
			it.Icon(ic)
		}
		return it
	}
	pinLabel := a.tr("pinProject")
	if a.isProjectPinned(proj) {
		pinLabel = a.tr("unpinProject")
	}
	item(pinLabel, lucide.Pin).OnClick(func() {
		a.togglePinProject(proj)
	})
	item(a.tr("newChat"), lucide.Compose).Disabled(a.busy).OnClick(func() {
		a.choose(proj, false)
	})
	m.Separator()
	item(a.tr("archiveProjectChats"), lucide.Archive).OnClick(func() {
		a.archiveProjectSessions(proj)
	})
	m.Separator()
	item(a.tr("removeProject"), lucide.Close).Danger().Disabled(a.c == nil || a.busy || !slices.Contains(a.info.Workspaces, proj)).OnClick(func() {
		a.openRemoveProjectDialog(proj)
	})
}

func (a *app) buildProjectsHeaderMenu(m *ui.Menu) {
	overlay.StyleMenu(m)
	sortSub := m.Submenu(a.tr("sortChats"), func(sub *ui.Menu) {
		overlay.StyleMenu(sub)
		sub.Item(a.tr("sortRecent")).Checked(a.sessionSort == 0).OnClick(func() {
			a.sessionSort = 0
			a.bump()
		})
		sub.Item(a.tr("sortName")).Checked(a.sessionSort == 1).OnClick(func() {
			a.sessionSort = 1
			a.bump()
		})
	})
	if ic := menuIcon(lucide.Sliders); ic != nil {
		sortSub.Icon(ic)
	}
	filterSub := m.Submenu(a.tr("filterChats"), func(sub *ui.Menu) {
		overlay.StyleMenu(sub)
		sub.Item(a.tr("filterAll")).Checked(a.sessionFilter == 0).OnClick(func() {
			a.sessionFilter = 0
			a.bump()
		})
		sub.Item(a.tr("filterRunning")).Checked(a.sessionFilter == 1).OnClick(func() {
			a.sessionFilter = 1
			a.bump()
		})
		sub.Item(a.tr("filterWaiting")).Checked(a.sessionFilter == 2).OnClick(func() {
			a.sessionFilter = 2
			a.bump()
		})
	})
	if ic := menuIcon(lucide.Search); ic != nil {
		filterSub.Icon(ic)
	}
	m.Separator()
	collapseLabel := a.tr("collapseAllProjects")
	if a.allProjectsCollapsed() {
		collapseLabel = a.tr("expandAllProjects")
	}
	it := m.Item(collapseLabel)
	if ic := menuIcon(lucide.Folder); ic != nil {
		it.Icon(ic)
	}
	it.OnClick(a.toggleCollapseAllProjects)
}

func (a *app) isArchived(id string) bool {
	return slices.Contains(a.archivedSessions, id)
}

func (a *app) archiveSession(id string) {
	if id == "" || a.isArchived(id) {
		return
	}
	a.archivedSessions = append(a.archivedSessions, id)
	a.pinnedSessions = slices.DeleteFunc(a.pinnedSessions, func(x string) bool { return x == id })
	if a.snap.Session.ID == id {
		a.snap = durable.Snapshot{}
		a.chosen = false
		a.clearDraft()
	}
	a.savePreferences()
	a.syncState()
}

func (a *app) isPinned(id string) bool {
	return slices.Contains(a.pinnedSessions, id)
}

func (a *app) togglePinSession(id string) {
	if id == "" {
		return
	}
	if a.isPinned(id) {
		a.pinnedSessions = slices.DeleteFunc(a.pinnedSessions, func(x string) bool { return x == id })
	} else {
		a.pinnedSessions = append(a.pinnedSessions, id)
	}
	a.savePreferences()
	a.bump()
}

func (a *app) copyToClipboard(text string) {
	if err := writeClipboardText(text); err != nil {
		a.notice = a.tr("copyFailed") + err.Error()
		a.bump()
	}
}

func (a *app) buildSessionMenu(m *ui.Menu, sess durable.Session) {
	overlay.StyleMenu(m)
	label := sess.Title
	if label == "" {
		label = sess.Workspace
	}
	item := func(text string, svg *ui.SVG) *ui.MenuItem {
		it := m.Item(text)
		if ic := menuIcon(svg); ic != nil {
			it.Icon(ic)
		}
		return it
	}
	item(a.tr("rename"), lucide.Pencil).OnClick(func() {
		a.openRenameDialog(sess)
	})
	pinLabel := a.tr("pin")
	if a.isPinned(sess.ID) {
		pinLabel = a.tr("unpin")
	}
	item(pinLabel, lucide.Pin).OnClick(func() {
		a.togglePinSession(sess.ID)
	})
	m.Separator()
	copySub := m.Submenu(a.tr("copy"), func(sub *ui.Menu) {
		overlay.StyleMenu(sub)
		sub.Item(a.tr("copyConvName")).OnClick(func() { a.copyToClipboard(label) })
		sub.Item(a.tr("copyConvID")).OnClick(func() { a.copyToClipboard(sess.ID) })
		sub.Item(a.tr("copyProjectName")).OnClick(func() { a.copyToClipboard(sess.Workspace) })
	})
	if ic := menuIcon(lucide.Copy); ic != nil {
		copySub.Icon(ic)
	}
	item(a.tr("forkSession"), lucide.Git).Disabled(a.c == nil || a.busy).OnClick(func() {
		a.forkSessionByID(sess)
	})
	m.Separator()
	if sess.Status == "running" && sess.Run != "" {
		item(a.tr("stop"), lucide.StopCircle).Disabled(a.c == nil).OnClick(func() {
			a.stopSessionRun(sess)
		})
	}
	item(a.tr("archive"), lucide.Archive).OnClick(func() {
		a.archiveSession(sess.ID)
	})
	del := item(a.tr("delete"), lucide.Trash).Danger()
	if sess.Status == "running" || a.c == nil || a.busy {
		del.Disabled(true)
	}
	del.OnClick(func() {
		a.deleteSession(sess.ID)
	})
}

func (a *app) runAsync(fn func()) {
	if a.dispatch != nil {
		go fn()
		return
	}
	fn()
}

func (a *app) postUI(fn func()) {
	if a.dispatch != nil {
		a.dispatch(fn)
		return
	}
	fn()
	a.syncState()
}

func (a *app) forkSessionByID(sess durable.Session) {
	if a.c == nil || a.busy {
		return
	}
	title := sess.Title + " · fork"
	if sess.Title == "" {
		title = sess.Workspace + " · fork"
	}
	var forked string
	a.load(sess.ID, "", func(ctx context.Context) error {
		id, err := a.c.Fork(ctx, sess.ID, title)
		forked = id
		return err
	})
	_ = forked
}

func (a *app) stopSessionRun(sess durable.Session) {
	if a.c == nil || sess.Run == "" {
		return
	}
	backend := a.c
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	a.runAsync(func() {
		err := backend.Abort(ctx, sess.Run)
		a.postUI(func() {
			if err != nil {
				a.notice = err.Error()
			}
			a.bump()
		})
	})
}

func (a *app) deleteSession(id string) {
	if id == "" || a.c == nil || a.busy {
		return
	}
	sc, ok := a.c.(client.SessionsClient)
	if !ok {
		return
	}
	backend := a.c
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	a.runAsync(func() {
		err := sc.DeleteSession(ctx, id)
		var list []durable.Session
		if err == nil {
			list, _ = backend.List(ctx)
		}
		a.postUI(func() {
			if err != nil {
				a.notice = err.Error()
				a.bump()
				return
			}
			a.archivedSessions = slices.DeleteFunc(a.archivedSessions, func(x string) bool { return x == id })
			a.pinnedSessions = slices.DeleteFunc(a.pinnedSessions, func(x string) bool { return x == id })
			if list != nil {
				a.sessions = list
			} else {
				a.sessions = slices.DeleteFunc(a.sessions, func(s durable.Session) bool { return s.ID == id })
			}
			if a.snap.Session.ID == id {
				a.snap = durable.Snapshot{}
				a.chosen = false
				a.clearDraft()
			}
			a.savePreferences()
			a.syncState()
		})
	})
}

func (a *app) openRenameDialog(sess durable.Session) {
	a.init()
	a.renameSessionID = sess.ID
	a.renameTitle = sess.Title
	a.renameError = ""
	a.renameBusy = false
	a.renameOpen = true
	a.syncState()
}

func (a *app) submitRenameSession() {
	id := a.renameSessionID
	title := strings.TrimSpace(a.renameTitle)
	if a.renameTitleSig != nil {
		title = strings.TrimSpace(a.renameTitleSig.Peek())
	}
	if id == "" || title == "" {
		a.renameError = a.tr("noMatches")
		a.bump()
		return
	}
	sc, ok := a.c.(client.SessionsClient)
	if !ok {
		a.renameOpen = false
		a.syncState()
		return
	}
	a.renameBusy = true
	a.renameError = ""
	a.bump()
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	a.runAsync(func() {
		err := sc.RenameSession(ctx, id, title)
		a.postUI(func() {
			a.renameBusy = false
			if err != nil {
				a.renameError = err.Error()
				a.syncState()
				return
			}
			for i := range a.sessions {
				if a.sessions[i].ID == id {
					a.sessions[i].Title = title
					break
				}
			}
			if a.snap.Session.ID == id {
				a.snap.Session.Title = title
			}
			a.renameOpen = false
			a.syncState()
		})
	})
}

func (a *app) renameSessionDialog() {
	a.init()
	feedback.Dialog(a.renameOpenSig, feedback.DialogProps{
		Title:     a.tr("renameSession"),
		TitleSize: feedback.DialogTitleLG,
		Width:     400,
	}, func() {
		field.Input(a.renameTitleSig, a.tr("renameSession"), field.InputProps{Size: field.InputLG}).AutoFocus()
		ui.Show(func() bool { a.rev.Get(); return a.renameError != "" }, func() {
			display.Text(func() string { a.rev.Get(); return a.renameError }).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
		})
	}, func() {
		action.Button(a.tr("cancel"), action.ButtonProps{Variant: action.Secondary, Size: action.SizeLG}).OnClick(func() {
			a.renameOpen = false
			a.syncState()
		})
		action.Button(a.tr("save"), action.ButtonProps{Variant: action.Primary, Size: action.SizeLG, Pending: a.renameBusy}).Disabled(func() bool {
			return strings.TrimSpace(a.renameTitleSig.Get()) == "" || a.renameBusy
		}).OnClick(a.submitRenameSession)
	})
}

func (a *app) openCreateProjectDialog() {
	a.init()
	a.newProjName = ""
	a.newProjPath = ""
	a.newProjError = ""
	a.newProjBusy = false
	a.newProjPicking = false
	a.newProjTarget = 0
	for i, t := range a.targets {
		if t.Name == a.host {
			a.newProjTarget = i
			break
		}
	}
	a.createProjOpen = true
	a.syncState()
}

func (a *app) targetList() []Target {
	if len(a.targets) > 0 {
		return a.targets
	}
	name := a.host
	if name == "" {
		name = "Local"
	}
	return []Target{{Name: name, Client: a.c}}
}

func (a *app) pickLocalProjectFolder() {
	if a.newProjPicking || a.newProjBusy || a.busy {
		return
	}
	wc, canAdd := a.c.(client.WorkspacesClient)
	a.newProjPicking = true
	a.newProjError = ""
	a.bump()
	win := a.window
	title := a.tr("chooseFolder")
	ctx := a.ctx
	a.runAsync(func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:            win,
			Directory:         true,
			CreateDirectories: true,
			Title:             title,
		})
		if ctx != nil && ctx.Err() != nil {
			return
		}
		a.postUI(func() {
			a.newProjPicking = false
			if err != nil {
				a.notice = err.Error()
				a.bump()
				return
			}
			if len(paths) == 0 || strings.TrimSpace(paths[0]) == "" {
				a.bump()
				return
			}
			dir := paths[0]
			name := filepath.Base(filepath.Clean(dir))
			if name == "" || name == "." || name == string(filepath.Separator) {
				name = "project"
			}
			if !canAdd {
				a.openCreateProjectDialog()
				a.newProjPath = dir
				a.newProjName = name
				a.syncState()
				return
			}
			ctx := a.ctx
			if ctx == nil {
				ctx = context.Background()
			}
			a.newProjBusy = true
			a.syncState()
			a.runAsync(func() {
				info, err := wc.AddWorkspace(ctx, name, dir)
				a.postUI(func() {
					a.newProjBusy = false
					if err != nil {
						a.openCreateProjectDialog()
						a.newProjName = name
						a.newProjPath = dir
						a.newProjError = err.Error()
						a.syncState()
						return
					}
					a.info = info
					a.notice = ""
					a.choose(name, true)
					a.navigate(navLocation{fresh: true, workspace: name}, false)
					a.syncState()
				})
			})
		})
	})
}

func (a *app) pickProjectFolder() {
	if a.newProjPicking || a.newProjBusy {
		return
	}
	a.newProjPicking = true
	a.newProjError = ""
	a.bump()
	win := a.window
	title := a.tr("chooseFolder")
	ctx := a.ctx
	a.runAsync(func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:            win,
			Directory:         true,
			CreateDirectories: true,
			Title:             title,
		})
		if ctx != nil && ctx.Err() != nil {
			return
		}
		a.postUI(func() {
			a.newProjPicking = false
			if err != nil {
				a.newProjError = err.Error()
				a.syncState()
				return
			}
			if len(paths) == 0 || strings.TrimSpace(paths[0]) == "" {
				a.syncState()
				return
			}
			dir := paths[0]
			a.newProjPath = dir
			if strings.TrimSpace(a.newProjName) == "" {
				base := filepath.Base(dir)
				if base != "" && base != "." && base != string(filepath.Separator) {
					a.newProjName = base
				}
			}
			a.syncState()
		})
	})
}

func (a *app) submitCreateProject() {
	name := strings.TrimSpace(a.newProjName)
	if a.newProjNameSig != nil {
		name = strings.TrimSpace(a.newProjNameSig.Peek())
	}
	path := strings.TrimSpace(a.newProjPath)
	if a.newProjPathSig != nil {
		path = strings.TrimSpace(a.newProjPathSig.Peek())
	}
	if name == "" || path == "" || a.newProjBusy {
		return
	}
	targets := a.targetList()
	idx := max(0, min(a.newProjTarget, len(targets)-1))
	target := targets[idx]
	backend := target.Client
	if backend == nil {
		backend = a.c
	}
	wc, ok := backend.(client.WorkspacesClient)
	if !ok {
		a.newProjError = a.tr("addWorkspaceUnsupported")
		a.syncState()
		return
	}
	a.newProjBusy = true
	a.newProjError = ""
	a.syncState()
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	a.runAsync(func() {
		info, err := wc.AddWorkspace(ctx, name, path)
		a.postUI(func() {
			a.newProjBusy = false
			if err != nil {
				a.newProjError = err.Error()
				a.syncState()
				return
			}
			if target.Name != "" && target.Name != a.host {
				a.c = target.Client
				a.host = target.Name
			}
			a.info = info
			if i := slices.Index(a.info.Workspaces, name); i >= 0 {
				a.workspace = i
			}
			if a.collapsedProjects != nil {
				delete(a.collapsedProjects, name)
			}
			a.createProjOpen = false
			a.newProjName = ""
			a.newProjPath = ""
			a.newProjError = ""
			a.syncState()
		})
	})
}

func (a *app) createProjectDialog() {
	a.init()
	feedback.Dialog(a.createProjOpenSig, feedback.DialogProps{
		Title:          a.tr("createProject"),
		TitleSize:      feedback.DialogTitleLG,
		Width:          440,
		BorderedFooter: true,
	}, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
			display.Label(a.tr("projectName"))
			field.Input(a.newProjNameSig, a.tr("projectName"), field.InputProps{
				Placeholder: a.tr("projectNamePh"),
				Size:        field.InputLG,
			}).AutoFocus()
		})

		ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
			display.Label(a.tr("server"))
			ui.Dynamic(func() {
				a.rev.Get()
				targets := a.targetList()
				if a.newProjTarget < 0 || a.newProjTarget >= len(targets) {
					a.newProjTarget = 0
				}
				names := make([]string, len(targets))
				for i, t := range targets {
					names[i] = a.hostName(t.Name)
				}
				field.Select(a.tr("server"), names[a.newProjTarget], names, 400, func(i int) {
					a.newProjTarget = i
					a.newProjError = ""
					a.bump()
				})
			})
		})

		ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
			display.Label(a.tr("sourceFolder"))
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Box().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
					field.Input(a.newProjPathSig, a.tr("folderPath"), field.InputProps{
						Placeholder: a.tr("folderPathPh"),
						Size:        field.InputLG,
					})
				})
				ui.Show(func() bool {
					a.rev.Get()
					targets := a.targetList()
					if a.newProjTarget < 0 || a.newProjTarget >= len(targets) {
						return true
					}
					name := targets[a.newProjTarget].Name
					return name == "Local" || name == ""
				}, func() {
					action.Button(a.tr("chooseFolder"), action.ButtonProps{
						Variant: action.Secondary,
						Size:    action.SizeLG,
						Icon:    lucide.FolderPlus,
					}).Style(s.Height(34)).Disabled(a.newProjPicking || a.newProjBusy).OnClick(a.pickProjectFolder)
				})
			})
			display.Text(a.tr("createProjectHint")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		})

		ui.Show(func() bool { a.rev.Get(); return a.newProjError != "" }, func() {
			display.Text(func() string { a.rev.Get(); return a.newProjError }).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
		})
	}, func() {
		action.Button(a.tr("cancel"), action.ButtonProps{Variant: action.Secondary, Size: action.SizeLG}).OnClick(func() {
			a.createProjOpen = false
			a.syncState()
		})
		action.Button(a.tr("createProject"), action.ButtonProps{
			Variant: action.Primary,
			Size:    action.SizeLG,
			Pending: a.newProjBusy,
		}).Disabled(func() bool {
			a.rev.Get()
			return strings.TrimSpace(a.newProjNameSig.Get()) == "" || strings.TrimSpace(a.newProjPathSig.Get()) == "" || a.newProjBusy
		}).OnClick(a.submitCreateProject)
	})
}

func (a *app) openRemoveProjectDialog(name string) {
	a.init()
	a.removeProjName = name
	a.removeProjError = ""
	a.removeProjBusy = false
	a.removeProjOpen = true
	a.syncState()
}

func (a *app) confirmRemoveProject() {
	name := strings.TrimSpace(a.removeProjName)
	if name == "" || a.removeProjBusy || a.c == nil {
		return
	}
	wc, ok := a.c.(client.WorkspacesClient)
	if !ok {
		a.removeProjError = a.tr("removeWorkspaceUnsupported")
		a.syncState()
		return
	}
	backend := a.c
	a.removeProjBusy = true
	a.removeProjError = ""
	a.syncState()
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	a.runAsync(func() {
		info, err := wc.RemoveWorkspace(ctx, name)
		var list []durable.Session
		if err == nil {
			list, _ = backend.List(ctx)
		}
		a.postUI(func() {
			a.removeProjBusy = false
			if err != nil {
				a.removeProjError = err.Error()
				a.syncState()
				return
			}
			a.info = info
			a.pinnedProjects = slices.DeleteFunc(a.pinnedProjects, func(x string) bool { return x == name })
			if a.collapsedProjects != nil {
				delete(a.collapsedProjects, name)
			}
			removedIDs := map[string]bool{}
			for _, sess := range a.sessions {
				if sess.Workspace == name {
					removedIDs[sess.ID] = true
				}
			}
			if len(removedIDs) > 0 {
				a.archivedSessions = slices.DeleteFunc(a.archivedSessions, func(id string) bool { return removedIDs[id] })
				a.pinnedSessions = slices.DeleteFunc(a.pinnedSessions, func(id string) bool { return removedIDs[id] })
			}
			if list != nil {
				a.sessions = list
			} else {
				a.sessions = slices.DeleteFunc(a.sessions, func(sess durable.Session) bool { return sess.Workspace == name })
			}
			if a.snap.Session.Workspace == name {
				a.snap = durable.Snapshot{}
				a.chosen = false
				a.clearDraft()
			}
			if a.sessionProject == name {
				a.sessionProject = ""
			}
			if len(a.info.Workspaces) == 0 {
				a.workspace = 0
			} else if a.workspace >= len(a.info.Workspaces) {
				a.workspace = len(a.info.Workspaces) - 1
			}
			for i := range a.squad {
				if a.squad[i].Workspace == name {
					a.squad[i].Workspace = ""
				}
			}
			a.removeProjOpen = false
			a.removeProjName = ""
			a.removeProjError = ""
			a.savePreferences()
			a.syncState()
		})
	})
}

func (a *app) removeProjectDialog() {
	a.init()
	feedback.Dialog(a.removeProjOpenSig, feedback.DialogProps{
		Title:          a.tr("removeProject"),
		TitleSize:      feedback.DialogTitleLG,
		Width:          420,
		BorderedFooter: true,
	}, func() {
		display.Text(func() string {
			a.rev.Get()
			return a.trf("removeProjectConfirmFmt", a.removeProjName)
		}).Style(s.FontSize(13.5), s.TextColor(s.Palette.Text))
		ui.Show(func() bool { a.rev.Get(); return a.removeProjError != "" }, func() {
			display.Text(func() string { a.rev.Get(); return a.removeProjError }).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
		})
	}, func() {
		action.Button(a.tr("cancel"), action.ButtonProps{Variant: action.Secondary, Size: action.SizeLG}).OnClick(func() {
			a.removeProjOpen = false
			a.syncState()
		})
		action.Button(a.tr("removeProject"), action.ButtonProps{
			Variant: action.Danger,
			Size:    action.SizeLG,
			Pending: a.removeProjBusy,
		}).Disabled(func() bool {
			a.rev.Get()
			return a.removeProjBusy
		}).OnClick(a.confirmRemoveProject)
	})
}

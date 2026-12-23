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
	"github.com/QinYangWang/brus/components/overlay"
	"github.com/QinYangWang/brus/components/phosphor"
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

func (a *app) projectGroups() []string {
	seen := map[string]bool{}
	var out []string
	for _, name := range a.info.Workspaces {
		if name != "" && !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	for _, sess := range a.sessions {
		if a.isArchived(sess.ID) {
			continue
		}
		if sess.Workspace != "" && !seen[sess.Workspace] {
			seen[sess.Workspace] = true
			out = append(out, sess.Workspace)
		}
	}
	return out
}

func (a *app) sessionsForProject(project string) []durable.Session {
	var pinned, rest []durable.Session
	for _, sess := range a.sessions {
		if sess.Workspace != project || a.isArchived(sess.ID) {
			continue
		}
		if a.isPinned(sess.ID) {
			pinned = append(pinned, sess)
		} else {
			rest = append(rest, sess)
		}
	}
	return append(pinned, rest...)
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
	item(a.tr("rename"), phosphor.Pencil).OnClick(func() {
		a.openRenameDialog(sess)
	})
	pinLabel := a.tr("pin")
	if a.isPinned(sess.ID) {
		pinLabel = a.tr("unpin")
	}
	item(pinLabel, phosphor.Pin).OnClick(func() {
		a.togglePinSession(sess.ID)
	})
	m.Separator()
	copySub := m.Submenu(a.tr("copy"), func(sub *ui.Menu) {
		overlay.StyleMenu(sub)
		sub.Item(a.tr("copyConvName")).OnClick(func() { a.copyToClipboard(label) })
		sub.Item(a.tr("copyConvID")).OnClick(func() { a.copyToClipboard(sess.ID) })
		sub.Item(a.tr("copyProjectName")).OnClick(func() { a.copyToClipboard(sess.Workspace) })
	})
	if ic := menuIcon(phosphor.Copy); ic != nil {
		copySub.Icon(ic)
	}
	item(a.tr("forkSession"), phosphor.Git).Disabled(a.c == nil || a.busy).OnClick(func() {
		a.forkSessionByID(sess)
	})
	m.Separator()
	if sess.Status == "running" && sess.Run != "" {
		item(a.tr("stop"), phosphor.StopCircle).Disabled(a.c == nil).OnClick(func() {
			a.stopSessionRun(sess)
		})
	}
	item(a.tr("archive"), phosphor.Archive).OnClick(func() {
		a.archiveSession(sess.ID)
	})
	del := item(a.tr("delete"), phosphor.Trash).Danger()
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
						Icon:    phosphor.FolderPlus,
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

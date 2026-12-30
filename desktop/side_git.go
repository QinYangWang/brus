package desktop

import (
	"context"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/QinYangWang/brus/client"
	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/display"
	"github.com/QinYangWang/brus/components/field"
	"github.com/QinYangWang/brus/components/layout"
	"github.com/QinYangWang/brus/components/lucide"
	dcomp "github.com/QinYangWang/brus/desktop/components"
	"github.com/QinYangWang/brus/durable"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func (a *app) commitInputSig() *ui.Signal[string] {
	if a.sideCommitMsgSig == nil {
		a.sideCommitMsgSig = ui.NewSignal("")
	}
	return a.sideCommitMsgSig
}

func (a *app) currentWorkspaceName() string {
	if a.snap.Session.Workspace != "" {
		return a.snap.Session.Workspace
	}
	if a.workspace >= 0 && a.workspace < len(a.info.Workspaces) {
		return a.info.Workspaces[a.workspace]
	}
	return ""
}

func (a *app) runOnUI(fn func()) {
	if a.dispatch != nil {
		a.dispatch(fn)
	} else {
		fn()
	}
}

func (a *app) refreshWorkspaceGit(force bool) {
	gc, ok := a.c.(client.WorkspaceGitClient)
	if !ok {
		return
	}
	ws := a.currentWorkspaceName()
	if ws == "" {
		return
	}
	key := ws + "\x00" + a.snap.Session.ID
	if a.sideGitLoading || (!force && a.sideGitAutoKey == key && a.sideGit != nil) {
		return
	}
	a.sideGitLoading = true
	a.sideGitErr = ""
	a.sideGitAutoKey = key
	a.bump()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		st, err := gc.WorkspaceGitStatus(ctx, ws)
		a.runOnUI(func() {
			a.sideGitLoading = false
			if err != nil {
				a.sideGitErr = err.Error()
			} else {
				stCopy := st
				a.sideGit = &stCopy
				if a.sideGitErr != "" {
					a.sideGitErr = ""
				}
			}
			a.bump()
		})
	}()
}

func (a *app) commitWorkspaceGit() {
	gc, ok := a.c.(client.WorkspaceGitClient)
	if !ok || a.sideGitBusy {
		return
	}
	msg := strings.TrimSpace(a.commitInputSig().Get())
	if msg == "" {
		return
	}
	ws := a.currentWorkspaceName()
	if ws == "" {
		return
	}
	donePrefix := a.tr("commitDone")
	a.sideGitBusy = true
	a.sideGitErr = ""
	a.sideGitNotice = ""
	a.bump()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		res, err := gc.WorkspaceGitCommit(ctx, ws, durable.GitCommitRequest{Message: msg})
		var st *durable.GitStatus
		if err == nil {
			if s, serr := gc.WorkspaceGitStatus(ctx, ws); serr == nil {
				st = &s
			}
		}
		a.runOnUI(func() {
			a.sideGitBusy = false
			if err != nil {
				a.sideGitErr = err.Error()
			} else {
				a.commitInputSig().Set("")
				if st != nil {
					a.sideGit = st
				}
				sha := res.CommitSHA
				if len(sha) > 8 {
					sha = sha[:8]
				}
				a.sideGitNotice = donePrefix + sha
				// Refresh open file diff if still present in the working tree.
				if p := a.sideDiffPath; p != "" && !a.openGitDiffByPath(p, false) {
					a.sideDiffPath = ""
					a.sideFileDiff = nil
					a.sideFileCode = nil
					a.sideShowFileList = true
				}
			}
			a.bump()
		})
	}()
}

func (a *app) openGitDiffByPath(path string, switchTab bool) bool {
	if a.snap.Change != nil && a.snap.Change.Path == path {
		a.sideDiffPath = ""
		a.sideFileDiff = nil
		a.sideFileCode = nil
		a.sideSelectedFile = ""
		a.sideShowFileList = false
		return true
	}
	if a.sideGit != nil {
		for _, fc := range a.sideGit.Files {
			if fc.Path == path && !fc.Truncated {
				oldB := editor.NewBuffer(fc.Original)
				newB := editor.NewBuffer(fc.Proposed)
				a.sideDiffPath = fc.Path
				a.sideFileDiff = &editor.DiffState{Old: oldB, New: newB, Layout: editor.DiffUnified}
				a.sideFileCode = &editor.State{Buffer: newB, ReadOnly: true}
				a.sideFileOrig = fc.Original
				a.sideFileProposed = fc.Proposed
				a.sideSelectedFile = ""
				a.sideURL = ""
				if switchTab {
					a.sideShowFileList = false
				}
				return true
			}
		}
	}
	return false
}

type sideTreeFile struct {
	path        string
	status      string
	added, del  int
	hint        string
	isGitChange bool
	isChange    bool // pending a.snap.Change
}

func (a *app) sideTreeFiles() (map[string]sideTreeFile, []string) {
	entries := map[string]sideTreeFile{}
	seenOrder := []string{}
	put := func(e sideTreeFile) {
		if _, exists := entries[e.path]; !exists {
			seenOrder = append(seenOrder, e.path)
		}
		entries[e.path] = e
	}
	if a.sideGit != nil {
		if a.sideTreeAll {
			for _, p := range a.sideGit.Tree {
				put(sideTreeFile{path: p})
			}
		}
		for _, fc := range a.sideGit.Files {
			put(sideTreeFile{path: fc.Path, status: fc.Status, added: fc.Added, del: fc.Deleted, isGitChange: true})
		}
	}
	if a.snap.Change != nil && a.snap.Change.Path != "" {
		added, del := changeLineStats(a.snap.Change)
		put(sideTreeFile{path: a.snap.Change.Path, status: "M", added: added, del: del, isChange: true})
	}
	// Session task and attachment files stay reachable alongside the tree.
	for _, task := range a.snap.Tasks {
		p := task.Path
		if p == "" {
			continue
		}
		if e, ok := entries[p]; ok {
			if e.hint == "" {
				e.hint = a.tr("kindTaskFile")
				entries[p] = e
			}
			continue
		}
		put(sideTreeFile{path: p, hint: a.tr("kindTaskFile")})
	}
	for _, src := range promptSources(a.snap.Entries) {
		if src.url {
			continue
		}
		if _, ok := entries[src.name]; !ok {
			put(sideTreeFile{path: src.name, hint: a.tr("kindAttachment")})
		}
	}
	sort.Strings(seenOrder)
	return entries, seenOrder
}

func (a *app) openSideTreeFile(e sideTreeFile) {
	if e.isChange || e.isGitChange {
		if a.openGitDiffByPath(e.path, true) {
			a.bump()
			return
		}
	}
	p := e.path
	body, exists := a.fileBody(p)
	if !exists {
		body = a.tr("fileBodyMissing")
	}
	a.sideSelectedFile = p
	a.sideShowFileList = false
	a.sideURL = ""
	a.sideView = &editor.State{Buffer: editor.NewBuffer(body), ReadOnly: true}
	a.bump()
}

func (a *app) sideFileTreeBody() {
	a.refreshWorkspaceGit(false)
	_, okGitClient := a.c.(client.WorkspaceGitClient)
	ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Padding(10, 10, 6), style.Align(style.Center), style.Gap(6)).Children(func() {
			ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
				field.SearchInput(a.sideQuerySig, a.tr("searchFiles"), field.InputProps{Placeholder: a.tr("searchFiles"), Size: field.InputMD})
			})
			action.IconButton(lucide.Refresh, a.tr("refreshFiles"), action.ButtonProps{
				Variant: action.Transparent, Size: action.SizeMD, Tooltip: a.tr("refreshFiles"),
			}).Style(style.Width(28), style.Height(28), style.Padding(0)).Disabled(a.sideGitLoading).OnClick(func() {
				a.refreshWorkspaceGit(true)
			})
		})
		if okGitClient && a.sideGit != nil && a.sideGit.IsRepo {
			ui.Row().Style(style.Width(style.Fill), style.Padding(0, 12, 6), style.Align(style.Center), style.Gap(6)).Children(func() {
				scopeLabel := a.tr("changedFiles")
				if a.sideTreeAll {
					scopeLabel = a.tr("allFiles")
				}
				action.Button(scopeLabel, action.ButtonProps{Variant: action.Transparent, Size: action.SizeSM, Icon: lucide.Folder}).Style(style.Padding(0, 8)).OnClick(func() {
					a.sideTreeAll = !a.sideTreeAll
					a.bump()
				})
				ui.Spacer()
				if a.sideGit.Branch != "" {
					ui.Row().Style(style.Align(style.Center), style.Gap(4)).Children(func() {
						display.IconMuted(lucide.Git, 12)
						display.Text(a.sideGit.Branch).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.MaxLines(1))
					})
				}
			})
		}
		layout.Divider()
		layout.ScrollArea().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
			ui.Dynamic(func() {
				a.rev.Get()
				q := strings.ToLower(strings.TrimSpace(a.sideQuerySig.Get()))
				entries, paths := a.sideTreeFiles()
				if q != "" {
					filtered := make([]string, 0, len(paths))
					for _, p := range paths {
						if strings.Contains(strings.ToLower(p), q) {
							filtered = append(filtered, p)
						}
					}
					paths = filtered
				}
				ui.Column().Style(style.Width(style.Fill), style.Padding(4, 6, 12), style.Gap(1)).Children(func() {
					shown := renderSideFileTree(paths, entries, a.sideTreeCollapsed, q != "", a)
					if shown == 0 {
						display.TextMuted(a.tr("noGitChanges")).Style(style.Padding(12, 6))
					}
				})
			})
		})
		if okGitClient {
			layout.Divider()
			a.sideCommitFooter()
		}
	})
}

func (a *app) sideCommitFooter() {
	ui.Dynamic(func() {
		a.rev.Get()
		a.sideCommitFooterContent()
	})
}

func (a *app) sideCommitFooterContent() {
	ui.Column().Style(style.Width(style.Fill), style.Padding(10, 12, 12), style.Gap(8)).Children(func() {
		if a.sideGit != nil && !a.sideGit.IsRepo {
			display.TextMuted(a.tr("notGitRepo"))
			return
		}
		ui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
			display.IconMuted(lucide.Git, 14)
			branch := ""
			changes := 0
			if a.sideGit != nil {
				branch = a.sideGit.Branch
				changes = len(a.sideGit.Files)
			}
			if branch == "" {
				branch = a.currentWorkspaceName()
			}
			display.Text(branch).Style(style.FontSize(12), style.FontWeight(style.Medium), style.Grow(1), style.MinWidth(0), style.MaxLines(1), style.Ellipsis("…"))
			if changes > 0 {
				display.Text(strconv.Itoa(changes)).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
			}
		})
		field.Input(a.commitInputSig(), a.tr("commitMessage"), field.InputProps{
			Placeholder: a.tr("commitPlaceholder"), Size: field.InputMD,
		}).Style(style.Width(style.Fill))
		msgEmpty := strings.TrimSpace(a.commitInputSig().Get()) == ""
		noChanges := a.sideGit != nil && len(a.sideGit.Files) == 0
		action.Button(a.tr("commit"), action.ButtonProps{Variant: action.Primary, Size: action.SizeSM, Icon: lucide.Check}).Style(style.Width(style.Fill)).Disabled(a.sideGitBusy || msgEmpty || noChanges).OnClick(a.commitWorkspaceGit)
		if a.sideGitErr != "" {
			display.Text(a.sideGitErr).Style(style.FontSize(11.5), style.TextColor(style.Palette.Danger), style.MaxLines(3)).Selectable()
		} else if a.sideGitNotice != "" {
			display.Text(a.sideGitNotice).Style(style.FontSize(11.5), style.TextColor(style.Palette.Success), style.MaxLines(2))
		}
	})
}

func renderSideFileTree(paths []string, entries map[string]sideTreeFile, collapsed map[string]bool, forceExpand bool, a *app) int {
	dirChildren := map[string]map[string]bool{}
	fileChildren := map[string][]string{}
	knownDirs := map[string]bool{"": true}
	for _, p := range paths {
		clean := filepath.ToSlash(p)
		parts := strings.Split(clean, "/")
		parent := ""
		for i := 0; i < len(parts)-1; i++ {
			if dirChildren[parent] == nil {
				dirChildren[parent] = map[string]bool{}
			}
			dirChildren[parent][parts[i]] = true
			parent = strings.Join(parts[:i+1], "/")
			knownDirs[parent] = true
		}
		fileChildren[parent] = append(fileChildren[parent], clean)
	}
	if collapsed == nil && a != nil {
		a.sideTreeCollapsed = map[string]bool{}
		collapsed = a.sideTreeCollapsed
	}
	isCollapsedFn := func(p string) bool { return collapsed != nil && collapsed[p] }
	shown := 0
	var walk func(dir string, depth int)
	walk = func(dir string, depth int) {
		var dirs []string
		for d := range dirChildren[dir] {
			dirs = append(dirs, d)
		}
		sort.Strings(dirs)
		for _, d := range dirs {
			full := d
			if dir != "" {
				full = dir + "/" + d
			}
			if !knownDirs[full] {
				continue
			}
			isCollapsed := isCollapsedFn(full) && !forceExpand
			dirPath := full
			dcomp.FileTreeDirRow(dcomp.FileTreeDirRowProps{
				AccessLabel: a.tr("fileTree") + ": " + dirPath,
				Label:       d,
				Indent:      float32(depth),
				Collapsed:   isCollapsed,
				OnToggle: func() {
					collapsed[dirPath] = !collapsed[dirPath]
					a.bump()
				},
			})
			if !isCollapsed {
				walk(dirPath, depth+1)
			}
		}
		files := fileChildren[dir]
		sort.Strings(files)
		for _, p := range files {
			e := entries[p]
			shown++
			eCopy := e
			dcomp.FileTreeRow(dcomp.FileTreeRowProps{
				AccessLabel: p,
				Label:       filepath.Base(p),
				Status:      e.status,
				Hint:        e.hint,
				Added:       e.added,
				Deleted:     e.del,
				Indent:      float32(depth),
				Selected:    !a.sideShowFileList && (e.isChange || e.isGitChange) && ((a.snap.Change != nil && a.snap.Change.Path == p && a.sideDiffPath == "") || a.sideDiffPath == p),
				OnClick:     func() { a.openSideTreeFile(eCopy) },
			})
		}
	}
	walk("", 0)
	return shown
}

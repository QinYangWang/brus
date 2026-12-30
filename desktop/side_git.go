package desktop

import (
	"context"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/QinYangWang/brus/client"
	"github.com/QinYangWang/brus/components"
	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/display"
	"github.com/QinYangWang/brus/components/field"
	"github.com/QinYangWang/brus/components/layout"
	"github.com/QinYangWang/brus/components/lucide"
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
	if len(a.info.Workspaces) > 0 {
		idx := a.workspace
		if idx < 0 || idx >= len(a.info.Workspaces) {
			idx = 0
		}
		return a.info.Workspaces[idx]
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

func (a *app) invalidateWorkspaceGit() {
	a.sideGitAutoKey = ""
	tab := canonicalSideTab(a.sideTab)
	if a.summaryOpen || (a.sideOpen && (tab == "files" || tab == "review")) {
		a.refreshWorkspaceGit(true)
	}
}

func (a *app) clearGitDiffSelection() {
	a.sideDiffPath = ""
	a.sideFileDiff = nil
	a.sideFileCode = nil
	a.sideFileOrig = ""
	a.sideFileProposed = ""
	a.sideDiffBinary = false
	a.sideDiffLoading = false
	a.sideDiffReqSeq++
}

func (a *app) gitScope() [2]string {
	return [2]string{a.host, a.currentWorkspaceName()}
}

func (a *app) watchWorkspaceGit(force bool) {
	ui.Watch(func() [3]string {
		a.rev.Get()
		return [3]string{a.host, a.currentWorkspaceName(), a.snap.Session.ID}
	}, func(_, _ [3]string) { a.refreshWorkspaceGit(force) })
}

func (a *app) refreshWorkspaceGit(force bool) {
	gc, ok := a.c.(client.WorkspaceGitClient)
	if !ok {
		return
	}
	scope := a.gitScope()
	if scope != a.sideGitScope {
		a.sideGitGeneration++
		a.sideGitScope = scope
		a.sideGit, a.sideGitDiffs = nil, nil
		a.sideGitLoading, a.sideGitPending, a.sideGitBusy = false, false, false
		a.sideGitAutoKey, a.sideGitErr, a.sideGitNotice = "", "", ""
		a.sideCommitMsgSig = nil
		a.clearGitDiffSelection()
		a.sideGitSeq++
	}
	generation := a.sideGitGeneration
	ws := scope[1]
	if ws == "" {
		return
	}
	if a.sideGitBusy {
		return
	}
	if a.sideGitLoading {
		if force {
			a.sideGitPending = true
		}
		return
	}
	key := ws + "\x00" + a.snap.Session.ID
	if !force && a.sideGitAutoKey == key && a.sideGit != nil {
		return
	}
	a.sideGitLoading = true
	a.sideGitErr = ""
	a.sideGitAutoKey = key
	a.bump()
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		st, err := gc.WorkspaceGitStatus(ctx, ws)
		a.runOnUI(func() {
			if a.sideGitGeneration != generation {
				return
			}
			a.sideGitLoading = false
			if a.gitScope() != scope {
				a.sideGitAutoKey = ""
				a.sideGitPending = false
				return
			}
			if err != nil {
				a.sideGitErr = err.Error()
			} else {
				stCopy := st
				a.sideGit = &stCopy
				a.sideGitSeq++
				a.sideGitDiffs = nil
				if a.sideGitErr != "" {
					a.sideGitErr = ""
				}
				if a.sideDiffPath != "" {
					remains := false
					for _, fc := range st.Files {
						if filepath.ToSlash(fc.Path) == a.sideDiffPath {
							remains = true
							break
						}
					}
					if remains {
						a.openGitDiffByPath(a.sideDiffPath, false)
					} else {
						a.clearGitDiffSelection()
					}
				}
			}
			if a.sideGitPending {
				a.sideGitPending = false
				a.refreshWorkspaceGit(true)
				return
			}
			a.bump()
		})
	})
}

func (a *app) commitWorkspaceGit() {
	gc, ok := a.c.(client.WorkspaceGitClient)
	if !ok || a.sideGitBusy || a.sideGitLoading || a.sideGitScope != a.gitScope() || a.sideGit == nil || !a.sideGit.IsRepo || len(a.sideGit.Files) == 0 {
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
	generation := a.sideGitGeneration
	donePrefix := a.tr("commitDone")
	a.sideGitBusy = true
	a.sideGitErr = ""
	a.sideGitNotice = ""
	a.bump()
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		res, err := gc.WorkspaceGitCommit(ctx, ws, durable.GitCommitRequest{Message: msg})
		a.runOnUI(func() {
			if a.sideGitGeneration != generation {
				return
			}
			a.sideGitBusy = false
			if a.sideGitScope != a.gitScope() {
				a.sideGitAutoKey = ""
				return
			}
			if err != nil {
				a.sideGitErr = err.Error()
				a.bump()
				return
			}
			if strings.TrimSpace(a.commitInputSig().Peek()) == msg {
				a.commitInputSig().Set("")
			}
			a.sideGitNotice = donePrefix + res.CommitSHA[:min(8, len(res.CommitSHA))]
			a.refreshWorkspaceGit(true)
		})
	})
}

func gitDiffHasBody(fc durable.GitFileChange) bool {
	return fc.Loaded || fc.Binary || fc.Original != "" || fc.Proposed != ""
}

func (a *app) cacheGitDiff(ws, path string, fc durable.GitFileChange) {
	if a.sideGitDiffs == nil {
		a.sideGitDiffs = map[string]durable.GitFileChange{}
	}
	fc.Path = path
	fc.Loaded = true
	a.sideGitDiffs[ws+"\x00"+path] = fc
}

func (a *app) applyGitDiffChange(fc durable.GitFileChange) {
	a.sideDiffLoading = false
	a.sideDiffBinary = fc.Binary
	if fc.Binary {
		a.sideFileDiff = nil
		a.sideFileCode = nil
		a.sideFileOrig = ""
		a.sideFileProposed = ""
		return
	}
	oldB := editor.NewBuffer(fc.Original)
	newB := editor.NewBuffer(fc.Proposed)
	a.sideFileDiff = &editor.DiffState{Old: oldB, New: newB, Layout: editor.DiffUnified}
	a.sideFileCode = &editor.State{Buffer: newB, ReadOnly: true}
	a.sideFileOrig = fc.Original
	a.sideFileProposed = fc.Proposed
}

func (a *app) openGitDiffByPath(path string, switchTab bool) bool {
	path = filepath.ToSlash(path)
	if path == "" {
		return false
	}
	if a.snap.Change != nil && filepath.ToSlash(a.snap.Change.Path) == path {
		a.clearGitDiffSelection()
		if switchTab {
			a.openSideTab("review")
		}
		return true
	}
	if a.sideGit == nil {
		return false
	}
	var fc durable.GitFileChange
	found := false
	for _, item := range a.sideGit.Files {
		if filepath.ToSlash(item.Path) == path {
			fc = item
			fc.Path = path
			found = true
			break
		}
	}
	if !found {
		return false
	}
	a.sideDiffPath = fc.Path
	if switchTab {
		a.openSideTab("review")
	}
	ws := a.currentWorkspaceName()
	if a.sideGitDiffs != nil {
		if cached, hasCached := a.sideGitDiffs[ws+"\x00"+fc.Path]; hasCached {
			a.sideDiffReqSeq++
			a.applyGitDiffChange(cached)
			return true
		}
	}
	if gitDiffHasBody(fc) || a.c == nil {
		a.sideDiffReqSeq++
		a.cacheGitDiff(ws, fc.Path, fc)
		a.applyGitDiffChange(fc)
		return true
	}
	if gc, ok := a.c.(client.WorkspaceGitClient); ok && ws != "" {
		a.sideDiffLoading = true
		a.sideDiffBinary = false
		a.sideFileDiff = nil
		a.sideFileCode = nil
		a.sideFileOrig = ""
		a.sideFileProposed = ""
		reqSeq := a.sideDiffReqSeq + 1
		a.sideDiffReqSeq = reqSeq
		targetPath := fc.Path
		origMeta := fc
		a.runAsync(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			loaded, err := gc.WorkspaceGitDiff(ctx, ws, targetPath)
			a.runOnUI(func() {
				if a.sideDiffReqSeq != reqSeq || a.sideDiffPath != targetPath {
					return
				}
				if err != nil {
					a.sideGitErr = err.Error()
					a.applyGitDiffChange(origMeta)
					a.bump()
					return
				}
				if loaded.Status == "" {
					loaded.Status = origMeta.Status
				}
				if loaded.Added == 0 && loaded.Deleted == 0 && (origMeta.Added != 0 || origMeta.Deleted != 0) {
					loaded.Added, loaded.Deleted = origMeta.Added, origMeta.Deleted
				}
				a.cacheGitDiff(ws, targetPath, loaded)
				if loaded.Added != origMeta.Added || loaded.Deleted != origMeta.Deleted || loaded.Status != origMeta.Status {
					a.sideTreeSeq++
				}
				a.applyGitDiffChange(loaded)
				a.bump()
			})
		})
		return true
	}
	a.sideDiffReqSeq++
	a.cacheGitDiff(ws, fc.Path, fc)
	a.applyGitDiffChange(fc)
	return true
}

type sideTreeMode uint8

const (
	sideTreeWorkspace sideTreeMode = iota
	sideTreeChanges
)

type sideTreeFile struct {
	path       string
	status     string
	hint       string
	added, del int
}

func (a *app) hasSideWorkspaceFiles() bool {
	if a.sideGit != nil && len(a.sideGit.Tree) > 0 {
		return true
	}
	if a.snap.Change != nil && a.snap.Change.Path != "" {
		return true
	}
	for _, task := range a.snap.Tasks {
		if task.Path != "" {
			return true
		}
	}
	for _, src := range promptSources(a.snap.Entries) {
		if !src.url && src.name != "" {
			return true
		}
	}
	return false
}

func (a *app) sideTreeFiles(mode sideTreeMode) (map[string]sideTreeFile, []string) {
	capHint := 8
	if a.sideGit != nil {
		if mode == sideTreeWorkspace {
			capHint = len(a.sideGit.Tree) + 8
		} else {
			capHint = len(a.sideGit.Files) + 4
		}
	}
	entries := make(map[string]sideTreeFile, capHint)
	order := make([]string, 0, capHint)
	put := func(e sideTreeFile) {
		e.path = filepath.ToSlash(e.path)
		if e.path == "" {
			return
		}
		if _, exists := entries[e.path]; !exists {
			order = append(order, e.path)
		}
		entries[e.path] = e
	}
	putAbsent := func(e sideTreeFile) {
		e.path = filepath.ToSlash(e.path)
		if e.path == "" {
			return
		}
		if _, exists := entries[e.path]; !exists {
			put(e)
		}
	}
	ws := a.currentWorkspaceName()
	if a.sideGit != nil {
		if mode == sideTreeWorkspace {
			for _, p := range a.sideGit.Tree {
				putAbsent(sideTreeFile{path: p})
			}
		} else {
			for _, fc := range a.sideGit.Files {
				status := fc.Status
				added, del := fc.Added, fc.Deleted
				if a.sideGitDiffs != nil {
					if cached, ok := a.sideGitDiffs[ws+"\x00"+filepath.ToSlash(fc.Path)]; ok {
						if cached.Status != "" {
							status = cached.Status
						}
						if cached.Added != 0 || cached.Deleted != 0 {
							added, del = cached.Added, cached.Deleted
						}
					}
				}
				put(sideTreeFile{path: fc.Path, status: status, added: added, del: del})
			}
		}
	}
	if a.snap.Change != nil && a.snap.Change.Path != "" {
		if mode == sideTreeWorkspace {
			putAbsent(sideTreeFile{path: a.snap.Change.Path})
		} else {
			added, del := changeLineStats(a.snap.Change)
			status := "M"
			if e, ok := entries[filepath.ToSlash(a.snap.Change.Path)]; ok && e.status != "" {
				status = e.status
			} else if a.snap.Change.Original == "" {
				status = "A"
			}
			put(sideTreeFile{path: a.snap.Change.Path, status: status, added: added, del: del})
		}
	}
	if mode == sideTreeWorkspace {
		for _, task := range a.snap.Tasks {
			if task.Path != "" {
				putAbsent(sideTreeFile{path: task.Path, hint: a.tr("kindTaskFile")})
			}
		}
		for _, src := range promptSources(a.snap.Entries) {
			if !src.url {
				putAbsent(sideTreeFile{path: src.name, hint: a.tr("kindAttachment")})
			}
		}
	}
	sort.Strings(order)
	return entries, order
}

func (a *app) sideTreeQuerySig(mode sideTreeMode) *ui.Signal[string] {
	if mode == sideTreeChanges {
		if a.sideReviewQuerySig == nil {
			a.sideReviewQuerySig = ui.NewSignal("")
		}
		return a.sideReviewQuerySig
	}
	if a.sideWorkspaceQuerySig == nil {
		a.sideWorkspaceQuerySig = ui.NewSignal("")
	}
	return a.sideWorkspaceQuerySig
}

func (a *app) sideTreeCollapsedMap(mode sideTreeMode) map[string]bool {
	if mode == sideTreeChanges {
		if a.sideReviewCollapsed == nil {
			a.sideReviewCollapsed = map[string]bool{}
		}
		return a.sideReviewCollapsed
	}
	if a.sideWorkspaceCollapsed == nil {
		a.sideWorkspaceCollapsed = map[string]bool{}
	}
	return a.sideWorkspaceCollapsed
}

func (a *app) selectReviewChangePath(path string) {
	a.openGitDiffByPath(path, false)
}

type sideTreeViewKey struct {
	mode         sideTreeMode
	gitSeq       int
	treeSeq      int
	gitPtr       *durable.GitStatus
	gitFiles     int
	gitTree      int
	query        string
	selectedPath string
	locale       string
	pendingPath  string
	pendingAdded int
	pendingDel   int
	taskCount    int
	entryCount   int
}

func (a *app) sideTreeSelectedPath(mode sideTreeMode) string {
	if mode == sideTreeWorkspace {
		if a.sideURL == "" {
			return a.normalizePreviewPath(a.sideSelectedFile)
		}
		return ""
	}
	if a.sideDiffPath != "" {
		return a.sideDiffPath
	}
	if a.snap.Change != nil {
		return filepath.ToSlash(a.snap.Change.Path)
	}
	return ""
}

func (a *app) sideTreeColumn(mode sideTreeMode, treeW float32) {
	a.watchWorkspaceGit(false)
	_, okGitClient := a.c.(client.WorkspaceGitClient)
	querySig := a.sideTreeQuerySig(mode)
	collapsed := a.sideTreeCollapsedMap(mode)
	ui.Column().Style(style.Width(treeW), style.Height(style.Fill), style.MinHeight(0), style.NoShrink(true)).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Padding(10, 10, 6), style.Align(style.Center), style.Gap(6)).Children(func() {
			ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
				field.SearchInput(querySig, a.tr("searchFiles"), field.InputProps{Placeholder: a.tr("searchFiles"), Size: field.InputMD})
			})
			action.IconButton(lucide.Refresh, a.tr("refreshFiles"), action.ButtonProps{
				Variant: action.Transparent, Size: action.SizeMD, Tooltip: a.tr("refreshFiles"),
			}).Style(style.Width(28), style.Height(28), style.Padding(0)).Disabled(func() bool {
				a.rev.Get()
				return a.sideGitLoading
			}).OnClick(func() {
				a.refreshWorkspaceGit(true)
			})
		})
		ui.DynamicOn(func() string {
			a.rev.Get()
			if okGitClient && a.sideGit != nil && a.sideGit.IsRepo {
				return a.sideGit.Branch
			}
			return ""
		}, func(branch string) {
			if branch != "" {
				ui.Row().Style(style.Width(style.Fill), style.Padding(0, 12, 6), style.Align(style.Center), style.Gap(6)).Children(func() {
					display.IconMuted(lucide.Git, 12)
					display.Text(branch).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.MaxLines(1), style.Ellipsis("…"), style.MinWidth(0))
				})
			}
		})
		layout.Divider()
		layout.ScrollArea().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
			ui.DynamicOn(func() sideTreeViewKey {
				a.rev.Get()
				pendingPath := ""
				pendingAdded, pendingDel := 0, 0
				if a.snap.Change != nil {
					pendingPath = filepath.ToSlash(a.snap.Change.Path)
					pendingAdded, pendingDel = changeLineStats(a.snap.Change)
				}
				gitFiles, gitTree := 0, 0
				if a.sideGit != nil {
					gitFiles = len(a.sideGit.Files)
					gitTree = len(a.sideGit.Tree)
				}
				return sideTreeViewKey{
					mode:         mode,
					gitSeq:       a.sideGitSeq,
					treeSeq:      a.sideTreeSeq,
					gitPtr:       a.sideGit,
					gitFiles:     gitFiles,
					gitTree:      gitTree,
					query:        strings.ToLower(strings.TrimSpace(querySig.Get())),
					selectedPath: a.sideTreeSelectedPath(mode),
					locale:       a.locale(),
					pendingPath:  pendingPath,
					pendingAdded: pendingAdded,
					pendingDel:   pendingDel,
					taskCount:    len(a.snap.Tasks),
					entryCount:   len(a.snap.Entries),
				}
			}, func(k sideTreeViewKey) {
				entries, allPaths := a.sideTreeFiles(mode)
				defaultCollapse := mode == sideTreeWorkspace && len(allPaths) > 200
				paths := allPaths
				if k.query != "" {
					filtered := make([]string, 0, len(paths))
					for _, p := range paths {
						if strings.Contains(strings.ToLower(p), k.query) {
							filtered = append(filtered, p)
						}
					}
					paths = filtered
				}
				var onOpen func(string)
				if mode == sideTreeWorkspace {
					onOpen = func(path string) {
						a.openSideFilePreview(path)
						a.bump()
					}
				} else {
					onOpen = func(path string) {
						a.selectReviewChangePath(path)
						a.bump()
					}
				}
				ui.Column().Style(style.Width(style.Fill), style.Padding(4, 6, 12), style.Gap(1)).Children(func() {
					shown := renderSideFileTree(paths, entries, collapsed, defaultCollapse, k.query != "", k.selectedPath, a, onOpen)
					if shown == 0 {
						emptyText := a.tr("noGitChanges")
						if mode == sideTreeWorkspace {
							emptyText = a.tr("filesPreviewHint")
						}
						display.TextMuted(emptyText).Style(style.Padding(12, 6))
					}
				})
			})
		})
		if mode == sideTreeChanges && okGitClient {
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
		a.gitCommitForm(a.tr("commit"))
		a.gitFeedback()
	})
}

func (a *app) gitCommitForm(label string) {
	msg := a.commitInputSig()
	field.Input(msg, a.tr("commitMessage"), field.InputProps{Placeholder: a.tr("commitPlaceholder"), Size: field.InputMD, Disabled: a.sideGitBusy}).Style(style.Width(style.Fill))
	action.Button(label, action.ButtonProps{Variant: action.Primary, Size: action.SizeSM, Icon: lucide.Check}).Style(style.Width(style.Fill)).Disabled(func() bool {
		a.rev.Get()
		return strings.TrimSpace(msg.Get()) == "" || a.sideGitBusy || a.sideGitLoading || a.sideGit == nil || !a.sideGit.IsRepo || len(a.sideGit.Files) == 0
	}).OnClick(a.commitWorkspaceGit)
}

func (a *app) gitFeedback() {
	if a.sideGitErr != "" {
		display.Text(a.sideGitErr).Style(style.FontSize(11.5), style.TextColor(style.Palette.Danger), style.MaxLines(3)).Tooltip(a.sideGitErr).Selectable()
	}
	if a.sideGitNotice != "" {
		display.Text(a.sideGitNotice).Style(style.FontSize(11.5), style.TextColor(style.Palette.Success), style.MaxLines(2))
	}
}

func renderSideFileTree(paths []string, entries map[string]sideTreeFile, collapsed map[string]bool, defaultCollapse, forceExpand bool, selectedPath string, a *app, onOpen func(string)) int {
	dirChildren := map[string]map[string]bool{}
	fileChildren := map[string][]string{}
	knownDirs := map[string]bool{"": true}
	for _, p := range paths {
		clean := filepath.ToSlash(p)
		parent := ""
		start := 0
		for {
			idx := strings.IndexByte(clean[start:], '/')
			if idx < 0 {
				break
			}
			seg := clean[start : start+idx]
			next := clean[:start+idx]
			if dirChildren[parent] == nil {
				dirChildren[parent] = map[string]bool{}
			}
			dirChildren[parent][seg] = true
			knownDirs[next] = true
			parent = next
			start += idx + 1
		}
		fileChildren[parent] = append(fileChildren[parent], clean)
	}
	isCollapsedFn := func(dirPath string) bool {
		if forceExpand {
			return false
		}
		if collapsed != nil {
			if v, ok := collapsed[dirPath]; ok {
				return v
			}
		}
		if defaultCollapse {
			return !(selectedPath != "" && strings.HasPrefix(selectedPath, dirPath+"/"))
		}
		return false
	}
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
			isCollapsed := isCollapsedFn(full)
			dirPath := full
			shown++
			components.FileTreeDirRow(components.FileTreeDirRowProps{
				AccessLabel: a.tr("fileTree") + ": " + dirPath,
				Label:       d,
				Indent:      float32(depth),
				Collapsed:   isCollapsed,
				OnToggle: func() {
					cur := isCollapsedFn(dirPath)
					if collapsed != nil {
						collapsed[dirPath] = !cur
					}
					a.sideTreeSeq++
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
			components.FileTreeRow(components.FileTreeRowProps{
				AccessLabel: p,
				Label:       filepath.Base(p),
				Status:      e.status,
				Hint:        e.hint,
				Added:       e.added,
				Deleted:     e.del,
				Indent:      float32(depth),
				Selected:    selectedPath != "" && selectedPath == p,
				OnClick:     func() { onOpen(eCopy.path) },
			})
		}
	}
	walk("", 0)
	return shown
}

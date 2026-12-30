package desktop

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/QinYangWang/brus/client"
	"github.com/QinYangWang/brus/components"
	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/display"
	"github.com/QinYangWang/brus/components/layout"
	"github.com/QinYangWang/brus/components/lucide"
	"github.com/QinYangWang/brus/components/nav"
	"github.com/QinYangWang/brus/components/overlay"
	"github.com/QinYangWang/brus/components/theme"
	"github.com/QinYangWang/brus/durable"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func (a *app) sideTreeWidth(panelWidth func() float32) float32 {
	w := float32(420)
	if panelWidth != nil {
		w = panelWidth()
	}
	return min(float32(260), max(float32(170), w*0.3))
}

func (a *app) sideFilesPanel(panelWidth func() float32) {
	a.init()
	ui.Row().Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0), style.MinWidth(0)).Children(func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Height(style.Fill)).Children(func() {
			a.sideFilesPreviewPane()
		})
		layout.Divider(layout.DividerProps{Orientation: layout.DividerVertical})
		a.sideTreeColumn(sideTreeWorkspace, a.sideTreeWidth(panelWidth))
	})
}

func (a *app) sideReviewPanel(panelWidth func() float32) {
	a.init()
	a.refreshWorkspaceGit(false)
	ui.Row().Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0), style.MinWidth(0)).Children(func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Height(style.Fill)).Children(func() {
			a.sideReviewDiffPane()
		})
		layout.Divider(layout.DividerProps{Orientation: layout.DividerVertical})
		a.sideTreeColumn(sideTreeChanges, a.sideTreeWidth(panelWidth))
	})
}

func (a *app) sideFileBreadcrumbItems(path string) []nav.BreadcrumbItem {
	clean := strings.TrimSuffix(filepath.ToSlash(path), "/")
	parts := strings.Split(clean, "/")
	items := make([]nav.BreadcrumbItem, 0, len(parts))
	for i, part := range parts {
		item := nav.BreadcrumbItem{Label: part, Current: i == len(parts)-1}
		if !item.Current {
			dir := strings.Join(parts[:i+1], "/")
			item.OnClick = func() {
				a.sideTreeQuerySig(sideTreeWorkspace).Set(dir)
				a.bump()
			}
		}
		items = append(items, item)
	}
	return items
}

func (a *app) sideFilesPreviewPane() {
	ui.Dynamic(func() {
		a.rev.Get()
		if a.sideURL == "" && a.sideView == nil {
			hasFiles := a.hasSideWorkspaceFiles()
			ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill), style.Padding(16), style.Justify(style.Center), style.Align(style.Start), style.Gap(10)).Children(func() {
				display.TextMuted(a.tr("filesPreviewHint"))
				action.Button(a.tr("openFile"), action.ButtonProps{Variant: action.Primary, Size: action.SizeMD}).Disabled(!hasFiles).OnClick(func() {
					_, paths := a.sideTreeFiles(sideTreeWorkspace)
					if len(paths) > 0 {
						a.openSideFilePreview(paths[0])
						a.bump()
					}
				})
			})
			return
		}

		ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Height(40), style.Align(style.Center), style.Padding(0, 8, 0, 10), style.Gap(6)).Children(func() {
				breadcrumbPath := a.sideSelectedFile
				if a.sideURL != "" {
					breadcrumbPath = a.sideURL
				}
				ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Overflow(style.Clip)).Children(func() {
					nav.Breadcrumb(a.sideFileBreadcrumbItems(breadcrumbPath))
				}).Tooltip(breadcrumbPath)
				action.IconButton(lucide.MoreVertical, a.tr("moreActions"), action.ButtonProps{
					Variant: action.Transparent, Size: action.SizeIconSM, Tooltip: a.tr("moreActions"),
				}).Style(style.Width(26), style.Height(26), style.Padding(0)).Menu(func(m *ui.Menu) {
					overlay.StyleMenu(m)
					m.Item(a.tr("copyContent")).OnClick(func() {
						content := a.sideURL
						if a.sideView != nil {
							content = a.sideView.Buffer.String()
						}
						a.copyToClipboard(content)
					})
					m.Item(a.tr("copyPath")).OnClick(func() {
						a.copyToClipboard(a.sideSelectedFile)
					})
				})
			})
			layout.Divider()
			if a.sideURL != "" {
				ui.Column().Style(style.Padding(12), style.Width(style.Fill)).Children(func() {
					layout.Card(layout.CardProps{Surface: layout.CardSubtle, Flat: true}).Style(style.Padding(12), style.Gap(8)).Children(func() {
						display.Text(a.sideURL).Selectable().Style(style.FontSize(12))
						display.Text(a.tr("linkNoFetch")).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted))
						action.Button(a.tr("copyLink"), action.ButtonProps{Variant: action.Secondary, Size: action.SizeSM}).OnClick(func() {
							if err := writeClipboardText(a.sideURL); err != nil {
								a.notice = a.tr("copyFailed") + err.Error()
							} else {
								a.notice = a.tr("linkCopied")
							}
							a.bump()
						})
					})
				})
				return
			}
			ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
				if a.sideView != nil {
					components.Editor(a.sideView)
				}
			})
		})
	})
}

func (a *app) sideReviewDiffPane() {
	ui.Dynamic(func() {
		a.rev.Get()
		if canonicalSideTab(a.sideTab) == "review" && a.snap.Change == nil && a.sideDiffPath == "" && a.sideGit != nil && len(a.sideGit.Files) > 0 {
			a.openGitDiffByPath(a.sideGit.Files[0].Path, false)
		}
		isPending := a.sideDiffPath == "" && a.snap.Change != nil
		isGitDiff := a.sideDiffPath != ""
		if !isPending && !isGitDiff {
			ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill), style.Padding(16)).Children(func() {
				if a.sideGitLoading && a.sideGit == nil {
					display.TextMuted(a.tr("loadingFilePreview"))
				} else {
					display.TextMuted(a.tr("noGitChanges"))
				}
			})
			return
		}

		activePath := a.sideDiffPath
		status := "M"
		added, del := 0, 0
		var diffState *editor.DiffState
		var codeState *editor.State
		if isPending {
			activePath = a.snap.Change.Path
			added, del = changeLineStats(a.snap.Change)
			if (!a.snap.Change.Existed && a.snap.Change.Original == "") || (a.snap.Change.Original == "" && a.snap.Change.Proposed != "") {
				status = "A"
			}
			if a.diff == nil {
				a.diff = &editor.DiffState{Old: editor.NewBuffer(a.snap.Change.Original), New: editor.NewBuffer(a.snap.Change.Proposed), Layout: editor.DiffUnified}
			}
			if a.code == nil {
				a.code = &editor.State{Buffer: a.diff.New, ReadOnly: true}
			}
			diffState, codeState = a.diff, a.code
		} else {
			hasStats := false
			if a.sideGit != nil {
				for _, fc := range a.sideGit.Files {
					if filepath.ToSlash(fc.Path) == a.sideDiffPath {
						if fc.Status != "" {
							status = fc.Status
						}
						added, del = fc.Added, fc.Deleted
						if added != 0 || del != 0 {
							hasStats = true
						}
						break
					}
				}
			}
			if a.sideGitDiffs != nil {
				ws := a.currentWorkspaceName()
				if cached, ok := a.sideGitDiffs[ws+"\x00"+a.sideDiffPath]; ok {
					if cached.Status != "" {
						status = cached.Status
					}
					if cached.Added != 0 || cached.Deleted != 0 || !hasStats {
						added, del = cached.Added, cached.Deleted
						if added != 0 || del != 0 {
							hasStats = true
						}
					}
				}
			}
			if !hasStats && added == 0 && del == 0 && !a.sideDiffBinary && !a.sideDiffLoading {
				added, del = changeLineStats(&durable.Change{Original: a.sideFileOrig, Proposed: a.sideFileProposed})
			}
			diffState, codeState = a.sideFileDiff, a.sideFileCode
		}

		ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Height(40), style.Align(style.Center), style.Padding(0, 8, 0, 12), style.Gap(6)).Children(func() {
				statusCol := style.Palette.Warning
				switch status {
				case durable.GitStatusAdded, durable.GitStatusUntracked:
					statusCol = theme.Colors.PositiveSolid
				case durable.GitStatusDeleted:
					statusCol = style.Palette.Danger
				}
				display.Text(status).Style(style.FontSize(11.5), style.FontWeight(style.Medium), style.TextColor(statusCol), style.NoShrink(true))
				display.Text(activePath).Tooltip(activePath).Style(style.Grow(1), style.MinWidth(0), style.FontSize(12), style.TextColor(style.Palette.Text), style.MaxLines(1), style.Ellipsis("…"))
				ui.Row().Style(style.Gap(5), style.NoShrink(true)).Children(func() {
					display.Textf("+%d", added).Style(style.FontSize(11.5), style.TextColor(style.Palette.Success))
					display.Textf("−%d", del).Style(style.FontSize(11.5), style.TextColor(style.Palette.Danger))
				})
				action.IconButton(lucide.MoreVertical, a.tr("moreActions"), action.ButtonProps{
					Variant: action.Transparent, Size: action.SizeIconSM, Tooltip: a.tr("moreActions"),
				}).Style(style.Width(26), style.Height(26), style.Padding(0)).Menu(func(m *ui.Menu) {
					overlay.StyleMenu(m)
					isSplit := diffState != nil && diffState.Layout == editor.DiffSplit
					m.Item(a.tr("splitDiff")).Checked(isSplit).Disabled(diffState == nil).OnClick(func() {
						if diffState != nil {
							diffState.Layout = editor.DiffSplit
							a.bump()
						}
					})
					m.Item(a.tr("unifiedDiff")).Checked(!isSplit).Disabled(diffState == nil).OnClick(func() {
						if diffState != nil {
							diffState.Layout = editor.DiffUnified
							a.bump()
						}
					})
				})
			})
			ui.Row().Style(style.Width(style.Fill), style.Height(38), style.Align(style.Center), style.Padding(0, 12)).Children(func() {
				action.SegmentedControl(a.panelSig, []string{a.tr("diff"), a.tr("proposal")}, nil).Label(a.tr("changeView"))
			})
			layout.Divider()
			ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
				p := a.panelSig.Get()
				if !isPending && a.sideDiffBinary {
					display.TextMuted(a.tr("fileBinaryPreview")).Style(style.Padding(16))
				} else if !isPending && a.sideDiffLoading && diffState == nil {
					display.TextMuted(a.tr("loadingFilePreview")).Style(style.Padding(16))
				} else if p == 0 {
					if diffState != nil {
						components.EditorDiff(diffState)
					}
				} else if codeState != nil {
					components.Editor(codeState)
				}
			})
			if isPending && a.snap.Approval != "" {
				layout.Divider()
				a.sideReviewApprovalSection()
			}
		})
	})
}

func (a *app) sideReviewApprovalSection() {
	ui.Column().Style(style.Width(style.Fill), style.Padding(12, 14), style.Gap(10)).Children(func() {
		statusLabel, statusColor := a.tr("statusWaiting"), style.Palette.Warning
		if a.snap.Session.Status == "unknown" {
			statusLabel, statusColor = a.tr("statusUnknown"), style.Palette.Danger
		}
		ui.Row().Style(style.Align(style.Center), style.Gap(7)).Children(func() {
			display.StatusDot(statusColor)
			display.Text(statusLabel).Style(style.FontSize(12), style.FontWeight(style.Medium), style.TextColor(statusColor))
		})
		if a.snap.Arguments != "" {
			layout.Card(layout.CardProps{Surface: layout.CardSubtle, Flat: true}).Style(style.Padding(8, 10)).Children(func() {
				display.Text(a.snap.Arguments).Selectable().Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.MaxLines(3), style.Ellipsis("…"))
			})
		}
		ui.Row().Style(style.Gap(8), style.Wrap(true)).Children(func() {
			approve := a.tr("approveOnce")
			if a.snap.Session.Status == "unknown" {
				approve = a.tr("approveVerified")
			}
			action.Button(approve, action.ButtonProps{Variant: action.Primary, Size: action.SizeMD}).Disabled(a.busy).OnClick(func() {
				task := a.snap.Approval
				a.load(a.snap.Session.ID, "", func(ctx context.Context) error { return a.c.Decide(ctx, task, true) })
			})
			if a.snap.Session.Status != "unknown" {
				if _, ok := a.c.(client.SessionModeClient); ok {
					action.Button(a.tr("trustSession"), action.ButtonProps{Variant: action.Secondary, Size: action.SizeMD}).Disabled(a.busy).OnClick(a.applySessionTrust).Tooltip(a.tr("trustSessionTip"))
				}
			}
			action.Button(a.tr("reject"), action.ButtonProps{Variant: action.Tertiary, Size: action.SizeMD}).Disabled(a.busy).OnClick(func() {
				task := a.snap.Approval
				a.load(a.snap.Session.ID, "", func(ctx context.Context) error { return a.c.Decide(ctx, task, false) })
			})
		})
	})
}

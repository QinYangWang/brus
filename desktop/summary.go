package desktop

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/display"
	"github.com/QinYangWang/brus/components/field"
	"github.com/QinYangWang/brus/components/layout"
	"github.com/QinYangWang/brus/components/nav"
	"github.com/QinYangWang/brus/components/phosphor"
	dcomp "github.com/QinYangWang/brus/desktop/components"
	"github.com/QinYangWang/brus/durable"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

type sourceItem struct {
	name, body string
	url        bool
}

// promptSources extracts the attachments and web links recorded in user
// messages of the current snapshot. Nothing synthetic is added.
func promptSources(entries []durable.Entry) []sourceItem {
	var out []sourceItem
	seen := map[string]bool{}
	add := func(s sourceItem) {
		key := s.name
		if !seen[key] {
			seen[key] = true
			out = append(out, s)
		}
	}
	const start, end = "--- 附件 \"", "\" ---\n"
	const tail = "\n--- 附件结束 ---"
	for _, entry := range entries {
		if entry.Message.Role != "user" {
			continue
		}
		rest := entry.Message.Content
		for {
			i := strings.Index(rest, start)
			if i < 0 {
				break
			}
			rest = rest[i+len(start):]
			j := strings.Index(rest, end)
			if j < 0 {
				break
			}
			name := strings.ReplaceAll(rest[:j], `\"`, `"`)
			rest = rest[j+len(end):]
			k := strings.Index(rest, tail)
			if k < 0 {
				break
			}
			add(sourceItem{name: name, body: rest[:k]})
			rest = rest[k+len(tail):]
		}
		for _, field := range strings.Fields(entry.Message.Content) {
			if strings.HasPrefix(field, "https://") || strings.HasPrefix(field, "http://") {
				u := strings.TrimRight(field, ".,;，。；)")
				add(sourceItem{name: u, body: u, url: true})
			}
		}
	}
	slices.Reverse(out)
	return out
}

// changeLineStats computes simple +/- line counts between original and proposed text.
func changeLineStats(ch *durable.Change) (int, int) {
	if ch == nil {
		return 0, 0
	}
	if ch.Original == ch.Proposed {
		return 0, 0
	}
	oldLines := strings.Split(ch.Original, "\n")
	newLines := strings.Split(ch.Proposed, "\n")
	p := 0
	for p < len(oldLines) && p < len(newLines) && oldLines[p] == newLines[p] {
		p++
	}
	q := 0
	for len(oldLines)-q > p && len(newLines)-q > p && oldLines[len(oldLines)-1-q] == newLines[len(newLines)-1-q] {
		q++
	}
	del := max(0, len(oldLines)-p-q)
	added := max(0, len(newLines)-p-q)
	if ch.Original == "" {
		del = 0
	}
	if ch.Proposed == "" {
		added = 0
	}
	return added, del
}

func (a *app) setSideTab(tab string) {
	if tab == "" {
		tab = "新标签页"
	}
	key := canonicalSideTab(tab)
	for _, t := range a.sideTabs {
		if canonicalSideTab(t) == key {
			a.sideTab = t
			return
		}
	}
	a.sideTab = tab
	a.sideTabs = append(a.sideTabs, tab)
}

func (a *app) closeSideTabAt(index int) {
	if index < 0 || index >= len(a.sideTabs) {
		return
	}
	closing := a.sideTabs[index]
	a.sideTabs = append(a.sideTabs[:index], a.sideTabs[index+1:]...)
	if closing != a.sideTab {
		return
	}
	a.sideView = nil
	a.sideURL = ""
	if len(a.sideTabs) == 0 {
		a.sideOpen = false
		a.sideTab = ""
		return
	}
	next := min(index, len(a.sideTabs)-1)
	a.sideTab = a.sideTabs[next]
}

// newSideTab appends a fresh "新标签页" tab (numbered 2, 3, ... when duplicates exist).
func (a *app) newSideTab() {
	name := "新标签页"
	for n := 2; ; n++ {
		used := false
		for _, t := range a.sideTabs {
			if t == name {
				used = true
				break
			}
		}
		if !used {
			break
		}
		name = "新标签页 " + strconv.Itoa(n)
	}
	a.setSideTab(name)
}

func (a *app) openSideTab(tab string) {
	a.sideOpen = true
	a.summaryOpen = false
	a.setSideTab(tab)
	a.sideView = nil
	a.sideURL = ""
}

func (a *app) openSideSource(src sourceItem) {
	a.sideOpen = true
	a.setSideTab("文件")
	if src.url {
		a.sideView = nil
		a.sideURL = src.body
		return
	}
	a.sideURL = ""
	a.sideView = &editor.State{Buffer: editor.NewBuffer(src.body), ReadOnly: true}
}

func (a *app) toggleSummary() {
	a.summaryOpen = !a.summaryOpen
	if a.summaryOpen {
		a.sideOpen = false
	}
}

func (a *app) toggleSide() {
	a.sideOpen = !a.sideOpen
	if a.sideOpen {
		a.summaryOpen = false
		if len(a.sideTabs) == 0 {
			a.setSideTab(a.sideTab)
		} else {
			a.sideTab = a.sideTabs[0]
		}
	}
}

// summaryPanel renders the reference "摘要" pane on the right.
func (a *app) summaryPanel() {

	layout.Panel().Style(style.Width(336), style.Height(style.Percent(100))).Children(func() {
		layout.Toolbar(18, true).Children(func() {
			ui.Dynamic(func() {
				a.rev.Get()
				display.Text(a.tr("summary")).Style(style.FontSize(13), style.FontWeight(style.Medium), style.Grow(1))
				action.IconButton(phosphor.Summary, a.tr("closeSummary"), action.ButtonProps{Variant: action.Transparent, Size: action.SizeMD}).OnClick(func() {
					a.summaryOpen = false
					a.bump()
				})
				action.IconButton(phosphor.Details, a.tr("rightSidebar"), action.ButtonProps{Variant: action.Transparent, Size: action.SizeMD}).OnClick(func() {
					a.openSideTab(a.sideTab)
					a.bump()
				})
			})
		})
		layout.ScrollArea().Style(style.Padding(14, 18)).Children(func() {
			ui.Dynamic(func() {
				a.rev.Get()
				s := a.snap.Session
				ui.Column().Style(style.Width(style.Fill), style.Gap(18)).Children(func() {
					if s.Status == "failed" && a.notice != "" {
						layout.Card(layout.CardProps{Surface: layout.CardSubtle}).Style(style.Padding(10)).Children(func() {
							display.Text(a.tr("runFailed")).Style(style.FontSize(12), style.FontWeight(style.Bold), style.TextColor(style.Palette.Danger))
							display.Text(a.notice).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted)).Selectable()
						})
					}
					// Changes
					ui.Column().Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
						display.Text(a.tr("changes")).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Margin(0, 0, 2, 0))
						if a.snap.Change != nil {
							added, del := changeLineStats(a.snap.Change)
							b := action.RowButton(a.tr("changes")).Tooltip(a.tr("viewChanges"))
							b.Children(func() {
								display.IconMuted(phosphor.Git, 16)
								name := s.Workspace
								if name == "" {
									name = filepath.Base(a.snap.Change.Path)
								}
								display.Text(name+a.tr("changeSuffix")).Style(style.FontSize(12.5), style.Grow(1), style.MinWidth(0), style.MaxLines(1), style.Ellipsis("…"))
								display.Textf("+%d", added).Style(style.FontSize(12), style.TextColor(style.Palette.Success))
								display.Textf("-%d", del).Style(style.FontSize(12), style.TextColor(style.Palette.Danger))
							})
							b.OnClick(func() {
								a.openSideTab("changes")
								a.bump()
							})
							display.Text(a.snap.Change.Path).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.Padding(0, 0, 0, 28), style.MaxLines(1), style.Ellipsis("…"))
						} else {
							display.TextMuted(a.tr("noChanges"))
						}
					})
					// Outputs
					ui.Column().Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
						ui.Row().Style(style.Align(style.Center)).Children(func() {
							display.Text(a.tr("outputs")).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Grow(1))
							action.IconButton(phosphor.Plus, a.tr("exportMD")).Disabled(len(a.snap.Entries) == 0).OnClick(a.exportTranscript)
						})
						lastAssistant := ""
						for i := len(a.snap.Entries) - 1; i >= 0; i-- {
							if a.snap.Entries[i].Message.Role == "assistant" && a.snap.Entries[i].Message.Content != "" {
								lastAssistant = a.snap.Entries[i].Message.Content
								break
							}
						}
						if lastAssistant == "" {
							display.TextMuted(a.tr("createOutput"))
						} else {
							b := action.RowButton(a.tr("lastReply"))
							b.Children(func() {
								display.IconMuted(phosphor.Folder, 14)
								display.Text(strings.ReplaceAll(lastAssistant, "\n", " ")).Style(style.FontSize(12), style.Grow(1), style.MinWidth(0), style.MaxLines(1), style.Ellipsis("…"))
							})
							b.OnClick(func() {
								a.openSideTab("output")
								a.bump()
							})
						}
					})
					// Sources
					sources := promptSources(a.snap.Entries)
					ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
						ui.Row().Style(style.Align(style.Center)).Children(func() {
							display.Text(a.tr("sources")).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Grow(1))
							action.IconButton(phosphor.Plus, a.tr("addSource")).Disabled(a.busy || a.picking).OnClick(a.attach)
						})
						if len(sources) == 0 {
							display.TextMuted(a.tr("noSources"))
						}
						for i := 0; i < min(len(sources), 6); i++ {
							src := sources[i]
							icon := phosphor.Folder
							if src.url {
								icon = phosphor.Link
							}
							b := action.RowButton(a.tr("sources") + ":" + src.name).Tooltip(src.name)
							b.Children(func() {
								display.IconMuted(icon, 14)
								display.Text(src.name).Style(style.FontSize(12), style.TextColor(style.Palette.Text), style.MinWidth(0), style.MaxLines(1), style.Ellipsis("…"))
							})
							b.OnClick(func() {
								a.openSideSource(src)
								a.bump()
							})
						}
						if len(sources) > 6 {
							vb := action.ButtonSlot(a.tr("viewAll"), action.ButtonProps{Variant: action.Transparent, Size: action.SizeMD}).Style(style.Justify(style.Start), style.Padding(0, 4))
							vb.Children(func() {
								display.IconMuted(phosphor.Link, 13)
								display.TextMuted(a.tr("viewAll"))
							})
							vb.OnClick(func() {
								a.openSideTab("files")
								a.bump()
							})
						}
					})
					ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
						display.Text(a.tr("sessionInfo")).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Margin(0, 0, 2, 0))
						a.inspectorField(a.tr("workspace"), s.Workspace)
						a.inspectorField(a.tr("model"), s.Model)
						a.inspectorField(a.tr("status"), a.statusName(s.Status))
						display.Textf(a.tr("usageSummaryFmt"), a.snap.Usage.Input+a.snap.Usage.Output, a.snap.Usage.Input, a.snap.Usage.Output).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted))
						if s.Parent != "" {
							action.Button(a.tr("backToParent"), action.ButtonProps{Variant: action.Transparent, Size: action.SizeMD}).Style(style.Width(style.Fill), style.Justify(style.Start)).OnClick(func() {
								a.openSession(s.Parent)
							})
						}
					})
				})
			})
		})
	})
}

// sidePanel renders the right-hand workspace sidebar with tabs and an opener grid.
func (a *app) sidePanel(width func() float32) {

	if len(a.sideTabs) == 0 && a.sideOpen {
		a.setSideTab(a.sideTab)
	}
	if a.sideTab == "" && len(a.sideTabs) > 0 {
		a.sideTab = a.sideTabs[0]
	}
	layout.Panel().Style(style.Width(width), style.Height(style.Percent(100))).Children(func() {
		layout.Toolbar(12, true).Children(func() {
			layout.ScrollAreaX().Children(func() {
				ui.Dynamic(func() {
					a.rev.Get()
					ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
						for i, name := range a.sideTabs {
							i, name := i, name
							label := a.sideTabLabel(name)
							nav.WorkspaceTab(label, a.tr("closeTabKey")+strconv.Itoa(i), a.tr("closeTabPrefix")+label, name == a.sideTab,
								func() { a.setSideTab(name); a.bump() }, func() { a.closeSideTabAt(i); a.bump() })
						}
					})
				})
			})
			ui.Dynamic(func() {
				a.rev.Get()
				action.IconButton(phosphor.Plus, a.tr("newTab"), action.ButtonProps{Variant: action.Transparent, Size: action.SizeMD}).Style(style.Width(28), style.Height(28), style.Padding(0)).OnClick(func() {
					a.newSideTab()
					a.bump()
				})
				action.IconButton(phosphor.Details, a.tr("collapseRight"), action.ButtonProps{Variant: action.Transparent, Size: action.SizeMD}).Style(style.Width(28), style.Height(28), style.Padding(0)).OnClick(func() {
					a.sideOpen = false
					a.bump()
				})
			})
		})
		layout.Divider()
		sideTabSig := ui.NewMemo(func() string {
			a.rev.Get()
			return canonicalSideTab(a.sideTab) + ":" + a.locale()
		})
		ui.DynamicOn(sideTabSig.Get, func(string) { a.sideBody(a.sideTab) })
	})
}

func (a *app) sideBody(tab string) {
	id := canonicalSideTab(tab)
	switch {
	case id == "new" || strings.HasPrefix(id, "new:"):
		a.sideHome()
	case id == "changes":
		a.sideChange()
	case id == "inspector":
		a.runInspector()
	case id == "output":
		a.sideOutput()
	case strings.HasPrefix(id, "file:"):
		a.sideFile()
	default:
		a.sideFiles()
	}
}

func (a *app) sideHome() {
	ui.Column().Style(style.Grow(1), style.Width(style.Fill), style.Padding(24), style.Gap(20)).Children(func() {
		field.SearchInput(a.sideQuerySig, a.tr("searchFileOrURL"), field.InputProps{Placeholder: a.tr("searchFileOrURL"), Size: field.InputXL})
		ui.Dynamic(func() {
			a.rev.Get()
			q := strings.TrimSpace(a.sideQuerySig.Get())
			if strings.HasPrefix(q, "http://") || strings.HasPrefix(q, "https://") {
				layout.Card(layout.CardProps{Surface: layout.CardSubtle}).Style(style.Padding(12), style.Gap(8)).Children(func() {
					display.Text(a.tr("link")).Style(style.FontSize(12), style.FontWeight(style.Bold))
					display.Text(q).Style(style.FontSize(12), style.MaxLines(2), style.Ellipsis("…")).Selectable()
					display.Text(a.tr("linkNoFetch")).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted))
					action.Button(a.tr("copyLink"), action.ButtonProps{Variant: action.Secondary, Size: action.SizeMD}).OnClick(func() {
						if err := mygo.Clipboard.Write(transfer.TextData(q)); err != nil {
							a.notice = a.tr("copyFailed") + err.Error()
						} else {
							a.notice = a.tr("linkCopied")
						}
						a.bump()
					})
				})
				return
			}
			display.TextMuted(a.tr("open"))
			cards := []struct {
				label, icon string
				run         func()
			}{
				{a.tr("sideChat"), "chat", func() {
					a.sideOpen = false
					a.promptFocus = true
					a.bump()
				}},
				{a.tr("tabChanges"), "git", func() {
					a.setSideTab("changes")
					a.bump()
				}},
				{a.tr("tabInspector"), "term", func() {
					a.setSideTab("inspector")
					a.bump()
				}},
				{a.tr("tabFiles"), "file", func() {
					a.setSideTab("files")
					a.bump()
				}},
			}
			ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(10)).Children(func() {
				for _, card := range cards {
					card := card
					ic := phosphor.Folder
					switch card.icon {
					case "chat":
						ic = phosphor.MessageSquare
					case "git":
						ic = phosphor.Git
					case "term":
						ic = phosphor.Terminal
					}
					b := action.ButtonSlot(card.label, action.ButtonProps{Variant: action.Tertiary, Size: action.SizeLG}).Style(style.Width(118), style.Height(100), style.Justify(style.Start), style.Align(style.Start), style.Padding(14, 14))
					b.Children(func() {
						ui.Column().Style(style.Height(style.Fill), style.Justify(style.SpaceBetween), style.Align(style.Start)).Children(func() {
							display.Icon(ic, 20).Style(style.TextColor(style.Palette.Text))
							display.Text(card.label).Style(style.FontSize(12.5), style.FontWeight(style.Bold))
						})
					})
					b.OnClick(card.run)
				}
			})
		})
	})
}

func (a *app) sideChange() {
	ui.Dynamic(func() {
		a.rev.Get()
		if a.snap.Change == nil {
			ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(8), style.Padding(24)).Children(func() {
				display.Text(a.tr("noFileChanges")).Style(style.FontSize(13), style.FontWeight(style.Medium))
				display.TextMuted(a.tr("noFileChangeSub"))
			})
			return
		}
		ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Height(46), style.Align(style.Center), style.Padding(0, 14), style.Gap(12)).Children(func() {
				action.SegmentedControl(a.panelSig, []string{a.tr("diff"), a.tr("proposal")}, nil).Label(a.tr("changeView")).Style(style.NoShrink(true))
				added, del := changeLineStats(a.snap.Change)
				ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center), style.Gap(8)).Children(func() {
					display.Text(a.snap.Change.Path).Style(style.Grow(1), style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.MinWidth(0), style.MaxLines(1), style.Ellipsis("…"))
					ui.Row().Style(style.Gap(5), style.NoShrink(true)).Children(func() {
						display.Textf("+%d", added).Style(style.FontSize(12), style.TextColor(style.Palette.Success))
						display.Textf("−%d", del).Style(style.FontSize(12), style.TextColor(style.Palette.Danger))
					})
				})
			})
			layout.Divider()
			ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
				ui.Dynamic(func() {
					p := a.panelSig.Get()
					if p == 0 && a.diff != nil {
						dcomp.EditorDiff(a.diff)
					} else if a.code != nil {
						dcomp.Editor(a.code)
					}
				})
			})
			if a.snap.Approval != "" {
				layout.Divider()
				ui.Column().Style(style.Width(style.Fill), style.Padding(12, 14), style.Gap(10)).Children(func() {
					statusLabel, statusColor := a.tr("statusWaiting"), style.Palette.Warning
					if a.snap.Session.Status == "unknown" {
						statusLabel, statusColor = a.tr("statusUnknown"), style.Palette.Danger
					}
					display.Text(statusLabel).Style(style.FontSize(12.5), style.FontWeight(style.Medium), style.TextColor(statusColor))
					if a.snap.Arguments != "" {
						layout.Card(layout.CardProps{Surface: layout.CardSubtle, Flat: true}).Style(style.Padding(8, 10)).Children(func() {
							display.Text(a.snap.Arguments).Selectable().Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.MaxLines(3), style.Ellipsis("…"))
						})
					}
					ui.Row().Style(style.Gap(10)).Children(func() {
						approve := a.tr("approveOnce")
						if a.snap.Session.Status == "unknown" {
							approve = a.tr("approveVerified")
						}
						action.Button(approve, action.ButtonProps{Variant: action.Primary, Size: action.SizeLG}).Disabled(a.busy).OnClick(func() {
							task := a.snap.Approval
							a.load(a.snap.Session.ID, "", func(ctx context.Context) error { return a.c.Decide(ctx, task, true) })
						})
						action.Button(a.tr("reject"), action.ButtonProps{Variant: action.Tertiary, Size: action.SizeLG}).Disabled(a.busy).OnClick(func() {
							task := a.snap.Approval
							a.load(a.snap.Session.ID, "", func(ctx context.Context) error { return a.c.Decide(ctx, task, false) })
						})
					})
				})
			}
		})
	})
}

func (a *app) sideOutput() {
	ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Padding(18), style.Gap(10)).Children(func() {
		ui.Row().Children(func() {
			display.Text(a.tr("lastReply")).Style(style.FontSize(12), style.FontWeight(style.Bold), style.Grow(1))
			action.Button(a.tr("exportMDBtn"), action.ButtonProps{Variant: action.Secondary, Size: action.SizeMD}).Disabled(func() bool {
				a.rev.Get()
				return len(a.snap.Entries) == 0
			}).OnClick(a.exportTranscript)
		})
		layout.ScrollArea().Children(func() {
			ui.Dynamic(func() {
				a.rev.Get()
				for i := len(a.snap.Entries) - 1; i >= 0; i-- {
					if a.snap.Entries[i].Message.Role == "assistant" && a.snap.Entries[i].Message.Content != "" {
						dcomp.Markdown(a.snap.Entries[i].Message.Content, 0)
						return
					}
				}
				display.TextMuted(a.tr("noAssistantReply"))
			})
		})
	})
}

func (a *app) sideFiles() {
	ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Padding(18), style.Gap(10)).Children(func() {
		ui.Box().Style(style.Width(style.Fill), style.MaxWidth(420)).Children(func() {
			field.SearchInput(a.sideQuerySig, a.tr("searchFiles"), field.InputProps{Placeholder: a.tr("searchFiles"), Size: field.InputMD})
		})
		layout.ScrollArea().Children(func() {
			ui.Dynamic(func() {
				a.rev.Get()
				type fileRow struct {
					label, kind string
					run         func()
				}
				var rows []fileRow
				seen := map[string]bool{}
				if a.snap.Change != nil {
					path := a.snap.Change.Path
					rows = append(rows, fileRow{label: path, kind: a.tr("kindChange"), run: func() {
						a.setSideTab("changes")
						a.bump()
					}})
					seen[path] = true
				}
				for _, task := range a.snap.Tasks {
					p := task.Path
					if p == "" || seen[p] {
						continue
					}
					seen[p] = true
					body, exists := a.fileBody(p)
					pCopy := p
					rows = append(rows, fileRow{label: p, kind: a.tr("kindTaskFile"), run: func() {
						b := body
						if !exists {
							b = a.tr("fileBodyMissing")
						}
						a.setSideTab("file:" + pCopy)
						a.sideView = &editor.State{Buffer: editor.NewBuffer(b), ReadOnly: true}
						a.bump()
					}})
				}
				for _, src := range promptSources(a.snap.Entries) {
					if src.url || seen[src.name] {
						continue
					}
					seen[src.name] = true
					s := src
					rows = append(rows, fileRow{label: s.name, kind: a.tr("kindAttachment"), run: func() {
						a.openSideSource(s)
						a.bump()
					}})
				}
				q := strings.TrimSpace(a.sideQuerySig.Get())
				ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
					shown := 0
					for _, row := range rows {
						if q != "" && !strings.Contains(strings.ToLower(row.label), strings.ToLower(q)) {
							continue
						}
						shown++
						r := row
						b := action.RowButton(a.tr("tabFiles") + ":" + r.label).Tooltip(r.label)
						b.Children(func() {
							display.IconMuted(phosphor.Folder, 15)
							display.Text(r.label).Style(style.FontSize(12.5), style.Grow(1), style.MinWidth(0), style.MaxLines(1), style.Ellipsis("…"))
							display.Text(r.kind).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
						})
						b.OnClick(r.run)
					}
					if shown == 0 {
						display.TextMuted(a.tr("noFiles"))
					}
				})
			})
		})
	})
}

// fileBody finds the best real content known for path from the snapshot.
func (a *app) fileBody(path string) (string, bool) {
	if a.snap.Change != nil && a.snap.Change.Path == path {
		return a.snap.Change.Proposed, true
	}
	for _, src := range promptSources(a.snap.Entries) {
		if src.name == path || filepath.Base(src.name) == filepath.Base(path) {
			return src.body, true
		}
	}
	return "", false
}

func (a *app) sideFile() {
	ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Padding(12), style.Gap(8)).Children(func() {
		ui.Row().Children(func() {
			action.Button(a.tr("backToFiles"), action.ButtonProps{Variant: action.Secondary, Size: action.SizeMD}).OnClick(func() {
				a.setSideTab("files")
				a.sideView = nil
				a.bump()
			})
			display.Text(func() string {
				a.rev.Get()
				id := canonicalSideTab(a.sideTab)
				return strings.TrimPrefix(id, "file:")
			}).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Grow(1), style.MinWidth(0), style.MaxLines(1), style.Ellipsis("…"), style.Margin(0, 0, 0, 8))
		})
		ui.Dynamic(func() {
			a.rev.Get()
			if a.sideView != nil {
				dcomp.Editor(a.sideView)
			}
		})
	})
}

func (a *app) exportTranscript() {
	if len(a.snap.Entries) == 0 {
		return
	}
	title := a.conversationTitle()
	name := strings.Map(func(r rune) rune {
		if strings.ContainsRune(`/\\:*?"<>|\n`, r) {
			return '-'
		}
		return r
	}, title)
	var b strings.Builder
	b.WriteString("# " + title + "\n\n")
	for _, e := range a.snap.Entries {
		if e.Message.Role == "user" || e.Message.Role == "assistant" {
			b.WriteString("## " + a.roleName(e.Message.Role) + "\n\n" + e.Message.Content + "\n\n")
		}
	}
	dialogTitle := a.tr("exportMD")
	errPrefix := a.tr("exportFailed")
	okPrefix := a.tr("exportedTo")
	go func() {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: a.window, Title: dialogTitle, DefaultPath: name + ".md"})
		if err != nil || path == "" {
			return
		}
		err = os.WriteFile(path, []byte(b.String()), 0o600)
		if a.dispatch != nil {
			a.dispatch(func() {
				if err != nil {
					a.notice = errPrefix + err.Error()
				} else {
					a.notice = okPrefix + path
				}
				a.bump()
			})
		}
	}()
}

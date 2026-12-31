package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/client"
	"github.com/QinYangWang/brus/components"
	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/display"
	"github.com/QinYangWang/brus/components/field"
	"github.com/QinYangWang/brus/components/layout"
	"github.com/QinYangWang/brus/components/lucide"
	"github.com/QinYangWang/brus/components/nav"
	"github.com/QinYangWang/brus/components/overlay"
	"github.com/QinYangWang/brus/components/theme"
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
	const start, end = "--- Attachment \"", "\" ---\n"
	const tail = "\n--- End of attachment ---"
	for _, entry := range entries {
		if entry.Kind == "compaction" || entry.Message == nil || entry.Message.GetRole() != "user" {
			continue
		}
		content := ai.MessageText(entry.Message)
		rest := content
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
		for _, field := range strings.Fields(content) {
			if strings.HasPrefix(field, "https://") || strings.HasPrefix(field, "http://") {
				u := strings.TrimRight(field, ".,;，。；)")
				add(sourceItem{name: u, body: u, url: true})
			}
		}
	}
	slices.Reverse(out)
	return out
}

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

func formatCompactTokens(n int) string {
	if n >= 1_000_000 {
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	}
	if n >= 1_000 {
		return fmt.Sprintf("%.1fk", float64(n)/1_000)
	}
	return strconv.Itoa(n)
}

func (a *app) sideShowingChange() bool {
	return a.snap.Change != nil && a.sideDiffPath == ""
}

func (a *app) setSideTab(tab string) {
	if tab == "" {
		tab = "new"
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
	closingKey := canonicalSideTab(closing)
	a.closeTerminal(closingKey)
	a.sideTabs = append(a.sideTabs[:index], a.sideTabs[index+1:]...)
	if closing != a.sideTab {
		return
	}
	if closingKey == "files" {
		a.sideFileReqSeq++
		a.sideView = nil
		a.sideURL = ""
		a.sideSelectedFile = ""
	}
	if len(a.sideTabs) == 0 {
		a.sideOpen = false
		a.sideTab = ""
		return
	}
	next := min(index, len(a.sideTabs)-1)
	a.sideTab = a.sideTabs[next]
}

func (a *app) newSideTab() {
	name := "new"
	for n := 2; ; n++ {
		used := false
		for _, t := range a.sideTabs {
			if canonicalSideTab(t) == name {
				used = true
				break
			}
		}
		if !used {
			break
		}
		name = "new:" + strconv.Itoa(n)
	}
	a.setSideTab(name)
}

func (a *app) openSideTab(tab string) {
	a.sideOpen = true
	a.summaryOpen = false
	a.setSideTab(tab)
}

func (a *app) openSideFilesList() {
	a.openSideTab("files")
}

func (a *app) openSideSource(src sourceItem) {
	a.sideFileReqSeq++
	a.openSideTab("files")
	if src.url {
		a.sideSelectedFile = src.name
		a.sideView = nil
		a.sideURL = src.body
		return
	}
	a.sideSelectedFile = src.name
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

func (a *app) ensureTerminal(key string) *components.TerminalSession {
	if a.sideTerms == nil {
		a.sideTerms = map[string]*components.TerminalSession{}
	}
	if sess := a.sideTerms[key]; sess != nil {
		return sess
	}
	dir := a.terminalDir()
	factory := a.newTerminal
	if factory == nil {
		factory = func(d string) (*components.TerminalSession, error) {
			return components.NewTerminalSession(d, func(int) {
				if a.dispatch != nil {
					a.dispatch(a.bump)
				}
			})
		}
	}
	sess, err := factory(dir)
	if err != nil {
		sess = components.NewMockTerminalSession(a.tr("tabTerminal"), dir, a.tr("terminalUnavailable")+" "+err.Error(), nil)
	}
	a.sideTerms[key] = sess
	return sess
}

func (a *app) restartTerminal(key string) {
	a.closeTerminal(key)
	a.ensureTerminal(key)
	a.bump()
}

func (a *app) closeTerminal(key string) {
	if a.sideTerms == nil {
		return
	}
	if sess, ok := a.sideTerms[key]; ok {
		delete(a.sideTerms, key)
		sess.Close()
	}
}

func (a *app) closeAllTerminals() {
	for k, sess := range a.sideTerms {
		delete(a.sideTerms, k)
		sess.Close()
	}
}

func (a *app) terminalDir() string {
	if cwd, err := os.Getwd(); err == nil {
		return cwd
	}
	if home, err := os.UserHomeDir(); err == nil {
		return home
	}
	return ""
}

func isTerminalTab(id string) bool {
	return id == "terminal" || strings.HasPrefix(id, "terminal:")
}

func (a *app) sideTabIcon(tab string) *ui.SVG {
	id := canonicalSideTab(tab)
	switch {
	case isTerminalTab(id):
		return lucide.Terminal
	case id == "files":
		return lucide.FileText
	case id == "review":
		return lucide.FileDiff
	case strings.HasPrefix(id, "file:"), id == "output":
		return lucide.FileText
	default:
		return nil
	}
}

func (a *app) sideTabDisplayLabel(tab string) string {
	id := canonicalSideTab(tab)
	if isTerminalTab(id) && a.sideTerms != nil {
		if sess := a.sideTerms[id]; sess != nil {
			if sess.Title != nil {
				if t := strings.TrimSpace(sess.Title.Peek()); t != "" {
					return t
				}
			}
			if sess.Dir != nil {
				if d := strings.TrimSpace(sess.Dir.Peek()); d != "" {
					if base := filepath.Base(d); base != "" && base != "." && base != "/" {
						return base
					}
				}
			}
		}
	}
	return a.sideTabLabel(tab)
}

func (a *app) summaryFileCount() int {
	seen := map[string]bool{}
	if a.snap.Change != nil && a.snap.Change.Path != "" {
		seen[a.snap.Change.Path] = true
	}
	for _, task := range a.snap.Tasks {
		if task.Path != "" {
			seen[task.Path] = true
		}
	}
	for _, src := range promptSources(a.snap.Entries) {
		if !src.url && src.name != "" {
			seen[src.name] = true
		}
	}
	return len(seen)
}

func (a *app) summaryPanel() {
	a.init()
	layout.Panel().Style(style.Width(336), style.Height(style.Percent(100))).Children(func() {
		layout.Toolbar(18, true).Children(func() {
			ui.Dynamic(func() {
				a.rev.Get()
				display.Text(a.tr("summary")).Style(style.FontSize(13), style.FontWeight(style.Semibold), style.Grow(1))
				action.IconButton(lucide.Summary, a.tr("closeSummary"), action.ButtonProps{Variant: action.Transparent, Size: action.SizeMD, Selected: true}).OnClick(func() {
					a.summaryOpen = false
					a.bump()
				})
				action.IconButton(lucide.Details, a.tr("rightSidebar"), action.ButtonProps{Variant: action.Transparent, Size: action.SizeMD}).OnClick(func() {
					a.openSideTab(a.sideTab)
					a.bump()
				})
			})
		})
		layout.ScrollArea().Style(style.Padding(10, 12, 18), style.Gap(10)).Children(func() {
			a.summaryGit()
			ui.Dynamic(func() {
				a.rev.Get()
				s := a.snap.Session
				rawInTokens, cachedTokens, outTokens := a.snap.Usage.Input, a.snap.Usage.CachedInput, a.snap.Usage.Output
				newInTokens := rawInTokens
				if cachedTokens > 0 && cachedTokens <= rawInTokens {
					newInTokens = rawInTokens - cachedTokens
				} else {
					cachedTokens = 0
				}
				billedTokens := newInTokens + outTokens

				sources := promptSources(a.snap.Entries)
				fileCount := a.summaryFileCount()
				inRatio := float32(0)
				inPct, outPct, cachePct := 0, 0, 0
				if billedTokens > 0 {
					inRatio = float32(newInTokens) / float32(billedTokens)
					inPct = (newInTokens*100 + billedTokens/2) / billedTokens
					outPct = (outTokens*100 + billedTokens/2) / billedTokens
				}
				cacheRatio := float32(0)
				if cachedTokens > 0 && rawInTokens > 0 {
					cacheRatio = float32(cachedTokens) / float32(rawInTokens)
					cachePct = (cachedTokens*100 + rawInTokens/2) / rawInTokens
				}
				railRatio := inRatio
				if billedTokens == 0 {
					railRatio = -1
				}
				costText := ""
				if a.snap.Usage.CostUSD > 0 {
					costText = fmt.Sprintf("$%.4f", a.snap.Usage.CostUSD)
				}
				inputLegend := a.tr("inputShort") + " " + formatCompactTokens(newInTokens)
				if cachedTokens > 0 {
					inputLegend += " · " + a.tr("cachedShort") + " " + formatCompactTokens(cachedTokens)
				}

				ui.Column().Style(style.Width(style.Fill), style.Gap(10)).Children(func() {
					if s.Status == "failed" && (a.notice != "" || a.snap.Error != "") {
						msg := a.notice
						if msg == "" {
							msg = a.modelError(a.snap.Error)
						}
						layout.Card(layout.CardProps{Surface: layout.CardDanger, Flat: true}).Style(style.Width(style.Fill), style.Padding(10, 12), style.Gap(4)).Children(func() {
							display.Text(a.tr("runFailed")).Style(style.FontSize(12), style.FontWeight(style.Semibold), style.TextColor(style.Palette.Danger))
							display.Text(msg).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted)).Selectable()
						})
					}

					a.summaryActivities()
					components.ContextUsageHeader(components.ContextUsageHeaderProps{
						TotalText: formatCompactTokens(billedTokens), UnitText: a.tr("tokensUnit"),
						CostText: costText, StatusText: a.statusName(s.Status),
						InputLegend:  inputLegend,
						OutputLegend: a.tr("outputShort") + " " + formatCompactTokens(outTokens),
						InputRatio:   railRatio,
						ExportLabel:  a.tr("exportMD"), MoreLabel: a.tr("moreOptions"),
						ExportDisabled: len(a.snap.Entries) == 0, OnExport: a.exportTranscript,
						MoreMenu: func(m *ui.Menu) {
							overlay.StyleMenu(m)
							m.Item(a.tr("addSource")).Disabled(a.busy || a.picking).OnClick(a.attach)
							if s.Parent != "" {
								m.Item(a.tr("backToParent")).OnClick(func() { a.openSession(s.Parent) })
							}
						},
					})

					ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
						components.LedgerHeader(components.LedgerHeaderProps{Title: a.tr("usage"), Hint: formatCompactTokens(billedTokens)})
						components.LedgerCard(func() {
							components.LedgerRow(components.LedgerRowProps{
								Leading: func() { components.LedgerDot(theme.Colors.BrandSolid) },
								Label:   a.tr("inputShort"), ShowBar: billedTokens > 0, BarRatio: inRatio, BarColor: theme.Colors.BrandSolid,
								Value: formatCompactTokens(newInTokens), Meta: fmt.Sprintf("%d%%", inPct),
							})
							components.LedgerRow(components.LedgerRowProps{
								Leading: func() { components.LedgerDot(theme.Colors.PositiveSolid) },
								Label:   a.tr("outputShort"), ShowBar: billedTokens > 0, BarRatio: 1 - inRatio, BarColor: theme.Colors.PositiveSolid,
								Value: formatCompactTokens(outTokens), Meta: fmt.Sprintf("%d%%", outPct), Divider: true,
							})
							if cachedTokens > 0 {
								components.LedgerRow(components.LedgerRowProps{
									Leading: func() { components.LedgerDot(theme.Colors.EnterpriseSolid) },
									Label:   a.tr("cachedShort"), ShowBar: true, BarRatio: cacheRatio, BarColor: theme.Colors.EnterpriseSolid,
									Value: formatCompactTokens(cachedTokens), Meta: fmt.Sprintf("%d%%", cachePct), Divider: true,
								})
							}
						})
					})

					ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
						components.LedgerHeader(components.LedgerHeaderProps{Title: a.tr("overview")})
						components.LedgerCard(func() {
							components.LedgerRow(components.LedgerRowProps{
								Icon: lucide.FileDiff, Label: a.tr("review"), Chevron: true,
								Trailing: func() {
									if a.snap.Change != nil && (a.sideGit == nil || !a.sideGit.IsRepo) {
										added, deleted := changeLineStats(a.snap.Change)
										summaryLineCounts(added, deleted)
									}
									if a.snap.Approval != "" && a.snap.Change != nil {
										display.StatusDot(style.Palette.Warning)
									}
								},
								OnClick: func() { a.openSideTab("review"); a.bump() },
							})
							fileValue := ""
							if fileCount > 0 {
								fileValue = strconv.Itoa(fileCount)
							}
							components.LedgerRow(components.LedgerRowProps{
								Icon: lucide.FileText, Label: a.tr("tabFiles"), Value: fileValue, Chevron: true, Divider: true,
								OnClick: func() { a.openSideFilesList(); a.bump() },
							})
							components.LedgerRow(components.LedgerRowProps{
								Icon: lucide.Terminal, Label: a.tr("tabTerminal"), Chevron: true, Divider: true,
								OnClick: func() { a.openSideTab("terminal"); a.bump() },
							})
							components.LedgerRow(components.LedgerRowProps{
								Icon: lucide.Code, Label: a.tr("outputs"), Chevron: true, Divider: true,
								OnClick: func() { a.openSideTab("output"); a.bump() },
							})
						})
					})

					if len(sources) > 0 {
						ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
							components.LedgerHeader(components.LedgerHeaderProps{
								Title: a.tr("sources"), Hint: strconv.Itoa(len(sources)),
								Trailing: func() {
									action.IconButton(lucide.Plus, a.tr("addSource"), action.ButtonProps{Variant: action.Transparent, Size: action.SizeIconSM}).Disabled(a.busy || a.picking).OnClick(a.attach)
								},
							})
							components.LedgerCard(func() {
								for i := 0; i < min(len(sources), 6); i++ {
									src := sources[i]
									icon := lucide.FileText
									if src.url {
										icon = lucide.Link
									}
									components.LedgerRow(components.LedgerRowProps{
										Icon: icon, Label: src.name, Chevron: true, Divider: i > 0,
										OnClick: func() { a.openSideSource(src); a.bump() },
									})
								}
							})
							if len(sources) > 6 {
								action.Button(a.tr("viewAll"), action.ButtonProps{Variant: action.Transparent, Size: action.SizeSM, Icon: lucide.Folder}).Style(style.Justify(style.Start), style.Padding(0, 8)).OnClick(func() {
									a.openSideFilesList()
									a.bump()
								})
							}
						})
					}

					wsModel := s.Workspace
					if s.Model != "" {
						if wsModel != "" {
							wsModel += " · "
						}
						wsModel += shortModelName(s.Model)
					}
					if wsModel != "" {
						display.Text(wsModel).Tooltip(s.Model).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.Padding(0, 2), style.Width(style.Fill), style.MaxLines(1), style.Ellipsis("…"))
					}
					if s.Parent != "" {
						action.Button(a.tr("backToParent"), action.ButtonProps{Variant: action.Tertiary, Size: action.SizeSM}).Style(style.Width(style.Fill), style.Justify(style.Start), style.Padding(0, 4)).OnClick(func() {
							a.openSession(s.Parent)
						})
					}
				})
			})
		})
	})
}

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
					ui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
						for i, name := range a.sideTabs {
							i, name := i, name
							label := a.sideTabDisplayLabel(name)
							nav.WorkspaceTab(label, a.tr("closeTabKey")+strconv.Itoa(i), a.tr("closeTabPrefix")+label, canonicalSideTab(name) == canonicalSideTab(a.sideTab),
								func() { a.setSideTab(name); a.bump() }, func() { a.closeSideTabAt(i); a.bump() }, a.sideTabIcon(name))
						}
					})
				})
			})
			ui.Dynamic(func() {
				a.rev.Get()
				action.IconButton(lucide.Plus, a.tr("newTab"), action.ButtonProps{Variant: action.Transparent, Size: action.SizeMD}).Style(style.Width(28), style.Height(28), style.Padding(0)).OnClick(func() {
					a.newSideTab()
					a.bump()
				})
				if activeID := canonicalSideTab(a.sideTab); isTerminalTab(activeID) {
					action.IconButton(lucide.Refresh, a.tr("terminalRestart"), action.ButtonProps{Variant: action.Transparent, Size: action.SizeMD, Tooltip: a.tr("terminalRestart")}).Style(style.Width(28), style.Height(28), style.Padding(0)).OnClick(func() {
						a.restartTerminal(activeID)
					})
				}
				action.IconButton(lucide.Details, a.tr("collapseRight"), action.ButtonProps{Variant: action.Transparent, Size: action.SizeMD}).Style(style.Width(28), style.Height(28), style.Padding(0)).OnClick(func() {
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
		ui.DynamicOn(sideTabSig.Get, func(string) { a.sideBody(a.sideTab, width) })
	})
}

func (a *app) sideBody(tab string, width func() float32) {
	id := canonicalSideTab(tab)
	switch {
	case id == "new" || strings.HasPrefix(id, "new:"):
		a.sideHome()
	case id == "files":
		a.sideFilesPanel(width)
	case id == "review":
		a.sideReviewPanel(width)
	case id == "terminal" || strings.HasPrefix(id, "terminal:"):
		a.sideTerminal(id)
	case id == "output":
		a.sideOutput()
	case strings.HasPrefix(id, "file:"):
		a.sideFile()
	default:
		a.sideHome()
	}
}

func (a *app) sideHome() {
	ui.Column().Style(style.Grow(1), style.Width(style.Fill), style.Padding(20), style.Gap(16)).Children(func() {
		field.SearchInput(a.sideQuerySig, a.tr("searchFileOrURL"), field.InputProps{Placeholder: a.tr("searchFileOrURL"), Size: field.InputXL})
		ui.Dynamic(func() {
			a.rev.Get()
			q := strings.TrimSpace(a.sideQuerySig.Get())
			if strings.HasPrefix(q, "http://") || strings.HasPrefix(q, "https://") {
				layout.Card(layout.CardProps{Surface: layout.CardSubtle, Flat: true}).Style(style.Padding(12), style.Gap(8)).Children(func() {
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
			display.Text(a.tr("open")).Style(style.FontSize(12), style.FontWeight(style.Medium), style.TextColor(style.Palette.TextMuted))
			cards := []struct {
				label string
				icon  *ui.SVG
				run   func()
			}{
				{a.tr("tabFiles"), lucide.FileText, func() {
					a.openSideTab("files")
					a.bump()
				}},
				{a.tr("review"), lucide.FileDiff, func() {
					a.openSideTab("review")
					a.bump()
				}},
				{a.tr("tabTerminal"), lucide.Terminal, func() {
					a.setSideTab("terminal")
					a.bump()
				}},
			}
			ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(10)).Children(func() {
				for _, card := range cards {
					card := card
					b := action.ButtonSlot(card.label, action.ButtonProps{Variant: action.Tertiary, Size: action.SizeLG}).Style(style.Grow(1), style.MinWidth(132), style.Height(96), style.Justify(style.Start), style.Align(style.Start), style.Padding(14))
					b.Children(func() {
						ui.Column().Style(style.Height(style.Fill), style.Justify(style.SpaceBetween), style.Align(style.Start)).Children(func() {
							display.Icon(card.icon, 20).Style(style.TextColor(style.Palette.Text))
							display.Text(card.label).Style(style.FontSize(13), style.FontWeight(style.Medium))
						})
					})
					b.OnClick(card.run)
				}
			})
		})
	})
}

func (a *app) sideTerminal(key string) {
	sess := a.ensureTerminal(key)
	components.TerminalPane(components.TerminalPaneProps{
		Session:         sess,
		FallbackTitle:   a.tr("tabTerminal"),
		ExitedLabel:     a.tr("terminalExited"),
		RestartLabel:    a.tr("terminalRestart"),
		PlaceholderText: a.tr("terminalUnavailable"),
		OnRestart: func() {
			a.restartTerminal(key)
		},
	})
}

func (a *app) sideOutput() {
	ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Padding(18), style.Gap(10)).Children(func() {
		ui.Row().Children(func() {
			display.Text(a.tr("lastReply")).Style(style.FontSize(12.5), style.FontWeight(style.Medium), style.Grow(1))
			action.Button(a.tr("exportMDBtn"), action.ButtonProps{Variant: action.Secondary, Size: action.SizeMD}).Disabled(func() bool {
				a.rev.Get()
				return len(a.snap.Entries) == 0
			}).OnClick(a.exportTranscript)
		})
		layout.ScrollArea().Children(func() {
			ui.Dynamic(func() {
				a.rev.Get()
				for _, task := range a.snap.Tasks {
					if task.CallID == "command:"+a.snap.Session.Run {
						display.Text(task.Output)
						return
					}
				}
				for i := len(a.snap.Entries) - 1; i >= 0; i-- {
					if msg := a.snap.Entries[i].Message; msg != nil && msg.GetRole() == "assistant" {
						if text := ai.MessageText(msg); text != "" {
							components.Markdown(text, 0)
							return
						}
					}
				}
				display.TextMuted(a.tr("noAssistantReply"))
			})
		})
	})
}

func (a *app) normalizePreviewPath(raw string) string {
	if raw == "" {
		return ""
	}
	p := raw
	if filepath.IsAbs(p) {
		if roots := a.workspaceRoots(); len(roots) > 0 {
			root := filepath.Clean(roots[0])
			if rel, err := filepath.Rel(root, filepath.Clean(p)); err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel) {
				p = rel
			}
		}
	}
	p = strings.ReplaceAll(filepath.ToSlash(p), "\\", "/")
	for strings.HasPrefix(p, "./") {
		p = strings.TrimPrefix(p, "./")
	}
	return p
}

func isBinaryPreviewBytes(b []byte) bool {
	n := min(len(b), 8000)
	return bytes.IndexByte(b[:n], 0) >= 0
}

func previewUTF8Prefix(b []byte, maxBytes int) string {
	if len(b) <= maxBytes {
		return string(b)
	}
	cut := b[:maxBytes]
	for len(cut) > 0 && !utf8.Valid(cut) {
		cut = cut[:len(cut)-1]
	}
	return string(cut)
}

func readPreviewRootBytes(rootFS *os.Root, relPath string, limit int) ([]byte, fs.FileInfo, error) {
	f, err := rootFS.Open(filepath.FromSlash(relPath))
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, info, fmt.Errorf("%s is not a regular file", relPath)
	}
	data, err := io.ReadAll(io.LimitReader(f, int64(limit)))
	if err != nil {
		return nil, info, err
	}
	return data, info, nil
}

func (a *app) resolveSidePreview(rawPath string, maxLocalBytes int) (body string, binary bool, found bool) {
	a.init()
	path := a.normalizePreviewPath(rawPath)
	if path == "" {
		return "", false, false
	}
	ws := a.currentWorkspaceName()
	if a.sideGitDiffs != nil {
		if fc, diffCached := a.sideGitDiffs[ws+"\x00"+path]; diffCached {
			if fc.Status == durable.GitStatusDeleted {
				return "", false, false
			}
			if fc.Binary {
				return "", true, true
			}
			return fc.Proposed, false, true
		}
	}
	if a.sideGit != nil {
		for _, fc := range a.sideGit.Files {
			if filepath.ToSlash(fc.Path) == path {
				if fc.Status == durable.GitStatusDeleted {
					break
				}
				if fc.Binary {
					return "", true, true
				}
				if fc.Loaded || fc.Proposed != "" {
					return fc.Proposed, false, true
				}
				break
			}
		}
	}
	if a.snap.Change != nil && a.normalizePreviewPath(a.snap.Change.Path) == path {
		return a.snap.Change.Proposed, false, true
	}
	sources := promptSources(a.snap.Entries)
	for _, src := range sources {
		if !src.url && (src.name == path || a.normalizePreviewPath(src.name) == path) {
			return src.body, false, true
		}
	}
	roots := a.workspaceRoots()
	if len(roots) > 0 && !filepath.IsAbs(path) && !strings.HasPrefix(path, "/") {
		if rootFS, err := os.OpenRoot(filepath.Clean(roots[0])); err == nil {
			data, info, rerr := readPreviewRootBytes(rootFS, path, maxLocalBytes+1)
			_ = rootFS.Close()
			if rerr == nil {
				if isBinaryPreviewBytes(data) || bytes.IndexByte(data, 0) >= 0 {
					return "", true, true
				}
				if maxLocalBytes < (1<<20) && (info.Size() > int64(maxLocalBytes) || len(data) > maxLocalBytes) {
					return "", false, false
				}
				return previewUTF8Prefix(data, maxLocalBytes), false, true
			}
		}
	}
	for i := len(a.snap.Entries) - 1; i >= 0; i-- {
		am, ok := ai.AsAssistant(a.snap.Entries[i].Message)
		if !ok {
			continue
		}
		calls := am.ToolCalls()
		for j := len(calls) - 1; j >= 0; j-- {
			call := calls[j]
			if call.Name != "Write" && call.Name != "write" {
				continue
			}
			args := call.Arguments
			if args == nil {
				_ = json.Unmarshal([]byte(call.RawArguments()), &args)
			}
			callPath, _ := args["path"].(string)
			if callPath != "" && a.normalizePreviewPath(callPath) == path {
				if content, _ := args["content"].(string); content != "" {
					return content, false, true
				}
			}
		}
	}
	for _, src := range sources {
		if !src.url && filepath.Base(src.name) == filepath.Base(path) {
			return src.body, false, true
		}
	}
	return "", false, false
}

func (a *app) fileBody(rawPath string) (string, bool) {
	body, binary, ok := a.resolveSidePreview(rawPath, 512*1024)
	if !ok || binary {
		return "", false
	}
	return body, true
}

func (a *app) openSideFilePreview(path string) {
	a.init()
	a.sideFileReqSeq++
	reqSeq := a.sideFileReqSeq
	normPath := a.normalizePreviewPath(path)
	a.openSideTab("files")
	a.sideSelectedFile = path
	a.sideURL = ""
	setView := func(text string) {
		a.sideView = &editor.State{Buffer: editor.NewBuffer(text), ReadOnly: true}
	}
	if body, binary, ok := a.resolveSidePreview(normPath, 1<<20); ok {
		if binary {
			setView(a.tr("fileBinaryPreview"))
		} else {
			setView(body)
		}
		return
	}
	if gc, ok := a.c.(client.WorkspaceGitClient); ok {
		if ws := a.currentWorkspaceName(); ws != "" && normPath != "" && !filepath.IsAbs(normPath) && !strings.HasPrefix(normPath, "/") {
			setView(a.tr("loadingFilePreview"))
			a.runAsync(func() {
				ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				defer cancel()
				wf, err := gc.WorkspaceReadFile(ctx, ws, normPath)
				a.runOnUI(func() {
					if reqSeq != a.sideFileReqSeq || a.sideSelectedFile != path {
						return
					}
					if err != nil {
						setView(a.tr("fileBodyMissing"))
					} else if wf.Binary {
						setView(a.tr("fileBinaryPreview"))
					} else {
						setView(wf.Content)
					}
					a.bump()
				})
			})
			return
		}
	}
	setView(a.tr("fileBodyMissing"))
}

func (a *app) sideFile() {
	ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Height(40), style.Align(style.Center), style.Padding(0, 10), style.Gap(8)).Children(func() {
			action.IconButton(lucide.ChevronLeft, a.tr("backToFiles"), action.ButtonProps{
				Variant: action.Transparent, Size: action.SizeIconSM, Tooltip: a.tr("backToFiles"),
			}).OnClick(func() {
				a.openSideFilesList()
				a.bump()
			})
			display.Text(func() string {
				a.rev.Get()
				id := canonicalSideTab(a.sideTab)
				return strings.TrimPrefix(id, "file:")
			}).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Grow(1), style.MinWidth(0), style.MaxLines(1), style.Ellipsis("…"))
		})
		layout.Divider()
		ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
			ui.Dynamic(func() {
				a.rev.Get()
				if a.sideView != nil {
					components.Editor(a.sideView)
				}
			})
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
		if e.Kind == "compaction" || e.Message == nil {
			continue
		}
		if role := e.Message.GetRole(); role == "user" || role == "assistant" {
			b.WriteString("## " + a.roleName(role) + "\n\n" + ai.MessageText(e.Message) + "\n\n")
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

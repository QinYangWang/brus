package desktop

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/QinYangWang/brus/client"
	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/display"
	"github.com/QinYangWang/brus/components/field"
	"github.com/QinYangWang/brus/components/layout"
	"github.com/QinYangWang/brus/components/lucide"
	"github.com/QinYangWang/brus/components/nav"
	"github.com/QinYangWang/brus/components/overlay"
	"github.com/QinYangWang/brus/components/theme"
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
	return a.snap.Change != nil && !a.sideShowFileList && a.sideSelectedFile == ""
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
	a.sideView = nil
	a.sideURL = ""
	a.sideSelectedFile = ""
	if len(a.sideTabs) == 0 {
		a.sideOpen = false
		a.sideTab = ""
		return
	}
	next := min(index, len(a.sideTabs)-1)
	a.sideTab = a.sideTabs[next]
}

// newSideTab appends a fresh "new" tab (numbered 2, 3, ... when duplicates exist).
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
	key := canonicalSideTab(tab)
	if key == "files" {
		a.sideShowFileList = false
		a.sideSelectedFile = ""
		a.sideView = nil
		a.sideURL = ""
		a.setSideTab("files")
		return
	}
	a.setSideTab(tab)
	if key != "terminal" && !strings.HasPrefix(key, "terminal:") {
		a.sideView = nil
		a.sideURL = ""
	}
}

func (a *app) openSideFilesList() {
	a.sideOpen = true
	a.summaryOpen = false
	a.sideShowFileList = true
	a.sideSelectedFile = ""
	a.sideView = nil
	a.sideURL = ""
	a.setSideTab("files")
}

func (a *app) openSideSource(src sourceItem) {
	a.sideOpen = true
	a.summaryOpen = false
	a.setSideTab("files")
	a.sideShowFileList = false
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

func (a *app) ensureTerminal(key string) *dcomp.TerminalSession {
	if a.sideTerms == nil {
		a.sideTerms = map[string]*dcomp.TerminalSession{}
	}
	if sess := a.sideTerms[key]; sess != nil {
		return sess
	}
	dir := a.terminalDir()
	factory := a.newTerminal
	if factory == nil {
		factory = func(d string) (*dcomp.TerminalSession, error) {
			return dcomp.NewTerminalSession(d, func(int) {
				if a.dispatch != nil {
					a.dispatch(a.bump)
				}
			})
		}
	}
	sess, err := factory(dir)
	if err != nil {
		sess = dcomp.NewMockTerminalSession(a.tr("tabTerminal"), dir, a.tr("terminalUnavailable")+" "+err.Error(), nil)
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
		if a.snap.Change != nil {
			return lucide.FileDiff
		}
		return lucide.FileText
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

func (a *app) summarySubagents(sessionID string) []durable.Session {
	seen := map[string]bool{}
	var out []durable.Session
	add := func(id string) {
		if id == "" || seen[id] {
			return
		}
		seen[id] = true
		sess := a.sessionByID(id)
		if sess.ID == "" {
			sess = durable.Session{ID: id, Title: id, Status: "completed"}
		}
		out = append(out, sess)
	}
	for _, task := range a.snap.Tasks {
		if task.Child != "" {
			add(task.Child)
		}
	}
	for _, sess := range a.sessions {
		if sess.Parent == sessionID && sessionID != "" {
			add(sess.ID)
		}
	}
	return out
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

// summaryPanel renders the sectioned Overview / Subagents / Tasks summary pane.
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
		layout.ScrollArea().Style(style.Padding(10, 12, 18)).Children(func() {
			ui.Dynamic(func() {
				a.rev.Get()
				s := a.snap.Session
				inTokens, outTokens := a.snap.Usage.Input, a.snap.Usage.Output
				totalTokens := inTokens + outTokens
				added, del := changeLineStats(a.snap.Change)
				subagents := a.summarySubagents(s.ID)
				sources := promptSources(a.snap.Entries)
				fileCount := a.summaryFileCount()
				inRatio := float32(0)
				inPct, outPct := 0, 0
				if totalTokens > 0 {
					inRatio = float32(inTokens) / float32(totalTokens)
					inPct = (inTokens*100 + totalTokens/2) / totalTokens
					outPct = (outTokens*100 + totalTokens/2) / totalTokens
				}
				railRatio := inRatio
				if totalTokens == 0 {
					railRatio = -1
				}
				costText := ""
				if a.snap.Usage.CostUSD > 0 {
					costText = fmt.Sprintf("$%.4f", a.snap.Usage.CostUSD)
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

					// Context usage hero + 4px share rail + legend/status micro row.
					dcomp.ContextUsageHeader(dcomp.ContextUsageHeaderProps{
						TotalText: formatCompactTokens(totalTokens), UnitText: a.tr("tokensUnit"),
						CostText: costText, StatusText: a.statusName(s.Status),
						InputLegend:  a.tr("inputShort") + " " + formatCompactTokens(inTokens),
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

					// Token ledger card (Context ledger rows with mini bars, value and share %).
					ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
						dcomp.LedgerHeader(dcomp.LedgerHeaderProps{Title: a.tr("usage"), Hint: formatCompactTokens(totalTokens)})
						dcomp.LedgerCard(func() {
							dcomp.LedgerRow(dcomp.LedgerRowProps{
								Leading: func() { dcomp.LedgerDot(theme.Colors.BrandSolid) },
								Label:   a.tr("inputShort"), ShowBar: totalTokens > 0, BarRatio: inRatio, BarColor: theme.Colors.BrandSolid,
								Value: formatCompactTokens(inTokens), Meta: fmt.Sprintf("%d%%", inPct),
							})
							dcomp.LedgerRow(dcomp.LedgerRowProps{
								Leading: func() { dcomp.LedgerDot(theme.Colors.PositiveSolid) },
								Label:   a.tr("outputShort"), ShowBar: totalTokens > 0, BarRatio: 1 - inRatio, BarColor: theme.Colors.PositiveSolid,
								Value: formatCompactTokens(outTokens), Meta: fmt.Sprintf("%d%%", outPct), Divider: true,
							})
						})
					})

					// Overview ledger card (navigation rows).
					ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
						dcomp.LedgerHeader(dcomp.LedgerHeaderProps{Title: a.tr("overview")})
						dcomp.LedgerCard(func() {
							dcomp.LedgerRow(dcomp.LedgerRowProps{
								Icon: lucide.FileDiff, Label: a.tr("review"), Chevron: true,
								Trailing: func() {
									if a.snap.Change != nil {
										ui.Row().Style(style.Gap(5), style.Align(style.Center)).Children(func() {
											display.Textf("+%d", added).Style(style.FontSize(12), style.TextColor(style.Palette.Success))
											display.Textf("−%d", del).Style(style.FontSize(12), style.TextColor(style.Palette.Danger))
											if a.snap.Approval != "" {
												display.StatusDot(style.Palette.Warning)
											}
										})
									}
								},
								OnClick: func() { a.openSideTab("files"); a.bump() },
							})
							fileValue := ""
							if fileCount > 0 {
								fileValue = strconv.Itoa(fileCount)
							}
							dcomp.LedgerRow(dcomp.LedgerRowProps{
								Icon: lucide.FileText, Label: a.tr("tabFiles"), Value: fileValue, Chevron: true, Divider: true,
								OnClick: func() { a.openSideFilesList(); a.bump() },
							})
							dcomp.LedgerRow(dcomp.LedgerRowProps{
								Icon: lucide.Terminal, Label: a.tr("tabTerminal"), Chevron: true, Divider: true,
								OnClick: func() { a.openSideTab("terminal"); a.bump() },
							})
							dcomp.LedgerRow(dcomp.LedgerRowProps{
								Icon: lucide.Code, Label: a.tr("outputs"), Chevron: true, Divider: true,
								OnClick: func() { a.openSideTab("output"); a.bump() },
							})
						})
					})

					// Plan ledger section (when update_plan has been recorded).
					if a.snap.Plan != nil && len(a.snap.Plan.Steps) > 0 {
						doneCount := 0
						for _, st := range a.snap.Plan.Steps {
							if st.Status == "done" {
								doneCount++
							}
						}
						hint := fmt.Sprintf("%d/%d", doneCount, len(a.snap.Plan.Steps))
						ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
							dcomp.LedgerHeader(dcomp.LedgerHeaderProps{Title: a.tr("planSection"), Hint: hint})
							dcomp.LedgerCard(func() {
								for i, st := range a.snap.Plan.Steps {
									col := style.Palette.TextMuted
									switch st.Status {
									case "done":
										col = theme.Colors.PositiveSolid
									case "in_progress":
										col = theme.Colors.BrandSolid
									case "blocked":
										col = style.Palette.Danger
									}
									dotCol := col
									dcomp.LedgerRow(dcomp.LedgerRowProps{
										Leading: func() { dcomp.LedgerDot(dotCol) },
										Label:   st.Title,
										Meta:    st.Status,
										Divider: i > 0,
									})
								}
							})
						})
					}

					// Delivery ledger section (when autonomous shipping is active/ready/shipped).
					if deliv := a.snap.Delivery; deliv != nil {
						verdictLabel := a.tr("verdictPending")
						verdictColor := style.Palette.TextMuted
						switch deliv.Verdict {
						case "pass":
							verdictLabel = a.tr("verdictPass")
							verdictColor = theme.Colors.PositiveSolid
						case "fail":
							verdictLabel = a.tr("verdictFail")
							verdictColor = style.Palette.Danger
						}
						autoLabel := a.tr("autonomyLocal")
						switch deliv.Autonomy {
						case "pr":
							autoLabel = a.tr("autonomyPR")
						case "autopilot":
							autoLabel = a.tr("autonomyAutopilot")
						}
						ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
							dcomp.LedgerHeader(dcomp.LedgerHeaderProps{Title: a.tr("deliverySection"), Hint: autoLabel})
							dcomp.LedgerCard(func() {
								rowIdx := 0
								dcomp.LedgerRow(dcomp.LedgerRowProps{
									Icon: lucide.ShieldCheck, Label: a.tr("deliveryVerdict"),
									Trailing: func() {
										ui.Row().Style(style.Gap(5), style.Align(style.Center)).Children(func() {
											dcomp.LedgerDot(verdictColor)
											display.Text(verdictLabel).Style(style.FontSize(12), style.TextColor(verdictColor))
										})
									},
								})
								rowIdx++
								if deliv.Branch != "" {
									dcomp.LedgerRow(dcomp.LedgerRowProps{
										Icon: lucide.Git, Label: a.tr("deliveryBranch"), Value: deliv.Branch, Divider: rowIdx > 0,
									})
									rowIdx++
								}
								if deliv.CommitSHA != "" {
									sha := deliv.CommitSHA
									if len(sha) > 8 {
										sha = sha[:8]
									}
									dcomp.LedgerRow(dcomp.LedgerRowProps{
										Icon: lucide.CheckCircle, Label: a.tr("deliveryCommit"), Value: sha, Divider: rowIdx > 0,
									})
									rowIdx++
								}
								if deliv.PRURL != "" {
									prVal := deliv.PRURL
									if deliv.PRNumber > 0 {
										prVal = fmt.Sprintf("#%d", deliv.PRNumber)
									}
									dcomp.LedgerRow(dcomp.LedgerRowProps{
										Icon: lucide.Link, Label: a.tr("deliveryPR"), Value: prVal, Divider: rowIdx > 0,
									})
								}
							})
							if deliv.Status == "ready" && deliv.Workdir != "" {
								sid := s.ID
								ui.Row().Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
									action.Button(a.tr("deliveryLand"), action.ButtonProps{Variant: action.Primary, Size: action.SizeSM}).Style(style.Grow(1)).Disabled(a.busy).OnClick(func() {
										dc, ok := a.c.(client.DeliveryClient)
										if !ok {
											a.notice = a.tr("deliveryUnsupported")
											a.bump()
											return
										}
										a.load(sid, "", func(ctx context.Context) error {
											_, err := dc.LandDelivery(ctx, sid)
											return err
										})
									})
									action.Button(a.tr("deliveryDiscard"), action.ButtonProps{Variant: action.Secondary, Size: action.SizeSM}).Disabled(a.busy).OnClick(func() {
										dc, ok := a.c.(client.DeliveryClient)
										if !ok {
											a.notice = a.tr("deliveryUnsupported")
											a.bump()
											return
										}
										a.load(sid, "", func(ctx context.Context) error {
											return dc.DiscardDelivery(ctx, sid)
										})
									})
								})
							}
						})
					}

					// Subagents ledger section (hidden when empty; whisper count, no pill).
					if len(subagents) > 0 {
						ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
							dcomp.LedgerHeader(dcomp.LedgerHeaderProps{Title: a.tr("subagents"), Hint: strconv.Itoa(len(subagents)), Open: a.summarySubagentsOpen})
							ui.Show(a.summarySubagentsOpen.Get, func() {
								ui.Column().Style(
									style.Width(style.Fill), style.Gap(4), style.Overflow(style.Clip),
									style.Enter(style.Collapse(true), style.Opacity(0)),
									style.Exit(style.Collapse(true), style.Opacity(0)),
									ui.Animate(&ui.Transition{Opacity: true, Animation: ui.Animation{Spring: ui.SpringOptions{Duration: 320 * time.Millisecond, Bounce: 0}}, ExitDuration: 180 * time.Millisecond, ExitEase: ui.EaseOut}),
								).Children(func() {
									ui.Dynamic(func() {
										a.rev.Get()
										showAll := stateBool(a, "summary:subagents:all:"+s.ID, false)
										limit := len(subagents)
										if !showAll.Get() && limit > 6 {
											limit = 6
										}
										dcomp.LedgerCard(func() {
											for i := 0; i < limit; i++ {
												child := subagents[i]
												item := a.subagentSummaryItem(child, time.Now())
												col := style.Palette.TextMuted
												switch item.State {
												case subStateRunning:
													col = theme.Colors.BrandSolid
												case subStateWaiting:
													col = style.Palette.Warning
												case subStateFailed:
													col = style.Palette.Danger
												}
												isAlert := item.State == subStateWaiting || item.State == subStateFailed
												isLive := item.State == subStateRunning || item.State == subStateWaiting
												id := child.ID
												var valueFn func() string
												if isLive {
													valueFn = func() string {
														a.rev.Get()
														sess := a.sessionByID(id)
														if sess.ID == "" {
															return ""
														}
														return a.subagentSummaryItem(sess, a.subagentNow()).Elapsed
													}
												}
												dotCol := col
												var trailing func()
												if isAlert {
													word := item.StatusLabel
													trailing = func() {
														display.Text(word).Style(style.FontSize(11.5), style.TextColor(dotCol), style.NoShrink(true))
													}
												}
												dcomp.LedgerRow(dcomp.LedgerRowProps{
													Leading: func() { dcomp.LedgerDot(dotCol) },
													Label:   item.Title, Value: item.Elapsed, ValueFunc: valueFn,
													Trailing: trailing, Chevron: true, Divider: i > 0,
													OnClick: func() { a.openSession(id) },
												})
											}
										})
										if len(subagents) > 6 {
											label := fmt.Sprintf(a.tr("viewAllSubagentsFmt"), len(subagents))
											if showAll.Get() {
												label = a.tr("showFewerSubagents")
											}
											action.Button(label, action.ButtonProps{Variant: action.Transparent, Size: action.SizeSM}).Style(style.Justify(style.Start), style.Padding(0, 8)).OnClick(func() {
												showAll.Set(!showAll.Peek())
												a.bump()
											})
										}
									})
								})
							})
						})
					}

					// Sources ledger section (only when sources exist).
					if len(sources) > 0 {
						ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
							dcomp.LedgerHeader(dcomp.LedgerHeaderProps{
								Title: a.tr("sources"), Hint: strconv.Itoa(len(sources)),
								Trailing: func() {
									action.IconButton(lucide.Plus, a.tr("addSource"), action.ButtonProps{Variant: action.Transparent, Size: action.SizeIconSM}).Disabled(a.busy || a.picking).OnClick(a.attach)
								},
							})
							dcomp.LedgerCard(func() {
								for i := 0; i < min(len(sources), 6); i++ {
									src := sources[i]
									icon := lucide.FileText
									if src.url {
										icon = lucide.Link
									}
									dcomp.LedgerRow(dcomp.LedgerRowProps{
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

					// Tasks ledger section (non-subagent tasks only; child tasks live in Subagents).
					visibleTasks := make([]durable.Task, 0, len(a.snap.Tasks))
					for _, task := range a.snap.Tasks {
						if task.Child == "" {
							visibleTasks = append(visibleTasks, task)
						}
					}
					ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
						dcomp.LedgerHeader(dcomp.LedgerHeaderProps{Title: a.tr("tasks"), Hint: strconv.Itoa(len(visibleTasks)), Open: a.summaryTasksOpen})
						ui.Show(a.summaryTasksOpen.Get, func() {
							if len(visibleTasks) == 0 {
								dcomp.LedgerStatusCard(a.tr("noBackgroundTasks"))
								return
							}
							dcomp.LedgerCard(func() {
								for i, task := range visibleTasks {
									task := task
									label := task.Path
									if label == "" {
										label = a.taskKindName(task.Kind) + " · " + a.taskStateName(task.State)
									}
									ic := lucide.Terminal
									if task.State == "done" || task.State == "completed" {
										ic = lucide.CheckCircle
									} else if task.Path != "" {
										ic = lucide.FileText
									}
									dcomp.LedgerRow(dcomp.LedgerRowProps{
										Icon: ic, Label: label, Chevron: task.Path != "", Divider: i > 0,
										OnClick: func() {
											if task.Path != "" {
												body, exists := a.fileBody(task.Path)
												if !exists {
													body = a.tr("fileBodyMissing")
												}
												a.openSideTab("files")
												a.sideSelectedFile = task.Path
												a.sideView = &editor.State{Buffer: editor.NewBuffer(body), ReadOnly: true}
												a.bump()
											}
										},
									})
								}
							})
						})
					})

					// Quiet workspace · model micro footer line (plus parent back entry).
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

// sidePanel renders the right-hand workspace sidebar with icon tabs, unified
// Files & Changes, and a seamless embedded MyGo terminal.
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
		ui.DynamicOn(sideTabSig.Get, func(string) { a.sideBody(a.sideTab) })
	})
}

func (a *app) sideBody(tab string) {
	id := canonicalSideTab(tab)
	switch {
	case id == "new" || strings.HasPrefix(id, "new:"):
		a.sideHome()
	case id == "terminal" || strings.HasPrefix(id, "terminal:"):
		a.sideTerminal(id)
	case id == "output":
		a.sideOutput()
	case strings.HasPrefix(id, "file:"):
		a.sideFile()
	default:
		a.sideFilesAndChanges()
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
				{a.tr("tabFilesChanges"), lucide.FileDiff, func() {
					a.sideShowFileList = false
					a.sideSelectedFile = ""
					a.setSideTab("files")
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
	dcomp.TerminalPane(dcomp.TerminalPaneProps{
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

func (a *app) sideFilesAndChanges() {
	ui.Dynamic(func() {
		a.rev.Get()
		// 1. Selected attachment / task file / URL viewer (OpenCode file panel: quiet back icon bar + full-bleed editor)
		if a.sideSelectedFile != "" {
			ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
				ui.Row().Style(style.Width(style.Fill), style.Height(40), style.Align(style.Center), style.Padding(0, 10), style.Gap(8)).Children(func() {
					action.IconButton(lucide.ChevronLeft, a.tr("backToFiles"), action.ButtonProps{
						Variant: action.Transparent, Size: action.SizeIconSM, Tooltip: a.tr("backToFiles"),
					}).OnClick(func() {
						a.sideSelectedFile = ""
						a.sideShowFileList = true
						a.sideView = nil
						a.sideURL = ""
						a.bump()
					})
					display.Text(a.sideSelectedFile).Tooltip(a.sideSelectedFile).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Grow(1), style.MinWidth(0), style.MaxLines(1), style.Ellipsis("…"))
				})
				layout.Divider()
				if a.sideURL != "" {
					ui.Column().Style(style.Padding(12), style.Width(style.Fill)).Children(func() {
						layout.Card(layout.CardProps{Surface: layout.CardSubtle, Flat: true}).Style(style.Padding(12), style.Gap(8)).Children(func() {
							display.Text(a.sideURL).Selectable().Style(style.FontSize(12))
							display.Text(a.tr("linkNoFetch")).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted))
							action.Button(a.tr("copyLink"), action.ButtonProps{Variant: action.Secondary, Size: action.SizeSM}).OnClick(func() {
								if err := mygo.Clipboard.Write(transfer.TextData(a.sideURL)); err != nil {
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
						dcomp.Editor(a.sideView)
					}
				})
			})
			return
		}

		// 2. OpenCode Review panel: 48px toolbar with file-list toggle, totals and Diff/Proposal
		// segments; compact file path strip; full-bleed diff; quiet approval footer.
		if a.snap.Change != nil && !a.sideShowFileList {
			ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
				added, del := changeLineStats(a.snap.Change)
				ui.Row().Style(style.Width(style.Fill), style.Height(48), style.Align(style.Center), style.Padding(0, 12), style.Gap(8)).Children(func() {
					action.IconButton(lucide.Folder, a.tr("fileList"), action.ButtonProps{
						Variant: action.Transparent,
						Size:    action.SizeIconSM,
						Tooltip: a.tr("fileList"),
					}).OnClick(func() {
						a.sideShowFileList = true
						a.bump()
					})
					ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center), style.Gap(6)).Children(func() {
						display.Text(a.tr("changes")).Style(style.FontSize(12.5), style.FontWeight(style.Medium), style.TextColor(style.Palette.Text), style.NoShrink(true))
						ui.Row().Style(style.Gap(5), style.NoShrink(true)).Children(func() {
							display.Textf("+%d", added).Style(style.FontSize(12), style.TextColor(style.Palette.Success))
							display.Textf("−%d", del).Style(style.FontSize(12), style.TextColor(style.Palette.Danger))
						})
					})
					action.SegmentedControl(a.panelSig, []string{a.tr("diff"), a.tr("proposal")}, nil).Label(a.tr("changeView")).Style(style.NoShrink(true))
				})
				layout.Divider()
				ui.Row().Style(style.Width(style.Fill), style.Height(30), style.Align(style.Center), style.Padding(0, 12), style.Gap(8)).Children(func() {
					display.Text("M").Style(style.FontSize(11.5), style.FontWeight(style.Medium), style.TextColor(style.Palette.Warning), style.NoShrink(true))
					display.Text(a.snap.Change.Path).Tooltip(a.snap.Change.Path).Style(style.Grow(1), style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.MinWidth(0), style.MaxLines(1), style.Ellipsis("…"))
					if a.snap.Approval != "" {
						display.StatusDot(style.Palette.Warning)
					}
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
			})
			return
		}

		// 3. Unified Files & Changes list: Context-style hairline ledger cards + OpenCode M letter mark.
		ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.Padding(12, 12, 8)).Children(func() {
				field.SearchInput(a.sideQuerySig, a.tr("searchFiles"), field.InputProps{Placeholder: a.tr("searchFiles"), Size: field.InputMD})
			})
			layout.ScrollArea().Children(func() {
				ui.Dynamic(func() {
					a.rev.Get()
					q := strings.ToLower(strings.TrimSpace(a.sideQuerySig.Get()))
					type fileRow struct {
						label, kind string
						run         func()
					}
					var fileRows []fileRow
					seen := map[string]bool{}
					if a.snap.Change != nil {
						seen[a.snap.Change.Path] = true
					}
					for _, task := range a.snap.Tasks {
						p := task.Path
						if p == "" || seen[p] {
							continue
						}
						seen[p] = true
						body, exists := a.fileBody(p)
						pCopy := p
						fileRows = append(fileRows, fileRow{label: p, kind: a.tr("kindTaskFile"), run: func() {
							b := body
							if !exists {
								b = a.tr("fileBodyMissing")
							}
							a.sideSelectedFile = pCopy
							a.sideShowFileList = false
							a.sideURL = ""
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
						fileRows = append(fileRows, fileRow{label: s.name, kind: a.tr("kindAttachment"), run: func() {
							a.openSideSource(s)
							a.bump()
						}})
					}
					var filtered []fileRow
					for _, row := range fileRows {
						if q == "" || strings.Contains(strings.ToLower(row.label), q) {
							filtered = append(filtered, row)
						}
					}
					showChange := a.snap.Change != nil && (q == "" || strings.Contains(strings.ToLower(a.snap.Change.Path), q))

					ui.Column().Style(style.Width(style.Fill), style.Padding(2, 12, 16), style.Gap(12)).Children(func() {
						shown := 0
						if showChange {
							shown++
							added, del := changeLineStats(a.snap.Change)
							ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
								dcomp.LedgerHeader(dcomp.LedgerHeaderProps{Title: a.tr("changes"), Hint: "1"})
								dcomp.LedgerCard(func() {
									dcomp.LedgerRow(dcomp.LedgerRowProps{
										Leading: func() {
											display.Text("M").Style(style.FontSize(11.5), style.FontWeight(style.Medium), style.TextColor(style.Palette.Warning), style.NoShrink(true))
										},
										Label: a.snap.Change.Path, Chevron: true,
										Trailing: func() {
											ui.Row().Style(style.Gap(5), style.Align(style.Center), style.NoShrink(true)).Children(func() {
												display.Textf("+%d", added).Style(style.FontSize(11.5), style.TextColor(style.Palette.Success))
												display.Textf("−%d", del).Style(style.FontSize(11.5), style.TextColor(style.Palette.Danger))
											})
										},
										OnClick: func() {
											a.sideShowFileList = false
											a.sideSelectedFile = ""
											a.bump()
										},
									})
								})
							})
						}
						if len(filtered) > 0 {
							shown += len(filtered)
							ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
								dcomp.LedgerHeader(dcomp.LedgerHeaderProps{Title: a.tr("tabFiles"), Hint: strconv.Itoa(len(filtered))})
								dcomp.LedgerCard(func() {
									for i, r := range filtered {
										r := r
										dcomp.LedgerRow(dcomp.LedgerRowProps{
											Icon: lucide.FileText, Label: r.label, Meta: r.kind, Chevron: true, Divider: i > 0,
											OnClick: r.run,
										})
									}
								})
							})
						}
						if shown == 0 {
							dcomp.LedgerStatusCard(a.tr("noFiles"))
						}
					})
				})
			})
		})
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
					dcomp.Editor(a.sideView)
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

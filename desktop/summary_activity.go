package desktop

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/QinYangWang/brus/client"
	"github.com/QinYangWang/brus/components"
	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/display"
	"github.com/QinYangWang/brus/components/lucide"
	"github.com/QinYangWang/brus/components/theme"
	"github.com/QinYangWang/brus/durable"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type summaryActivity struct {
	id, title, tooltip, status string
	elapsed                    func() string
	open                       func()
	stop                       func(context.Context) error
}

func (a *app) summaryActivities() {
	sid := a.snap.Session.ID
	if sid == "" {
		return
	}
	backend := a.c
	var agents, jobs []summaryActivity
	for _, child := range a.sessions {
		if child.Parent != sid || (child.AgentRole == "" && a.childTaskFor(child.ID) == nil) {
			continue
		}
		title := firstNonEmpty(cleanChildSessionTitle(child.Title), child.ID)
		row := summaryActivity{id: child.ID, title: title, tooltip: child.Title + " · " + child.ID, status: child.Status, open: func() { a.openSession(child.ID) }}
		if task := a.childTaskFor(child.ID); task != nil && task.Created > 0 {
			row.elapsed = func() string { return formatSubagentElapsed(task.Created, task.Finished, a.subagentNow()) }
		}
		if backend != nil && child.Run != "" && (liveSessionStatus(child.Status) || child.Status == "waiting" || child.Status == "unknown") {
			row.stop = func(ctx context.Context) error { return backend.Abort(ctx, child.Run) }
		}
		agents = append(agents, row)
	}
	pc, ok := backend.(client.ProcessClient)
	for _, job := range a.snap.Processes {
		row := summaryActivity{id: job.ID, title: firstNonEmpty(strings.Join(strings.Fields(job.Command), " "), job.ID), tooltip: job.Command + " · " + job.ID, status: job.Status}
		if ok && job.Status == "running" {
			row.stop = func(ctx context.Context) error { return pc.StopProcess(ctx, sid, job.ID) }
		}
		jobs = append(jobs, row)
	}
	a.activitySection("subagents", agents, a.summarySubagentsOpen, "viewAllSubagentsFmt", "showFewerSubagents")
	a.activitySection("backgroundTasks", jobs, a.summaryTasksOpen, "summaryMoreTasks", "summaryFewerTasks")
}

func (a *app) activitySection(key string, rows []summaryActivity, open *ui.Signal[bool], more, less string) {
	if len(rows) == 0 {
		return
	}
	running := 0
	for _, row := range rows {
		if row.stop != nil {
			running++
		}
	}
	hint := strconv.Itoa(len(rows))
	if running > 0 {
		hint = fmt.Sprintf(a.tr("summaryRunning"), running)
	}
	slices.SortStableFunc(rows, func(x, y summaryActivity) int {
		if (x.stop == nil) == (y.stop == nil) {
			return 0
		}
		if x.stop != nil {
			return -1
		}
		return 1
	})
	showAll := stateBool(a, "summary:"+key+":all:"+a.snap.Session.ID, false)
	ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
		components.LedgerHeader(components.LedgerHeaderProps{Title: a.tr(key), Hint: hint, Open: open})
		ui.Show(open.Get, func() {
			ui.Dynamic(func() {
				limit := len(rows)
				if !showAll.Get() {
					limit = min(6, limit)
				}
				components.LedgerCard(func() {
					for _, row := range rows[:limit] {
						a.activityRow(row)
					}
				})
				if len(rows) > 6 {
					label := fmt.Sprintf(a.tr(more), len(rows))
					if showAll.Get() {
						label = a.tr(less)
					}
					action.Button(label, action.ButtonProps{Variant: action.Transparent, Size: action.SizeSM}).Style(style.Justify(style.Start), style.Padding(0, 8)).OnClick(func() { showAll.Set(!showAll.Peek()) })
				}
			})
		})
	})
}

func (a *app) activityRow(row summaryActivity) {
	label, col := a.statusName(row.status), style.Palette.TextMuted
	switch row.status {
	case "running", "children":
		col = theme.Colors.BrandSolid
	case "waiting", "unknown":
		col = style.Palette.Warning
	case "failed":
		col = style.Palette.Danger
	case "timed_out":
		label, col = a.tr("processTimeout"), style.Palette.Danger
	case "interrupted":
		label, col = a.tr("processInterrupted"), style.Palette.Warning
	case "stopped", "cancelled":
		label = a.tr("subagentStopped")
	}
	props := components.SummaryActivityProps{Title: row.title, Tooltip: row.tooltip, Status: label, Color: col, Elapsed: row.elapsed, OnOpen: row.open}
	if row.stop != nil {
		stopping := stateBool(a, "summary:stop:"+row.id, false)
		props.Stopping = stopping
		props.StopLabel = a.tr("stop") + " " + row.title
		props.OnStop = func() {
			if stopping.Peek() {
				return
			}
			stopping.Set(true)
			epoch := a.epoch
			a.runAsync(func() {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				err := row.stop(ctx)
				a.runOnUI(func() {
					stopping.Set(false)
					if err != nil && epoch == a.epoch {
						a.notice = err.Error()
						a.bump()
					}
				})
			})
		}
	}
	components.SummaryActivityRow(props)
}

func (a *app) summaryGit() {
	a.watchWorkspaceGit(true)
	c := ui.Current()
	var cancel func()
	var tick func()
	tick = func() {
		if a.summaryOpen {
			a.refreshSummaryGit()
		}
		cancel = c.After(5*time.Second, tick)
	}
	cancel = c.After(5*time.Second, tick)
	ui.OnCleanup(func() {
		if cancel != nil {
			cancel()
		}
	})
	ui.DynamicOn(func() *durable.GitStatus {
		a.rev.Get()
		return a.sideGit
	}, func(st *durable.GitStatus) {
		if st != nil && !st.IsRepo {
			return
		}
		if st == nil {
			ui.Dynamic(func() {
				a.rev.Get()
				if a.sideGitErr != "" {
					a.gitFeedback()
				}
			})
			return
		}
		added, deleted := 0, 0
		partial := false
		for _, f := range st.Files {
			added += f.Added
			deleted += f.Deleted
			partial = partial || f.Truncated
		}
		components.LedgerCard(func() {
			components.LedgerRow(components.LedgerRowProps{Icon: lucide.Git, Label: firstNonEmpty(st.Branch, a.currentWorkspaceName()), Trailing: func() {
				action.IconButton(lucide.Refresh, a.tr("refreshFiles"), action.ButtonProps{Variant: action.Transparent, Size: action.SizeIconSM}).Disabled(func() bool { a.rev.Get(); return a.sideGitLoading || a.sideGitBusy }).OnClick(func() { a.refreshWorkspaceGit(true) })
			}})
			label := a.tr("changes") + " · " + strconv.Itoa(len(st.Files))
			if len(st.Files) == 0 {
				label = a.tr("noGitChanges")
			}
			components.LedgerRow(components.LedgerRowProps{Icon: lucide.FileDiff, Label: label, Divider: true, Chevron: true, Trailing: func() {
				summaryLineCounts(added, deleted)
			}, OnClick: func() { a.openSideTab("review"); a.bump() }})
			if partial {
				display.TextMuted(a.tr("partialStats")).Style(style.FontSize(11), style.Padding(0, 12))
			}
			if len(st.Files) > 0 {
				ui.Column().Style(style.Width(style.Fill), style.Padding(6, 10, 10), style.Gap(6)).Children(func() { a.gitCommitForm(a.tr("commitAll")) })
			}
			ui.Dynamic(func() {
				a.rev.Get()
				if a.sideGitErr != "" || a.sideGitNotice != "" {
					ui.Column().Style(style.Width(style.Fill), style.Padding(4, 10, 8)).Children(a.gitFeedback)
				}
			})
		})
	})
}

func summaryLineCounts(added, deleted int) {
	display.Textf("+%d", added).Style(style.FontSize(12), style.TextColor(style.Palette.Success))
	display.Textf("−%d", deleted).Style(style.FontSize(12), style.TextColor(style.Palette.Danger))
}

func (a *app) refreshSummaryGit() {
	gc, ok := a.c.(client.WorkspaceGitClient)
	if !ok || a.sideGitLoading || a.sideGitBusy || a.sideGit == nil || !a.sideGit.IsRepo {
		return
	}
	ws, host, generation := a.currentWorkspaceName(), a.host, a.sideGitGeneration
	a.sideGitLoading = true
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		st, err := gc.WorkspaceGitStatus(ctx, ws)
		a.runOnUI(func() {
			if generation != a.sideGitGeneration {
				return
			}
			a.sideGitLoading = false
			if host != a.host || ws != a.currentWorkspaceName() {
				return
			}
			if err != nil {
				a.sideGitErr = err.Error()
			} else {
				a.sideGit, a.sideGitErr = &st, ""
			}
			a.bump()
		})
	})
}

package desktop

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/display"
	"github.com/QinYangWang/brus/components/layout"
	"github.com/QinYangWang/brus/components/phosphor"
	dcomp "github.com/QinYangWang/brus/desktop/components"
	"github.com/QinYangWang/brus/durable"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	toolOutputFoldBytes = 720
	toolOutputFoldLines = 8
	toolOutputPreview   = 360
)

type conversationState struct {
	expanded map[string]*ui.Signal[bool]
}

func (s *conversationState) conversationStateMarker() *conversationState { return s }

func (s *conversationState) expansion(key string) *ui.Signal[bool] {
	if s.expanded == nil {
		s.expanded = make(map[string]*ui.Signal[bool])
	}
	if open := s.expanded[key]; open != nil {
		return open
	}
	open := ui.NewSignal(false)
	s.expanded[key] = open
	return open
}

var fallbackConversationStates sync.Map

func conversationStateFor(a *app) *conversationState {
	if holder, ok := any(a).(interface{ conversationStateMarker() *conversationState }); ok {
		if state := holder.conversationStateMarker(); state != nil {
			return state
		}
	}
	value, _ := fallbackConversationStates.LoadOrStore(a, &conversationState{})
	return value.(*conversationState)
}

func (a *app) conversation() {
	a.init()
	dcomp.Conversation(func(clearance *ui.Signal[float32]) {
		ui.DynamicOn(func() *ui.ScrollState { a.rev.Get(); return a.listScroll }, func(scroll *ui.ScrollState) {
			ui.DynamicOn(func() bool { a.rev.Get(); return len(a.snap.Entries) == 0 && a.snap.Partial == "" }, func(empty bool) {
				if !empty {
					a.conversationTurns(scroll, clearance)
					return
				}
				dcomp.ConversationEmpty(clearance, func() { a.conversationEmpty(); a.conversationFooter() })
			})
		})
	}, a.prompt)
}

func (a *app) conversationHeader() {
	ui.Show(func() bool {
		a.rev.Get()
		return len(a.snap.Entries) >= 100 && !a.isActiveSession()
	}, func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Spacer().Style(style.Grow(1))
			ui.Dynamic(func() {
				a.rev.Get()
				action.Button(a.tr("earlierMessages"), action.ButtonProps{Variant: action.Secondary, Size: action.SizeLG}).Disabled(a.busy).OnClick(a.earlier)
			})
		})
	})
}

func (a *app) conversationFooter() {
	ui.Show(func() bool {
		a.rev.Get()
		st := a.snap.Session.Status
		return len(a.snap.Entries) == 0 || st == "failed" || st == "unknown"
	}, a.conversationActivity)
	ui.Show(func() bool {
		a.rev.Get()
		return a.isActiveSession() && a.progressSig.Get() != ""
	}, func() {
		ui.Column().Style(style.Gap(4)).Children(func() {
			display.Text(func() string { a.rev.Get(); return a.tr("liveOutput") }).Style(style.FontSize(11), style.FontWeight(style.Bold), style.TextColor(style.Palette.TextMuted))
			layout.ScrollAreaMax(96).Children(func() {
				display.Text(a.progressSig.Get).Selectable()
			})
		})
	})
	ui.Show(func() bool {
		a.rev.Get()
		return a.snap.Approval != "" && !(a.sideOpen && canonicalSideTab(a.sideTab) == "changes")
	}, func() {
		ui.Dynamic(func() {
			a.rev.Get()
			a.conversationApproval(a.snap.Session)
		})
	})
	ui.Show(func() bool {
		a.rev.Get()
		return a.notice != "" && a.snap.Session.Status != "failed"
	}, func() {
		display.Text(func() string {
			a.rev.Get()
			return a.notice
		}).Selectable().Style(style.TextColor(style.Palette.TextMuted))
	})
}

func (a *app) conversationActivity() {
	ui.Dynamic(func() {
		a.rev.Get()
		s := a.snap.Session
		if s.Status == "" && !a.busy {
			return
		}
		title, detail, color := "", "", style.Palette.TextMuted
		switch s.Status {
		case "running":
			title, color = a.tr("statusRunning"), style.Palette.Accent
			switch {
			case a.snap.Partial != "":
				detail = a.tr("receivingReply")
			case a.progress != "":
				detail = a.tr("runningTool")
			default:
				detail = a.tr("generatingReply")
			}
		case "waiting", "unknown":
			title, color = a.tr("statusWaiting"), style.Palette.Warning
			if s.Status == "unknown" {
				title = a.tr("awaitingVerify")
				color = style.Palette.Danger
				detail = a.tr("verifyDetail")
			} else {
				detail = a.tr("approvalDetail")
			}
		case "children":
			title, color = a.tr("statusChildren"), style.Palette.Warning
			detail = a.tr("childrenDetail")
		case "failed":
			title, color = a.tr("runFailed"), style.Palette.Danger
			detail = a.notice
			if detail == "" {
				detail = a.tr("runFailedDetail")
			}
		case "cancelled":
			title, color = a.tr("statusCancelled"), style.Palette.TextMuted
			detail = a.tr("cancelledDetail")
		case "":
			title, color = a.tr("syncing"), style.Palette.TextMuted
			detail = a.connectionLabel(a.connection)
			if a.connection == "" {
				detail = a.tr("loadingSession")
			}
		}
		if title == "" {
			return
		}
		ui.Row().Style(style.Gap(10), style.Align(style.Center), style.Padding(4, 2)).Children(func() {
			display.Text(title).Style(style.FontSize(12.5), style.FontWeight(style.Semibold), style.TextColor(color))
			if detail != "" {
				display.Text(detail).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted)).Selectable()
			}
		})
	})
}

func (a *app) conversationStatusPill(status string) {
	if status == "" {
		return
	}
	color := style.Palette.TextMuted
	switch status {
	case "running":
		color = style.Palette.Accent
	case "waiting", "unknown", "children":
		color = style.Palette.Warning
	case "failed":
		color = style.Palette.Danger
	case "completed":
		color = style.Palette.Success
	}
	display.StatusBadge(a.statusName(status), color)
}

func (a *app) conversationEmpty() {
	ui.Dynamic(func() {
		a.rev.Get()
		ui.Column().Style(style.Width(style.Fill), style.Align(style.Start), style.Gap(4)).Children(func() {
			display.Icon(phosphor.PaintBrush, 22).Style(style.AlignSelf(style.Start), style.TextColor(style.Palette.Text), style.Margin(0, 0, 10, 8))
			display.Text(a.tr("emptyConvTitle")).Style(style.FontWeight(style.Semibold), style.FontSize(22), style.FixedLineHeight(28), style.LetterSpacing(-0.3), style.Margin(0, 0, 12, 8))
			icons := []*ui.SVG{phosphor.Code, phosphor.Search, phosphor.CheckCircle}
			for i, key := range []string{"sug1", "sug2", "sug3"} {
				key := key
				suggestion := a.tr(key)
				dcomp.StarterRow(icons[i], suggestion, "conversation-suggestion:"+key, a.busy, func() {
					a.input = suggestion
					setSig(a.inputSig, suggestion)
					a.bump()
				})
			}
		})
	})
}

func (a *app) toolOutput(state *conversationState, entry durable.Entry, index int) {
	content := entry.Message.Content
	preview, long := foldToolOutput(content)
	if !long {
		display.Text(content).Selectable()
		return
	}
	key := "tool-output:" + strconv.FormatInt(entry.ID, 10)
	if entry.ID == 0 {
		key += ":" + strconv.Itoa(index)
	}
	open := state.expansion(key)
	label := a.tr("expandToolOut")
	if open.Peek() {
		label = a.tr("collapseToolOut")
	}
	dcomp.CollapsibleOutput(open, label, fmt.Sprintf(a.tr("toolOutputLines"), strings.Count(content, "\n")+1), content, preview)
}

func foldToolOutput(content string) (string, bool) {
	if len(content) <= toolOutputFoldBytes && strings.Count(content, "\n") < toolOutputFoldLines {
		return content, false
	}
	runes := []rune(content)
	if len(runes) <= toolOutputPreview {
		return content, true
	}
	return string(runes[:toolOutputPreview]) + "…", true
}

func (a *app) conversationApproval(s durable.Session) {
	task := a.snap.Approval
	if task == "" {
		return
	}
	approve := a.tr("approveOnce")
	if s.Status == "unknown" {
		approve = a.tr("approveVerified")
	}
	layout.Card(layout.CardProps{Surface: layout.CardSubtle, Flat: true}).Style(style.Padding(12, 14), style.Gap(10)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			display.Text(a.tr("statusWaiting")).Style(style.FontWeight(style.Semibold), style.FontSize(13), style.TextColor(style.Palette.Warning))
			if s.Status == "unknown" {
				display.Text(a.tr("statusUnknown")).Style(style.FontSize(12), style.TextColor(style.Palette.Danger))
			}
		})
		if a.snap.Arguments != "" {
			layout.ScrollAreaMax(120).Children(func() {
				display.Text(a.snap.Arguments).Selectable().Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			})
		}
		ui.Row().Style(style.Gap(10)).Children(func() {
			action.Button(approve, action.ButtonProps{Variant: action.Primary, Size: action.SizeLG}).Disabled(a.busy).OnClick(func() {
				a.load(s.ID, "", func(ctx context.Context) error { return a.c.Decide(ctx, task, true) })
			})
			action.Button(a.tr("reject"), action.ButtonProps{Variant: action.Tertiary, Size: action.SizeLG}).Disabled(a.busy).OnClick(func() {
				a.load(s.ID, "", func(ctx context.Context) error { return a.c.Decide(ctx, task, false) })
			})
		})
	})
}

func (a *app) runInspector() {
	a.init()
	ui.Dynamic(func() {
		a.rev.Get()
		s := a.snap.Session
		pageTokens := 0
		for _, entry := range a.snap.Entries {
			pageTokens += entry.Tokens
		}
		totalTokens := a.snap.Usage.Input + a.snap.Usage.Output

		layout.Panel().Style(style.Width(236), style.Height(style.Percent(100)), style.Padding(16), style.Gap(12)).Children(func() {
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				display.Text(a.tr("runDetails")).Style(style.FontWeight(style.Bold), style.Grow(1))
				a.conversationStatusPill(s.Status)
			})
			if a.busy && a.connection != "" {
				display.Text(a.connectionLabel(a.connection)).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
			}
			if s.Status == "failed" {
				layout.Card(layout.CardProps{Surface: layout.CardDanger}).Style(style.Padding(8), style.Gap(3)).Children(func() {
					display.Text(a.tr("runFailed")).Style(style.FontWeight(style.Bold), style.TextColor(style.Palette.Danger))
					if a.notice != "" {
						layout.ScrollAreaMax(76).Children(func() { display.Text(a.notice).Selectable().Style(style.TextColor(style.Palette.TextMuted)) })
					}
				})
			}
			ui.Column().Style(style.Gap(3)).Children(func() {
				a.inspectorField(a.tr("workspace"), s.Workspace)
				a.inspectorField(a.tr("model"), s.Model)
				a.inspectorField(a.tr("status"), a.statusName(s.Status))
				a.inspectorField(a.tr("run"), s.Run)
				display.Textf(a.tr("eventsFmt"), a.snap.Sequence).Selectable().Style(style.FontSize(12))
			})
			if s.Parent != "" {
				parent := a.sessionByID(s.Parent)
				if parent.Title != "" {
					display.Text(a.tr("parentSession")+parent.Title).Selectable().Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.MaxLines(1), style.Ellipsis("…"))
				}
				action.Button(a.tr("backToParent"), action.ButtonProps{Variant: action.Transparent, Size: action.SizeMD}).Style(style.Width(style.Fill), style.Justify(style.Start)).Disabled(a.busy).OnClick(func() {
					a.clearDraft()
					a.load(s.Parent, "", nil)
				})
			}
			ui.Column().Style(style.Gap(3)).Children(func() {
				display.Text(a.tr("usage")).Style(style.FontWeight(style.Bold))
				display.Textf(a.tr("totalTokensFmt"), totalTokens).Selectable()
				display.Textf(a.tr("pageTokensFmt"), pageTokens).Selectable().Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
				display.Textf(a.tr("inOutTokensFmt"), a.snap.Usage.Input, a.snap.Usage.Output).Selectable().Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
				if a.snap.Usage.CostUSD > 0 {
					display.Textf("$%.5f", a.snap.Usage.CostUSD).Selectable().Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
				}
			})
			action.Button(a.tr("forkSession"), action.ButtonProps{Variant: action.Secondary, Size: action.SizeLG}).Style(style.Width(style.Fill), style.Justify(style.Start)).Disabled(a.busy || s.ID == "").OnClick(func() {
				a.load(s.ID, "", func(ctx context.Context) error {
					_, err := a.c.Fork(ctx, s.ID, "Fork · "+s.Title)
					return err
				})
			})
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				display.Text(a.tr("tasks")).Style(style.FontWeight(style.Bold))
				if len(a.snap.Tasks) > 0 {
					done := 0
					for _, task := range a.snap.Tasks {
						if task.State == "done" {
							done++
						}
					}
					display.Textf(a.tr("doneCountFmt"), done, len(a.snap.Tasks)).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
				}
			})
			layout.ScrollArea().Children(func() {
				ui.Column().Style(style.Gap(8)).Children(func() {
					if len(a.snap.Tasks) == 0 {
						display.TextMuted(a.tr("noTasks"))
						return
					}
					for i, task := range a.snap.Tasks {
						a.inspectorTask(task, i)
					}
				})
			})
		})
	})
}

func (a *app) inspectorField(label, value string) {
	if value == "" {
		return
	}
	display.Textf("%s  %s", label, value).Selectable().Style(style.FontSize(12), style.MaxLines(2), style.Ellipsis("…"))
}

func (a *app) inspectorTask(task durable.Task, index int) {
	layout.Card().Style(style.Padding(9), style.Gap(5)).Children(func() {
		ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			display.Text(a.taskKindName(task.Kind)).Style(style.FontWeight(style.Bold), style.Grow(1), style.MinWidth(0), style.MaxLines(1), style.Ellipsis("…"))
			display.Text(a.taskStateName(task.State)).Style(style.FontSize(11), style.TextColor(taskStateColor(task.State)))
		})
		meta := ""
		if task.Policy != "" {
			meta = a.tr("permissionPrefix") + a.policyName(task.Policy)
		}
		if task.Attempt > 0 {
			if meta != "" {
				meta += " · "
			}
			meta += a.tr("attemptPrefix") + strconv.Itoa(task.Attempt)
		}
		if meta != "" {
			display.Text(meta).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
		}
		if task.Path != "" {
			display.Text(task.Path).Selectable().Style(style.FontSize(12), style.MaxLines(3), style.Ellipsis("…"))
		}
		if task.Child == "" {
			return
		}
		child := a.sessionByID(task.Child)
		summary := task.Child
		if child.Title != "" {
			summary = child.Title
		}
		if child.Status != "" {
			summary += " · " + a.statusName(child.Status)
		}
		display.Text(a.tr("childPrefix")+summary).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.MaxLines(2), style.Ellipsis("…"))
		key := "open-child:" + strconv.Itoa(index) + ":" + task.ID
		action.Button(a.tr("openChild"), action.ButtonProps{Variant: action.Transparent, Size: action.SizeMD}).Style(style.Width(style.Fill), style.Justify(style.Start)).Key(key).Disabled(a.busy).OnClick(func() {
			a.clearDraft()
			a.load(task.Child, "", nil)
		})
	})
}

func (a *app) sessionByID(id string) durable.Session {
	for _, session := range a.sessions {
		if session.ID == id {
			return session
		}
	}
	return durable.Session{}
}

func (a *app) taskKindName(kind string) string {
	switch kind {
	case "tool":
		return a.tr("taskTool")
	case "model":
		return a.tr("taskModel")
	case "submission":
		return a.tr("taskSubmission")
	default:
		if kind == "" {
			return a.tr("taskDefault")
		}
		return kind
	}
}

func (a *app) taskStateName(state string) string {
	switch state {
	case "pending":
		return a.tr("taskPending")
	case "preparing":
		return a.tr("taskPreparing")
	case "running":
		return a.tr("taskRunning")
	case "waiting":
		return a.tr("taskWaiting")
	case "children":
		return a.tr("taskChildren")
	case "done", "completed":
		return a.tr("taskDone")
	case "failed":
		return a.tr("taskFailed")
	case "unknown":
		return a.tr("taskUnknown")
	case "cancelled":
		return a.tr("taskCancelled")
	default:
		return state
	}
}

func taskKindName(kind string) string {
	switch kind {
	case "tool":
		return translate(localeZhHans, "taskTool")
	case "model":
		return translate(localeZhHans, "taskModel")
	case "submission":
		return translate(localeZhHans, "taskSubmission")
	default:
		if kind == "" {
			return translate(localeZhHans, "taskDefault")
		}
		return kind
	}
}

func taskStateName(state string) string {
	switch state {
	case "pending":
		return translate(localeZhHans, "taskPending")
	case "preparing":
		return translate(localeZhHans, "taskPreparing")
	case "running":
		return translate(localeZhHans, "taskRunning")
	case "waiting":
		return translate(localeZhHans, "taskWaiting")
	case "children":
		return translate(localeZhHans, "taskChildren")
	case "done", "completed":
		return translate(localeZhHans, "taskDone")
	case "failed":
		return translate(localeZhHans, "taskFailed")
	case "unknown":
		return translate(localeZhHans, "taskUnknown")
	case "cancelled":
		return translate(localeZhHans, "taskCancelled")
	default:
		return state
	}
}

func taskStateColor(state string) style.Color {
	switch state {
	case "failed", "unknown":
		return style.Palette.Danger
	case "waiting", "children":
		return style.Palette.Warning
	case "done", "completed":
		return style.Palette.Success
	default:
		return style.Palette.TextMuted
	}
}

func (a *app) policyName(policy string) string {
	switch policy {
	case "safe":
		return a.tr("policySafe")
	case "verify":
		return a.tr("policyVerify")
	case "never":
		return a.tr("policyNever")
	default:
		return policy
	}
}

func policyName(policy string) string {
	switch policy {
	case "safe":
		return translate(localeZhHans, "policySafe")
	case "verify":
		return translate(localeZhHans, "policyVerify")
	case "never":
		return translate(localeZhHans, "policyNever")
	default:
		return policy
	}
}

package desktop

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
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
	}, func() {
		a.trustPromptCard()
		a.subagentRunningDock()
		a.subagentStatusDock()
		a.prompt()
	})
	dcomp.BindSubagentClock(a.subagentClock)
	ui.Shortcut(0, ui.KeyEscape, func() {
		if a.snap.Session.Parent == "" || a.recording != "" || a.page != "" {
			return
		}
		if a.subagentCapsuleOpen != nil && a.subagentCapsuleOpen.Peek() {
			return
		}
		a.openSession(a.snap.Session.Parent)
	})
}

func (a *app) subagentRunningDock() {
	ui.Show(func() bool {
		a.rev.Get()
		return a.snap.Session.Parent == "" && len(a.runningSubagentItems(time.Now())) > 0
	}, func() {
		ui.Column().Style(
			style.Width(style.Fill), style.Padding(0, 0, 8, 0),
			style.Enter(style.Opacity(0), style.Translate(0, 6)),
			style.Exit(style.Opacity(0), style.Translate(0, 4)),
			ui.Animate(&ui.Transition{
				Opacity: true, Pose: true,
				Animation:    ui.Animation{Spring: ui.SpringOptions{Duration: 320 * time.Millisecond, Bounce: 0}},
				ExitDuration: 160 * time.Millisecond, ExitEase: ui.EaseOut,
			}),
		).Children(func() {
			dcomp.SubagentRunningBar(dcomp.SubagentRunningBarProps{
				Label: func() string {
					a.rev.Get()
					items := a.runningSubagentItems(time.Now())
					if len(items) == 1 {
						return a.tr("subagentRunningOne")
					}
					return fmt.Sprintf(a.tr("subagentRunningFmt"), len(items))
				},
				Hint: a.tr("subagentCapsuleA11y"),
				Open: a.subagentCapsuleOpen,
				Items: func() []dcomp.SubagentRunningBarItem {
					a.rev.Get()
					items := a.runningSubagentItems(time.Now())
					list := make([]dcomp.SubagentRunningBarItem, 0, len(items))
					for _, it := range items {
						id := it.ChildID
						list = append(list, dcomp.SubagentRunningBarItem{
							ChildID: id, Title: it.Title,
							MetaFunc: func() string {
								a.rev.Get()
								sess := a.sessionByID(id)
								if sess.ID == "" {
									return ""
								}
								return a.subagentSummaryItem(sess, a.subagentNow()).Elapsed
							},
						})
					}
					return list
				},
				OnSelect: func(id string) {
					a.subagentCapsuleOpen.Set(false)
					a.openSession(id)
				},
			})
		})
	})
}

func (a *app) subagentStatusDock() {
	ui.Show(func() bool {
		a.rev.Get()
		return a.snap.Session.Parent != ""
	}, func() {
		size := ui.Current().Size()
		ui.Dynamic(func() {
			a.rev.Get()
			s := a.snap.Session
			st := subagentStateFromStatus(s.Status)
			dcomp.SubagentStatusBar(dcomp.SubagentStatusBarProps{
				StatusLabel: a.subagentStateLabel(st),
				ElapsedFunc: func() string { return sessionRunElapsed(a.snap, a.subagentNow()) },
				Model:       shortModelName(s.Model),
				BackLabel:   a.tr("mainSession"),
				EscLabel:    "Esc",
				Running:     st == subStateRunning,
				Danger:      st == subStateFailed,
				Warning:     st == subStateWaiting,
				Stopped:     st == subStateStopped,
				ShowEsc:     size.Get().Width >= 560,
				OnBack:      func() { a.openSession(s.Parent) },
			})
		})
	})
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
		return a.snap.Question != nil
	}, func() {
		ui.Dynamic(func() {
			a.rev.Get()
			a.conversationQuestion(a.snap.Session)
		})
	})
	ui.Show(func() bool {
		a.rev.Get()
		return a.snap.Approval != "" && !(a.sideOpen && canonicalSideTab(a.sideTab) == "files" && a.sideShowingChange())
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
			display.Text(a.tr("emptyConvTitle")).Style(style.FontWeight(style.Semibold), style.FontSize(22), style.FixedLineHeight(28), style.LetterSpacing(-0.4), style.Margin(0, 0, 12, 8))
			icons := []*ui.SVG{lucide.Code, lucide.Search, lucide.CheckCircle}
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
		if a.snap.ApprovalReason != "" {
			display.Text(a.snap.ApprovalReason).Selectable().Style(style.FontSize(12.5), style.TextColor(style.Palette.Text))
		}
		if a.snap.Arguments != "" {
			layout.ScrollAreaMax(120).Children(func() {
				display.Text(a.snap.Arguments).Selectable().Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			})
		}
		ui.Row().Style(style.Gap(10)).Children(func() {
			action.Button(approve, action.ButtonProps{Variant: action.Primary, Size: action.SizeLG}).Disabled(a.busy).OnClick(func() {
				a.load(s.ID, "", func(ctx context.Context) error { return a.c.Decide(ctx, task, true) })
			})
			if s.Status != "unknown" {
				if _, ok := a.c.(client.SessionModeClient); ok {
					action.Button(a.tr("trustSession"), action.ButtonProps{Variant: action.Secondary, Size: action.SizeLG}).Disabled(a.busy).OnClick(a.applySessionTrust(false)).Tooltip(a.tr("trustSessionTip"))
				}
			}
			action.Button(a.tr("reject"), action.ButtonProps{Variant: action.Tertiary, Size: action.SizeLG}).Disabled(a.busy).OnClick(func() {
				a.load(s.ID, "", func(ctx context.Context) error { return a.c.Decide(ctx, task, false) })
			})
		})
	})
}

func (a *app) currentTrustWorkspace() string {
	if a.snap.Session.ID != "" && a.snap.Session.Workspace != "" {
		return a.snap.Session.Workspace
	}
	if a.workspace >= 0 && a.workspace < len(a.info.Workspaces) {
		return a.info.Workspaces[a.workspace]
	}
	return ""
}

func (a *app) isWorkspaceTrusted(ws string) bool {
	return ws != "" && slices.Contains(a.trustedProjects, ws)
}

func (a *app) trustPromptKey() string {
	if a.snap.Session.ID != "" {
		return a.snap.Session.ID
	}
	return "fresh:" + a.currentTrustWorkspace()
}

func (a *app) shouldShowTrustPrompt() bool {
	if a.snap.Session.Parent != "" || a.isWorkspaceTrusted(a.currentTrustWorkspace()) {
		return false
	}
	if a.currentTrustWorkspace() == "" || a.trustDeclined[a.trustPromptKey()] {
		return false
	}
	if a.snap.Session.ID != "" {
		return a.snap.Session.Mode == "ask" || a.snap.Session.Mode == ""
	}
	return a.mode != 3
}

func (a *app) trustPromptCard() {
	ui.Show(func() bool {
		a.rev.Get()
		return a.shouldShowTrustPrompt()
	}, func() {
		ui.Dynamic(func() {
			a.rev.Get()
			layout.Card(layout.CardProps{Surface: layout.CardSubtle, Flat: true}).Style(style.Width(style.Fill), style.Margin(0, 0, 8, 0), style.Padding(12, 14), style.Gap(8)).Children(func() {
				display.Text(a.tr("trustCardTitle")).Style(style.FontWeight(style.Semibold), style.FontSize(13), style.TextColor(style.Palette.Text))
				display.Text(a.currentTrustWorkspace()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.MaxLines(1), style.Ellipsis("…"))
				display.Text(a.tr("trustCardBody")).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
				ui.Row().Style(style.Gap(8), style.Wrap(true)).Children(func() {
					action.Button(a.tr("trustAlways"), action.ButtonProps{Variant: action.Primary, Size: action.SizeMD}).Disabled(a.busy).OnClick(a.applySessionTrust(true))
					action.Button(a.tr("trustSessionOnly"), action.ButtonProps{Variant: action.Secondary, Size: action.SizeMD}).Disabled(a.busy).OnClick(a.applySessionTrust(false))
					action.Button(a.tr("trustDecline"), action.ButtonProps{Variant: action.Tertiary, Size: action.SizeMD}).Disabled(a.busy).OnClick(func() {
						if a.trustDeclined == nil {
							a.trustDeclined = map[string]bool{}
						}
						a.trustDeclined[a.trustPromptKey()] = true
						if a.snap.Session.ID == "" {
							a.mode = 0
							setSig(a.modeSig, 0)
						}
						a.bump()
					})
				})
			})
		})
	})
}

// applySessionTrust switches the current session (or the new-chat draft) to
// Pi-style trust mode and approves any pending tool call. When persistent is
// true, the workspace is also remembered in preferences so future new chats
// on this project start trusted without asking again.
func (a *app) applySessionTrust(persistent bool) func() {
	return func() {
		a.init()
		ws := a.currentTrustWorkspace()
		if ws == "" {
			return
		}
		if a.trustDeclined != nil {
			delete(a.trustDeclined, a.trustPromptKey())
		}
		if persistent && !slices.Contains(a.trustedProjects, ws) {
			a.trustedProjects = append(a.trustedProjects, ws)
			a.savePreferences()
		}
		a.mode = 3
		setSig(a.modeSig, 3)
		sid := a.snap.Session.ID
		if sid == "" || a.c == nil {
			a.bump()
			return
		}
		mc, _ := a.c.(client.SessionModeClient)
		task := a.snap.Approval
		a.load(sid, "", func(ctx context.Context) error {
			if mc != nil {
				if err := mc.SetSessionMode(ctx, sid, "trust"); err != nil {
					return err
				}
			}
			if task != "" {
				return a.c.Decide(ctx, task, true)
			}
			return nil
		})
	}
}

func (a *app) submitQuestionAnswer(sessionID, taskID, answer string) {
	answer = strings.TrimSpace(answer)
	if answer == "" || taskID == "" || a.c == nil || a.busy {
		return
	}
	qc, ok := a.c.(client.QuestionsClient)
	if !ok {
		return
	}
	a.questionInput = ""
	a.questionSelected = nil
	a.questionTaskID = ""
	setSig(a.questionInputSig, "")
	a.load(sessionID, "", func(ctx context.Context) error {
		return qc.Answer(ctx, taskID, answer)
	})
}

func (a *app) conversationQuestion(s durable.Session) {
	q := a.snap.Question
	if q == nil || q.TaskID == "" {
		return
	}
	if a.questionTaskID != q.TaskID {
		a.questionTaskID = q.TaskID
		a.questionSelected = map[string]bool{}
		a.questionInput = ""
		setSig(a.questionInputSig, "")
	}
	composeMulti := func(custom string) string {
		var parts []string
		for _, opt := range q.Options {
			if a.questionSelected[opt] {
				parts = append(parts, opt)
			}
		}
		custom = strings.TrimSpace(custom)
		if custom != "" {
			parts = append(parts, custom)
		}
		return strings.Join(parts, ", ")
	}
	layout.Card(layout.CardProps{Surface: layout.CardSubtle, Flat: true}).Style(style.Padding(12, 14), style.Gap(10)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			display.Icon(lucide.HelpCircle, 15).Style(style.TextColor(style.Palette.Accent))
			display.Text(a.tr("questionTitle")).Style(style.FontWeight(style.Semibold), style.FontSize(13), style.TextColor(style.Palette.Text))
		})
		display.Text(q.Question).Selectable().Style(style.FontSize(13), style.TextColor(style.Palette.Text))
		if len(q.Options) > 0 {
			ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(6)).Children(func() {
				for _, opt := range q.Options {
					opt := opt
					variant := action.Secondary
					if q.MultiSelect && a.questionSelected[opt] {
						variant = action.Primary
					}
					action.Button(opt, action.ButtonProps{Variant: variant, Size: action.SizeMD}).Disabled(a.busy).OnClick(func() {
						if !q.MultiSelect {
							a.submitQuestionAnswer(s.ID, q.TaskID, opt)
							return
						}
						if a.questionSelected == nil {
							a.questionSelected = map[string]bool{}
						}
						a.questionSelected[opt] = !a.questionSelected[opt]
						a.bump()
					})
				}
			})
		}
		ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Box().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
				field.Input(a.questionInputSig, a.tr("questionCustomPh"), field.InputProps{
					Placeholder: a.tr("questionCustomPh"),
					Size:        field.InputMD,
				})
			})
			action.Button(a.tr("questionSubmit"), action.ButtonProps{Variant: action.Primary, Size: action.SizeMD}).Disabled(func() bool {
				a.rev.Get()
				custom := ""
				if a.questionInputSig != nil {
					custom = a.questionInputSig.Get()
				}
				return a.busy || composeMulti(custom) == ""
			}).OnClick(func() {
				custom := a.questionInput
				if a.questionInputSig != nil {
					custom = a.questionInputSig.Peek()
				}
				a.submitQuestionAnswer(s.ID, q.TaskID, composeMulti(custom))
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

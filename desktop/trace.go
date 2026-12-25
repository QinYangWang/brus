package desktop

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/display"
	"github.com/QinYangWang/brus/components/lucide"
	"github.com/QinYangWang/brus/components/theme"
	dcomp "github.com/QinYangWang/brus/desktop/components"
	"github.com/QinYangWang/brus/durable"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

type turnTrace struct {
	RunID, Status     string
	Created, Finished int64
	User              *durable.Entry
	Calls             []ai.Call
	Outputs           map[string]durable.Entry
	ExtraOutputs      []durable.Entry
	Answer            *durable.Entry
	Partial           string
}

// groupTurns groups snapshot entries by run. A turn has one user prompt, any
// tool calls and tool outputs recorded under that run, and the final assistant
// reply. Only real recorded timestamps and statuses are used.
func groupTurns(entries []durable.Entry, sessionRun, partial string) []turnTrace {
	var turns []turnTrace
	byRun := map[string]int{}
	for i := range entries {
		e := &entries[i]
		key := e.RunID
		if key == "" {
			if e.Message.Role == "user" || len(turns) == 0 {
				key = "entry:" + strconv.FormatInt(e.ID, 10)
			} else {
				key = turns[len(turns)-1].RunID
			}
		}
		idx, ok := byRun[key]
		if !ok {
			turns = append(turns, turnTrace{RunID: key, Status: e.Status, Created: e.Created, Finished: e.Finished, Outputs: map[string]durable.Entry{}})
			idx = len(turns) - 1
			byRun[key] = idx
		}
		t := &turns[idx]
		if e.Status != "" {
			t.Status = e.Status
		}
		if t.Created == 0 && e.Created != 0 {
			t.Created = e.Created
		}
		if e.Finished != 0 {
			t.Finished = e.Finished
		}
		switch e.Message.Role {
		case "user":
			t.User = e
		case "assistant":
			if len(e.Message.Calls) > 0 {
				t.Calls = append(t.Calls, e.Message.Calls...)
			} else {
				t.Answer = e
			}
		case "tool":
			t.Outputs[e.Message.CallID] = *e
		}
	}
	if partial != "" {
		if idx, ok := byRun[sessionRun]; ok {
			turns[idx].Partial = partial
		} else {
			turns = append(turns, turnTrace{RunID: sessionRun, Status: "running", Created: time.Now().Unix(), Partial: partial, Outputs: map[string]durable.Entry{}})
		}
	}
	for i := range turns {
		tt := &turns[i]
		known := map[string]bool{}
		for _, c := range tt.Calls {
			known[c.ID] = true
		}
		for callID, out := range tt.Outputs {
			if callID == "" || !known[callID] {
				tt.ExtraOutputs = append(tt.ExtraOutputs, out)
			}
		}
	}
	return turns
}

var (
	pencilIcon     = lucide.Pencil
	copyIcon       = lucide.Copy
	checkIcon      = lucide.Check
	fileSearchIcon = lucide.FileSearch
	globeIcon      = lucide.Globe
)

func formatTurnTimeLocale(locale string, sec int64) string {
	if sec <= 0 {
		return ""
	}
	t := time.Unix(sec, 0).Local()
	return formatMonthDay(locale, int(t.Month()), t.Day()) + " " + t.Format("15:04")
}

func formatTurnTime(sec int64) string {
	return formatTurnTimeLocale(localeZhHans, sec)
}

func formatDayLabelLocale(locale string, sec int64) string {
	if sec <= 0 {
		return ""
	}
	t := time.Unix(sec, 0).Local()
	if locale == localeEN {
		weekdays := []string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}
		return formatMonthDay(locale, int(t.Month()), t.Day()) + ", " + weekdays[int(t.Weekday())]
	}
	weekdays := []string{"星期日", "星期一", "星期二", "星期三", "星期四", "星期五", "星期六"}
	return formatMonthDay(locale, int(t.Month()), t.Day()) + weekdays[int(t.Weekday())]
}

func formatDayLabel(sec int64) string {
	return formatDayLabelLocale(localeZhHans, sec)
}

func sameDay(a, b int64) bool {
	if a <= 0 || b <= 0 {
		return false
	}
	ta, tb := time.Unix(a, 0).Local(), time.Unix(b, 0).Local()
	return ta.Year() == tb.Year() && ta.YearDay() == tb.YearDay()
}

func cleanUserPrompt(content string) string {
	rest := content
	for {
		i := strings.Index(rest, "--- 附件 \"")
		if i < 0 {
			break
		}
		j := strings.Index(rest[i:], "\" ---\n")
		if j < 0 {
			break
		}
		after := rest[i+j+6:]
		k := strings.Index(after, "\n--- 附件结束 ---\n\n")
		if k < 0 {
			break
		}
		rest = rest[:i] + after[k+len("\n--- 附件结束 ---\n\n"):]
	}
	return strings.TrimSpace(rest)
}

func turnDurationLabelLocale(locale string, t turnTrace, active bool, now time.Time) string {
	if t.Created <= 0 {
		if active {
			return translate(locale, "thinking")
		}
		return translate(locale, "statusCompleted")
	}
	start := time.Unix(t.Created, 0)
	end := time.Unix(t.Finished, 0)
	if active || t.Finished <= 0 {
		sec := int(now.Sub(start).Seconds())
		if sec < 0 {
			sec = 0
		}
		if sec == 0 {
			return translate(locale, "thinkingDots")
		}
		return formatPlural(locale, "runningSecFmt", sec)
	}
	sec := int(end.Sub(start).Seconds())
	if sec < 0 {
		sec = 0
	}
	return formatPlural(locale, "elapsedSecFmt", sec)
}

func formatPlural(locale, key string, sec int) string {
	return strings.ReplaceAll(translate(locale, key), "%d", strconv.Itoa(sec))
}

func turnDurationLabel(t turnTrace, active bool, now time.Time) string {
	return turnDurationLabelLocale(localeZhHans, t, active, now)
}

type traceRowView struct {
	icon                     *ui.SVG
	verb, detail             string
	add, del                 int
	isSearch, isEdit, hasAdd bool
	mono                     bool
	outputID                 string
	callID, subPrompt        string
	isDelegate               bool
}

func buildTraceRows(t turnTrace, loc ...string) []traceRowView {
	locale := localeZhHans
	if len(loc) > 0 && loc[0] != "" {
		locale = loc[0]
	}
	var rows []traceRowView
	for _, extra := range t.ExtraOutputs {
		preview := strings.TrimSpace(strings.Split(extra.Message.Content, "\n")[0])
		runes := []rune(preview)
		if len(runes) > 56 {
			preview = string(runes[:56]) + "…"
		}
		rows = append(rows, traceRowView{icon: checkIcon, verb: translate(locale, "toolOutput"), detail: preview, outputID: "entry:" + strconv.FormatInt(extra.ID, 10)})
	}
	for _, call := range t.Calls {
		name := call.Function.Name
		var args map[string]any
		_ = json.Unmarshal([]byte(call.Function.Arguments), &args)
		strArg := func(keys ...string) string {
			for _, k := range keys {
				if v, ok := args[k].(string); ok && v != "" {
					return v
				}
			}
			return ""
		}
		row := traceRowView{icon: checkIcon, verb: name, mono: true, outputID: call.ID, callID: call.ID}
		switch name {
		case "delegate":
			prompt := strArg("prompt")
			row.verb, row.detail, row.subPrompt = "subagent", subagentPromptTitle(prompt, 72), prompt
			row.isDelegate, row.icon = true, lucide.Sparkles
		case "read":
			row.verb, row.detail = "Read", strArg("path")
			row.icon = fileSearchIcon
		case "list", "glob":
			row.verb, row.detail = "List", strArg("path", "pattern")
			row.icon = lucide.Folder
		case "grep":
			q, path := strArg("query"), strArg("path")
			row.detail = q
			if path != "" {
				row.detail = path + ": " + q
			}
			row.verb = translate(locale, "searched")
			row.isSearch = true
			row.icon = lucide.Search
		case "write":
			p := strArg("path")
			content := strArg("content")
			row.verb, row.detail = "Write", p
			row.isEdit = true
			row.add = countNonEmptyLines(content)
			row.hasAdd = true
			row.icon = checkIcon
		case "edit":
			row.verb, row.detail = "Edit", strArg("path")
			row.isEdit = true
			old := strArg("old")
			newStr := strArg("content")
			row.add, row.del = countNonEmptyLines(newStr), countNonEmptyLines(old)
			row.hasAdd = true
			row.icon = checkIcon
		case "shell", "bash":
			row.verb, row.detail = "Run", strArg("command")
			row.icon = lucide.Terminal
		case "ask_user":
			row.verb, row.detail = translate(locale, "askVerb"), strArg("question")
			row.icon = lucide.HelpCircle
		default:
			row.detail = strArg("query", "pattern", "path")
			if strings.Contains(name, "search") {
				row.verb = strings.ReplaceAll(translate(locale, "searchedFmt"), "%s", row.detail)
				row.detail = ""
				row.isSearch = true
				row.icon = lucide.Search
			}
			if strings.HasPrefix(name, "mcp_") {
				row.icon = globeIcon
			}
		}
		if out, ok := t.Outputs[call.ID]; ok && row.detail == "" && !row.isSearch {
			preview := strings.TrimSpace(strings.Split(out.Message.Content, "\n")[0])
			runes := []rune(preview)
			if len(runes) > 40 {
				preview = string(runes[:40]) + "…"
			}
			row.detail = preview
		}
		rows = append(rows, row)
	}
	return rows
}

func countNonEmptyLines(s string) int {
	if s == "" {
		return 0
	}
	n := 1
	for _, r := range s {
		if r == '\n' {
			n++
		}
	}
	return n
}

func (a *app) conversationTurns(scroll *ui.ScrollState, clearance *ui.Signal[float32]) {
	c := ui.Current()
	// Update the items without replacing the list during a stream or thumb drag.
	var turns []turnTrace
	items := func() []turnTrace {
		a.rev.Get()
		turns = groupTurns(a.snap.Entries, a.snap.Session.Run, a.snap.Partial)
		return turns
	}
	dcomp.ConversationList(scroll, items, func(t turnTrace) string { return t.RunID }, func(turn turnTrace, r ui.ListRow) {
		idx := ui.Untrack(r.Index)
		s := a.snap.Session
		active := s.Status == "running" || s.Status == "children" || s.Status == "unknown"
		isFirst := func() bool { return r.Index() == 0 }
		isLast := func() bool {
			a.rev.Get()
			return r.Index() == len(turns)-1
		}
		dcomp.ConversationTurn(isFirst, isLast, clearance, func() {
			ui.Show(isFirst, a.conversationHeader)
			ui.Show(func() bool {
				a.rev.Get()
				i := r.Index()
				return turn.Created > 0 && i > 0 && i < len(turns) && !sameDay(turns[i-1].Created, turn.Created)
			}, func() {
				dcomp.DayDivider(formatDayLabelLocale(a.locale(), turn.Created))
			})
			a.turnView(turn, idx, (active && turn.RunID == s.Run) || (turn.Status == "running" && turn.Partial != ""), ui.Untrack(func() bool { return r.Index() == len(turns)-1 }), c.Now())
			ui.Show(isLast, a.conversationFooter)
		})
	})
}

func (a *app) turnView(turn turnTrace, index int, isActive bool, isLast bool, now time.Time) {
	ui.Column().Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(12)).Children(func() {
		locale := a.locale()
		if turn.User != nil {
			text := cleanUserPrompt(turn.User.Message.Content)
			hovered := ui.NewSignal(false)
			userCol := ui.Column().Style(style.Align(style.End), style.Width(style.Fill), style.MinWidth(0), style.Gap(3))
			userCol.OnHover(func(in bool) { hovered.Set(in) })
			userCol.Children(func() {
				if text != "" {
					ui.Row().Style(
						style.Width(style.Fill), style.Justify(style.End),
						style.Enter(style.Opacity(0), style.Translate(0, 8)),
						ui.Animate(&ui.Transition{Opacity: true, Pose: true, Animation: ui.Animation{Spring: ui.SpringOptions{Duration: 320 * time.Millisecond, Bounce: 0}}}),
					).Children(func() {
						dcomp.UserMessage(text, a.bodySize())
					})
				}
				ui.Row().Style(
					style.Justify(style.End),
					style.AlignSelf(style.End),
					style.Gap(2),
					style.Align(style.Center),
					style.Dynamic(func() style.Attr {
						if hovered.Get() {
							return style.Opacity(1)
						}
						return style.Opacity(0.5)
					}),
				).Children(func() {
					if tstr := formatTurnTimeLocale(locale, turn.Created); tstr != "" {
						display.Text(tstr).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.Margin(0, 3, 0, 0))
					}
					action.IconButton(pencilIcon, a.tr("editMsgKey")+strconv.Itoa(index), action.ButtonProps{Variant: action.Transparent, Size: action.SizeIconSM, Tooltip: a.tr("editToInput")}).OnClick(func() {
						a.input = text
						a.promptFocus = true
						setSig(a.inputSig, text)
						a.bump()
					})
					action.IconButton(copyIcon, a.tr("copyMsgKey")+strconv.Itoa(index), action.ButtonProps{Variant: action.Transparent, Size: action.SizeIconSM, Tooltip: a.tr("copyMessage")}).OnClick(func() {
						if err := mygo.Clipboard.Write(transfer.TextData(text)); err != nil {
							a.notice = a.tr("copyFailed") + err.Error()
							a.bump()
						}
					})
				})
			})
		}
		rows := buildTraceRows(turn, locale)
		working := isActive || (a.snap.Session.ID != "" && turn.Status == "running" && turn.RunID == a.snap.Session.Run)
		traceLabel := turnDurationLabelLocale(locale, turn, working, now)
		if a.snap.Session.Status == "waiting" && isLast && a.snap.Approval != "" {
			traceLabel = a.tr("statusWaiting")
		}
		openKey := "trace:" + turn.RunID + ":" + strconv.Itoa(index)
		openInitial := len(rows) > 0 && (a.Verbose || working || (turn.User == nil && turn.Answer == nil) || (a.snap.Approval != "" && isLast))
		open := stateBool(a, openKey, openInitial)
		if a.Verbose && working && len(rows) == 0 && !open.Peek() {
			delete(a.expanded, openKey)
		}
		dcomp.CollapsibleTrace(open, traceLabel, nil, func() {
			if len(rows) == 0 {
				if working {
					display.TextMuted(a.tr("generatingReply"))
				} else {
					display.TextMuted(a.tr("preparingCtx"))
				}
				return
			}
			for ri, row := range rows {
				row := row
				itemKey := openKey + ":row:" + strconv.Itoa(ri)
				if row.isDelegate {
					var call ai.Call
					for _, c := range turn.Calls {
						if c.ID == row.callID {
							call = c
							break
						}
					}
					item := a.delegateSubagentItem(call, turn, time.Now())
					if row.detail != "" {
						item.Title = row.detail
					}
					out, hasOut := turn.Outputs[row.outputID]
					var openSig *ui.Signal[bool]
					if hasOut || item.ChildID != "" {
						openSig = stateBool(a, itemKey+":subout", false)
					}
					fullTip := item.FullPrompt
					if r := []rune(fullTip); len(r) > 200 {
						fullTip = string(r[:200]) + "…"
					}
					col := theme.Colors.BrandSolid
					switch item.State {
					case subStateWaiting:
						col = style.Palette.Warning
					case subStateFailed:
						col = style.Palette.Danger
					case subStateDone:
						col = style.Palette.Success
					case subStateStopped:
						col = style.Palette.TextMuted
					}
					var metaFn func() string
					if item.State == subStateRunning || item.State == subStateWaiting {
						metaFn = func() string {
							a.rev.Get()
							return a.delegateSubagentItem(call, turn, a.subagentNow()).Elapsed
						}
					}
					dcomp.SubagentRow(dcomp.SubagentRowProps{
						Title: item.Title, FullTitle: fullTip, StatusLabel: item.StatusLabel, Meta: item.Elapsed, MetaFunc: metaFn,
						StatusColor: col, CanOpen: item.CanOpen, Open: openSig, AnimateIn: true,
						Output: out.Message.Content, EmptyOutput: a.tr("subagentRunningPlaceholder"),
						ExpandLabel: a.tr("subagentToggleResult"), CollapseLabel: a.tr("subagentHideResult"),
						OnOpen: func() { a.openSession(item.ChildID) },
					})
					continue
				}
				out, hasOut := turn.Outputs[row.outputID]
				output := ""
				if hasOut {
					output = out.Message.Content
				}
				if id, err := strconv.ParseInt(strings.TrimPrefix(row.outputID, "entry:"), 10, 64); strings.HasPrefix(row.outputID, "entry:") && err == nil {
					for _, e := range a.snap.Entries {
						if e.ID == id {
							output, hasOut = e.Message.Content, true
							break
						}
					}
				}
				a.traceRow(row, itemKey, output, hasOut && output != "")
			}
		})

		if turn.Answer != nil && turn.Answer.Message.Content != "" {
			ui.Column().Style(
				style.Width(style.Fill), style.MinWidth(0),
				style.Enter(style.Opacity(0), style.Translate(0, 8)),
				ui.Animate(&ui.Transition{Opacity: true, Pose: true, Animation: ui.Animation{Spring: ui.SpringOptions{Duration: 320 * time.Millisecond, Bounce: 0}}}),
			).Children(func() {
				dcomp.Markdown(turn.Answer.Message.Content, a.bodySize())
			})
		}
		if turn.Partial != "" {
			dcomp.MarkdownStream(turn.Partial, !working, a.bodySize())
		}
		if turn.Answer != nil && turn.Answer.Message.Content != "" {
			hovered := ui.NewSignal(false)
			row := ui.Row().Style(
				style.Gap(4),
				style.Margin(-6, 0, 0, 0),
				style.Enter(style.Opacity(0), style.Translate(0, 4)),
				ui.Animate(&ui.Transition{
					Opacity: true, Pose: true, Colors: true,
					Animation: ui.Animation{Spring: ui.SpringOptions{Duration: 340 * time.Millisecond, Bounce: 0}},
				}),
				style.Dynamic(func() style.Attr {
					if hovered.Get() {
						return style.Opacity(1)
					}
					return style.Opacity(0.55)
				}),
			)
			row.OnHover(func(in bool) { hovered.Set(in) })
			row.Children(func() {
				action.IconButton(copyIcon, a.tr("copyReply")+":"+strconv.Itoa(index), action.ButtonProps{Variant: action.Transparent, Size: action.SizeIconSM, Tooltip: a.tr("copyReply")}).OnClick(func() {
					if err := mygo.Clipboard.Write(transfer.TextData(turn.Answer.Message.Content)); err != nil {
						a.notice = a.tr("copyFailed") + err.Error()
						a.bump()
					}
				})
			})
		}
	})
}

func (a *app) traceRow(row traceRowView, key, output string, hasOutput bool) {
	open := stateBool(a, key, false)
	p := dcomp.TraceRowProps{
		Icon: row.icon, Verb: row.verb, Detail: row.detail,
		Add: row.add, Del: row.del, HasAdd: row.hasAdd,
		Open: open,
	}
	if strings.HasPrefix(row.outputID, "entry:") {
		p.ExpandLabel = a.tr("expandToolOut")
		p.CollapseLabel = a.tr("collapseToolOut")
	}
	if hasOutput {
		p.Output = output
	}
	dcomp.TraceRow(p)
}

func stateBool(a *app, key string, initial bool) *ui.Signal[bool] {
	s := conversationStateFor(a)
	if p := s.expanded[key]; p != nil {
		return p
	}
	if s.expanded == nil {
		s.expanded = map[string]*ui.Signal[bool]{}
	}
	v := ui.NewSignal(initial)
	s.expanded[key] = v
	return v
}

func (t turnTrace) CreatedStr() string { return formatTurnTime(t.Created) }

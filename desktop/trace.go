package desktop

import (
	"encoding/json"
	"fmt"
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

type turnPartKind int

const (
	partReasoning turnPartKind = iota
	partTool
	partNote
	partExtraOutput
)

type turnPart struct {
	Kind      turnPartKind
	ID        string
	Text      string
	Call      ai.Call
	Extra     durable.Entry
	Streaming bool
}

type turnTrace struct {
	RunID, Status     string
	Created, Finished int64
	User              *durable.Entry
	Calls             []ai.Call
	Outputs           map[string]durable.Entry
	ExtraOutputs      []durable.Entry
	Parts             []turnPart
	Answer            *durable.Entry
	Partial           string
	PartialThinking   string
	LiveOutputs       map[string]string
}

func appendTailUTF8(cur, chunk string, maxBytes int) string {
	s := cur + chunk
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	start := len(s) - maxBytes
	for start < len(s) && (s[start]&0xc0) == 0x80 {
		start++
	}
	return s[start:]
}

func hasLiveToolOutput(tasks []durable.Task) bool {
	for _, t := range tasks {
		if t.Kind == "tool" && t.Output != "" {
			return true
		}
	}
	return false
}

// groupTurns groups snapshot entries by run. A turn has one user prompt, any
// reasoning blocks, intermediate notes, tool calls and tool outputs recorded
// under that run in chronological order, and the final assistant reply.
// Only real recorded timestamps and statuses are used.
func groupTurns(entries []durable.Entry, sessionRun, partial string) []turnTrace {
	var turns []turnTrace
	byRun := map[string]int{}
	for i := range entries {
		e := &entries[i]
		// An internal summary uses the user role for model compatibility.
		if e.Kind == "compaction" {
			continue
		}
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
			if r := strings.TrimSpace(e.Message.Reasoning); r != "" {
				slot := 0
				for _, p := range t.Parts {
					if p.Kind == partReasoning {
						slot++
					}
				}
				t.Parts = append(t.Parts, turnPart{
					Kind: partReasoning,
					ID:   "reason-slot:" + strconv.Itoa(slot),
					Text: r,
				})
			}
			if len(e.Message.Calls) > 0 {
				if note := strings.TrimSpace(e.Message.Content); note != "" {
					t.Parts = append(t.Parts, turnPart{
						Kind: partNote,
						ID:   "note:" + strconv.FormatInt(e.ID, 10),
						Text: note,
					})
				}
				t.Calls = append(t.Calls, e.Message.Calls...)
				for _, call := range e.Message.Calls {
					t.Parts = append(t.Parts, turnPart{
						Kind: partTool,
						ID:   "call:" + call.ID,
						Call: call,
					})
				}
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
				tt.Parts = append(tt.Parts, turnPart{
					Kind:  partExtraOutput,
					ID:    "entry:" + strconv.FormatInt(out.ID, 10),
					Extra: out,
				})
			}
		}
		// Ensure part IDs are strictly unique within a turn for keyed ui.For.
		seenID := map[string]int{}
		for pi := range tt.Parts {
			id := tt.Parts[pi].ID
			if n := seenID[id]; n > 0 {
				tt.Parts[pi].ID = id + ":" + strconv.Itoa(n)
			}
			seenID[id]++
		}
	}
	return turns
}

func groupTurnsFromSnapshot(snap durable.Snapshot, extraLiveOut map[string]string) []turnTrace {
	turns := groupTurns(snap.Entries, snap.Session.Run, snap.Partial)
	pt := strings.TrimSpace(snap.PartialThinking)
	liveByCall := map[string]string{}
	for _, task := range snap.Tasks {
		if task.Kind != "tool" || task.CallID == "" {
			continue
		}
		out := task.Output
		if out == "" && extraLiveOut != nil {
			out = extraLiveOut[task.ID]
		}
		if out != "" {
			liveByCall[task.CallID] = out
		}
	}
	if pt == "" && len(liveByCall) == 0 {
		return turns
	}
	runID := snap.Session.Run
	idx := -1
	for i := range turns {
		if turns[i].RunID == runID {
			idx = i
			break
		}
	}
	if idx < 0 {
		turns = append(turns, turnTrace{
			RunID:   runID,
			Status:  "running",
			Created: time.Now().Unix(),
			Outputs: map[string]durable.Entry{},
		})
		idx = len(turns) - 1
	}
	t := &turns[idx]
	if pt != "" {
		t.PartialThinking = pt
		t.Parts = append(t.Parts, turnPart{
			Kind:      partReasoning,
			ID:        "reason:live",
			Text:      pt,
			Streaming: true,
		})
	}
	if len(liveByCall) > 0 {
		t.LiveOutputs = liveByCall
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
	return formatMonthDay(locale, int(t.Month()), t.Day()) + translate(locale, fmt.Sprintf("weekday%d", int(t.Weekday())))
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
		i := strings.Index(rest, "--- Attachment \"")
		if i < 0 {
			break
		}
		j := strings.Index(rest[i:], "\" ---\n")
		if j < 0 {
			break
		}
		after := rest[i+j+6:]
		k := strings.Index(after, "\n--- End of attachment ---\n\n")
		if k < 0 {
			break
		}
		rest = rest[:i] + after[k+len("\n--- End of attachment ---\n\n"):]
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
		rows = append(rows, buildExtraOutputRow(extra, locale))
	}
	for _, call := range t.Calls {
		rows = append(rows, buildTraceRowForCall(call, t, locale))
	}
	return rows
}

func buildExtraOutputRow(extra durable.Entry, locale string) traceRowView {
	preview := strings.TrimSpace(strings.Split(extra.Message.Content, "\n")[0])
	runes := []rune(preview)
	if len(runes) > 56 {
		preview = string(runes[:56]) + "…"
	}
	return traceRowView{icon: checkIcon, verb: translate(locale, "toolOutput"), detail: preview, outputID: "entry:" + strconv.FormatInt(extra.ID, 10)}
}

func buildTraceRowForCall(call ai.Call, t turnTrace, locale string) traceRowView {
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
		if row.detail == "" {
			var batch struct {
				Paths    []string
				Sections []struct {
					Path, Symbol string
					Offset       int
				}
			}
			if json.Unmarshal([]byte(call.Function.Arguments), &batch) == nil {
				for _, s := range batch.Sections {
					target := s.Path
					if s.Symbol != "" {
						target += "#" + s.Symbol
					} else if s.Offset > 0 {
						target += ":" + strconv.Itoa(s.Offset)
					}
					batch.Paths = append(batch.Paths, target)
				}
				row.detail = strings.Join(batch.Paths, ", ")
			}
		}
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
		var add, del int
		if rawEdits, ok := args["edits"].([]any); ok && len(rawEdits) > 0 {
			for _, item := range rawEdits {
				m, ok := item.(map[string]any)
				if !ok {
					continue
				}
				oldStr, _ := m["old"].(string)
				if oldStr == "" {
					oldStr, _ = m["oldText"].(string)
				}
				newStr, _ := m["content"].(string)
				if newStr == "" {
					newStr, _ = m["newText"].(string)
				}
				add += countNonEmptyLines(newStr)
				del += countNonEmptyLines(oldStr)
			}
		} else {
			old := strArg("old", "oldText")
			newStr := strArg("content", "newText")
			add, del = countNonEmptyLines(newStr), countNonEmptyLines(old)
		}
		row.add, row.del = add, del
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
	return row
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

func (a *app) reasoningSize() float32 {
	sz := a.bodySize() - 1.5
	if sz < 12 {
		return 12
	}
	return sz
}

func (a *app) currentTurns() []turnTrace {
	a.init()
	rev := a.rev.Peek()
	partial := a.partialSig.Peek()
	if a.turnsCacheValid && a.turnsCacheRev == rev && a.turnsCachePartial == partial {
		a.attachLiveOutputs(a.turnsCache)
		return a.turnsCache
	}
	turns := groupTurns(a.snap.Entries, a.snap.Session.Run, "")
	runID := a.snap.Session.Run
	hasLive := partial != "" || (strings.TrimSpace(a.thinkingSig.Peek()) != "" &&
		(a.snap.Session.Status == "running" || a.snap.Session.Status == "children" || a.snap.Session.Status == "unknown"))
	if hasLive {
		found := false
		for i := range turns {
			if turns[i].RunID == runID {
				found = true
				break
			}
		}
		if !found {
			turns = append(turns, turnTrace{
				RunID:   runID,
				Status:  "running",
				Created: time.Now().Unix(),
				Outputs: map[string]durable.Entry{},
			})
		}
	}
	a.turnsCache = turns
	a.turnsCacheRev = rev
	a.turnsCachePartial = partial
	a.turnsCacheValid = true
	a.attachLiveOutputs(a.turnsCache)
	return turns
}

func (a *app) attachLiveOutputs(turns []turnTrace) {
	liveByCall := map[string]string{}
	for _, task := range a.snap.Tasks {
		if task.Kind != "tool" || task.CallID == "" {
			continue
		}
		out := task.Output
		if out == "" {
			out = a.liveToolOut[task.ID]
		}
		if out == "" && a.liveToolSigs != nil && a.liveToolSigs[task.CallID] != nil {
			out = a.liveToolSigs[task.CallID].Peek()
		}
		if out != "" {
			liveByCall[task.CallID] = out
		}
	}
	for i := range turns {
		turns[i].LiveOutputs = nil
	}
	if len(liveByCall) == 0 {
		return
	}
	for i := range turns {
		for _, c := range turns[i].Calls {
			if out, ok := liveByCall[c.ID]; ok {
				if turns[i].LiveOutputs == nil {
					turns[i].LiveOutputs = map[string]string{}
				}
				turns[i].LiveOutputs[c.ID] = out
			}
		}
	}
}

func (a *app) turnByRun(runID string) (turnTrace, bool) {
	turns := a.currentTurns()
	for i := range turns {
		if turns[i].RunID == runID {
			return turns[i], true
		}
	}
	return turnTrace{}, false
}

func (a *app) conversationTurns(scroll *ui.ScrollState, clearance *ui.Signal[float32]) {
	a.init()
	c := ui.Current()
	// Key the virtual list by stable RunID strings so streaming text, thinking,
	// and tool output updates never destroy or remount the active turn row.
	items := func() []string {
		a.rev.Get()
		a.partialSig.Get()
		turns := a.currentTurns()
		ids := make([]string, len(turns))
		for i := range turns {
			ids[i] = turns[i].RunID
		}
		return ids
	}
	list := dcomp.ConversationList(scroll, items, func(id string) string { return id }, func(runID string, r ui.ListRow) {
		isFirst := func() bool { return r.Index() == 0 }
		isLast := func() bool {
			a.rev.Get()
			return r.Index() == len(a.currentTurns())-1
		}
		dcomp.ConversationTurn(isFirst, isLast, clearance, func() {
			ui.Show(isFirst, a.conversationHeader)
			ui.Show(func() bool {
				a.rev.Get()
				turns := a.currentTurns()
				i := r.Index()
				return i > 0 && i < len(turns) && turns[i].Created > 0 && !sameDay(turns[i-1].Created, turns[i].Created)
			}, func() {
				a.rev.Get()
				turns := a.currentTurns()
				i := r.Index()
				if i >= 0 && i < len(turns) {
					dcomp.DayDivider(formatDayLabelLocale(a.locale(), turns[i].Created))
				}
			})
			a.turnView(runID, r, c.Now())
			ui.Show(isLast, a.conversationFooter)
		})
	})
	a.jumpToTurn = func(turnIndex int) {
		if turnIndex >= 0 && list.Valid() {
			list.ScrollTo(turnIndex, style.Start)
		}
	}
}

func (a *app) turnView(runID string, r ui.ListRow, now time.Time) {
	ui.Column().Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(12)).Children(func() {
		getTurn := func() (turnTrace, bool) {
			a.rev.Get()
			a.partialSig.Get()
			return a.turnByRun(runID)
		}
		isLast := func() bool {
			a.rev.Get()
			return r.Index() == len(a.currentTurns())-1
		}
		isWorking := func() bool {
			a.rev.Get()
			t, ok := a.turnByRun(runID)
			s := a.snap.Session
			active := s.Status == "running" || s.Status == "children" || s.Status == "unknown"
			if active && runID == s.Run {
				return true
			}
			if s.ID != "" && ok && t.Status == "running" && runID == s.Run {
				return true
			}
			return ok && t.Status == "running" && (a.partialSig.Get() != "" || a.thinkingSig.Get() != "")
		}
		isWaitingApproval := func() bool {
			a.rev.Get()
			return a.snap.Session.Status == "waiting" && isLast() && a.snap.Approval != ""
		}
		hasAnyParts := func() bool {
			t, ok := getTurn()
			if ok && len(t.Parts) > 0 {
				return true
			}
			return isWorking() && a.thinkingSig.Get() != ""
		}

		// User message bubble mounts once and never remounts while streaming.
		ui.Show(func() bool {
			t, ok := getTurn()
			return ok && t.User != nil
		}, func() {
			ptr := ui.Untrack(func() *turnTrace {
				t, ok := a.turnByRun(runID)
				if !ok {
					return nil
				}
				return &t
			})
			if ptr == nil || ptr.User == nil {
				return
			}
			t := *ptr
			locale := a.locale()
			index := ui.Untrack(r.Index)
			text := cleanUserPrompt(t.User.Message.Content)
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
						ui.Column().Style(style.Dynamic(func() style.Attr {
							return a.findBlockHighlight(runID, "user")
						})).Children(func() {
							dcomp.UserMessage(text, a.bodySize())
						})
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
					ui.Animate(&ui.Transition{Opacity: true, Animation: ui.Animation{Duration: 150 * time.Millisecond, Ease: ui.EaseOut}}),
				).Children(func() {
					if tstr := formatTurnTimeLocale(locale, t.Created); tstr != "" {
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
		})

		traceLabelFn := func() string {
			locale := a.locale()
			if isWaitingApproval() {
				return a.tr("statusWaiting")
			}
			t, _ := getTurn()
			working := isWorking()
			curNow := now
			if working {
				curNow = a.subagentNow()
			}
			return turnDurationLabelLocale(locale, t, working, curNow)
		}

		cs := ensureTraceMaps(a)
		openKey := "trace:" + runID
		initPtr := ui.Untrack(func() *turnTrace {
			t, ok := a.turnByRun(runID)
			if !ok {
				return nil
			}
			return &t
		})
		var initTurn turnTrace
		initOK := initPtr != nil
		if initOK {
			initTurn = *initPtr
		}
		initWorking := ui.Untrack(isWorking)
		initHasParts := (initOK && len(initTurn.Parts) > 0) || (initWorking && a.thinkingSig.Peek() != "")
		initLast := ui.Untrack(isLast)
		openInitial := initHasParts && (a.Verbose || initWorking || (initOK && initTurn.User == nil && initTurn.Answer == nil) || (a.snap.Approval != "" && initLast))
		if cs.toolExpandMode == 1 {
			openInitial = true
		}
		open := stateBool(a, openKey, openInitial)
		if cs.toolExpandMode == 1 {
			open.Set(true)
			cs.traceUserToggled[openKey] = true
			cs.traceAutoState[openKey] = true
		}
		if _, tracked := cs.traceAutoState[openKey]; !tracked {
			cs.traceAutoState[openKey] = open.Peek()
		}
		cs.traceWasWorking[openKey] = initWorking

		type traceFoldState struct {
			working, hasParts, verbose, waitingApproval bool
		}
		ui.Watch(func() traceFoldState {
			return traceFoldState{
				working:         isWorking(),
				hasParts:        hasAnyParts(),
				verbose:         a.Verbose,
				waitingApproval: isWaitingApproval(),
			}
		}, func(next, prev traceFoldState) {
			if prevAuto, tracked := cs.traceAutoState[openKey]; tracked && open.Peek() != prevAuto {
				cs.traceUserToggled[openKey] = true
			}
			if !cs.traceUserToggled[openKey] {
				if next.working && next.hasParts {
					if !open.Peek() {
						open.Set(true)
					}
					cs.traceAutoState[openKey] = true
				} else if prev.working && !next.working && !next.verbose && !next.waitingApproval {
					if open.Peek() {
						open.Set(false)
					}
					cs.traceAutoState[openKey] = false
				}
			}
			cs.traceWasWorking[openKey] = next.working
		})

		dcomp.CollapsibleTraceLive(open, traceLabelFn, func() bool { return isWorking() && !isWaitingApproval() }, nil, func() {
			ui.Show(func() bool { return !hasAnyParts() }, func() {
				ui.Show(isWorking, func() { display.TextMuted(a.tr("generatingReply")) })
				ui.Show(func() bool { return !isWorking() }, func() { display.TextMuted(a.tr("preparingCtx")) })
			})

			findPart := func(id string) (turnPart, turnTrace, bool) {
				t, ok := getTurn()
				if !ok {
					return turnPart{}, turnTrace{}, false
				}
				for _, p := range t.Parts {
					if p.ID == id {
						return p, t, true
					}
				}
				return turnPart{}, t, false
			}

			partKeys := func() []string {
				t, ok := getTurn()
				var keys []string
				nReason := 0
				if ok {
					keys = make([]string, 0, len(t.Parts)+1)
					for _, p := range t.Parts {
						if p.Kind == partReasoning {
							nReason++
							if !a.showThinkingBlocks() {
								continue
							}
						}
						keys = append(keys, p.ID)
					}
				}
				if isWorking() && a.thinkingActiveSig.Get() && a.showThinkingBlocks() {
					keys = append(keys, "reason-slot:"+strconv.Itoa(nReason))
				}
				return keys
			}

			// Keyed ui.For ensures existing reasoning and tool rows never unmount
			// or replay Collapse enter animations when new parts or updates arrive.
			ui.For(partKeys, func(id string) string { return id }, func(partID string) {
				itemKey := openKey + ":" + partID
				if strings.HasPrefix(partID, "reason-slot:") {
					isStreaming := func() bool {
						_, _, persisted := findPart(partID)
						if persisted {
							return false
						}
						return isWorking() && a.thinkingActiveSig.Get()
					}
					contentFn := func() string {
						if p, _, ok := findPart(partID); ok {
							return p.Text
						}
						if isWorking() {
							return a.thinkingSig.Get()
						}
						return ""
					}
					titleFn := func() string {
						if isStreaming() {
							return a.tr("thinkingLive")
						}
						return a.tr("thoughtTitle")
					}
					rOpen := stateBool(a, itemKey+":think", true)
					pid := partID
					ui.Column().Style(style.Width(style.Fill), style.MinWidth(0), style.Dynamic(func() style.Attr {
						return a.findBlockHighlight(runID, pid)
					})).Children(func() {
						dcomp.ReasoningRow(dcomp.ReasoningRowProps{
							Key:           itemKey,
							TitleFunc:     titleFn,
							ContentFunc:   contentFn,
							StreamingFunc: isStreaming,
							FontSize:      a.reasoningSize(),
							Open:          rOpen,
							AnimateIn:     true,
						})
					})
					return
				}

				if strings.HasPrefix(partID, "note:") {
					ptr := ui.Untrack(func() *turnPart {
						p, _, ok := findPart(partID)
						if !ok {
							return nil
						}
						return &p
					})
					if ptr == nil {
						return
					}
					pid := partID
					ui.Column().Style(style.Width(style.Fill), style.MinWidth(0), style.Dynamic(func() style.Attr {
						return a.findBlockHighlight(runID, pid)
					})).Children(func() {
						dcomp.TraceNote(ptr.Text)
					})
					return
				}

				if strings.HasPrefix(partID, "entry:") {
					ptr := ui.Untrack(func() *turnPart {
						p, _, ok := findPart(partID)
						if !ok {
							return nil
						}
						return &p
					})
					if ptr == nil {
						return
					}
					row := buildExtraOutputRow(ptr.Extra, a.locale())
					output := ptr.Extra.Message.Content
					extraOpen := stateBool(a, itemKey, cs.toolExpandMode == 1)
					pid := partID
					ui.Column().Style(style.Width(style.Fill), style.MinWidth(0), style.Dynamic(func() style.Attr {
						return a.findBlockHighlight(runID, pid)
					})).Children(func() {
						a.traceRowWithAnim(row, itemKey, extraOpen, output, nil, output != "", false, true)
					})
					return
				}

				if strings.HasPrefix(partID, "call:") {
					ptr := ui.Untrack(func() *struct {
						p turnPart
						t turnTrace
					} {
						p, t, ok := findPart(partID)
						if !ok {
							return nil
						}
						return &struct {
							p turnPart
							t turnTrace
						}{p: p, t: t}
					})
					if ptr == nil {
						return
					}
					locale := a.locale()
					row := buildTraceRowForCall(ptr.p.Call, ptr.t, locale)
					if row.isDelegate {
						call := ptr.p.Call
						ui.Dynamic(func() {
							t, ok := getTurn()
							if !ok {
								return
							}
							item := a.delegateSubagentItem(call, t, time.Now())
							if row.detail != "" {
								item.Title = row.detail
							}
							out, hasOut := t.Outputs[row.outputID]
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
									return a.delegateSubagentItem(call, t, a.subagentNow()).Elapsed
								}
							}
							dcomp.SubagentRow(dcomp.SubagentRowProps{
								Title: item.Title, FullTitle: fullTip, StatusLabel: item.StatusLabel, Meta: item.Elapsed, MetaFunc: metaFn,
								StatusColor: col, CanOpen: item.CanOpen, Open: openSig, AnimateIn: true,
								Output: out.Message.Content, EmptyOutput: a.tr("subagentRunningPlaceholder"),
								ExpandLabel: a.tr("subagentToggleResult"), CollapseLabel: a.tr("subagentHideResult"),
								OnOpen: func() { a.openSession(item.ChildID) },
							})
						})
						return
					}

					drawerKey := itemKey + ":drawer"
					hasPersistedFn := func() bool {
						t, ok := getTurn()
						if !ok {
							return false
						}
						_, found := t.Outputs[row.outputID]
						return found
					}
					runningFn := func() bool {
						return isWorking() && !hasPersistedFn()
					}
					liveSig := a.liveToolSignal(row.outputID)
					outputFn := func() string {
						if t, ok := getTurn(); ok {
							if out, found := t.Outputs[row.outputID]; found {
								return out.Message.Content
							}
						}
						return liveSig.Get()
					}
					detailFn := func() string {
						if row.detail != "" {
							return row.detail
						}
						if t, ok := getTurn(); ok {
							return buildTraceRowForCall(ptr.p.Call, t, locale).detail
						}
						return ""
					}
					initRunning := ui.Untrack(runningFn)
					initOpen := initRunning && liveSig.Peek() != ""
					if cs.toolExpandMode != 0 {
						initOpen = cs.toolExpandMode == 1
					}
					rowOpen := stateBool(a, drawerKey, initOpen)
					if cs.toolExpandMode != 0 {
						rowOpen.Set(initOpen)
						cs.traceUserToggled[drawerKey] = true
					}
					if _, tracked := cs.traceAutoState[drawerKey]; !tracked {
						cs.traceAutoState[drawerKey] = rowOpen.Peek()
					}
					cs.traceWasWorking[drawerKey] = initRunning

					type toolDrawerState struct {
						running, hasPersisted, hasLive bool
					}
					ui.Watch(func() toolDrawerState {
						return toolDrawerState{
							running:      runningFn(),
							hasPersisted: hasPersistedFn(),
							hasLive:      liveSig.Get() != "",
						}
					}, func(next, _ toolDrawerState) {
						if prevAuto, tracked := cs.traceAutoState[drawerKey]; tracked && rowOpen.Peek() != prevAuto {
							cs.traceUserToggled[drawerKey] = true
						}
						if !cs.traceUserToggled[drawerKey] {
							if next.running && next.hasLive {
								if !rowOpen.Peek() {
									rowOpen.Set(true)
								}
								cs.traceAutoState[drawerKey] = true
								cs.traceWasWorking[drawerKey] = true
							} else if next.hasPersisted && cs.traceWasWorking[drawerKey] {
								if rowOpen.Peek() {
									rowOpen.Set(false)
								}
								cs.traceAutoState[drawerKey] = false
								cs.traceWasWorking[drawerKey] = false
							}
						}
					})

					pid := partID
					ui.Column().Style(style.Width(style.Fill), style.MinWidth(0), style.Dynamic(func() style.Attr {
						return a.findBlockHighlight(runID, pid)
					})).Children(func() {
						dcomp.TraceRow(dcomp.TraceRowProps{
							Key:         itemKey,
							Icon:        row.icon,
							Verb:        row.verb,
							DetailFunc:  detailFn,
							Add:         row.add,
							Del:         row.del,
							HasAdd:      row.hasAdd,
							Open:        rowOpen,
							OutputFunc:  outputFn,
							AnimateIn:   true,
							RunningFunc: runningFn,
						})
					})
				}
			})
		})

		// Unified streaming + persisted final answer mounts once and transitions
		// done: false -> true in place with zero unmount/remount jitter.
		answerTextFn := func() string {
			if isWorking() {
				if p := a.partialSig.Get(); p != "" {
					return p
				}
			}
			if t, ok := getTurn(); ok && t.Answer != nil && t.Answer.Message.Content != "" {
				return t.Answer.Message.Content
			}
			if isWorking() {
				return a.partialSig.Get()
			}
			return ""
		}
		answerDoneFn := func() bool {
			if isWorking() && a.partialSig.Get() != "" {
				return false
			}
			return a.streamDoneSig.Get()
		}
		ui.Show(func() bool { return answerTextFn() != "" }, func() {
			ui.Column().Style(style.Width(style.Fill), style.MinWidth(0), style.Dynamic(func() style.Attr {
				return a.findBlockHighlight(runID, "answer")
			})).Children(func() {
				dcomp.MarkdownStreamLive(answerTextFn, answerDoneFn, a.bodySize())
			})
		})

		// Answer copy action row.
		ui.Show(func() bool {
			t, ok := getTurn()
			return ok && t.Answer != nil && t.Answer.Message.Content != ""
		}, func() {
			index := ui.Untrack(r.Index)
			hovered := ui.NewSignal(false)
			row := ui.Row().Style(
				style.Gap(4),
				style.Margin(-6, 0, 0, 0),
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
					if t, ok := a.turnByRun(runID); ok && t.Answer != nil {
						if err := mygo.Clipboard.Write(transfer.TextData(t.Answer.Message.Content)); err != nil {
							a.notice = a.tr("copyFailed") + err.Error()
							a.bump()
						}
					}
				})
			})
		})
	})
}

func (a *app) traceRow(row traceRowView, key, output string, hasOutput, running bool) {
	a.traceRowWithOpen(row, key, stateBool(a, key, false), output, hasOutput, running)
}

func (a *app) traceRowWithOpen(row traceRowView, key string, open *ui.Signal[bool], output string, hasOutput, running bool) {
	a.traceRowWithAnim(row, key, open, output, nil, hasOutput, running, true)
}

func (a *app) traceRowWithAnim(row traceRowView, key string, open *ui.Signal[bool], output string, outputFn func() string, hasOutput, running, animateIn bool) {
	p := dcomp.TraceRowProps{
		Key:  key,
		Icon: row.icon, Verb: row.verb, Detail: row.detail,
		Add: row.add, Del: row.del, HasAdd: row.hasAdd,
		Open:       open,
		OutputFunc: outputFn,
		AnimateIn:  animateIn,
		Running:    running,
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

func ensureTraceMaps(a *app) *conversationState {
	s := conversationStateFor(a)
	if s.traceAutoState == nil {
		s.traceAutoState = map[string]bool{}
	}
	if s.traceUserToggled == nil {
		s.traceUserToggled = map[string]bool{}
	}
	if s.traceWasWorking == nil {
		s.traceWasWorking = map[string]bool{}
	}
	if s.seenPartKeys == nil {
		s.seenPartKeys = map[string]bool{}
	}
	return s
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

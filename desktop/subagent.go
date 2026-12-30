package desktop

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/durable"
)

func (a *app) subagentNow() time.Time {
	if a.subagentClock != nil {
		return time.Unix(a.subagentClock.Get(), 0)
	}
	return time.Now()
}

type subagentState int

const (
	subStateRunning subagentState = iota
	subStateWaiting
	subStateDone
	subStateFailed
	subStateStopped
)

type subagentItem struct {
	ChildID     string
	Title       string
	FullPrompt  string
	StatusLabel string
	Elapsed     string
	State       subagentState
	CanOpen     bool
}

func subagentPromptTitle(prompt string, maxRunes int) string {
	line := ""
	for _, candidate := range strings.Split(prompt, "\n") {
		trimmed := strings.TrimSpace(candidate)
		if trimmed != "" {
			line = trimmed
			break
		}
	}
	runes := []rune(line)
	if maxRunes > 0 && len(runes) > maxRunes {
		return string(runes[:maxRunes]) + "…"
	}
	return line
}

func cleanChildSessionTitle(title string) string {
	title = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(title), "Child · "))
	return subagentPromptTitle(title, 72)
}

// formatSubagentElapsed matches OpenCode's subagent elapsed buckets:
// "12s", "1m 05s", "1h 02m" (tabular, non-negative).
func formatSubagentElapsed(created, finished int64, now time.Time) string {
	if created <= 0 {
		return ""
	}
	end := now.Unix()
	if finished > 0 {
		end = finished
	}
	sec := max(int64(0), end-created)
	switch {
	case sec < 60:
		return fmt.Sprintf("%ds", sec)
	case sec < 3600:
		return fmt.Sprintf("%dm %02ds", sec/60, sec%60)
	default:
		return fmt.Sprintf("%dh %02dm", sec/3600, (sec%3600)/60)
	}
}

func sessionRunElapsed(snap durable.Snapshot, now time.Time) string {
	created, finished := int64(0), int64(0)
	for _, e := range snap.Entries {
		if e.RunID != "" && snap.Session.Run != "" && e.RunID != snap.Session.Run {
			continue
		}
		if e.Created > 0 && (created == 0 || e.Created < created) {
			created = e.Created
		}
		if e.Finished > finished {
			finished = e.Finished
		}
	}
	switch snap.Session.Status {
	case "running", "children":
		finished = 0
	}
	return formatSubagentElapsed(created, finished, now)
}

func (a *app) subagentStateLabel(st subagentState) string {
	switch st {
	case subStateRunning:
		return a.tr("statusRunning")
	case subStateWaiting:
		return a.tr("subagentNeedsYou")
	case subStateDone:
		return a.tr("subagentDone")
	case subStateFailed:
		return a.tr("statusFailed")
	default:
		return a.tr("subagentStopped")
	}
}

func subagentOutputState(out durable.Entry) (subagentState, bool) {
	c := strings.ToLower(strings.TrimSpace(ai.MessageText(out.Message)))
	if c == "" {
		return 0, false
	}
	line := c
	if i := strings.IndexByte(line, '\n'); i >= 0 {
		line = strings.TrimSpace(line[:i])
	}
	switch {
	case strings.HasPrefix(line, "error:"), line == "child failed":
		return subStateFailed, true
	case line == "child cancelled", line == "child canceled", line == "child stopped":
		return subStateStopped, true
	default:
		return subStateDone, true
	}
}

func subagentStateFromStatus(status string) subagentState {
	switch status {
	case "running", "children":
		return subStateRunning
	case "waiting", "unknown":
		return subStateWaiting
	case "failed":
		return subStateFailed
	case "cancelled", "canceled", "stopped", "interrupted":
		return subStateStopped
	default:
		return subStateDone
	}
}

func (a *app) childTaskFor(childID string) *durable.Task {
	if childID == "" {
		return nil
	}
	for i := range a.snap.Tasks {
		t := &a.snap.Tasks[i]
		if t.Child == childID {
			return t
		}
	}
	return nil
}

func (a *app) delegateSubagentItem(call ai.ToolCall, turn turnTrace, now time.Time) subagentItem {
	var args struct {
		Prompt string
	}
	_ = json.Unmarshal([]byte(call.RawArguments()), &args)
	prompt := strings.TrimSpace(args.Prompt)
	title := subagentPromptTitle(prompt, 72)

	var task *durable.Task
	for i := range a.snap.Tasks {
		t := &a.snap.Tasks[i]
		if t.Child != "" && t.CallID != "" && t.CallID == call.ID {
			task = t
			break
		}
	}

	childID := ""
	if task != nil {
		childID = task.Child
	} else if prompt != "" && a.snap.Session.ID != "" {
		// Legacy/unpaged fallback: child titles are "Child · " + first 30 runes of prompt.
		for _, sess := range a.sessions {
			if sess.Parent != a.snap.Session.ID {
				continue
			}
			prefix := strings.TrimSpace(strings.TrimPrefix(sess.Title, "Child · "))
			if prefix != "" && strings.HasPrefix(prompt, prefix) {
				childID = sess.ID
				break
			}
		}
	}

	out := turn.Outputs[call.ID]
	outSt, hasOutSt := subagentOutputState(out)
	if childID == "" {
		st := subStateRunning
		if hasOutSt {
			st = outSt
		} else {
			switch turn.Status {
			case "failed":
				st = subStateFailed
			case "cancelled", "canceled":
				st = subStateStopped
			case "completed":
				st = subStateFailed
			}
		}
		return subagentItem{
			Title:       firstNonEmpty(title, a.tr("subagents")),
			FullPrompt:  prompt,
			StatusLabel: a.subagentStateLabel(st),
			State:       st,
		}
	}

	created, finished := int64(0), int64(0)
	if task != nil {
		created, finished = task.Created, task.Finished
	}
	status := ""
	sess := a.sessionByID(childID)
	if sess.ID != "" {
		status = sess.Status
		if title == "" {
			title = cleanChildSessionTitle(sess.Title)
		}
	} else if task != nil {
		switch task.State {
		case "done", "completed":
			status = "completed"
		case "failed":
			status = "failed"
		case "waiting":
			status = "waiting"
		default:
			status = "running"
		}
	}
	st := subagentStateFromStatus(status)
	if sess.ID == "" && hasOutSt {
		st = outSt
	}
	return subagentItem{
		ChildID:     childID,
		Title:       firstNonEmpty(title, childID),
		FullPrompt:  firstNonEmpty(prompt, title),
		StatusLabel: a.subagentStateLabel(st),
		Elapsed:     formatSubagentElapsed(created, finished, now),
		State:       st,
		CanOpen:     true,
	}
}

func (a *app) subagentSummaryItem(child durable.Session, now time.Time) subagentItem {
	st := subagentStateFromStatus(child.Status)
	var elapsed string
	if task := a.childTaskFor(child.ID); task != nil {
		elapsed = formatSubagentElapsed(task.Created, task.Finished, now)
	}
	if elapsed == "" && child.ID == a.snap.Session.ID {
		elapsed = sessionRunElapsed(a.snap, now)
	}
	title := cleanChildSessionTitle(child.Title)
	return subagentItem{
		ChildID:     child.ID,
		Title:       firstNonEmpty(title, child.ID),
		FullPrompt:  strings.TrimSpace(child.Title),
		StatusLabel: a.subagentStateLabel(st),
		Elapsed:     elapsed,
		State:       st,
		CanOpen:     child.ID != "",
	}
}

func (a *app) runningSubagentItems(now time.Time) []subagentItem {
	var out []subagentItem
	if a.snap.Session.ID == "" {
		return out
	}
	for _, sess := range a.sessions {
		if sess.Parent != a.snap.Session.ID {
			continue
		}
		if sess.Status != "running" && sess.Status != "children" {
			continue
		}
		item := a.subagentSummaryItem(sess, now)
		out = append(out, item)
	}
	return out
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

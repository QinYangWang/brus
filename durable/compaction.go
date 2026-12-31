package durable

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/QinYangWang/brus/ai"
)

const (
	defaultCompactTokens       = 100000
	defaultCompactEntries      = 240
	defaultKeepRecentTokens    = 20000
	maxCompactionExcerpt       = 49152
	maxCompactionBytes         = 24576
	maxSummaryMDBytes          = 18432
	maxCompactionTailToken     = defaultKeepRecentTokens
	refinerMaxOutputTokens     = 4096
	toolResultSerializeMaxRune = 2000

	compactionSummaryPrefix = "The conversation history before this point was compacted into the following summary:\n\n<summary>\n"
	compactionSummarySuffix = "\n</summary>"
)

const summarizationSystemPrompt = `You are a context summarization assistant. Your task is to read a conversation between a user and an AI coding assistant, then produce a structured summary following the exact format specified.

Do NOT continue the conversation. Do NOT respond to any questions in the conversation. ONLY output the structured summary.`

const summarizationPrompt = `The messages above are a conversation to summarize. Create a structured context checkpoint summary that another LLM will use to continue the work.

Use this exact format:

## Goal
[What is the user trying to accomplish? Can be multiple items if the session covers different tasks.]

## Constraints & Preferences
- [Any constraints, preferences, or requirements mentioned by user]
- [Or "(none)" if none were mentioned]

## Progress
### Done
- [x] [Completed tasks/changes]

### In Progress
- [ ] [Current work]

### Blocked
- [Issues preventing progress, if any]

## Key Decisions
- **[Decision]**: [Brief rationale]

## Next Steps
1. [Ordered list of what should happen next]

## Critical Context
- [Any data, examples, function signatures, or references needed to continue]
- [Or "(none)" if not applicable]

Keep each section concise. Preserve exact file paths, function names, and error messages.`

const updateSummarizationPrompt = `The messages above are NEW conversation messages to incorporate into the existing summary provided in <previous-summary> tags.

Update the existing structured summary with new information. RULES:
- PRESERVE all existing information from the previous summary
- ADD new progress, decisions, and context from the new messages
- UPDATE the Progress section: move items from "In Progress" to "Done" when completed
- UPDATE "Next Steps" based on what was accomplished
- PRESERVE exact file paths, function names, and error messages
- If something is no longer relevant, you may remove it

Use this exact format:

## Goal
[Preserve existing goals, add new ones if the task expanded]

## Constraints & Preferences
- [Preserve existing, add new ones discovered]

## Progress
### Done
- [x] [Include previously done items AND newly completed items]

### In Progress
- [ ] [Current work]

### Blocked
- [Current blockers, remove if resolved]

## Key Decisions
- **[Decision]**: [Brief rationale] (preserve all previous, add new)

## Next Steps
1. [Update based on current state]

## Critical Context
- [Preserve important context, add new if needed]

Keep each section concise. Preserve exact file paths, function names, and error messages.`

const turnPrefixSummarizationPrompt = `This is the PREFIX of a turn that was too large to keep in full. The SUFFIX (recent work) is retained verbatim.

Summarize the prefix to provide context for the retained suffix:

## Original Request
[What did the user ask for in this turn?]

## Early Progress
- [Key decisions and work done in the prefix]

## Context for Suffix
- [Information needed to understand the retained recent work]

Be concise. Focus on what's needed to understand the kept suffix.`

func isCompactionSummaryContent(content string) bool {
	return strings.HasPrefix(content, compactionSummaryPrefix) || strings.HasPrefix(content, "<session_state")
}

func wrapCompactionSummary(body string) string {
	return compactionSummaryPrefix + strings.TrimSpace(body) + compactionSummarySuffix
}

func unwrapCompactionSummary(content string) string {
	s := strings.TrimSpace(content)
	if rest, ok := strings.CutPrefix(s, compactionSummaryPrefix); ok {
		if inner, ok2 := strings.CutSuffix(rest, compactionSummarySuffix); ok2 {
			s = inner
		}
	} else if rest, ok := strings.CutPrefix(s, "<summary>"); ok {
		if inner, ok2 := strings.CutSuffix(rest, "</summary>"); ok2 {
			s = inner
		}
	}
	return stripTrailingFileLists(strings.TrimSpace(s))
}

func stripTrailingFileLists(md string) string {
	for _, tag := range []string{"\n\n<modified-files>\n", "\n<modified-files>\n", "\n\n<read-files>\n", "\n<read-files>\n"} {
		if idx := strings.LastIndex(md, tag); idx >= 0 {
			tail := md[idx:]
			if strings.HasSuffix(strings.TrimSpace(tail), "</modified-files>") || strings.HasSuffix(strings.TrimSpace(tail), "</read-files>") {
				md = strings.TrimSpace(md[:idx])
			}
		}
	}
	return md
}

func isContinuationPrompt(prompt string) bool {
	s := strings.ToLower(strings.TrimSpace(prompt))
	s = strings.TrimRight(s, "!.。！?？~吧啊呀")
	s = strings.TrimSpace(s)
	switch s {
	case "继续", "继续做", "接着", "接着做", "继续完成", "继续执行", "继续改",
		"好", "好的", "可以", "行", "去做", "开始",
		"continue", "go on", "keep going", "proceed", "resume",
		"yes", "ok", "okay", "go ahead", "do it", "next", "keep working":
		return true
	default:
		return false
	}
}

func shouldReplaceGoal(prevGoal, prompt string) bool {
	trimmed := strings.TrimSpace(prompt)
	if trimmed == "" {
		return false
	}
	if strings.TrimSpace(prevGoal) == "" {
		return true
	}
	if isContinuationPrompt(trimmed) {
		return false
	}
	if len([]rune(trimmed)) <= 4 && !strings.ContainsAny(trimmed, "/.") {
		return false
	}
	return true
}

func extractJSONObject(raw string) string {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "```") {
		if nl := strings.IndexByte(s, '\n'); nl >= 0 {
			s = s[nl+1:]
		} else {
			s = strings.TrimPrefix(s, "```json")
			s = strings.TrimPrefix(s, "```")
		}
		if end := strings.LastIndex(s, "```"); end >= 0 {
			s = s[:end]
		}
		s = strings.TrimSpace(s)
	}
	if start := strings.IndexByte(s, '{'); start >= 0 {
		if end := strings.LastIndexByte(s, '}'); end > start {
			return s[start : end+1]
		}
	}
	return s
}

func compactionCallLabel(name, args string) string {
	var a struct {
		Path    string `json:"path"`
		Symbol  string `json:"symbol"`
		Query   string `json:"query"`
		Command string `json:"command"`
		URL     string `json:"url"`
	}
	if json.Unmarshal([]byte(args), &a) == nil {
		switch {
		case a.Path != "" && a.Symbol != "":
			return clipText(name+"(path="+a.Path+"#"+a.Symbol+")", 96)
		case a.Path != "":
			return clipText(name+"(path="+a.Path+")", 96)
		case a.Command != "":
			return clipText(name+"(command="+clipPreview(a.Command, 64)+")", 96)
		case a.URL != "":
			return clipText(name+"(url="+clipPreview(a.URL, 64)+")", 96)
		case a.Query != "":
			return clipText(name+"(query="+clipPreview(a.Query, 56)+")", 96)
		}
	}
	return clipText(name, 80)
}

func (r *Runtime) compactThreshold() int {
	r.settingsMu.RLock()
	ct := r.settings.CompactTokens
	r.settingsMu.RUnlock()
	if ct > 0 {
		return ct
	}
	return defaultCompactTokens
}

// compactTailBudget returns Pi's keepRecentTokens budget (20,000 tokens at the
// default 100k threshold; scaled proportionally for small test thresholds).
func (r *Runtime) compactTailBudget() int {
	th := r.compactThreshold()
	if th <= 0 {
		return 0
	}
	if th < 400 {
		return max(1, th/2)
	}
	return min(th/4, defaultKeepRecentTokens)
}

func clipMultiline(s string, maxRunes int) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
	if s == "" {
		return ""
	}
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes]) + fmt.Sprintf("\n[... %d more characters truncated]", len(r)-maxRunes)
}

func estimateTokens(entries []Entry) int {
	total := 0
	for _, e := range entries {
		total += entryEstTokens(e)
	}
	return total
}

func appendUnique(dst []string, items ...string) []string {
	seen := make(map[string]bool, len(dst))
	for _, d := range dst {
		seen[d] = true
	}
	for _, s := range items {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		dst = append(dst, s)
	}
	return dst
}

type cutPointResult struct {
	firstKeptIdx int
	turnStartIdx int
	isSplitTurn  bool
}

// findCutPoint implements Pi's cut-point algorithm: walk backwards from endIdx
// accumulating estimated tokens until keepRecentTokens is reached, cutting only
// at user or assistant entries (never at tool result entries).
func findCutPoint(entries []Entry, startIdx, endIdx, keepRecentTokens int) cutPointResult {
	var valid []int
	for i := startIdx; i < endIdx; i++ {
		if entries[i].Kind == "compaction" || entries[i].Kind == "branch_summary" {
			continue
		}
		role := messageRole(entries[i].Message)
		if role == "user" || role == "assistant" {
			valid = append(valid, i)
		}
	}
	if len(valid) == 0 {
		return cutPointResult{firstKeptIdx: startIdx, turnStartIdx: -1}
	}
	cutIdx := valid[0]
	if keepRecentTokens <= 0 {
		cutIdx = valid[len(valid)-1]
	} else {
		accumulated := 0
		for i := endIdx - 1; i >= startIdx; i-- {
			accumulated += entryEstTokens(entries[i])
			if accumulated >= keepRecentTokens {
				foundLater := false
				for _, c := range valid {
					if c >= i {
						cutIdx = c
						foundLater = true
						break
					}
				}
				if !foundLater {
					// Trailing tool outputs alone crossed budget: keep their preceding assistant call.
					cutIdx = valid[len(valid)-1]
				}
				// If a single oversized entry at startIdx pushed total context past the
				// threshold, advance to the next valid cut point so startIdx is summarized.
				if cutIdx == startIdx && len(valid) > 1 {
					cutIdx = valid[1]
				}
				break
			}
		}
	}
	turnStart := -1
	isSplit := false
	if cutIdx >= startIdx && cutIdx < endIdx && messageRole(entries[cutIdx].Message) != "user" {
		for j := cutIdx - 1; j >= startIdx; j-- {
			if entries[j].Kind != "compaction" && messageRole(entries[j].Message) == "user" {
				turnStart = j
				isSplit = true
				break
			}
		}
	}
	return cutPointResult{
		firstKeptIdx: cutIdx,
		turnStartIdx: turnStart,
		isSplitTurn:  isSplit,
	}
}

// extractToolFileOps records cumulative read and modified file paths from
// summarized tool calls so the model never needs to re-discover touched files.
func extractToolFileOps(msgs []ai.ChatMessage, readSet, modSet map[string]bool) {
	for _, m := range msgs {
		if messageRole(m) != "assistant" {
			continue
		}
		for _, tc := range assistantToolCalls(m) {
			var a struct {
				Path     string   `json:"path"`
				Paths    []string `json:"paths"`
				Sections []struct {
					Path string `json:"path"`
				} `json:"sections"`
			}
			if json.Unmarshal([]byte(tc.RawArguments()), &a) != nil {
				continue
			}
			switch tc.Name {
			case "Read", "read", "code":
				if p := strings.TrimSpace(a.Path); p != "" {
					readSet[p] = true
				}
				for _, p := range a.Paths {
					if p = strings.TrimSpace(p); p != "" {
						readSet[p] = true
					}
				}
				for _, sec := range a.Sections {
					if p := strings.TrimSpace(sec.Path); p != "" {
						readSet[p] = true
					}
				}
			case "Write", "Edit", "write", "edit":
				if p := strings.TrimSpace(a.Path); p != "" {
					modSet[p] = true
				}
			}
		}
	}
}

func computeFileLists(readSet, modSet map[string]bool) (readOnly, modified []string) {
	for p := range modSet {
		if p != "" {
			modified = append(modified, p)
		}
	}
	for p := range readSet {
		if p != "" && !modSet[p] {
			readOnly = append(readOnly, p)
		}
	}
	sort.Strings(readOnly)
	sort.Strings(modified)
	if len(readOnly) > 80 {
		readOnly = readOnly[len(readOnly)-80:]
	}
	if len(modified) > 80 {
		modified = modified[len(modified)-80:]
	}
	return readOnly, modified
}

func formatFileOperations(readOnly, modified []string) string {
	var sections []string
	if len(readOnly) > 0 {
		sections = append(sections, "<read-files>\n"+strings.Join(readOnly, "\n")+"\n</read-files>")
	}
	if len(modified) > 0 {
		sections = append(sections, "<modified-files>\n"+strings.Join(modified, "\n")+"\n</modified-files>")
	}
	if len(sections) == 0 {
		return ""
	}
	return "\n\n" + strings.Join(sections, "\n\n")
}

type branchFactsMeta struct {
	pins            []string
	modifiedPaths   []string
	modifiedSummary string
	pendingQueue    []string
	prevSummaryMD   string
	prevReadFiles   []string
	prevModFiles    []string
}

// projectBranchFacts deterministically builds Done / Active / Todo / DeadEnds
// from SQLite tables along the active branch rooted at leafID.
func projectBranchFacts(t *sql.Tx, sessionID string, leafID int64) (BranchState, int, error) {
	st, epoch, _, err := projectBranchFactsWithMeta(t, sessionID, leafID)
	return st, epoch, err
}

func projectBranchFactsWithMeta(t *sql.Tx, sessionID string, leafID int64) (BranchState, int, branchFactsMeta, error) {
	st := BranchState{EntryID: leafID}
	var meta branchFactsMeta
	epoch := 0

	rows, err := t.Query(`WITH RECURSIVE chain(id, parent_id, kind, depth) AS (
		SELECT id, parent_id, kind, 0 FROM entry WHERE id=? AND session=?
		UNION ALL
		SELECT e.id, e.parent_id, e.kind, c.depth+1
		FROM entry e JOIN chain c ON e.id = c.parent_id
		WHERE e.session=? AND c.kind != 'compaction' AND c.depth < 600
	)
	SELECT c.id, c.kind, e.run FROM chain c JOIN entry e ON e.id = c.id ORDER BY c.depth ASC`, leafID, sessionID, sessionID)
	if err != nil {
		return st, epoch, meta, err
	}
	var compactID int64
	runSet := map[string]bool{}
	var runOrder []string
	for rows.Next() {
		var id int64
		var kind, runID string
		if err := rows.Scan(&id, &kind, &runID); err != nil {
			rows.Close()
			return st, epoch, meta, err
		}
		if kind == "compaction" && compactID == 0 {
			compactID = id
		}
		if runID != "" && !runSet[runID] {
			runSet[runID] = true
			runOrder = append(runOrder, runID)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return st, epoch, meta, err
	}

	_ = t.QueryRow("SELECT count(*) FROM entry WHERE session=? AND kind='compaction'", sessionID).Scan(&epoch)
	if compactID > 0 {
		if prev, prevMD, prevRead, prevMod, err := persistedStateFull(t, compactID); err == nil {
			st.Goal, st.Facts, st.Done, st.DeadEnds = prev.Goal, prev.Facts, prev.Done, prev.DeadEnds
			if len(runOrder) == 1 {
				st.Active, st.Todo = prev.Active, prev.Todo
			}
			meta.prevSummaryMD = prevMD
			meta.prevReadFiles = prevRead
			meta.prevModFiles = prevMod
		}
	}

	pRows, err := t.Query("SELECT data FROM event WHERE session=? AND kind='context.pin' ORDER BY seq DESC LIMIT 16", sessionID)
	if err == nil {
		var pins []string
		for pRows.Next() {
			var p string
			if pRows.Scan(&p) == nil && strings.TrimSpace(p) != "" {
				pins = append(pins, clipPreview(p, 140))
			}
		}
		pRows.Close()
		for i, j := 0, len(pins)-1; i < j; i, j = i+1, j-1 {
			pins[i], pins[j] = pins[j], pins[i]
		}
		meta.pins = appendUnique(meta.pins, pins...)
		st.Facts = appendUnique(st.Facts, pins...)
	}

	for i, j := 0, len(runOrder)-1; i < j; i, j = i+1, j-1 {
		runOrder[i], runOrder[j] = runOrder[j], runOrder[i]
	}

	if st.Goal == "" && len(runOrder) > 0 {
		_ = t.QueryRow("SELECT coalesce(prompt,'') FROM run WHERE id=?", runOrder[0]).Scan(&st.Goal)
		st.Goal = clipPreview(st.Goal, 240)
	}

	var recentCmds []string
	var inspectedTargets []string
	modifiedPaths := appendUnique(nil, meta.prevModFiles...)

	for _, runID := range runOrder {
		var status, prompt string
		if err := t.QueryRow("SELECT coalesce(status,''), coalesce(prompt,'') FROM run WHERE id=?", runID).Scan(&status, &prompt); err == nil {
			if (status == "running" || status == "waiting" || status == "children") && shouldReplaceGoal(st.Goal, prompt) {
				st.Goal = clipPreview(prompt, 240)
			}
		}

		cRows, err := t.Query(`SELECT k.path FROM checkpoint k JOIN task t ON t.id=k.task WHERE t.run=? AND t.state='done' ORDER BY t.rowid`, runID)
		if err == nil {
			var paths []string
			for cRows.Next() {
				var p string
				if cRows.Scan(&p) == nil && p != "" {
					paths = append(paths, p)
				}
			}
			cRows.Close()
			modifiedPaths = appendUnique(modifiedPaths, paths...)
		}

		tRows, err := t.Query(`SELECT input
			FROM task WHERE run=? AND kind='tool' AND state='done' ORDER BY rowid`, runID)
		if err == nil {
			for tRows.Next() {
				var rawInput string
				if tRows.Scan(&rawInput) != nil {
					continue
				}
				tc, perr := parseToolCall(rawInput)
				if perr != nil {
					continue
				}
				raw := tc.RawArguments()
				switch tc.Name {
				case "Bash", "bash":
					var a struct {
						Command string `json:"command"`
					}
					if json.Unmarshal([]byte(raw), &a) == nil && strings.TrimSpace(a.Command) != "" {
						recentCmds = appendUnique(recentCmds, "Ran: "+clipPreview(a.Command, 100))
					}
				case "Read", "read", "code":
					var a struct {
						Path     string   `json:"path"`
						Paths    []string `json:"paths"`
						Sections []struct{ Path, Symbol string }
						Symbol   string `json:"symbol"`
						Action   string `json:"action"`
					}
					if json.Unmarshal([]byte(raw), &a) == nil {
						if a.Path != "" {
							target := a.Path
							if a.Symbol != "" {
								target += "#" + a.Symbol
							} else if a.Action != "" {
								target += " (" + a.Action + ")"
							}
							inspectedTargets = appendUnique(inspectedTargets, target)
						}
						for _, section := range a.Sections {
							target := section.Path
							if section.Symbol != "" {
								target += "#" + section.Symbol
							}
							inspectedTargets = appendUnique(inspectedTargets, target)
						}
						for _, p := range a.Paths {
							if strings.TrimSpace(p) != "" {
								inspectedTargets = appendUnique(inspectedTargets, strings.TrimSpace(p))
							}
						}
					}
				}
			}
			tRows.Close()
		}

		chRows, err := t.Query(`SELECT s.title, coalesce(r.status,'idle') FROM child c
			JOIN task t ON t.id=c.task JOIN session s ON s.id=c.session
			LEFT JOIN run r ON r.rowid=(SELECT max(rowid) FROM run WHERE session=s.id)
			WHERE t.run=?`, runID)
		if err == nil {
			for chRows.Next() {
				var title, status string
				if chRows.Scan(&title, &status) == nil {
					label := "Subagent (" + status + "): " + clipPreview(title, 100)
					if status == "completed" {
						st.Done = appendUnique(st.Done, label)
					} else if status == "running" || status == "waiting" {
						st.Active = appendUnique(st.Active, label)
					}
				}
			}
			chRows.Close()
		}

		eRows, err := t.Query(`SELECT kind, data FROM event WHERE run=? AND kind IN ('tool.failed','run.failed') ORDER BY seq DESC LIMIT 6`, runID)
		if err == nil {
			var fails []string
			for eRows.Next() {
				var kind, data string
				if eRows.Scan(&kind, &data) == nil && strings.TrimSpace(data) != "" {
					fails = append(fails, kind+": "+clipPreview(data, 130))
				}
			}
			eRows.Close()
			st.DeadEnds = appendUnique(st.DeadEnds, fails...)
		}
	}

	meta.modifiedPaths = append([]string(nil), modifiedPaths...)
	if len(modifiedPaths) > 0 {
		shown := modifiedPaths
		if len(shown) > 40 {
			extra := len(shown) - 40
			shown = append(append([]string(nil), shown[len(shown)-40:]...), fmt.Sprintf("+%d more", extra))
		}
		meta.modifiedSummary = "Modified: " + strings.Join(shown, ", ")
		st.Done = appendUnique(st.Done, meta.modifiedSummary)
	}
	if len(recentCmds) > 6 {
		recentCmds = recentCmds[len(recentCmds)-6:]
	}
	st.Done = appendUnique(st.Done, recentCmds...)
	if len(inspectedTargets) > 30 {
		inspectedTargets = inspectedTargets[len(inspectedTargets)-30:]
	}
	if len(inspectedTargets) > 0 {
		st.Facts = appendUnique(st.Facts, "Read: "+strings.Join(inspectedTargets, ", "))
	}

	qRows, err := t.Query(`SELECT prompt FROM steering WHERE session=? AND consumed=0 ORDER BY rowid`, sessionID)
	if err == nil {
		for qRows.Next() {
			var p string
			if qRows.Scan(&p) == nil {
				item := "Steer: " + clipPreview(p, 110)
				meta.pendingQueue = appendUnique(meta.pendingQueue, item)
				st.Todo = appendUnique(st.Todo, item)
			}
		}
		qRows.Close()
	}
	iRows, err := t.Query(`SELECT prompt FROM inbox WHERE session=? ORDER BY rowid`, sessionID)
	if err == nil {
		for iRows.Next() {
			var p string
			if iRows.Scan(&p) == nil {
				item := "Queued: " + clipPreview(p, 110)
				meta.pendingQueue = appendUnique(meta.pendingQueue, item)
				st.Todo = appendUnique(st.Todo, item)
			}
		}
		iRows.Close()
	}

	if len(st.Facts) > 32 {
		st.Facts = st.Facts[len(st.Facts)-32:]
	}
	if len(st.Done) > 32 {
		st.Done = st.Done[len(st.Done)-32:]
	}
	if len(st.DeadEnds) > 16 {
		st.DeadEnds = st.DeadEnds[len(st.DeadEnds)-16:]
	}
	return st, epoch, meta, nil
}

func persistedState(t *sql.Tx, id int64) (BranchState, error) {
	st, _, _, _, err := persistedStateFull(t, id)
	return st, err
}

func persistedStateFull(t *sql.Tx, id int64) (st BranchState, summaryMD string, readFiles, modFiles []string, err error) {
	var raw [5]string
	var readJ, modJ string
	err = t.QueryRow(`SELECT goal, coalesce(facts_json,'[]'), done_json, active_json, todo_json, dead_ends_json,
		coalesce(summary_md,''), coalesce(read_files_json,'[]'), coalesce(modified_files_json,'[]')
		FROM branch_state WHERE entry_id=?`, id).
		Scan(&st.Goal, &raw[0], &raw[1], &raw[2], &raw[3], &raw[4], &summaryMD, &readJ, &modJ)
	if err != nil {
		return st, "", nil, nil, err
	}
	for i, dst := range []*[]string{&st.Facts, &st.Done, &st.Active, &st.Todo, &st.DeadEnds} {
		if err := json.Unmarshal([]byte(raw[i]), dst); err != nil {
			return st, "", nil, nil, err
		}
	}
	_ = json.Unmarshal([]byte(readJ), &readFiles)
	_ = json.Unmarshal([]byte(modJ), &modFiles)
	if summaryMD == "" {
		var body string
		if t.QueryRow("SELECT coalesce(body,'') FROM entry WHERE id=?", id).Scan(&body) == nil && body != "" {
			if m, err := unmarshalChatMessage([]byte(body)); err == nil && ai.MessageText(m) != "" {
				summaryMD = unwrapCompactionSummary(ai.MessageText(m))
			}
		}
	}
	return st, summaryMD, readFiles, modFiles, nil
}

// compactState bounds persisted BranchState slices so /state and deterministic
// fallback projections remain strictly bounded across arbitrary epochs.
func compactState(st BranchState) BranchState {
	seen := map[string]bool{}
	line := func(s string, n int) string {
		s = strings.Join(strings.Fields(s), " ")
		if len(s) > n {
			s = clipText(s, n-len("…"))
		}
		return s
	}
	items := func(in []string, count, budget int) []string {
		var out []string
		for i := len(in) - 1; i >= 0 && len(out) < count && budget >= 24; i-- {
			v := line(in[i], min(budget, 240))
			if v == "" || seen[v] {
				continue
			}
			seen[v] = true
			out = append(out, v)
			budget -= len(v)
		}
		for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
			out[i], out[j] = out[j], out[i]
		}
		return out
	}
	st.Goal = line(st.Goal, 400)
	seen[st.Goal] = true
	st.Active = items(st.Active, 4, 800)
	st.Todo = items(st.Todo, 12, 2400)
	st.Facts = items(st.Facts, 16, 3200)
	st.Done = items(st.Done, 16, 3200)
	st.DeadEnds = items(st.DeadEnds, 8, 1400)
	return st
}

// buildCompactionTranscript implements Pi's serializeConversation format
// ([User]:, [Assistant]:, [Assistant tool calls]:, [Tool result]:) so the
// summarizer sees structured text rather than live chat-completion tool turns.
// Reasoning/thinking blocks are intentionally omitted, and oversized middle
// segments condense while keeping the first 35% and last 65%.
func buildCompactionTranscript(msgs []ai.ChatMessage, budget int) string {
	callLabels := map[string]string{}
	for _, m := range msgs {
		for _, tc := range assistantToolCalls(m) {
			if tc.ID == "" || tc.Name == "" {
				continue
			}
			callLabels[tc.ID] = compactionCallLabel(tc.Name, tc.RawArguments())
		}
	}
	var blocks []string
	total := 0
	for _, m := range msgs {
		role := messageRole(m)
		text := ai.MessageText(m)
		calls := assistantToolCalls(m)
		if role == "system" {
			continue
		}
		var parts []string
		switch role {
		case "user":
			if c := strings.TrimSpace(text); c != "" {
				parts = append(parts, "[User]: "+clipMultiline(c, 2400))
			}
		case "assistant":
			if c := strings.TrimSpace(text); c != "" {
				parts = append(parts, "[Assistant]: "+clipMultiline(c, 2400))
			}
			if len(calls) > 0 {
				labels := make([]string, 0, len(calls))
				for _, tc := range calls {
					if lbl := callLabels[tc.ID]; lbl != "" {
						labels = append(labels, lbl)
					} else if tc.Name != "" {
						labels = append(labels, tc.Name)
					}
				}
				if len(labels) > 0 {
					parts = append(parts, "[Assistant tool calls]: "+strings.Join(labels, "; "))
				}
			}
		case "toolResult":
			if c := clipMultiline(text, toolResultSerializeMaxRune); c != "" {
				hdr := "[Tool result]"
				callID := ""
				if tr, ok := ai.AsToolResult(m); ok {
					callID = tr.ToolCallID
				}
				if lbl := callLabels[callID]; lbl != "" {
					hdr = "[Tool result (" + lbl + ")]"
				}
				parts = append(parts, hdr+": "+c)
			}
		}
		if len(parts) == 0 {
			continue
		}
		block := strings.Join(parts, "\n")
		blocks = append(blocks, block)
		total += len(block) + 2
	}
	if len(blocks) == 0 {
		return ""
	}
	if budget <= 0 || total <= budget {
		return strings.Join(blocks, "\n\n")
	}
	const sep = "\n\n... [middle turns condensed] ...\n\n"
	avail := budget - len(sep)
	if avail <= 200 {
		return clipText(strings.Join(blocks, "\n\n"), max(200, budget))
	}
	headBudget := (avail * 35) / 100
	tailBudget := avail - headBudget
	var head []string
	usedHead := 0
	headEnd := 0
	for i := 0; i < len(blocks); i++ {
		if usedHead > 0 && usedHead+len(blocks[i])+2 > headBudget {
			break
		}
		head = append(head, blocks[i])
		usedHead += len(blocks[i]) + 2
		headEnd = i + 1
	}
	var tail []string
	usedTail := 0
	for i := len(blocks) - 1; i >= headEnd; i-- {
		if usedTail > 0 && usedTail+len(blocks[i])+2 > tailBudget {
			break
		}
		tail = append(tail, blocks[i])
		usedTail += len(blocks[i]) + 2
	}
	for i, j := 0, len(tail)-1; i < j; i, j = i+1, j-1 {
		tail[i], tail[j] = tail[j], tail[i]
	}
	if len(tail) == 0 {
		return strings.Join(head, "\n\n")
	}
	return strings.Join(head, "\n\n") + sep + strings.Join(tail, "\n\n")
}

// parseMarkdownBranchState extracts structured BranchState fields from Pi's
// Markdown summary headings (both full summaries and split-turn prefixes).
func parseMarkdownBranchState(raw string) (BranchState, bool) {
	var st BranchState
	section := ""
	matched := false
	cleanBullet := func(s string) string {
		s = strings.TrimSpace(s)
		for _, pfx := range []string{"[x] ", "[X] ", "[ ] "} {
			if rest, ok := strings.CutPrefix(s, pfx); ok {
				s = strings.TrimSpace(rest)
				break
			}
		}
		if s == "(none)" || s == "[none]" || strings.EqualFold(s, "none") {
			return ""
		}
		return s
	}
	addItem := func(item string) {
		item = cleanBullet(item)
		if item == "" {
			return
		}
		switch section {
		case "goal":
			if st.Goal == "" {
				st.Goal = item
			} else {
				st.Goal += " " + item
			}
		case "done":
			st.Done = appendUnique(st.Done, item)
		case "active":
			st.Active = appendUnique(st.Active, item)
		case "todo":
			st.Todo = appendUnique(st.Todo, item)
		case "facts":
			st.Facts = appendUnique(st.Facts, item)
		case "deadends":
			st.DeadEnds = appendUnique(st.DeadEnds, item)
		default:
			return
		}
		matched = true
	}
	for _, ln := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		t := strings.TrimSpace(ln)
		if t == "" {
			continue
		}
		if strings.HasPrefix(t, "#") {
			h := strings.ToLower(strings.TrimSpace(strings.TrimLeft(t, "#")))
			h = strings.TrimRight(h, ":")
			switch {
			case strings.Contains(h, "goal") || strings.Contains(h, "original request"):
				section = "goal"
			case strings.Contains(h, "in progress") || strings.Contains(h, "active"):
				section = "active"
			case strings.Contains(h, "dead end") || strings.Contains(h, "blocked") || strings.Contains(h, "blocker"):
				section = "deadends"
			case strings.Contains(h, "done") || strings.Contains(h, "completed") || strings.Contains(h, "early progress") || strings.Contains(h, "progress so far") || h == "progress":
				section = "done"
			case strings.Contains(h, "todo") || strings.Contains(h, "next step") || strings.Contains(h, "pending") || strings.Contains(h, "remaining"):
				section = "todo"
			case strings.Contains(h, "constraint") || strings.Contains(h, "preference") || strings.Contains(h, "fact") || strings.Contains(h, "decision") || strings.Contains(h, "finding") || strings.Contains(h, "signature") || strings.Contains(h, "critical context") || strings.Contains(h, "context for suffix") || strings.Contains(h, "context needed"):
				section = "facts"
			default:
				section = ""
			}
			continue
		}
		if section == "" {
			continue
		}
		if rest, ok := strings.CutPrefix(t, "- "); ok {
			addItem(rest)
		} else if rest, ok := strings.CutPrefix(t, "* "); ok {
			addItem(rest)
		} else if dot := strings.Index(t, ". "); dot > 0 && dot <= 3 {
			allDigits := true
			for _, ch := range t[:dot] {
				if ch < '0' || ch > '9' {
					allDigits = false
					break
				}
			}
			if allDigits {
				addItem(t[dot+2:])
			} else {
				addItem(t)
			}
		} else {
			addItem(t)
		}
	}
	return st, matched
}

// renderBranchStateMarkdown formats a BranchState into Pi's canonical Markdown
// checkpoint structure (used for deterministic fallback, handoff, and legacy replay).
func renderBranchStateMarkdown(st BranchState) string {
	st = compactState(st)
	var b strings.Builder
	b.WriteString("## Goal\n")
	if st.Goal != "" {
		b.WriteString(st.Goal + "\n")
	} else {
		b.WriteString("(unspecified)\n")
	}
	b.WriteString("\n## Progress\n")
	if len(st.Done) > 0 {
		b.WriteString("### Done\n")
		for _, item := range st.Done {
			b.WriteString("- [x] " + item + "\n")
		}
	}
	if len(st.Active) > 0 {
		b.WriteString("### In Progress\n")
		for _, item := range st.Active {
			b.WriteString("- [ ] " + item + "\n")
		}
	}
	if len(st.DeadEnds) > 0 {
		b.WriteString("### Blocked\n")
		for _, item := range st.DeadEnds {
			b.WriteString("- " + item + "\n")
		}
	}
	if len(st.Facts) > 0 {
		b.WriteString("\n## Key Decisions & Critical Context\n")
		for _, item := range st.Facts {
			b.WriteString("- " + item + "\n")
		}
	}
	if len(st.Todo) > 0 {
		b.WriteString("\n## Next Steps\n")
		for i, item := range st.Todo {
			fmt.Fprintf(&b, "%d. %s\n", i+1, item)
		}
	}
	return strings.TrimSpace(b.String())
}

func formatCompactionState(st BranchState, _ int, _ int64) string {
	return wrapCompactionSummary(renderBranchStateMarkdown(st))
}

func ensureGoalAndPinsInMarkdown(md string, protectedGoal string, pins []string, pendingQueue []string) string {
	md = strings.TrimSpace(md)
	if protectedGoal != "" && !strings.Contains(md, protectedGoal) {
		parsed, _ := parseMarkdownBranchState(md)
		if !shouldReplaceGoal(protectedGoal, parsed.Goal) {
			md = "## Goal\n" + protectedGoal + "\n\n" + md
		}
	}
	var missingPins []string
	for _, p := range pins {
		if p != "" && !strings.Contains(md, p) {
			missingPins = append(missingPins, "- "+p)
		}
	}
	if len(missingPins) > 0 {
		md += "\n\n### Pinned Invariants\n" + strings.Join(missingPins, "\n")
	}
	var missingQueue []string
	for _, q := range pendingQueue {
		if q != "" && !strings.Contains(md, q) {
			missingQueue = append(missingQueue, "- "+q)
		}
	}
	if len(missingQueue) > 0 {
		md += "\n\n### Queued Input\n" + strings.Join(missingQueue, "\n")
	}
	if len(md) > maxSummaryMDBytes {
		md = clipText(md, maxSummaryMDBytes-len("…"))
	}
	return md
}

func projectCompactionSeed(t *sql.Tx, sessionID string, leafID int64) (BranchState, int, branchFactsMeta, error) {
	st := BranchState{EntryID: leafID}
	var meta branchFactsMeta
	epoch := 0

	rows, err := t.Query(`WITH RECURSIVE chain(id, parent_id, kind, depth) AS (
		SELECT id, parent_id, kind, 0 FROM entry WHERE id=? AND session=?
		UNION ALL
		SELECT e.id, e.parent_id, e.kind, c.depth+1
		FROM entry e JOIN chain c ON e.id = c.parent_id
		WHERE e.session=? AND c.kind != 'compaction' AND c.depth < 600
	)
	SELECT c.id, c.kind, e.run FROM chain c JOIN entry e ON e.id = c.id ORDER BY c.depth ASC`, leafID, sessionID, sessionID)
	if err != nil {
		return st, epoch, meta, err
	}
	var compactID int64
	runSet := map[string]bool{}
	var runOrder []string
	for rows.Next() {
		var id int64
		var kind, runID string
		if err := rows.Scan(&id, &kind, &runID); err != nil {
			rows.Close()
			return st, epoch, meta, err
		}
		if kind == "compaction" && compactID == 0 {
			compactID = id
		}
		if runID != "" && !runSet[runID] {
			runSet[runID] = true
			runOrder = append(runOrder, runID)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return st, epoch, meta, err
	}

	_ = t.QueryRow("SELECT count(*) FROM entry WHERE session=? AND kind='compaction'", sessionID).Scan(&epoch)
	if compactID > 0 {
		if prev, prevMD, prevRead, prevMod, err := persistedStateFull(t, compactID); err == nil {
			st.Goal, st.Facts, st.Done, st.DeadEnds = prev.Goal, prev.Facts, prev.Done, prev.DeadEnds
			if len(runOrder) == 1 {
				st.Active, st.Todo = prev.Active, prev.Todo
			}
			meta.prevSummaryMD = prevMD
			meta.prevReadFiles = prevRead
			meta.prevModFiles = prevMod
		}
	}
	pRows, err := t.Query("SELECT data FROM event WHERE session=? AND kind='context.pin' ORDER BY seq DESC LIMIT 16", sessionID)
	if err == nil {
		var pins []string
		for pRows.Next() {
			var p string
			if pRows.Scan(&p) == nil && strings.TrimSpace(p) != "" {
				pins = append(pins, clipPreview(p, 140))
			}
		}
		pRows.Close()
		for i, j := 0, len(pins)-1; i < j; i, j = i+1, j-1 {
			pins[i], pins[j] = pins[j], pins[i]
		}
		meta.pins = appendUnique(meta.pins, pins...)
		st.Facts = appendUnique(st.Facts, pins...)
	}
	for i, j := 0, len(runOrder)-1; i < j; i, j = i+1, j-1 {
		runOrder[i], runOrder[j] = runOrder[j], runOrder[i]
	}
	if st.Goal == "" && len(runOrder) > 0 {
		_ = t.QueryRow("SELECT coalesce(prompt,'') FROM run WHERE id=?", runOrder[0]).Scan(&st.Goal)
		st.Goal = clipPreview(st.Goal, 240)
	}
	modifiedPaths := appendUnique(nil, meta.prevModFiles...)
	for _, runID := range runOrder {
		var status, prompt string
		if err := t.QueryRow("SELECT coalesce(status,''), coalesce(prompt,'') FROM run WHERE id=?", runID).Scan(&status, &prompt); err == nil {
			if (status == "running" || status == "waiting" || status == "children") && shouldReplaceGoal(st.Goal, prompt) {
				st.Goal = clipPreview(prompt, 240)
			}
		}
		cRows, err := t.Query(`SELECT k.path FROM checkpoint k JOIN task t ON t.id=k.task WHERE t.run=? AND t.state='done' ORDER BY t.rowid`, runID)
		if err == nil {
			var paths []string
			for cRows.Next() {
				var p string
				if cRows.Scan(&p) == nil && p != "" {
					paths = append(paths, p)
				}
			}
			cRows.Close()
			modifiedPaths = appendUnique(modifiedPaths, paths...)
		}
	}
	meta.modifiedPaths = append([]string(nil), modifiedPaths...)
	if len(modifiedPaths) > 0 {
		shown := modifiedPaths
		if len(shown) > 40 {
			extra := len(shown) - 40
			shown = append(append([]string(nil), shown[len(shown)-40:]...), fmt.Sprintf("+%d more", extra))
		}
		meta.modifiedSummary = "Modified: " + strings.Join(shown, ", ")
		st.Done = appendUnique(st.Done, meta.modifiedSummary)
	}
	qRows, err := t.Query(`SELECT prompt FROM steering WHERE session=? AND consumed=0 ORDER BY rowid`, sessionID)
	if err == nil {
		for qRows.Next() {
			var p string
			if qRows.Scan(&p) == nil {
				item := "Steer: " + clipPreview(p, 110)
				meta.pendingQueue = appendUnique(meta.pendingQueue, item)
				st.Todo = appendUnique(st.Todo, item)
			}
		}
		qRows.Close()
	}
	iRows, err := t.Query(`SELECT prompt FROM inbox WHERE session=? ORDER BY rowid`, sessionID)
	if err == nil {
		for iRows.Next() {
			var p string
			if iRows.Scan(&p) == nil {
				item := "Queued: " + clipPreview(p, 110)
				meta.pendingQueue = appendUnique(meta.pendingQueue, item)
				st.Todo = appendUnique(st.Todo, item)
			}
		}
		iRows.Close()
	}
	return st, epoch, meta, nil
}

func (r *Runtime) callCompactionSummarizer(ctx context.Context, model, promptBody string) (string, ai.Usage, bool) {
	ep, ok := r.modelEndpoint(model)
	if !ok {
		return "", ai.Usage{}, false
	}
	opts := ep.Options
	opts.MaxTokens = refinerMaxOutputTokens
	opts.ThinkingLevel = ai.ThinkingLow
	ep.Options = opts
	tc := ai.NormalizeContext(ai.Context{Messages: []ai.ChatMessage{userTextMessage(summarizationSystemPrompt + "\n\n" + promptBody)}})
	msg, err := modelEndpointMessage(ctx, ep, tc)
	if err != nil {
		return "", msg.Usage, false
	}
	if msg.StopReason == ai.StopLength {
		return "", msg.Usage, false
	}
	text := strings.TrimSpace(msg.Text())
	if text == "" {
		return "", msg.Usage, false
	}
	return text, msg.Usage, true
}

// maybeCompact implements Pi's cut-point compaction strictly OUTSIDE SQLite
// transactions when projected context tokens exceed threshold, on manual
// context(action="compact"), or on reactive context-overflow self-healing.
func (r *Runtime) maybeCompact(ctx context.Context, s *step) error {
	return r.maybeCompactWithInstructions(ctx, s, "")
}

func appendCompactionInstructions(prompt, instructions string) string {
	instructions = strings.TrimSpace(instructions)
	if instructions == "" {
		return prompt
	}
	if len(instructions) > 16384 {
		instructions = clipText(instructions, 16384)
	}
	return prompt + "\n\nApply these additional instructions while preserving the required summary format:\n<instructions>\n" + instructions + "\n</instructions>"
}

func (r *Runtime) compactSession(ctx context.Context, sessionID, instructions string) (string, error) {
	if len(instructions) > 16384 {
		return "", errors.New("compaction instructions too long")
	}
	var s step
	if err := r.tx(ctx, func(t *sql.Tx) error {
		var model string
		var leaf sql.NullInt64
		if err := t.QueryRow("SELECT model, leaf_id FROM session WHERE id=?", sessionID).Scan(&model, &leaf); err != nil {
			return err
		}
		var active int
		if err := t.QueryRow("SELECT count(*) FROM run WHERE session=? AND finished IS NULL", sessionID).Scan(&active); err != nil {
			return err
		}
		if active > 0 {
			return errors.New("cannot compact while a run is active")
		}
		if !leaf.Valid {
			return errors.New("nothing to compact")
		}
		entries, _, _, err := branchHistoryWithTail(t, sessionID, 0, 600, true, r.compactTailBudget())
		if err != nil {
			return err
		}
		startIdx := 0
		var runID string
		for i, e := range entries {
			if e.RunID != "" {
				runID = e.RunID
			}
			if e.Kind == "compaction" {
				startIdx = i + 1
			}
		}
		hasNew := false
		for i := startIdx; i < len(entries); i++ {
			if entries[i].Kind != "compaction" {
				hasNew = true
				break
			}
		}
		if !hasNew {
			return errors.New("nothing new to compact")
		}
		if runID == "" {
			if err := t.QueryRow("SELECT id FROM run WHERE session=? AND finished IS NOT NULL ORDER BY rowid DESC LIMIT 1", sessionID).Scan(&runID); err != nil {
				return err
			}
		}
		messages := make([]ai.ChatMessage, len(entries))
		for i, e := range entries {
			messages[i] = e.Message
		}
		s = step{
			forceCompact:  true,
			manualCompact: true,
			leafID:        leaf.Int64,
			estTokens:     estimateTokens(entries),
			job:           job{Session: sessionID, Run: runID},
			model:         model,
			entries:       entries,
			messages:      messages,
		}
		return nil
	}); err != nil {
		return "", err
	}
	if err := r.maybeCompactWithInstructions(ctx, &s, instructions); err != nil {
		return "", err
	}
	var raw string
	if err := r.db.QueryRowContext(ctx, `SELECT coalesce(l.body,e.body) FROM entry e
		JOIN session s ON s.leaf_id=e.id
		LEFT JOIN large_output l ON l.entry=e.id
		WHERE e.session=? AND e.kind='compaction'`, sessionID).Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", errors.New("session changed while compacting")
		}
		return "", err
	}
	msg, err := unmarshalChatMessage([]byte(raw))
	if err != nil {
		return "", err
	}
	return unwrapCompactionSummary(ai.MessageText(msg)), nil
}

func (r *Runtime) maybeCompactWithInstructions(ctx context.Context, s *step, instructions string) error {
	th := r.compactThreshold()
	if !s.forceCompact && s.estTokens < th && s.branchEntries < defaultCompactEntries {
		return nil
	}
	if s.leafID == 0 || len(s.entries) == 0 {
		return nil
	}
	if !s.forceCompact && (s.branchEntries < 1 || len(s.entries) < 2) {
		return nil
	}
	// Defer automatic compaction while a fresh tool screenshot awaits inspection.
	if !s.forceCompact {
		for i := len(s.messages) - 1; i >= 0 && messageRole(s.messages[i]) == "toolResult"; i-- {
			if hasImages(s.messages[i]) {
				return nil
			}
		}
	}

	startIdx := 0
	for i, e := range s.entries {
		if e.Kind == "compaction" {
			compactID := e.ID
			startIdx = i + 1
			// Skip any re-attached active-run image user entry older than the previous cut point.
			var prevFirstKept int64
			_ = r.db.QueryRowContext(ctx, "SELECT coalesce(first_kept_entry_id,0) FROM branch_state WHERE entry_id=?", compactID).Scan(&prevFirstKept)
			for startIdx < len(s.entries) && prevFirstKept > 0 && s.entries[startIdx].ID > 0 && s.entries[startIdx].ID < prevFirstKept {
				startIdx++
			}
			break
		}
	}
	keepBudget := r.compactTailBudget()
	var cut cutPointResult
	if s.manualCompact {
		// Explicit context(action="compact") checkpoints the entire segment up to leaf_id.
		cut = cutPointResult{firstKeptIdx: len(s.entries), turnStartIdx: -1}
	} else {
		cut = findCutPoint(s.entries, startIdx, len(s.entries), keepBudget)
	}
	cutIdx := cut.firstKeptIdx
	if cutIdx <= startIdx {
		if !s.forceCompact {
			// Nothing older than keepRecentTokens is eligible to summarize yet.
			return nil
		}
		// Explicit or emergency overflow compaction: advance to the latest valid
		// cut point after startIdx, or summarize the entire segment if none exists.
		lastValid := -1
		for i := len(s.entries) - 1; i > startIdx; i-- {
			if s.entries[i].Kind != "compaction" && (messageRole(s.entries[i].Message) == "user" || messageRole(s.entries[i].Message) == "assistant") {
				lastValid = i
				break
			}
		}
		if lastValid > startIdx {
			cutIdx = lastValid
			cut.firstKeptIdx = cutIdx
			cut.turnStartIdx = -1
			cut.isSplitTurn = false
			if messageRole(s.entries[cutIdx].Message) != "user" {
				for j := cutIdx - 1; j >= startIdx; j-- {
					if s.entries[j].Kind != "compaction" && messageRole(s.entries[j].Message) == "user" {
						cut.turnStartIdx = j
						cut.isSplitTurn = true
						break
					}
				}
			}
		} else {
			cutIdx = len(s.entries)
			cut.firstKeptIdx = cutIdx
			cut.turnStartIdx = -1
			cut.isSplitTurn = false
		}
	}
	if cutIdx <= startIdx {
		return nil
	}

	summarizedMsgs := make([]ai.ChatMessage, 0, cutIdx-startIdx)
	for i := startIdx; i < cutIdx; i++ {
		if s.entries[i].Kind == "compaction" {
			continue
		}
		summarizedMsgs = append(summarizedMsgs, s.entries[i].Message)
	}
	if len(summarizedMsgs) == 0 {
		return nil
	}

	var facts BranchState
	var meta branchFactsMeta
	var epoch int
	useRefiner := r.hasModel(s.model)
	if err := r.tx(ctx, func(t *sql.Tx) error {
		var err error
		if useRefiner {
			facts, epoch, meta, err = projectCompactionSeed(t, s.Session, s.leafID)
		} else {
			facts, epoch, meta, err = projectBranchFactsWithMeta(t, s.Session, s.leafID)
		}
		return err
	}); err != nil {
		return err
	}
	nextEpoch := epoch + 1

	readSet := map[string]bool{}
	modSet := map[string]bool{}
	for _, p := range meta.prevReadFiles {
		readSet[p] = true
	}
	for _, p := range meta.prevModFiles {
		modSet[p] = true
	}
	for _, p := range meta.modifiedPaths {
		modSet[p] = true
	}
	extractToolFileOps(summarizedMsgs, readSet, modSet)
	readOnlyFiles, modifiedFiles := computeFileLists(readSet, modSet)

	prevSummary := strings.TrimSpace(meta.prevSummaryMD)
	if prevSummary == "" {
		for _, e := range s.entries {
			if e.Kind == "compaction" {
				prevSummary = unwrapCompactionSummary(ai.MessageText(e.Message))
				break
			}
		}
	}

	facts = compactState(facts)
	refined := facts
	var summaryMD string
	refinedOK := false
	var totalUsage ai.Usage

	parseRefinerOutput := func(raw string) (string, BranchState, bool) {
		unwrapped := unwrapCompactionSummary(raw)
		jsonCandidate := extractJSONObject(unwrapped)
		if strings.HasPrefix(jsonCandidate, "{") {
			var parsed BranchState
			if json.Unmarshal([]byte(jsonCandidate), &parsed) == nil {
				parsed = compactState(parsed)
				merged := facts
				if parsed.Goal != "" && shouldReplaceGoal(facts.Goal, parsed.Goal) {
					merged.Goal = parsed.Goal
				}
				if len(parsed.Facts) > 0 {
					merged.Facts = appendUnique(meta.pins, parsed.Facts...)
				}
				if len(parsed.Done) > 0 {
					var baseDone []string
					if meta.modifiedSummary != "" {
						baseDone = append(baseDone, meta.modifiedSummary)
					}
					merged.Done = appendUnique(baseDone, parsed.Done...)
				}
				if len(parsed.Active) > 0 {
					merged.Active = parsed.Active
				}
				if len(parsed.Todo) > 0 {
					merged.Todo = appendUnique(parsed.Todo, meta.pendingQueue...)
				}
				if len(parsed.DeadEnds) > 0 {
					merged.DeadEnds = parsed.DeadEnds
				}
				merged = compactState(merged)
				return renderBranchStateMarkdown(merged), merged, true
			}
		}
		if parsed, ok := parseMarkdownBranchState(unwrapped); ok {
			parsed = compactState(parsed)
			merged := facts
			if parsed.Goal != "" && shouldReplaceGoal(facts.Goal, parsed.Goal) {
				merged.Goal = parsed.Goal
			}
			if len(parsed.Facts) > 0 {
				merged.Facts = appendUnique(meta.pins, parsed.Facts...)
			}
			if len(parsed.Done) > 0 {
				var baseDone []string
				if meta.modifiedSummary != "" {
					baseDone = append(baseDone, meta.modifiedSummary)
				}
				merged.Done = appendUnique(baseDone, parsed.Done...)
			}
			if len(parsed.Active) > 0 {
				merged.Active = parsed.Active
			}
			if len(parsed.Todo) > 0 {
				merged.Todo = appendUnique(parsed.Todo, meta.pendingQueue...)
			}
			if len(parsed.DeadEnds) > 0 {
				merged.DeadEnds = parsed.DeadEnds
			}
			merged = compactState(merged)
			md := ensureGoalAndPinsInMarkdown(unwrapped, merged.Goal, meta.pins, meta.pendingQueue)
			return md, merged, true
		}
		return "", BranchState{}, false
	}

	addUsage := func(u ai.Usage) {
		totalUsage.Input += u.Input
		totalUsage.Output += u.Output
		totalUsage.CachedInput += u.CachedInput
		totalUsage.CostUSD += u.CostUSD
	}

	if useRefiner {
		// Split-turn handling (Pi's generateSummary + generateTurnPrefixSummary):
		// when cutting mid-turn AND there is prior turn history (or a previous summary),
		// summarize prior completed turns and the current turn prefix separately, then merge.
		if cut.isSplitTurn && cut.turnStartIdx >= startIdx && (cut.turnStartIdx > startIdx || prevSummary != "") {
			var historyMD string
			historyOK := true
			if cut.turnStartIdx > startIdx {
				var histMsgs []ai.ChatMessage
				for i := startIdx; i < cut.turnStartIdx; i++ {
					if s.entries[i].Kind != "compaction" {
						histMsgs = append(histMsgs, s.entries[i].Message)
					}
				}
				excerpt := buildCompactionTranscript(histMsgs, (maxCompactionExcerpt*65)/100)
				prompt := "<conversation>\n" + excerpt + "\n</conversation>\n\n"
				if prevSummary != "" {
					prompt += "<previous-summary>\n" + clipText(prevSummary, maxSummaryMDBytes) + "\n</previous-summary>\n\n" + updateSummarizationPrompt
				} else {
					prompt += summarizationPrompt
				}
				rawHist, u, ok := r.callCompactionSummarizer(ctx, s.model, appendCompactionInstructions(prompt, instructions))
				addUsage(u)
				if md, st, pok := parseRefinerOutput(rawHist); ok && pok {
					historyMD = md
					refined = st
				} else {
					historyOK = false
				}
			} else {
				historyMD = ensureGoalAndPinsInMarkdown(prevSummary, facts.Goal, meta.pins, nil)
			}

			if historyOK {
				var prefixMsgs []ai.ChatMessage
				for i := cut.turnStartIdx; i < cutIdx; i++ {
					if s.entries[i].Kind != "compaction" {
						prefixMsgs = append(prefixMsgs, s.entries[i].Message)
					}
				}
				prefixExcerpt := buildCompactionTranscript(prefixMsgs, (maxCompactionExcerpt*35)/100)
				prefixPrompt := "<conversation>\n" + prefixExcerpt + "\n</conversation>\n\n" + turnPrefixSummarizationPrompt
				rawPrefix, u, ok := r.callCompactionSummarizer(ctx, s.model, appendCompactionInstructions(prefixPrompt, instructions))
				addUsage(u)
				if prefixMD, prefixSt, pok := parseRefinerOutput(rawPrefix); ok && pok {
					if prefixSt.Goal != "" && shouldReplaceGoal(refined.Goal, prefixSt.Goal) {
						refined.Goal = prefixSt.Goal
					}
					refined.Facts = appendUnique(refined.Facts, prefixSt.Facts...)
					refined.Done = appendUnique(refined.Done, prefixSt.Done...)
					if len(prefixSt.Active) > 0 {
						refined.Active = prefixSt.Active
					}
					refined.Todo = appendUnique(refined.Todo, prefixSt.Todo...)
					refined.DeadEnds = appendUnique(refined.DeadEnds, prefixSt.DeadEnds...)
					refined = compactState(refined)
					combined := strings.TrimSpace(historyMD) + "\n\n---\n\n**Turn Context (split turn):**\n\n" + strings.TrimSpace(prefixMD)
					summaryMD = ensureGoalAndPinsInMarkdown(combined, refined.Goal, meta.pins, meta.pendingQueue)
					refinedOK = true
				}
			}
		} else {
			excerpt := buildCompactionTranscript(summarizedMsgs, maxCompactionExcerpt)
			var prompt strings.Builder
			prompt.WriteString("<conversation>\n" + excerpt + "\n</conversation>\n\n")
			seedContext := prevSummary
			if seedContext == "" && (facts.Goal != "" || len(meta.pins) > 0 || meta.modifiedSummary != "") {
				seedContext = renderBranchStateMarkdown(facts)
			}
			if prevSummary != "" {
				prompt.WriteString("<previous-summary>\n" + clipText(prevSummary, maxSummaryMDBytes) + "\n</previous-summary>\n\n")
				prompt.WriteString(updateSummarizationPrompt)
			} else {
				if seedContext != "" {
					prompt.WriteString("<known-facts>\n" + clipText(seedContext, 4096) + "\n</known-facts>\n\n")
				}
				prompt.WriteString(summarizationPrompt)
			}
			rawOut, u, ok := r.callCompactionSummarizer(ctx, s.model, appendCompactionInstructions(prompt.String(), instructions))
			addUsage(u)
			if ok {
				if md, st, pok := parseRefinerOutput(rawOut); pok {
					summaryMD = md
					refined = st
					refinedOK = true
				}
			}
		}

		if !refinedOK {
			_ = r.tx(ctx, func(t *sql.Tx) error {
				if full, _, _, err := projectBranchFactsWithMeta(t, s.Session, s.leafID); err == nil {
					refined = compactState(full)
				}
				return nil
			})
		}
	}

	refined = compactState(refined)
	if summaryMD == "" {
		summaryMD = renderBranchStateMarkdown(refined)
	}
	if len(summaryMD) > maxSummaryMDBytes {
		summaryMD = clipText(summaryMD, maxSummaryMDBytes-len("…"))
	}
	fullSummary := wrapCompactionSummary(summaryMD + formatFileOperations(readOnlyFiles, modifiedFiles))
	if len(fullSummary) > maxCompactionBytes {
		avail := maxCompactionBytes - len(compactionSummaryPrefix) - len(compactionSummarySuffix) - len(formatFileOperations(readOnlyFiles, modifiedFiles)) - len("…")
		if avail > 256 {
			summaryMD = clipText(summaryMD, avail)
			fullSummary = wrapCompactionSummary(summaryMD + formatFileOperations(readOnlyFiles, modifiedFiles))
		} else {
			fullSummary = wrapCompactionSummary(clipText(summaryMD, maxCompactionBytes-256))
		}
	}

	tokensBefore := s.estTokens
	var candidateFirstKeptID int64
	if cutIdx < len(s.entries) {
		candidateFirstKeptID = s.entries[cutIdx].ID
	}

	return r.tx(ctx, func(t *sql.Tx) error {
		var curLeaf sql.NullInt64
		if err := t.QueryRow("SELECT leaf_id FROM session WHERE id=?", s.Session).Scan(&curLeaf); err != nil {
			return err
		}
		if s.ID == "" {
			var active int
			if err := t.QueryRow("SELECT count(*) FROM run WHERE session=? AND finished IS NULL", s.Session).Scan(&active); err != nil {
				return err
			}
			if active > 0 {
				return errors.New("cannot compact while a run is active")
			}
		}
		if !curLeaf.Valid || curLeaf.Int64 != s.leafID {
			return nil
		}
		entryID, err := s.entryKind(t, "compaction", userTextMessage(fullSummary), 0, "compaction")
		if err != nil {
			return err
		}
		firstKeptID := candidateFirstKeptID
		if firstKeptID <= 0 {
			// Sentinel > 0 indicates a v6 compaction with zero pre-compaction kept entries.
			firstKeptID = entryID
		}
		factsB, _ := json.Marshal(refined.Facts)
		doneB, _ := json.Marshal(refined.Done)
		activeB, _ := json.Marshal(refined.Active)
		todoB, _ := json.Marshal(refined.Todo)
		deadB, _ := json.Marshal(refined.DeadEnds)
		readB, _ := json.Marshal(readOnlyFiles)
		modB, _ := json.Marshal(modifiedFiles)
		if _, err := t.Exec(`INSERT INTO branch_state(
			entry_id, session, goal, facts_json, done_json, active_json, todo_json, dead_ends_json,
			first_kept_entry_id, tokens_before, summary_md, read_files_json, modified_files_json)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			entryID, s.Session, refined.Goal, string(factsB), string(doneB), string(activeB), string(todoB), string(deadB),
			firstKeptID, tokensBefore, summaryMD, string(readB), string(modB)); err != nil {
			return err
		}
		if totalUsage != (ai.Usage{}) && s.ID != "" {
			if err := s.recordUsage(t, totalUsage); err != nil {
				return err
			}
		}
		if err := s.event(t, "context.compacted", fmt.Sprintf("epoch=%d first_kept=%d tokens_before=%d", nextEpoch, firstKeptID, tokensBefore)); err != nil {
			return err
		}
		// Reload projected branch context: [Compaction Summary] + [firstKeptID..prevLeaf] + [post].
		entries, anchors, anchorID, err := branchHistoryWithTail(t, s.Session, 0, 600, true, keepBudget)
		if err != nil {
			return err
		}
		s.entries = make([]Entry, 0, len(entries))
		s.messages = make([]ai.ChatMessage, 0, len(entries))
		for _, v := range entries {
			v.Message = stripUnsignedThinking(v.Message)
			s.entries = append(s.entries, v)
			s.messages = append(s.messages, v.Message)
		}
		s.messages = orderToolResults(s.messages)
		s.cacheAnchors = anchors
		s.anchorID = anchorID
		s.leafID = entryID
		s.epochStart = 1
		s.estTokens = projectedCompactableTokens(t, s.entries, entryID)
		s.branchEntries = 0
		return nil
	})
}

func estimateMessageTokens(msgs []ai.ChatMessage) int {
	total := 0
	for _, m := range msgs {
		total += messageEstTokens(m)
	}
	return total
}

// projectedCompactableTokens sums estimated tokens across projected non-summary
// entries (excluding the compaction checkpoint node itself and any re-attached
// active-run user image messages older than first_kept_entry_id).
func projectedCompactableTokens(t *sql.Tx, entries []Entry, compactID int64) int {
	var firstKeptID int64
	if compactID > 0 {
		_ = t.QueryRow("SELECT coalesce(first_kept_entry_id,0) FROM branch_state WHERE entry_id=?", compactID).Scan(&firstKeptID)
	}
	total := 0
	for _, v := range entries {
		if v.Kind == "compaction" {
			continue
		}
		if firstKeptID > 0 && v.ID > 0 && v.ID < firstKeptID && hasImages(v.Message) {
			continue
		}
		total += entryEstTokens(v)
	}
	return total
}

package durable

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
)

const (
	defaultCompactTokens  = 120000
	defaultCompactEntries = 160
	maxCompactionExcerpt  = 16000
)

func (r *Runtime) compactThreshold() int {
	r.settingsMu.RLock()
	ct := r.settings.CompactTokens
	r.settingsMu.RUnlock()
	if ct > 0 {
		return ct
	}
	return defaultCompactTokens
}

func estimateTokens(entries []Entry) int {
	chars := 0
	for _, e := range entries {
		chars += len(e.Message.Content)
		for _, c := range e.Message.Calls {
			chars += len(c.Function.Name) + len(c.Function.Arguments)
		}
	}
	return chars / 4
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

// projectBranchFacts deterministically builds Done / Active / Todo / DeadEnds
// from SQLite tables along the active branch rooted at leafID.
func projectBranchFacts(t *sql.Tx, sessionID string, leafID int64) (BranchState, int, error) {
	st := BranchState{EntryID: leafID}
	epoch := 0

	// Walk active branch up to (and including) the most recent compaction node.
	rows, err := t.Query(`WITH RECURSIVE chain(id, parent_id, kind, depth) AS (
		SELECT id, parent_id, kind, 0 FROM entry WHERE id=? AND session=?
		UNION ALL
		SELECT e.id, e.parent_id, e.kind, c.depth+1
		FROM entry e JOIN chain c ON e.id = c.parent_id
		WHERE e.session=? AND c.kind != 'compaction' AND c.depth < 600
	)
	SELECT c.id, c.kind, e.run FROM chain c JOIN entry e ON e.id = c.id ORDER BY c.depth ASC`, leafID, sessionID, sessionID)
	if err != nil {
		return st, epoch, err
	}
	var compactID int64
	runSet := map[string]bool{}
	var runOrder []string
	for rows.Next() {
		var id int64
		var kind, runID string
		if err := rows.Scan(&id, &kind, &runID); err != nil {
			rows.Close()
			return st, epoch, err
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
		return st, epoch, err
	}

	// Load epoch count & previous persisted branch_state if any.
	_ = t.QueryRow("SELECT count(*) FROM entry WHERE session=? AND kind='compaction'", sessionID).Scan(&epoch)
	if compactID > 0 {
		var doneRaw, activeRaw, todoRaw, deadRaw string
		if err := t.QueryRow("SELECT goal, done_json, active_json, todo_json, dead_ends_json FROM branch_state WHERE entry_id=?", compactID).
			Scan(&st.Goal, &doneRaw, &activeRaw, &todoRaw, &deadRaw); err == nil {
			_ = json.Unmarshal([]byte(doneRaw), &st.Done)
			_ = json.Unmarshal([]byte(activeRaw), &st.Active)
			_ = json.Unmarshal([]byte(todoRaw), &st.Todo)
			_ = json.Unmarshal([]byte(deadRaw), &st.DeadEnds)
		}
	}

	// Reverse runOrder so oldest run on this segment comes first.
	for i, j := 0, len(runOrder)-1; i < j; i, j = i+1, j-1 {
		runOrder[i], runOrder[j] = runOrder[j], runOrder[i]
	}

	// Seed Goal from the earliest user prompt if unset.
	if st.Goal == "" && len(runOrder) > 0 {
		_ = t.QueryRow("SELECT coalesce(prompt,'') FROM run WHERE id=?", runOrder[0]).Scan(&st.Goal)
		st.Goal = clipPreview(st.Goal, 300)
	}

	// Gather verified file modifications (checkpoint), commands, children, and failures.
	for _, runID := range runOrder {
		var status, prompt string
		if err := t.QueryRow("SELECT coalesce(status,''), coalesce(prompt,'') FROM run WHERE id=?", runID).Scan(&status, &prompt); err == nil {
			if status == "running" || status == "waiting" || status == "children" {
				st.Active = appendUnique(st.Active, clipPreview(prompt, 160))
			}
		}

		// Verified file edits/writes with completed tasks.
		if plan, pe := loadRunPlanTx(t, runID); pe == nil && plan != nil {
			if st.Goal == "" && plan.Goal != "" {
				st.Goal = clipPreview(plan.Goal, 300)
			}
			for _, ps := range plan.Steps {
				label := fmt.Sprintf("Plan [%s]: %s", ps.ID, clipPreview(ps.Title, 120))
				switch ps.Status {
				case "done":
					st.Done = appendUnique(st.Done, label)
				case "in_progress":
					st.Active = appendUnique(st.Active, label)
				case "blocked":
					st.DeadEnds = appendUnique(st.DeadEnds, label+" ("+clipPreview(ps.Note, 80)+")")
				default:
					st.Todo = appendUnique(st.Todo, label)
				}
			}
		}

		cRows, err := t.Query(`SELECT k.path FROM checkpoint k JOIN task t ON t.id=k.task WHERE t.run=? AND t.state='done' ORDER BY t.rowid`, runID)
		if err == nil {
			var paths []string
			for cRows.Next() {
				var p string
				if cRows.Scan(&p) == nil && p != "" {
					paths = append(paths, "Modified "+p)
				}
			}
			cRows.Close()
			st.Done = appendUnique(st.Done, paths...)
		}

		// Completed bash/shell tool invocations.
		tRows, err := t.Query(`SELECT json_extract(input,'$.function.name'), json_extract(input,'$.function.arguments')
			FROM task WHERE run=? AND kind='tool' AND state='done' ORDER BY rowid`, runID)
		if err == nil {
			var cmds []string
			for tRows.Next() {
				var name, raw sql.NullString
				if tRows.Scan(&name, &raw) != nil {
					continue
				}
				if name.String == "bash" || name.String == "shell" {
					var a struct {
						Command string `json:"command"`
					}
					if json.Unmarshal([]byte(raw.String), &a) == nil && strings.TrimSpace(a.Command) != "" {
						cmds = append(cmds, "Ran: "+clipPreview(a.Command, 120))
					}
				}
			}
			tRows.Close()
			if len(cmds) > 12 {
				cmds = cmds[len(cmds)-12:]
			}
			st.Done = appendUnique(st.Done, cmds...)
		}

		// Completed / active delegated children.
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

		// Failed tools / runs (dead ends to avoid repeating).
		eRows, err := t.Query(`SELECT kind, data FROM event WHERE run=? AND kind IN ('tool.failed','run.failed') ORDER BY seq DESC LIMIT 8`, runID)
		if err == nil {
			var fails []string
			for eRows.Next() {
				var kind, data string
				if eRows.Scan(&kind, &data) == nil && strings.TrimSpace(data) != "" {
					fails = append(fails, kind+": "+clipPreview(data, 140))
				}
			}
			eRows.Close()
			st.DeadEnds = appendUnique(st.DeadEnds, fails...)
		}
	}

	// Queued inbox & pending steering become Pending items.
	qRows, err := t.Query(`SELECT prompt FROM steering WHERE session=? AND consumed=0 ORDER BY rowid`, sessionID)
	if err == nil {
		for qRows.Next() {
			var p string
			if qRows.Scan(&p) == nil {
				st.Todo = appendUnique(st.Todo, "Steer: "+clipPreview(p, 140))
			}
		}
		qRows.Close()
	}
	iRows, err := t.Query(`SELECT prompt FROM inbox WHERE session=? ORDER BY rowid`, sessionID)
	if err == nil {
		for iRows.Next() {
			var p string
			if iRows.Scan(&p) == nil {
				st.Todo = appendUnique(st.Todo, "Queued: "+clipPreview(p, 140))
			}
		}
		iRows.Close()
	}

	if len(st.Done) > 24 {
		st.Done = st.Done[len(st.Done)-24:]
	}
	if len(st.DeadEnds) > 12 {
		st.DeadEnds = st.DeadEnds[len(st.DeadEnds)-12:]
	}
	return st, epoch, nil
}

func formatCompactionState(st BranchState, epoch int, baseEntryID int64) string {
	var b strings.Builder
	fmt.Fprintf(&b, "<session_state epoch=\"%d\" based_on_entry=\"%d\">\n", epoch, baseEntryID)
	b.WriteString("## Goal\n")
	if st.Goal != "" {
		b.WriteString(st.Goal)
	} else {
		b.WriteString("(see latest user request)")
	}
	b.WriteString("\n\n## Done (SQLite-verified)\n")
	if len(st.Done) == 0 {
		b.WriteString("- (none recorded)\n")
	} else {
		for _, item := range st.Done {
			b.WriteString("- " + item + "\n")
		}
	}
	b.WriteString("\n## In Progress\n")
	if len(st.Active) == 0 {
		b.WriteString("- (none)\n")
	} else {
		for _, item := range st.Active {
			b.WriteString("- " + item + "\n")
		}
	}
	b.WriteString("\n## Pending\n")
	if len(st.Todo) == 0 {
		b.WriteString("- (none recorded)\n")
	} else {
		for _, item := range st.Todo {
			b.WriteString("- " + item + "\n")
		}
	}
	if len(st.DeadEnds) > 0 {
		b.WriteString("\n## Dead Ends / Constraints (Do Not Repeat)\n")
		for _, item := range st.DeadEnds {
			b.WriteString("- " + item + "\n")
		}
	}
	b.WriteString("</session_state>")
	return b.String()
}

// maybeCompact runs epoch-based compaction OUTSIDE SQLite transactions only when
// the active branch exceeds the token/entry threshold. Prior entries are never
// mutated, preserving KV cache across turns within an epoch.
func (r *Runtime) maybeCompact(ctx context.Context, s *step) error {
	if s.estTokens < r.compactThreshold() && s.branchEntries < defaultCompactEntries {
		return nil
	}
	if s.leafID == 0 {
		return nil
	}
	var facts BranchState
	var epoch int
	if err := r.tx(ctx, func(t *sql.Tx) error {
		var err error
		facts, epoch, err = projectBranchFacts(t, s.Session, s.leafID)
		return err
	}); err != nil {
		return err
	}
	nextEpoch := epoch + 1

	// Best-effort semantic refinement outside transaction using the active model.
	// On error or non-JSON output, fall back safely to the deterministic SQLite skeleton.
	refined := facts
	if r.hasModel(s.model) && len(s.messages) > 0 {
		var lines []string
		used := 0
		for i := len(s.messages) - 1; i >= 0; i-- {
			m := s.messages[i]
			if m.Role == "system" {
				continue
			}
			var line string
			switch m.Role {
			case "user":
				if c := clipPreview(m.Content, 400); c != "" {
					line = "user: " + c
				}
			case "assistant":
				if c := clipPreview(m.Content, 400); c != "" {
					line = "assistant: " + c
				} else {
					var names []string
					for _, tc := range m.Calls {
						if tc.Function.Name != "" {
							names = append(names, tc.Function.Name)
						}
					}
					var parts []string
					if len(names) > 0 {
						parts = append(parts, "calls=["+strings.Join(names, ", ")+"]")
					}
					if reas := clipPreview(m.Reasoning, 250); reas != "" {
						parts = append(parts, reas)
					}
					if len(parts) > 0 {
						line = "assistant: " + strings.Join(parts, " ")
					}
				}
			case "tool":
				if c := clipPreview(m.Content, 400); c != "" {
					line = "tool: " + c
				}
			}
			if line == "" {
				continue
			}
			if used+len(line)+1 > maxCompactionExcerpt && len(lines) > 0 {
				break
			}
			lines = append(lines, line)
			used += len(line) + 1
		}
		for i, j := 0, len(lines)-1; i < j; i, j = i+1, j-1 {
			lines[i], lines[j] = lines[j], lines[i]
		}
		excerpt := strings.Join(lines, "\n")
		factsJSON, _ := json.Marshal(facts)
		prompt := "Update this coding session state JSON using the conversation excerpt. " +
			"Keep all SQLite-verified done/deadEnds items intact; preserve concrete findings, file paths, and conclusions discovered so far (not just command names) in done/active/todo so work does not re-read files already inspected. " +
			"Return ONLY valid JSON with keys goal, done, active, todo, deadEnds.\n\n" +
			"SQLite facts:\n" + string(factsJSON) + "\n\nConversation excerpt:\n" + excerpt
		eng := r.engineSnapshot()
		res, err := eng.Generate(ctx, ai.Request{
			Model:        s.model,
			Messages:     []ai.Message{{Role: "user", Content: prompt}},
			DisableTools: true,
		}, func(string) error { return nil })
		if err == nil {
			var parsed struct {
				Goal     string   `json:"goal"`
				Done     []string `json:"done"`
				Active   []string `json:"active"`
				Todo     []string `json:"todo"`
				DeadEnds []string `json:"deadEnds"`
			}
			raw := strings.TrimSpace(res.Message.Content)
			raw = strings.TrimPrefix(raw, "```json")
			raw = strings.TrimPrefix(raw, "```")
			raw = strings.TrimSuffix(raw, "```")
			raw = strings.TrimSpace(raw)
			if json.Unmarshal([]byte(raw), &parsed) == nil {
				if parsed.Goal != "" {
					refined.Goal = clipPreview(parsed.Goal, 400)
				}
				refined.Done = appendUnique(facts.Done, parsed.Done...)
				refined.Active = appendUnique(facts.Active, parsed.Active...)
				refined.Todo = appendUnique(facts.Todo, parsed.Todo...)
				refined.DeadEnds = appendUnique(facts.DeadEnds, parsed.DeadEnds...)
			}
		}
	}

	summary := formatCompactionState(refined, nextEpoch, s.leafID)
	return r.tx(ctx, func(t *sql.Tx) error {
		// Re-check leaf hasn't moved while summarizing outside tx.
		var curLeaf sql.NullInt64
		if err := t.QueryRow("SELECT leaf_id FROM session WHERE id=?", s.Session).Scan(&curLeaf); err != nil {
			return err
		}
		if !curLeaf.Valid || curLeaf.Int64 != s.leafID {
			return nil
		}
		entryID, err := s.entryKind(t, "compaction", ai.Message{Role: "user", Content: summary}, 0, "compaction")
		if err != nil {
			return err
		}
		doneB, _ := json.Marshal(refined.Done)
		activeB, _ := json.Marshal(refined.Active)
		todoB, _ := json.Marshal(refined.Todo)
		deadB, _ := json.Marshal(refined.DeadEnds)
		if _, err := t.Exec(`INSERT INTO branch_state(entry_id, session, goal, done_json, active_json, todo_json, dead_ends_json)
			VALUES(?,?,?,?,?,?,?)`, entryID, s.Session, refined.Goal, string(doneB), string(activeB), string(todoB), string(deadB)); err != nil {
			return err
		}
		if err := s.event(t, "context.compacted", fmt.Sprintf("epoch=%d entries=%d", nextEpoch, s.branchEntries)); err != nil {
			return err
		}
		// Reload active branch starting at the new compaction node.
		entries, anchors, anchorID, err := branchHistory(t, s.Session, 0, 600, true)
		if err != nil {
			return err
		}
		s.messages = make([]ai.Message, 0, len(entries))
		for _, v := range entries {
			s.messages = append(s.messages, v.Message)
		}
		s.messages = orderToolResults(s.messages)
		s.cacheAnchors = anchors
		s.anchorID = anchorID
		s.leafID = entryID
		s.estTokens = estimateTokens(entries)
		s.branchEntries = len(entries)
		return nil
	})
}

var _ = agent.Safe

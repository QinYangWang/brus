package durable

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"

	"github.com/QinYangWang/brus/ai"
)

// BranchInfo summarizes a fork or leaf node in a session's entry tree.
type BranchInfo struct {
	EntryID  int64  `json:"entryId"`
	ParentID int64  `json:"parentId,omitempty"`
	Kind     string `json:"kind"`
	RunID    string `json:"run,omitempty"`
	Preview  string `json:"preview,omitempty"`
	Created  int64  `json:"created,omitempty"`
	Active   bool   `json:"active"`
}

// BranchState is the SQLite-backed summary of verified facts, work done, in progress,
// pending items, and dead ends along a session branch.
type BranchState struct {
	EntryID  int64    `json:"entryId,omitempty"`
	Goal     string   `json:"goal,omitempty"`
	Facts    []string `json:"facts,omitempty"`
	Done     []string `json:"done,omitempty"`
	Active   []string `json:"active,omitempty"`
	Todo     []string `json:"todo,omitempty"`
	DeadEnds []string `json:"deadEnds,omitempty"`
}

func computePrefixHash(parentHash, kind, body string) string {
	sum := sha256.Sum256([]byte(parentHash + "\n" + kind + "\n" + body))
	return hex.EncodeToString(sum[:16])
}

func tableHasColumn(t *sql.Tx, table, col string) (bool, error) {
	rows, err := t.Query("PRAGMA table_info(" + table + ")")
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull int
		var dflt sql.NullString
		var pk int
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return false, err
		}
		if name == col {
			return true, nil
		}
	}
	return false, rows.Err()
}

func ensureV3Columns(t *sql.Tx) error {
	var hasSession int
	if err := t.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name='session'").Scan(&hasSession); err != nil || hasSession == 0 {
		return err
	}
	adds := []struct{ table, col, ddl string }{
		{"session", "leaf_id", "ALTER TABLE session ADD COLUMN leaf_id INTEGER REFERENCES entry(id)"},
		{"entry", "parent_id", "ALTER TABLE entry ADD COLUMN parent_id INTEGER REFERENCES entry(id)"},
		{"entry", "kind", "ALTER TABLE entry ADD COLUMN kind TEXT NOT NULL DEFAULT 'message'"},
		{"entry", "prefix_hash", "ALTER TABLE entry ADD COLUMN prefix_hash TEXT NOT NULL DEFAULT ''"},
		{"accounting", "cached_input", "ALTER TABLE accounting ADD COLUMN cached_input INTEGER NOT NULL DEFAULT 0"},
	}
	for _, a := range adds {
		var exists int
		if err := t.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name=?", a.table).Scan(&exists); err != nil {
			return err
		}
		if exists == 0 {
			continue
		}
		ok, err := tableHasColumn(t, a.table, a.col)
		if err != nil {
			return err
		}
		if !ok {
			if _, err := t.Exec(a.ddl); err != nil {
				return err
			}
		}
	}
	return nil
}

func ensureV4Columns(t *sql.Tx) error {
	adds := []struct{ table, col, ddl string }{
		{"run", "workdir", "ALTER TABLE run ADD COLUMN workdir TEXT NOT NULL DEFAULT ''"},
		{"run", "branch", "ALTER TABLE run ADD COLUMN branch TEXT NOT NULL DEFAULT ''"},
		{"child", "role", "ALTER TABLE child ADD COLUMN role TEXT NOT NULL DEFAULT 'researcher'"},
		{"child", "workdir", "ALTER TABLE child ADD COLUMN workdir TEXT NOT NULL DEFAULT ''"},
		{"child", "branch", "ALTER TABLE child ADD COLUMN branch TEXT NOT NULL DEFAULT ''"},
		{"child", "verdict", "ALTER TABLE child ADD COLUMN verdict TEXT NOT NULL DEFAULT ''"},
		{"child", "verdict_json", "ALTER TABLE child ADD COLUMN verdict_json TEXT NOT NULL DEFAULT ''"},
		{"child", "fingerprint", "ALTER TABLE child ADD COLUMN fingerprint TEXT NOT NULL DEFAULT ''"},
	}
	for _, a := range adds {
		var exists int
		if err := t.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name=?", a.table).Scan(&exists); err != nil {
			return err
		}
		if exists == 0 {
			continue
		}
		ok, err := tableHasColumn(t, a.table, a.col)
		if err != nil {
			return err
		}
		if !ok {
			if _, err := t.Exec(a.ddl); err != nil {
				return err
			}
		}
	}
	return nil
}

// backfillTreeLinks connects legacy linear entries into a parent_id chain,
// computes deterministic prefix hashes, and sets session.leaf_id.
func backfillTreeLinks(t *sql.Tx) error {
	sRows, err := t.Query("SELECT id FROM session WHERE leaf_id IS NULL")
	if err != nil {
		return err
	}
	var sessionIDs []string
	for sRows.Next() {
		var id string
		if err := sRows.Scan(&id); err != nil {
			sRows.Close()
			return err
		}
		sessionIDs = append(sessionIDs, id)
	}
	sRows.Close()
	if err := sRows.Err(); err != nil {
		return err
	}
	for _, sid := range sessionIDs {
		rows, err := t.Query(`SELECT e.id, coalesce(l.body, e.body), coalesce(e.kind,'message')
			FROM entry e LEFT JOIN large_output l ON l.entry=e.id
			WHERE e.session=? ORDER BY e.id`, sid)
		if err != nil {
			return err
		}
		type item struct {
			id         int64
			body, kind string
		}
		var items []item
		for rows.Next() {
			var it item
			if err := rows.Scan(&it.id, &it.body, &it.kind); err != nil {
				rows.Close()
				return err
			}
			items = append(items, it)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		var prevID sql.NullInt64
		prevHash := ""
		for _, it := range items {
			h := computePrefixHash(prevHash, it.kind, it.body)
			if _, err := t.Exec("UPDATE entry SET parent_id=?, prefix_hash=? WHERE id=?", prevID, h, it.id); err != nil {
				return err
			}
			prevID = sql.NullInt64{Int64: it.id, Valid: true}
			prevHash = h
		}
		if prevID.Valid {
			if _, err := t.Exec("UPDATE session SET leaf_id=? WHERE id=?", prevID.Int64, sid); err != nil {
				return err
			}
		}
	}
	return nil
}

// branchHistory reads entries along the active tree branch ending at session.leaf_id.
// For model calls it stops ascending at the nearest kind='compaction' node and
// returns cache-optimal breakpoint indices (BP2: fork/compaction anchor, BP3: leaf)
// relative to the returned slice.
func branchHistory(t *sql.Tx, sessionID string, before int64, limit int, forModel bool) (out []Entry, cacheAnchors []int, anchorID int64, err error) {
	return branchHistoryWithTail(t, sessionID, before, limit, forModel, 0)
}

const maxCompactionTailEntries = 24

func messageEstTokens(m ai.Message) int {
	chars := len(m.Content) + len(m.Reasoning) + len(m.ReasoningSignature) + len(m.CallID)
	for _, c := range m.Calls {
		chars += len(c.ID) + len(c.Function.Name) + len(c.Function.Arguments)
	}
	// Match Pi's ESTIMATED_IMAGE_CHARS = 4800 (~1200 tokens per image).
	chars += len(m.Images) * 4800
	return 4 + (chars+3)/4
}

func entryEstTokens(e Entry) int {
	return messageEstTokens(e.Message)
}

// loadPreCompactionTail fetches a bounded, protocol-valid suffix of complete turns
// immediately preceding compactEntry.ParentID so mid-session compactions keep recent
// file reads/edits in context while preserving a frozen KV-cache prefix for the epoch.
func loadPreCompactionTail(t *sql.Tx, sessionID string, parentID int64, tokenBudget int) ([]Entry, error) {
	if parentID <= 0 || tokenBudget <= 0 {
		return nil, nil
	}
	const scanDepth = 48
	rows, err := t.Query(`WITH RECURSIVE chain(id, parent_id, kind, depth) AS (
		SELECT id, parent_id, kind, 0 FROM entry WHERE id=? AND session=?
		UNION ALL
		SELECT e.id, e.parent_id, e.kind, c.depth+1
		FROM entry e JOIN chain c ON e.id = c.parent_id
		WHERE e.session=? AND c.kind NOT IN ('compaction','branch_summary') AND c.depth < ?
	)
	SELECT e.id, coalesce(l.body,e.body), e.tokens, e.stop, r.id, r.status, r.created, coalesce(r.finished,0), coalesce(e.parent_id,0), coalesce(e.kind,'message')
	FROM chain c
	JOIN entry e ON e.id = c.id
	LEFT JOIN large_output l ON l.entry = e.id
	JOIN run r ON r.id = e.run
	WHERE c.kind NOT IN ('compaction','branch_summary')
	ORDER BY c.depth ASC
	LIMIT ?`, parentID, sessionID, sessionID, scanDepth, scanDepth)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var anc []Entry
	for rows.Next() {
		var v Entry
		var raw string
		if err := rows.Scan(&v.ID, &raw, &v.Tokens, &v.Stop, &v.RunID, &v.Status, &v.Created, &v.Finished, &v.ParentID, &v.Kind); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(raw), &v.Message); err != nil {
			return nil, err
		}
		anc = append(anc, v)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(anc) == 0 {
		return nil, nil
	}
	// Reverse to chronological order (oldest -> parent of compaction).
	for i, j := 0, len(anc)-1; i < j; i, j = i+1, j-1 {
		anc[i], anc[j] = anc[j], anc[i]
	}

	// Group entries into complete atomic turns so parallel assistant tool calls
	// and their tool results are never split or wiped mid-turn.
	type atomicTurn []Entry
	var turns []atomicTurn
	for i := 0; i < len(anc); {
		m := &anc[i].Message
		m.Reasoning = ""
		m.ReasoningField = ""
		m.ReasoningSignature = ""
		if m.Role == "tool" {
			// Skip stray leading tool result without a preceding assistant call.
			i++
			continue
		}
		if m.Role == "assistant" && len(m.Calls) > 0 {
			end := i + 1
			for end < len(anc) && anc[end].Message.Role == "tool" {
				tm := &anc[end].Message
				tm.Reasoning = ""
				tm.ReasoningField = ""
				tm.ReasoningSignature = ""
				end++
			}
			turns = append(turns, anc[i:end])
			i = end
			continue
		}
		turns = append(turns, anc[i:i+1])
		i++
	}
	if len(turns) == 0 {
		return nil, nil
	}

	clipTool := func(e *Entry, window int) {
		if e.Message.Role == "tool" && len(e.Message.Content) > window*2+64 {
			e.Message.Content = clipText(e.Message.Content, window) + " [context recall #" + itoa64(e.ID) + "] …" + trimTailUTF8(e.Message.Content, window)
		}
	}
	clipAssistant := func(e *Entry, limit int) {
		if e.Message.Role == "assistant" && len(e.Message.Content) > limit {
			e.Message.Content = clipText(e.Message.Content, limit) + " [context recall #" + itoa64(e.ID) + "]"
		}
	}
	turnStats := func(tr atomicTurn) (tokens int, hasImages bool) {
		for i := range tr {
			if len(tr[i].Message.Images) > 0 {
				hasImages = true
			}
			tokens += entryEstTokens(tr[i])
		}
		return tokens, hasImages
	}

	// Apply per-turn clipping before accumulating from newest to oldest.
	for idx := len(turns) - 1; idx >= 0; idx-- {
		ageFromEnd := len(turns) - 1 - idx
		for j := range turns[idx] {
			if tokenBudget <= 1024 {
				window := min(240, tokenBudget/2)
				clipTool(&turns[idx][j], window)
				clipAssistant(&turns[idx][j], 360)
			} else if ageFromEnd < 2 {
				clipTool(&turns[idx][j], 2048)
				clipAssistant(&turns[idx][j], 2000)
			} else {
				clipTool(&turns[idx][j], 480)
				clipAssistant(&turns[idx][j], 2000)
			}
		}
	}

	used := 0
	totalEntries := 0
	startTurn := len(turns)
	for idx := len(turns) - 1; idx >= 0; idx-- {
		tok, hasImages := turnStats(turns[idx])
		if hasImages || totalEntries+len(turns[idx]) > maxCompactionTailEntries || used+tok > tokenBudget {
			break
		}
		used += tok
		totalEntries += len(turns[idx])
		startTurn = idx
	}

	// Never drop the agent's most recent non-image turn solely because its
	// parallel tool results exceeded tokenBudget: aggressively clip them to fit.
	if startTurn == len(turns) && tokenBudget >= 512 {
		newest := turns[len(turns)-1]
		_, hasImages := turnStats(newest)
		if !hasImages && len(newest) <= maxCompactionTailEntries {
			baseChars := 0
			toolCount := 0
			for i := range newest {
				if newest[i].Message.Role == "tool" {
					toolCount++
				} else {
					baseChars += len(newest[i].Message.Content)
					for _, c := range newest[i].Message.Calls {
						baseChars += len(c.ID) + len(c.Function.Name) + len(c.Function.Arguments)
					}
				}
			}
			if toolCount > 0 {
				win := max(120, (tokenBudget*4-baseChars-len(newest)*20)/(2*toolCount))
				for i := range newest {
					clipTool(&newest[i], win)
				}
			}
			startTurn = len(turns) - 1
			used, _ = turnStats(newest)
		}
	}
	if startTurn >= len(turns) {
		return nil, nil
	}

	var selected []Entry
	for idx := startTurn; idx < len(turns); idx++ {
		selected = append(selected, turns[idx]...)
	}
	if len(selected) == 0 {
		return nil, nil
	}
	// activeInputs restores the current request even across earlier epochs.
	if selected[0].Status == "running" {
		return selected, nil
	}
	// Older turns need a user anchor within the same budget.
	if selected[0].Message.Role != "user" {
		userIdx := -1
		for idx := startTurn - 1; idx >= 0; idx-- {
			if len(turns[idx]) == 1 && turns[idx][0].Message.Role == "user" {
				userIdx = idx
				break
			}
		}
		if userIdx >= 0 && len(selected)+1 <= maxCompactionTailEntries && len(turns[userIdx][0].Message.Images) == 0 && used+entryEstTokens(turns[userIdx][0]) <= tokenBudget {
			out := make([]Entry, 0, 1+len(selected))
			out = append(out, turns[userIdx][0])
			out = append(out, selected...)
			return out, nil
		}
		for len(selected) > 0 && selected[0].Message.Role != "user" {
			selected = selected[1:]
		}
		if len(selected) == 0 {
			return nil, nil
		}
	}
	return selected, nil
}

// Keep the current request and steering (including attachments) verbatim
// even when a turn spans multiple epochs or exceeds the working tail.
func activeInputs(t *sql.Tx, anchor Entry, tail []Entry) ([]Entry, error) {
	if anchor.Status != "running" {
		return tail, nil
	}
	before := anchor.ID
	if len(tail) > 0 {
		before = tail[0].ID
	}
	rows, err := t.Query(`WITH RECURSIVE chain(id,parent_id) AS (
		SELECT id,parent_id FROM entry WHERE id=? AND run=?
		UNION ALL SELECT e.id,e.parent_id FROM entry e JOIN chain c ON e.id=c.parent_id WHERE e.run=?)
		SELECT e.id,e.body FROM chain c JOIN entry e ON c.id=e.id
		WHERE e.id<? AND e.kind='message' AND json_extract(e.body,'$.role')='user' ORDER BY e.id`,
		anchor.ParentID, anchor.RunID, anchor.RunID, before)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var inputs []Entry
	for rows.Next() {
		var raw string
		e := Entry{RunID: anchor.RunID, Kind: "message", Status: anchor.Status}
		if err := rows.Scan(&e.ID, &raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(raw), &e.Message); err != nil {
			return nil, err
		}
		inputs = append(inputs, e)
	}
	return append(inputs, tail...), rows.Err()
}

// loadKeptEntriesFromCutPoint loads the verbatim pre-compaction segment
// [firstKeptID .. parentID] along the entry parent chain, skipping any older
// compaction nodes inside that range (Pi's buildContextEntries semantics).
func loadKeptEntriesFromCutPoint(t *sql.Tx, sessionID string, parentID, firstKeptID int64, keepBudget int) ([]Entry, error) {
	if parentID <= 0 || firstKeptID <= 0 || firstKeptID > parentID {
		return nil, nil
	}
	const maxKeptDepth = 600
	rows, err := t.Query(`WITH RECURSIVE chain(id, parent_id, kind, depth) AS (
		SELECT id, parent_id, kind, 0 FROM entry WHERE id=? AND session=?
		UNION ALL
		SELECT e.id, e.parent_id, e.kind, c.depth+1
		FROM entry e JOIN chain c ON e.id = c.parent_id
		WHERE e.session=? AND c.id != ? AND c.depth < ?
	)
	SELECT e.id, coalesce(l.body,e.body), e.tokens, e.stop, r.id, r.status, r.created, coalesce(r.finished,0), coalesce(e.parent_id,0), coalesce(e.kind,'message')
	FROM chain c
	JOIN entry e ON e.id = c.id
	LEFT JOIN large_output l ON l.entry = e.id
	JOIN run r ON r.id = e.run
	ORDER BY c.depth ASC`, parentID, sessionID, sessionID, firstKeptID, maxKeptDepth)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var rev []Entry
	foundCut := false
	for rows.Next() {
		var v Entry
		var raw string
		if err := rows.Scan(&v.ID, &raw, &v.Tokens, &v.Stop, &v.RunID, &v.Status, &v.Created, &v.Finished, &v.ParentID, &v.Kind); err != nil {
			return nil, err
		}
		if v.ID == firstKeptID {
			foundCut = true
		}
		if v.Kind == "compaction" || v.Kind == "branch_summary" {
			continue
		}
		if err := json.Unmarshal([]byte(raw), &v.Message); err != nil {
			return nil, err
		}
		// Strip unsigned ephemeral reasoning on entries older than the compaction checkpoint.
		if v.Message.Role == "assistant" && v.Message.Reasoning != "" && v.Message.ReasoningSignature == "" {
			v.Message.Reasoning = ""
			v.Message.ReasoningField = ""
		}
		rev = append(rev, v)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if !foundCut || len(rev) == 0 {
		return nil, nil
	}
	for i, j := 0, len(rev)-1; i < j; i, j = i+1, j-1 {
		rev[i], rev[j] = rev[j], rev[i]
	}
	// Under standard production thresholds (keepBudget = 20000 tokens = 80 KB >
	// 64 KiB max tool output), every kept entry is 100% verbatim. Only when a
	// caller configures a tiny custom CompactTokens budget and a single kept
	// tool output exceeds keepBudget do we bound that entry in memory.
	if keepBudget > 0 {
		for i := range rev {
			if rev[i].Message.Role == "tool" && entryEstTokens(rev[i]) > keepBudget {
				window := min(2048, max(160, (keepBudget*4)/9))
				if keepBudget <= 1024 {
					window = min(240, max(120, keepBudget/4))
				}
				if len(rev[i].Message.Content) > window*2+64 {
					rev[i].Message.Content = clipText(rev[i].Message.Content, window) + " [context recall #" + itoa64(rev[i].ID) + "] …" + trimTailUTF8(rev[i].Message.Content, window)
				}
			}
		}
	}
	return rev, nil
}

// activeImageInputs preserves any user message carrying image attachments from
// the currently running run that fell before firstKeptID, since text summaries
// cannot encode raw pixel attachments mid-run.
func activeImageInputs(t *sql.Tx, anchor Entry, beforeID int64) ([]Entry, error) {
	if anchor.Status != "running" || anchor.ParentID <= 0 || beforeID <= 0 {
		return nil, nil
	}
	rows, err := t.Query(`WITH RECURSIVE chain(id,parent_id) AS (
		SELECT id,parent_id FROM entry WHERE id=? AND run=?
		UNION ALL SELECT e.id,e.parent_id FROM entry e JOIN chain c ON e.id=c.parent_id WHERE e.run=?)
		SELECT e.id,coalesce(l.body,e.body) FROM chain c JOIN entry e ON c.id=e.id LEFT JOIN large_output l ON l.entry=e.id
		WHERE e.id<? AND e.kind='message' AND json_extract(coalesce(l.body,e.body),'$.role')='user' ORDER BY e.id`,
		anchor.ParentID, anchor.RunID, anchor.RunID, beforeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var inputs []Entry
	for rows.Next() {
		var raw string
		e := Entry{RunID: anchor.RunID, Kind: "message", Status: anchor.Status}
		if err := rows.Scan(&e.ID, &raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(raw), &e.Message); err != nil {
			return nil, err
		}
		if len(e.Message.Images) > 0 {
			inputs = append(inputs, e)
		}
	}
	return inputs, rows.Err()
}

func branchHistoryWithTail(t *sql.Tx, sessionID string, before int64, limit int, forModel bool, tailTokenBudget int) (out []Entry, cacheAnchors []int, anchorID int64, err error) {
	var leaf sql.NullInt64
	if err = t.QueryRow("SELECT leaf_id FROM session WHERE id=?", sessionID).Scan(&leaf); err != nil {
		return nil, nil, 0, err
	}
	// Fallback for legacy/synthetic rows where leaf_id was never set.
	if !leaf.Valid {
		rows, qerr := t.Query(`SELECT e.id, coalesce(l.body,e.body), e.tokens, e.stop, r.id, r.status, r.created, coalesce(r.finished,0), coalesce(e.parent_id,0), coalesce(e.kind,'message')
			FROM entry e LEFT JOIN large_output l ON l.entry = e.id JOIN run r ON r.id = e.run
			WHERE e.session=? AND (? = 0 OR e.id < ?)
			ORDER BY e.id DESC LIMIT ?`, sessionID, before, before, limit)
		if qerr != nil {
			return nil, nil, 0, qerr
		}
		for rows.Next() {
			var v Entry
			var raw string
			if err = rows.Scan(&v.ID, &raw, &v.Tokens, &v.Stop, &v.RunID, &v.Status, &v.Created, &v.Finished, &v.ParentID, &v.Kind); err != nil {
				rows.Close()
				return nil, nil, 0, err
			}
			if err = json.Unmarshal([]byte(raw), &v.Message); err != nil {
				rows.Close()
				return nil, nil, 0, err
			}
			out = append(out, v)
		}
		rows.Close()
		if err = rows.Err(); err != nil {
			return nil, nil, 0, err
		}
		for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
			out[i], out[j] = out[j], out[i]
		}
		return out, nil, 0, nil
	}
	q := `WITH RECURSIVE chain(id, parent_id, kind, depth) AS (
		SELECT id, parent_id, kind, 0 FROM entry WHERE id=? AND session=?
		UNION ALL
		SELECT e.id, e.parent_id, e.kind, c.depth+1
		FROM entry e JOIN chain c ON e.id = c.parent_id
		WHERE e.session=? AND (? = 0 OR c.kind != 'compaction') AND c.depth < ?
	)
	SELECT e.id, coalesce(l.body,e.body), e.tokens, e.stop, r.id, r.status, r.created, coalesce(r.finished,0), coalesce(e.parent_id,0), coalesce(e.kind,'message')
	FROM chain c
	JOIN entry e ON e.id = c.id
	LEFT JOIN large_output l ON l.entry = e.id
	JOIN run r ON r.id = e.run
	WHERE (? = 0 OR e.id < ?)
	ORDER BY c.depth ASC
	LIMIT ?`
	stopAtCompact := 0
	if forModel {
		stopAtCompact = 1
	}
	maxDepth := max(limit+16, 2000)
	if !forModel || before > 0 {
		maxDepth = 10000
	}
	rows, err := t.Query(q, leaf.Int64, sessionID, sessionID, stopAtCompact, maxDepth, before, before, limit)
	if err != nil {
		return nil, nil, 0, err
	}
	for rows.Next() {
		var v Entry
		var raw string
		if err = rows.Scan(&v.ID, &raw, &v.Tokens, &v.Stop, &v.RunID, &v.Status, &v.Created, &v.Finished, &v.ParentID, &v.Kind); err != nil {
			rows.Close()
			return nil, nil, 0, err
		}
		if err = json.Unmarshal([]byte(raw), &v.Message); err != nil {
			rows.Close()
			return nil, nil, 0, err
		}
		out = append(out, v)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return nil, nil, 0, err
	}
	// Reverse to chronological order (oldest -> leaf).
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	compactionIdx := -1
	if forModel && len(out) > 0 && out[0].Kind == "compaction" {
		anchor := out[0]
		// Bound oversized summaries on replay without rewriting history.
		if len(anchor.Message.Content) > maxCompactionBytes {
			if st, e := persistedState(t, anchor.ID); e == nil {
				anchor.Message.Content = formatCompactionState(st, 0, anchor.ParentID)
			} else {
				anchor.Message.Content = clipText(anchor.Message.Content, maxCompactionBytes-len("…"))
			}
			out[0] = anchor
		}
		var firstKeptID int64
		_ = t.QueryRow("SELECT coalesce(first_kept_entry_id,0) FROM branch_state WHERE entry_id=?", anchor.ID).Scan(&firstKeptID)
		if firstKeptID > 0 {
			// Pi-style canonical projection:
			// [Compaction Summary (role=user)] + [kept entries firstKeptID..anchor.ParentID] + [entries after compaction].
			var kept []Entry
			beforeID := anchor.ID
			if firstKeptID < anchor.ID && anchor.ParentID > 0 {
				kept, err = loadKeptEntriesFromCutPoint(t, sessionID, anchor.ParentID, firstKeptID, tailTokenBudget)
				if err != nil {
					return nil, nil, 0, err
				}
				if len(kept) > 0 {
					beforeID = kept[0].ID
				}
			}
			imgInputs, err := activeImageInputs(t, anchor, beforeID)
			if err != nil {
				return nil, nil, 0, err
			}
			projected := make([]Entry, 0, 1+len(imgInputs)+len(kept)+len(out)-1)
			// Active-run image prompts precede the compaction summary so explicit
			// checkpoints end at <summary> while keeping image pixels in context.
			projected = append(projected, imgInputs...)
			projected = append(projected, anchor)
			projected = append(projected, kept...)
			projected = append(projected, out[1:]...)
			// Anchor BP2 at the end of the frozen [imgInputs + summary + kept] prefix.
			compactionIdx = len(imgInputs) + len(kept)
			out = projected
		} else {
			// Legacy pre-v6 compaction fallback (first_kept_entry_id == 0).
			tail, err := loadPreCompactionTail(t, sessionID, anchor.ParentID, tailTokenBudget)
			if err != nil {
				return nil, nil, 0, err
			}
			tail, err = activeInputs(t, anchor, tail)
			if err != nil {
				return nil, nil, 0, err
			}
			for len(tail) > 0 && tail[0].Message.Role != "user" {
				tail = tail[1:]
			}
			compactionIdx = len(tail)
			out = append(tail, out...)
		}
	}
	if forModel && len(out) > 0 {
		// BP2: nearest compaction node or fork point shared with sibling branches.
		bp2 := -1
		if compactionIdx >= 0 && compactionIdx < len(out) {
			bp2 = compactionIdx
			anchorID = out[compactionIdx].ID
		}
		forkRows, ferr := t.Query(`SELECT parent_id FROM entry WHERE session=? AND parent_id IS NOT NULL GROUP BY parent_id HAVING count(*) > 1`, sessionID)
		if ferr == nil {
			forks := map[int64]bool{}
			for forkRows.Next() {
				var pid int64
				if forkRows.Scan(&pid) == nil {
					forks[pid] = true
				}
			}
			forkRows.Close()
			for i := len(out) - 1; i >= max(0, compactionIdx); i-- {
				if forks[out[i].ID] {
					bp2 = i
					anchorID = out[i].ID
					break
				}
			}
		}
		if bp2 >= 0 {
			cacheAnchors = append(cacheAnchors, bp2)
		}
		// BP3: latest committed entry on the active branch.
		bp3 := len(out) - 1
		if bp3 != bp2 {
			cacheAnchors = append(cacheAnchors, bp3)
		}
	}
	return out, cacheAnchors, anchorID, nil
}

// Branches returns leaf and fork entries in a session's entry tree.
func (r *Runtime) Branches(ctx context.Context, sessionID string) ([]BranchInfo, error) {
	var out []BranchInfo
	err := r.tx(ctx, func(t *sql.Tx) error {
		var leaf sql.NullInt64
		if err := t.QueryRow("SELECT leaf_id FROM session WHERE id=?", sessionID).Scan(&leaf); err != nil {
			return err
		}
		rows, err := t.Query(`SELECT e.id, coalesce(e.parent_id,0), coalesce(e.kind,'message'), e.run, r.created, substr(coalesce(l.body,e.body),1,160)
			FROM entry e
			JOIN run r ON r.id = e.run
			LEFT JOIN large_output l ON l.entry = e.id
			WHERE e.session=?
			  AND (e.id = ? OR e.kind IN ('compaction','branch_summary')
			       OR NOT EXISTS(SELECT 1 FROM entry c WHERE c.session=e.session AND c.parent_id=e.id)
			       OR (SELECT count(*) FROM entry c WHERE c.session=e.session AND c.parent_id=e.id) > 1)
			ORDER BY e.id DESC LIMIT 64`, sessionID, leaf.Int64)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var b BranchInfo
			var raw string
			if err := rows.Scan(&b.EntryID, &b.ParentID, &b.Kind, &b.RunID, &b.Created, &raw); err != nil {
				return err
			}
			var msg struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			}
			if json.Unmarshal([]byte(raw), &msg) == nil && msg.Content != "" {
				b.Preview = msg.Role + ": " + clipPreview(msg.Content, 80)
			} else {
				b.Preview = b.Kind
			}
			b.Active = leaf.Valid && b.EntryID == leaf.Int64
			out = append(out, b)
		}
		return rows.Err()
	})
	return out, err
}

// SwitchBranch moves session.leaf_id to an existing entry in the same session.
// Sibling branches remain intact and share KV cache up to their common ancestor.
func (r *Runtime) SwitchBranch(ctx context.Context, sessionID string, entryID int64) error {
	if sessionID == "" || entryID <= 0 {
		return errors.New("invalid branch target")
	}
	return r.tx(ctx, func(t *sql.Tx) error {
		var active int
		if err := t.QueryRow("SELECT count(*) FROM run WHERE session=? AND finished IS NULL", sessionID).Scan(&active); err != nil {
			return err
		}
		if active > 0 {
			return errors.New("cannot switch branch while a run is active")
		}
		var exists int
		if err := t.QueryRow("SELECT 1 FROM entry WHERE id=? AND session=?", entryID, sessionID).Scan(&exists); err != nil {
			return err
		}
		if _, err := t.Exec("UPDATE session SET leaf_id=? WHERE id=?", entryID, sessionID); err != nil {
			return err
		}
		return (job{Session: sessionID}).event(t, "session.branched", itoa64(entryID))
	})
}

// BranchState projects the current branch's Done / Active / Todo / DeadEnds ledger from SQLite.
func (r *Runtime) BranchState(ctx context.Context, sessionID string) (BranchState, error) {
	var st BranchState
	err := r.tx(ctx, func(t *sql.Tx) error {
		var leaf sql.NullInt64
		if err := t.QueryRow("SELECT leaf_id FROM session WHERE id=?", sessionID).Scan(&leaf); err != nil {
			return err
		}
		if !leaf.Valid {
			return nil
		}
		var err error
		st, _, err = projectBranchFacts(t, sessionID, leaf.Int64)
		return err
	})
	return st, err
}

func clipPreview(s string, maxRunes int) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes]) + "…"
}

func itoa64(v int64) string {
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	neg := v < 0
	if neg {
		v = -v
	}
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func ensureV5Columns(t *sql.Tx) error {
	adds := []struct{ table, col, ddl string }{
		{"inbox", "images", "ALTER TABLE inbox ADD COLUMN images TEXT NOT NULL DEFAULT ''"},
		{"steering", "images", "ALTER TABLE steering ADD COLUMN images TEXT NOT NULL DEFAULT ''"},
		{"branch_state", "facts_json", "ALTER TABLE branch_state ADD COLUMN facts_json TEXT NOT NULL DEFAULT '[]'"},
	}
	for _, a := range adds {
		var exists int
		if err := t.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name=?", a.table).Scan(&exists); err != nil {
			return err
		}
		if exists == 0 {
			continue
		}
		ok, err := tableHasColumn(t, a.table, a.col)
		if err != nil {
			return err
		}
		if !ok {
			if _, err := t.Exec(a.ddl); err != nil {
				return err
			}
		}
	}
	return nil
}

func ensureV6Columns(t *sql.Tx) error {
	adds := []struct{ table, col, ddl string }{
		{"branch_state", "first_kept_entry_id", "ALTER TABLE branch_state ADD COLUMN first_kept_entry_id INTEGER NOT NULL DEFAULT 0"},
		{"branch_state", "tokens_before", "ALTER TABLE branch_state ADD COLUMN tokens_before INTEGER NOT NULL DEFAULT 0"},
		{"branch_state", "summary_md", "ALTER TABLE branch_state ADD COLUMN summary_md TEXT NOT NULL DEFAULT ''"},
		{"branch_state", "read_files_json", "ALTER TABLE branch_state ADD COLUMN read_files_json TEXT NOT NULL DEFAULT '[]'"},
		{"branch_state", "modified_files_json", "ALTER TABLE branch_state ADD COLUMN modified_files_json TEXT NOT NULL DEFAULT '[]'"},
	}
	for _, a := range adds {
		var exists int
		if err := t.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name=?", a.table).Scan(&exists); err != nil {
			return err
		}
		if exists == 0 {
			continue
		}
		ok, err := tableHasColumn(t, a.table, a.col)
		if err != nil {
			return err
		}
		if !ok {
			if _, err := t.Exec(a.ddl); err != nil {
				return err
			}
		}
	}
	return nil
}

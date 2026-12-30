package durable

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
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

// branchHistory reads entries along the active tree branch ending at session.leaf_id.
// For model calls it stops ascending at the nearest kind='compaction' node and
// returns cache-optimal breakpoint indices (BP2: fork/compaction anchor, BP3: leaf)
// relative to the returned slice.
func branchHistory(t *sql.Tx, sessionID string, before int64, limit int, forModel bool) (out []Entry, cacheAnchors []int, anchorID int64, err error) {
	return branchHistoryWithTail(t, sessionID, before, limit, forModel, 0)
}

const maxCompactionTailEntries = 24

func messageEstTokens(m ai.ChatMessage) int {
	chars, images := messageEstChars(m)
	chars += images * 4800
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
		v.Message, err = unmarshalChatMessage([]byte(raw))
		if err != nil {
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
		anc[i].Message = stripUnsignedThinking(anc[i].Message)
		if messageRole(anc[i].Message) == "toolResult" {
			// Skip stray leading tool result without a preceding assistant call.
			i++
			continue
		}
		if messageRole(anc[i].Message) == "assistant" && len(assistantToolCalls(anc[i].Message)) > 0 {
			end := i + 1
			for end < len(anc) && messageRole(anc[end].Message) == "toolResult" {
				anc[end].Message = stripUnsignedThinking(anc[end].Message)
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
		text := ai.MessageText(e.Message)
		if messageRole(e.Message) == "toolResult" && len(text) > window*2+64 {
			e.Message = replaceMessageText(e.Message, clipText(text, window)+" [context recall #"+itoa64(e.ID)+"] …"+trimTailUTF8(text, window))
		}
	}
	clipAssistant := func(e *Entry, limit int) {
		text := ai.MessageText(e.Message)
		if messageRole(e.Message) == "assistant" && len(text) > limit {
			e.Message = replaceMessageText(e.Message, clipText(text, limit)+" [context recall #"+itoa64(e.ID)+"]")
		}
	}
	turnStats := func(tr atomicTurn) (tokens int, hasImg bool) {
		for i := range tr {
			if hasImages(tr[i].Message) {
				hasImg = true
			}
			tokens += entryEstTokens(tr[i])
		}
		return tokens, hasImg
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
				if messageRole(newest[i].Message) == "toolResult" {
					toolCount++
				} else {
					baseChars += len(ai.MessageText(newest[i].Message))
					for _, c := range assistantToolCalls(newest[i].Message) {
						baseChars += len(c.ID) + len(c.Name) + len(c.RawArguments())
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
	if messageRole(selected[0].Message) != "user" {
		userIdx := -1
		for idx := startTurn - 1; idx >= 0; idx-- {
			if len(turns[idx]) == 1 && messageRole(turns[idx][0].Message) == "user" {
				userIdx = idx
				break
			}
		}
		if userIdx >= 0 && len(selected)+1 <= maxCompactionTailEntries && !hasImages(turns[userIdx][0].Message) && used+entryEstTokens(turns[userIdx][0]) <= tokenBudget {
			out := make([]Entry, 0, 1+len(selected))
			out = append(out, turns[userIdx][0])
			out = append(out, selected...)
			return out, nil
		}
		for len(selected) > 0 && messageRole(selected[0].Message) != "user" {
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
		e.Message, err = unmarshalChatMessage([]byte(raw))
		if err != nil {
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
		v.Message, err = unmarshalChatMessage([]byte(raw))
		if err != nil {
			return nil, err
		}
		// Strip unsigned ephemeral reasoning on entries older than the compaction checkpoint.
		v.Message = stripUnsignedThinking(v.Message)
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
			if messageRole(rev[i].Message) == "toolResult" && entryEstTokens(rev[i]) > keepBudget {
				window := min(2048, max(160, (keepBudget*4)/9))
				if keepBudget <= 1024 {
					window = min(240, max(120, keepBudget/4))
				}
				text := ai.MessageText(rev[i].Message)
				if len(text) > window*2+64 {
					rev[i].Message = replaceMessageText(rev[i].Message, clipText(text, window)+" [context recall #"+itoa64(rev[i].ID)+"] …"+trimTailUTF8(text, window))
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
		msg, err := unmarshalChatMessage([]byte(raw))
		if err != nil {
			return nil, err
		}
		e.Message = msg
		if hasImages(e.Message) {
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
			if v.Message, err = unmarshalChatMessage([]byte(raw)); err != nil {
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
		if v.Message, err = unmarshalChatMessage([]byte(raw)); err != nil {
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
		if len(ai.MessageText(anchor.Message)) > maxCompactionBytes {
			if st, e := persistedState(t, anchor.ID); e == nil {
				anchor.Message = replaceMessageText(anchor.Message, formatCompactionState(st, 0, anchor.ParentID))
			} else {
				anchor.Message = replaceMessageText(anchor.Message, clipText(ai.MessageText(anchor.Message), maxCompactionBytes-len("…")))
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
			for len(tail) > 0 && messageRole(tail[0].Message) != "user" {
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
		rows, err := t.Query(`SELECT e.id, coalesce(e.parent_id,0), coalesce(e.kind,'message'), e.run, r.created, coalesce(l.body,e.body)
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
			msg, err := unmarshalChatMessage([]byte(raw))
			if err == nil && ai.MessageText(msg) != "" {
				b.Preview = messageRole(msg) + ": " + clipPreview(ai.MessageText(msg), 80)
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

package durable

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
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

// BranchState is the SQLite-backed summary of work done, in progress, pending,
// and dead ends along a session branch.
type BranchState struct {
	EntryID  int64    `json:"entryId,omitempty"`
	Goal     string   `json:"goal,omitempty"`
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
	var leaf sql.NullInt64
	if err = t.QueryRow("SELECT leaf_id FROM session WHERE id=?", sessionID).Scan(&leaf); err != nil {
		return nil, nil, 0, err
	}
	// Fallback for any session whose leaf_id is unset.
	if !leaf.Valid {
		if err = t.QueryRow("SELECT id FROM entry WHERE session=? ORDER BY id DESC LIMIT 1", sessionID).Scan(&leaf); err == sql.ErrNoRows {
			return nil, nil, 0, nil
		} else if err != nil {
			return nil, nil, 0, err
		}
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
	  AND (? = 0 OR c.kind IN ('compaction','branch_summary') OR r.status IN ('completed','running'))
	ORDER BY c.depth ASC
	LIMIT ?`
	stopAtCompact := 0
	filterModel := 0
	if forModel {
		stopAtCompact = 1
		filterModel = 1
	}
	maxDepth := limit + 16
	if !forModel || before > 0 {
		maxDepth = 10000
	}
	rows, err := t.Query(q, leaf.Int64, sessionID, sessionID, stopAtCompact, maxDepth, before, before, filterModel, limit)
	if err != nil {
		return nil, nil, 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var v Entry
		var raw string
		if err = rows.Scan(&v.ID, &raw, &v.Tokens, &v.Stop, &v.RunID, &v.Status, &v.Created, &v.Finished, &v.ParentID, &v.Kind); err != nil {
			return nil, nil, 0, err
		}
		if err = json.Unmarshal([]byte(raw), &v.Message); err != nil {
			return nil, nil, 0, err
		}
		out = append(out, v)
	}
	if err = rows.Err(); err != nil {
		return nil, nil, 0, err
	}
	// Reverse to chronological order (oldest -> leaf).
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	if forModel && len(out) > 0 {
		// BP2: nearest compaction node or fork point shared with sibling branches.
		bp2 := -1
		if out[0].Kind == "compaction" {
			bp2 = 0
			anchorID = out[0].ID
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
			for i := len(out) - 1; i >= 0; i-- {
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

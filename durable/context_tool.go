package durable

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/QinYangWang/brus/ai"
)

func recallCallLabels(t *sql.Tx, sessionID string) map[string]string {
	labels := map[string]string{}
	rows, err := t.Query(`WITH RECURSIVE chain(id,parent_id) AS (
		SELECT id,parent_id FROM entry WHERE session=? AND id=(SELECT leaf_id FROM session WHERE id=?)
		UNION ALL SELECT e.id,e.parent_id FROM entry e JOIN chain c ON e.id=c.parent_id WHERE e.session=?)
		SELECT coalesce(l.body,e.body) FROM chain c JOIN entry e ON c.id=e.id LEFT JOIN large_output l ON l.entry=e.id
		WHERE json_extract(coalesce(l.body,e.body),'$.role')='assistant'`,
		sessionID, sessionID, sessionID)
	if err != nil {
		return labels
	}
	defer rows.Close()
	for rows.Next() {
		var raw string
		if rows.Scan(&raw) != nil {
			continue
		}
		m, err := ai.UnmarshalMessage([]byte(raw))
		if err != nil {
			continue
		}
		for _, tc := range assistantToolCalls(m) {
			if tc.ID == "" || tc.Name == "" {
				continue
			}
			lbl := tc.Name
			var arg struct {
				Path    string `json:"path"`
				Symbol  string `json:"symbol"`
				Query   string `json:"query"`
				Command string `json:"command"`
			}
			if json.Unmarshal([]byte(tc.RawArguments()), &arg) == nil {
				switch {
				case arg.Path != "" && arg.Symbol != "":
					lbl += " " + arg.Path + "#" + arg.Symbol
				case arg.Path != "":
					lbl += " " + arg.Path
				case arg.Query != "":
					lbl += " " + clipPreview(arg.Query, 48)
				case arg.Command != "":
					lbl += " " + clipPreview(arg.Command, 48)
				}
			}
			labels[tc.ID] = lbl
		}
	}
	return labels
}

func formatRecallOrigin(role, callID string, callLabels map[string]string) string {
	if role == "toolResult" || role == "tool" {
		if lbl := callLabels[callID]; lbl != "" {
			return "[tool:" + lbl + "] "
		}
		return "[tool] "
	}
	if role != "" {
		return "[" + role + "] "
	}
	return ""
}

func (r *Runtime) contextQuery(ctx context.Context, s step, action, q string) (string, error) {
	var out string
	err := r.tx(ctx, func(t *sql.Tx) error {
		switch action {
		case "status":
			entries, _, _, err := branchHistoryWithTail(t, s.Session, 0, 600, true, r.compactTailBudget())
			if err != nil {
				return err
			}
			var turns int
			if err := t.QueryRow("SELECT count(*) FROM task WHERE run=? AND kind='model' AND state='done'", s.Run).Scan(&turns); err != nil {
				return err
			}
			out = fmt.Sprintf("estimated_history_tokens=%d compact_threshold=%d remaining_turns=%d (last turn has no tools)", estimateTokens(entries), r.compactThreshold(), max(0, r.maxTurns(s.isChild)-turns))
		case "recall":
			trimmed := strings.TrimSpace(q)
			callLabels := recallCallLabels(t, s.Session)
			if strings.HasPrefix(trimmed, "#") {
				if id, perr := strconv.ParseInt(strings.TrimPrefix(trimmed, "#"), 10, 64); perr == nil && id > 0 {
					var raw string
					qerr := t.QueryRow(`WITH RECURSIVE chain(id,parent_id) AS (
						SELECT id,parent_id FROM entry WHERE session=? AND id=(SELECT leaf_id FROM session WHERE id=?)
						UNION ALL SELECT e.id,e.parent_id FROM entry e JOIN chain c ON e.id=c.parent_id WHERE e.session=?)
						SELECT coalesce(l.body,e.body)
						FROM chain c JOIN entry e ON c.id=e.id LEFT JOIN large_output l ON l.entry=e.id
						WHERE e.id=? LIMIT 1`, s.Session, s.Session, s.Session, id).Scan(&raw)
					if qerr != nil && qerr != sql.ErrNoRows {
						return qerr
					}
					if qerr == nil {
						if m, err := ai.UnmarshalMessage([]byte(raw)); err == nil && ai.MessageText(m) != "" {
							callID := ""
							if tr, ok := ai.AsToolResult(m); ok {
								callID = tr.ToolCallID
							}
							txt := ai.MessageText(m)
							out = fmt.Sprintf("#%d %s%s", id, formatRecallOrigin(m.GetRole(), callID, callLabels), clipText(txt, 4000))
							return nil
						}
					}
					out = "no matches"
					return nil
				}
			}
			terms, terr := parseRecallTerms(q)
			if terr != nil {
				return terr
			}
			rows, e := t.Query(`WITH RECURSIVE chain(id,parent_id) AS (
 SELECT id,parent_id FROM entry WHERE session=? AND id=(SELECT leaf_id FROM session WHERE id=?)
 UNION ALL SELECT e.id,e.parent_id FROM entry e JOIN chain c ON e.id=c.parent_id WHERE e.session=?)
 SELECT e.id, coalesce(l.body,e.body)
 FROM chain c JOIN entry e ON c.id=e.id LEFT JOIN large_output l ON l.entry=e.id
 ORDER BY e.id DESC`, s.Session, s.Session, s.Session)
			if e != nil {
				return e
			}
			type recallHit struct {
				id     int
				role   string
				callID string
				txt    string
			}
			var hits []recallHit
			for rows.Next() {
				var h recallHit
				var raw string
				if err := rows.Scan(&h.id, &raw); err != nil {
					rows.Close()
					return err
				}
				m, err := ai.UnmarshalMessage([]byte(raw))
				if err != nil {
					continue
				}
				h.txt = ai.MessageText(m)
				if h.txt == "" {
					continue
				}
				h.role = m.GetRole()
				if tr, ok := ai.AsToolResult(m); ok {
					h.callID = tr.ToolCallID
				}
				lowerTxt := strings.ToLower(h.txt)
				all := true
				for _, term := range terms {
					if !strings.Contains(lowerTxt, term) {
						all = false
						break
					}
				}
				if all {
					hits = append(hits, h)
				}
			}
			rows.Close()
			if rows.Err() != nil {
				return rows.Err()
			}
			if len(hits) > 8 {
				hits = hits[:8]
			}
			for _, h := range hits {
				out += fmt.Sprintf("#%d %s%s\n", h.id, formatRecallOrigin(h.role, h.callID, callLabels), recallSnippet(h.txt, terms))
			}
			if out == "" {
				out = "no matches"
			}
			return nil
		case "compact", "pin":
			if action == "pin" && (strings.TrimSpace(q) == "" || len(q) > 1024) {
				return errors.New("pin requires query text up to 1024 bytes")
			}
			out = "Note pinned for this session."
			if action == "compact" {
				q = ""
				out = "Compaction requested at the next model boundary."
			}
			_, e := t.Exec("INSERT OR IGNORE INTO event(session,run,task,kind,data) SELECT ?,?,?,?,? WHERE NOT EXISTS (SELECT 1 FROM event WHERE task=? AND kind=?)", s.Session, s.Run, s.ID, "context."+action, q, s.ID, "context."+action)
			return e
		case "handoff":
			st, epoch, e := projectBranchFacts(t, s.Session, s.leafID)
			if e != nil {
				return e
			}
			out = formatCompactionState(st, epoch, s.leafID)
		default:
			return errors.New("unknown context action")
		}
		return nil
	})
	return out, err
}

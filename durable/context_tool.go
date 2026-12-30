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
		WHERE json_extract(coalesce(l.body,e.body),'$.role')='assistant' AND coalesce(l.body,e.body) LIKE '%"tool_calls":%'`,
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
		var m ai.Message
		if json.Unmarshal([]byte(raw), &m) != nil {
			continue
		}
		for _, tc := range m.Calls {
			if tc.ID == "" || tc.Function.Name == "" {
				continue
			}
			lbl := tc.Function.Name
			var arg struct {
				Path    string `json:"path"`
				Symbol  string `json:"symbol"`
				Query   string `json:"query"`
				Command string `json:"command"`
			}
			if json.Unmarshal([]byte(tc.Function.Arguments), &arg) == nil {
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
	if role == "tool" {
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
					var role, callID, txt string
					qerr := t.QueryRow(`WITH RECURSIVE chain(id,parent_id) AS (
						SELECT id,parent_id FROM entry WHERE session=? AND id=(SELECT leaf_id FROM session WHERE id=?)
						UNION ALL SELECT e.id,e.parent_id FROM entry e JOIN chain c ON e.id=c.parent_id WHERE e.session=?)
						SELECT coalesce(json_extract(coalesce(l.body,e.body),'$.role'),''),
						       coalesce(json_extract(coalesce(l.body,e.body),'$.tool_call_id'),''),
						       coalesce(json_extract(coalesce(l.body,e.body),'$.content'),'')
						FROM chain c JOIN entry e ON c.id=e.id LEFT JOIN large_output l ON l.entry=e.id
						WHERE e.id=? LIMIT 1`, s.Session, s.Session, s.Session, id).Scan(&role, &callID, &txt)
					if qerr == sql.ErrNoRows || txt == "" {
						out = "no matches"
						return nil
					}
					if qerr != nil {
						return qerr
					}
					out = fmt.Sprintf("#%d %s%s", id, formatRecallOrigin(role, callID, callLabels), clipText(txt, 4000))
					return nil
				}
			}
			terms, terr := parseRecallTerms(q)
			if terr != nil {
				return terr
			}
			clauses := make([]string, len(terms))
			args := []any{s.Session, s.Session, s.Session}
			for i, term := range terms {
				clauses[i] = "instr(lower(txt),lower(?))>0"
				args = append(args, term)
			}
			// Search content only, never tool arguments, reasoning or image payloads.
			rows, e := t.Query(`WITH RECURSIVE chain(id,parent_id) AS (
 SELECT id,parent_id FROM entry WHERE session=? AND id=(SELECT leaf_id FROM session WHERE id=?)
 UNION ALL SELECT e.id,e.parent_id FROM entry e JOIN chain c ON e.id=c.parent_id WHERE e.session=?)
 SELECT e.id,
        coalesce(json_extract(coalesce(l.body,e.body),'$.role'),''),
        coalesce(json_extract(coalesce(l.body,e.body),'$.tool_call_id'),''),
        json_extract(coalesce(l.body,e.body),'$.content') AS txt
 FROM chain c JOIN entry e ON c.id=e.id LEFT JOIN large_output l ON l.entry=e.id
 WHERE `+strings.Join(clauses, " AND ")+` ORDER BY e.id DESC LIMIT 40`, args...)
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
				if err := rows.Scan(&h.id, &h.role, &h.callID, &h.txt); err != nil {
					rows.Close()
					return err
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

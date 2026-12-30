package durable

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	htmltemplate "html/template"
	"strconv"
	"strings"
	"time"

	"github.com/QinYangWang/brus/ai"
)

type SessionActionRequest struct {
	Action  string `json:"action"`
	Title   string `json:"title,omitempty"`
	Text    string `json:"text,omitempty"`
	EntryID int64  `json:"entryId,omitempty"`
}

type SessionActionResult struct {
	ID      string               `json:"id"`
	Text    string               `json:"text,omitempty"`
	Entries []SessionActionEntry `json:"entries,omitempty"`
}

type SessionActionEntry struct {
	ID       int64  `json:"id"`
	ParentID int64  `json:"parentId,omitempty"`
	Role     string `json:"role"`
	Text     string `json:"text"`
}

const maxSessionImportBytes = 32 << 20

func (r *Runtime) SessionAction(ctx context.Context, id string, req SessionActionRequest) (SessionActionResult, error) {
	if strings.TrimSpace(id) == "" {
		return SessionActionResult{}, errors.New("session id required")
	}
	switch strings.ToLower(strings.TrimSpace(req.Action)) {
	case "tree":
		entries, err := r.sessionActionTree(ctx, id)
		return SessionActionResult{ID: id, Entries: entries}, err
	case "fork":
		if req.EntryID <= 0 {
			return SessionActionResult{}, errors.New("entryId required for fork")
		}
		newID, text, err := r.forkOrCloneSession(ctx, id, req.Title, req.EntryID, false)
		return SessionActionResult{ID: newID, Text: text}, err
	case "clone":
		newID, _, err := r.forkOrCloneSession(ctx, id, req.Title, 0, true)
		return SessionActionResult{ID: newID}, err
	case "compact":
		text, err := r.compactSession(ctx, id, req.Text)
		return SessionActionResult{ID: id, Text: text}, err
	case "import":
		newID, title, err := r.importSessionJSONL(ctx, id, req.Text, req.Title)
		return SessionActionResult{ID: newID, Text: title}, err
	case "export":
		text, err := r.exportSessionJSONL(ctx, id)
		return SessionActionResult{ID: id, Text: text}, err
	case "html":
		text, err := r.exportSessionHTML(ctx, id)
		return SessionActionResult{ID: id, Text: text}, err
	default:
		return SessionActionResult{}, fmt.Errorf("unknown session action %q", req.Action)
	}
}

func loadSessionRow(t *sql.Tx, id string) (Session, error) {
	var s Session
	err := t.QueryRow(sessions+" WHERE s.id=?", id).Scan(
		&s.ID, &s.Workspace, &s.Title, &s.Model, &s.Run, &s.Status,
		&s.Parent, &s.Effort, &s.Mode,
	)
	return s, err
}

func safeSessionActionMode(mode string) string {
	switch mode {
	case "read", "ask":
		return mode
	default:
		return "ask"
	}
}

func (r *Runtime) sessionActionTree(ctx context.Context, id string) ([]SessionActionEntry, error) {
	out := make([]SessionActionEntry, 0)
	err := r.tx(ctx, func(t *sql.Tx) error {
		var exists int
		if err := t.QueryRow("SELECT 1 FROM session WHERE id=?", id).Scan(&exists); err != nil {
			return err
		}
		rows, err := t.Query(`SELECT e.id, coalesce(e.parent_id,0), coalesce(e.kind,'message'), coalesce(l.body,e.body)
			FROM entry e LEFT JOIN large_output l ON l.entry=e.id
			WHERE e.session=? ORDER BY e.id`, id)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item SessionActionEntry
			var kind, raw string
			if err := rows.Scan(&item.ID, &item.ParentID, &kind, &raw); err != nil {
				return err
			}
			var msg ai.Message
			if err := json.Unmarshal([]byte(raw), &msg); err != nil {
				return err
			}
			item.Role = msg.Role
			if kind != "" && kind != "message" {
				item.Role = kind
			}
			if item.Role == "" {
				item.Role = kind
			}
			item.Text = msg.Content
			out = append(out, item)
		}
		return rows.Err()
	})
	return out, err
}

func loadBranchChainTx(t *sql.Tx, sessionID string, leaf sql.NullInt64) ([]Entry, error) {
	if !leaf.Valid {
		return nil, nil
	}
	rows, err := t.Query(`WITH RECURSIVE chain(id, parent_id, kind, depth) AS (
			SELECT id, parent_id, kind, 0 FROM entry WHERE id=? AND session=?
			UNION ALL
			SELECT e.id, e.parent_id, e.kind, c.depth+1 FROM entry e JOIN chain c ON e.id=c.parent_id
			WHERE e.session=? AND c.depth < 10000
		)
		SELECT e.id, coalesce(l.body,e.body), e.tokens, e.stop, r.id, r.status, r.created, coalesce(r.finished,0),
			coalesce(e.parent_id,0), coalesce(e.kind,'message')
		FROM chain c JOIN entry e ON e.id=c.id JOIN run r ON r.id=e.run LEFT JOIN large_output l ON l.entry=e.id
		ORDER BY c.depth DESC`, leaf.Int64, sessionID, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Entry
	for rows.Next() {
		var v Entry
		var raw string
		if err := rows.Scan(&v.ID, &raw, &v.Tokens, &v.Stop, &v.RunID, &v.Status, &v.Created, &v.Finished, &v.ParentID, &v.Kind); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(raw), &v.Message); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func currentSessionLeafTx(t *sql.Tx, sessionID string) (sql.NullInt64, error) {
	var leaf sql.NullInt64
	if err := t.QueryRow("SELECT leaf_id FROM session WHERE id=?", sessionID).Scan(&leaf); err != nil {
		return leaf, err
	}
	if !leaf.Valid {
		_ = t.QueryRow("SELECT max(id) FROM entry WHERE session=?", sessionID).Scan(&leaf)
	}
	return leaf, nil
}

func copyChainToSessionTx(t *sql.Tx, sourceID, newID, runID, title string, src Session, chain []Entry, leaf sql.NullInt64) error {
	mode := safeSessionActionMode(src.Mode)
	profileParent := ""
	if newID != "" {
		profileParent = sourceID
	}
	if err := createSession(t, newID, Session{
		Workspace: src.Workspace,
		Title:     title,
		Model:     src.Model,
		Parent:    profileParent,
		Effort:    src.Effort,
		Mode:      mode,
	}); err != nil {
		return err
	}
	if _, err := t.Exec("INSERT INTO run(id,session,key,prompt,status,finished) VALUES(?,?,?,?,'completed',unixepoch())",
		runID, newID, "session-action-"+runID, ""); err != nil {
		return err
	}
	idMap := make(map[int64]int64, len(chain))
	var prevID sql.NullInt64
	prevHash := ""
	for _, entry := range chain {
		rawBody, err := json.Marshal(entry.Message)
		if err != nil {
			return err
		}
		kind := entry.Kind
		if kind == "" {
			kind = "message"
		}
		hash := computePrefixHash(prevHash, kind, string(rawBody))
		res, err := t.Exec(`INSERT INTO entry(session,run,body,tokens,stop,parent_id,kind,prefix_hash)
			VALUES(?,?,?,?,?,?,?,?)`,
			newID, runID, string(rawBody), entry.Tokens, entry.Stop, prevID, kind, hash)
		if err != nil {
			return err
		}
		newEntryID, err := res.LastInsertId()
		if err != nil {
			return err
		}
		idMap[entry.ID] = newEntryID
		prevID = sql.NullInt64{Int64: newEntryID, Valid: true}
		prevHash = hash
	}
	for _, entry := range chain {
		if entry.Kind != "compaction" {
			continue
		}
		newEntryID := idMap[entry.ID]
		var goal, factsJ, doneJ, activeJ, todoJ, deadJ, summaryMD, readJ, modJ string
		var oldKeptID int64
		var tokensBefore int
		if err := t.QueryRow(`SELECT goal, coalesce(facts_json,'[]'), done_json, active_json, todo_json, dead_ends_json,
			coalesce(first_kept_entry_id,0), coalesce(tokens_before,0), coalesce(summary_md,''), coalesce(read_files_json,'[]'), coalesce(modified_files_json,'[]')
			FROM branch_state WHERE entry_id=?`, entry.ID).
			Scan(&goal, &factsJ, &doneJ, &activeJ, &todoJ, &deadJ, &oldKeptID, &tokensBefore, &summaryMD, &readJ, &modJ); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			return err
		}
		newKeptID := int64(0)
		if oldKeptID > 0 {
			newKeptID = idMap[oldKeptID]
			if newKeptID == 0 {
				newKeptID = newEntryID
			}
		}
		if _, err := t.Exec(`INSERT INTO branch_state(
			entry_id, session, goal, facts_json, done_json, active_json, todo_json, dead_ends_json,
			first_kept_entry_id, tokens_before, summary_md, read_files_json, modified_files_json)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			newEntryID, newID, goal, factsJ, doneJ, activeJ, todoJ, deadJ, newKeptID, tokensBefore, summaryMD, readJ, modJ); err != nil {
			return err
		}
	}
	if leaf.Valid && len(chain) > 0 {
		leafID := prevID.Int64
		if mapped := idMap[leaf.Int64]; mapped != 0 {
			leafID = mapped
		}
		if _, err := t.Exec("UPDATE session SET leaf_id=? WHERE id=?", leafID, newID); err != nil {
			return err
		}
	}
	return (job{Session: newID}).event(t, "session.forked", sourceID)
}

func (r *Runtime) forkOrCloneSession(ctx context.Context, id, title string, entryID int64, clone bool) (string, string, error) {
	newID := rand.Text()
	runID := rand.Text()
	var selectedText string
	err := r.tx(ctx, func(t *sql.Tx) error {
		src, err := loadSessionRow(t, id)
		if err != nil {
			return err
		}
		if title == "" {
			title = src.Title
		}
		var targetLeaf sql.NullInt64
		if clone {
			targetLeaf, err = currentSessionLeafTx(t, id)
			if err != nil {
				return err
			}
		} else {
			var parent sql.NullInt64
			var kind, raw string
			err = t.QueryRow(`SELECT coalesce(e.parent_id,0), coalesce(e.kind,'message'), coalesce(l.body,e.body)
				FROM entry e LEFT JOIN large_output l ON l.entry=e.id WHERE e.id=? AND e.session=?`, entryID, id).
				Scan(&parent, &kind, &raw)
			if err != nil {
				return err
			}
			var msg ai.Message
			if err := json.Unmarshal([]byte(raw), &msg); err != nil {
				return err
			}
			if kind != "message" || msg.Role != "user" {
				return errors.New("fork entry must be a user message")
			}
			targetLeaf = parent
			selectedText = msg.Content
		}
		chain, err := loadBranchChainTx(t, id, targetLeaf)
		if err != nil {
			return err
		}
		return copyChainToSessionTx(t, id, newID, runID, title, src, chain, targetLeaf)
	})
	if err != nil {
		return "", "", err
	}
	return newID, selectedText, nil
}

type piExportHeader struct {
	Type      string `json:"type"`
	Version   int    `json:"version"`
	ID        string `json:"id"`
	Timestamp string `json:"timestamp"`
	CWD       string `json:"cwd"`
}

type piExportBase struct {
	Type      string `json:"type"`
	ID        string `json:"id"`
	ParentID  any    `json:"parentId"`
	Timestamp string `json:"timestamp"`
}

func piMessageFromBrus(msg ai.Message, model, stop string, toolNames map[string]string) (map[string]any, map[string]string) {
	timestamp := time.Now().UnixMilli()
	switch msg.Role {
	case "assistant":
		content := make([]map[string]any, 0, len(msg.Calls)+2)
		if msg.Reasoning != "" {
			content = append(content, map[string]any{"type": "thinking", "thinking": msg.Reasoning})
		}
		if msg.Content != "" {
			content = append(content, map[string]any{"type": "text", "text": msg.Content})
		}
		for _, call := range msg.Calls {
			var args any
			if json.Unmarshal([]byte(call.Function.Arguments), &args) != nil || args == nil {
				args = map[string]any{"raw": call.Function.Arguments}
			}
			content = append(content, map[string]any{
				"type": "toolCall", "id": call.ID, "name": call.Function.Name, "arguments": args,
			})
			if toolNames != nil {
				toolNames[call.ID] = call.Function.Name
			}
		}
		stopReason := msgStopReason(msg, stop)
		return map[string]any{
			"role":       "assistant",
			"content":    content,
			"api":        "openai-completions",
			"provider":   "brus",
			"model":      model,
			"timestamp":  timestamp,
			"stopReason": stopReason,
			"usage": map[string]any{
				"input": 0, "output": 0, "cacheRead": 0, "cacheWrite": 0, "totalTokens": 0,
				"cost": map[string]any{"input": 0, "output": 0, "cacheRead": 0, "cacheWrite": 0, "total": 0},
			},
		}, toolNames
	case "tool":
		toolName := ""
		if toolNames != nil {
			toolName = toolNames[msg.CallID]
		}
		isError := strings.HasPrefix(strings.ToLower(strings.TrimSpace(msg.Content)), "error")
		return map[string]any{
			"role":       "toolResult",
			"toolCallId": msg.CallID,
			"toolName":   toolName,
			"content":    []map[string]any{{"type": "text", "text": msg.Content}},
			"isError":    isError,
			"timestamp":  timestamp,
		}, toolNames
	default:
		var content any = msg.Content
		if len(msg.Images) > 0 {
			blocks := make([]map[string]any, 0, len(msg.Images)+1)
			if msg.Content != "" {
				blocks = append(blocks, map[string]any{"type": "text", "text": msg.Content})
			}
			for _, img := range msg.Images {
				mimeType := img.MediaType
				if mimeType == "" {
					mimeType = "image/png"
				}
				blocks = append(blocks, map[string]any{"type": "image", "data": img.Base64, "mimeType": mimeType})
			}
			content = blocks
		}
		return map[string]any{
			"role":      "user",
			"content":   content,
			"timestamp": timestamp,
		}, toolNames
	}
}

func msgStopReason(msg ai.Message, stop string) string {
	if len(msg.Calls) > 0 {
		return "toolUse"
	}
	if stop == "length" {
		return "length"
	}
	return "stop"
}

func (r *Runtime) exportSessionJSONL(ctx context.Context, id string) (string, error) {
	var b strings.Builder
	err := r.tx(ctx, func(t *sql.Tx) error {
		src, err := loadSessionRow(t, id)
		if err != nil {
			return err
		}
		leaf, err := currentSessionLeafTx(t, id)
		if err != nil {
			return err
		}
		chain, err := loadBranchChainTx(t, id, leaf)
		if err != nil {
			return err
		}
		now := time.Now().UTC().Format(time.RFC3339Nano)
		header, err := json.Marshal(piExportHeader{
			Type: "session", Version: 3, ID: src.ID, Timestamp: now, CWD: r.workspaceRoot(src.Workspace),
		})
		if err != nil {
			return err
		}
		b.Write(header)
		b.WriteByte('\n')
		piIDs := make(map[int64]string, len(chain))
		for _, entry := range chain {
			piIDs[entry.ID] = strconv.FormatInt(entry.ID, 36)
		}
		toolNames := make(map[string]string)
		for i, entry := range chain {
			var parent any
			if i > 0 {
				parent = piIDs[chain[i-1].ID]
			} else if entry.ParentID != 0 {
				if mapped := piIDs[entry.ParentID]; mapped != "" {
					parent = mapped
				}
			}
			tsUnix := entry.Created
			if tsUnix <= 0 {
				tsUnix = time.Now().Unix()
			}
			base := piExportBase{
				ID:        piIDs[entry.ID],
				ParentID:  parent,
				Timestamp: time.Unix(tsUnix, 0).UTC().Format(time.RFC3339Nano),
			}
			var line any
			switch entry.Kind {
			case "compaction":
				summary := unwrapCompactionSummary(entry.Message.Content)
				var firstKept int64
				var tokensBefore int
				if qerr := t.QueryRow(`SELECT coalesce(summary_md,''), coalesce(first_kept_entry_id,0), coalesce(tokens_before,0)
					FROM branch_state WHERE entry_id=?`, entry.ID).Scan(&summary, &firstKept, &tokensBefore); qerr == nil && summary == "" {
					summary = unwrapCompactionSummary(entry.Message.Content)
				}
				firstKeptID := base.ID
				if mapped := piIDs[firstKept]; mapped != "" {
					firstKeptID = mapped
				}
				base.Type = "compaction"
				line = struct {
					piExportBase
					Summary          string `json:"summary"`
					FirstKeptEntryID string `json:"firstKeptEntryId"`
					TokensBefore     int    `json:"tokensBefore"`
				}{base, summary, firstKeptID, tokensBefore}
			case "branch_summary":
				base.Type = "branch_summary"
				line = struct {
					piExportBase
					FromID  string `json:"fromId"`
					Summary string `json:"summary"`
				}{base, "", entry.Message.Content}
			default:
				base.Type = "message"
				msgMap, nextNames := piMessageFromBrus(entry.Message, src.Model, entry.Stop, toolNames)
				toolNames = nextNames
				rawMsg, err := json.Marshal(msgMap)
				if err != nil {
					return err
				}
				// Replace the generated timestamp with the entry timestamp for stable round-trips.
				var stamped map[string]any
				if json.Unmarshal(rawMsg, &stamped) == nil {
					stamped["timestamp"] = time.Unix(tsUnix, 0).UnixMilli()
					rawMsg, _ = json.Marshal(stamped)
				}
				line = struct {
					piExportBase
					Message json.RawMessage `json:"message"`
				}{base, rawMsg}
			}
			encoded, err := json.Marshal(line)
			if err != nil {
				return err
			}
			b.Write(encoded)
			b.WriteByte('\n')
		}
		return nil
	})
	return b.String(), err
}

var sessionHTMLTemplate = htmltemplate.Must(htmltemplate.New("session").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; base-uri 'none'; form-action 'none'; style-src 'unsafe-inline'">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}}</title>
<style>body{font-family:system-ui,sans-serif;max-width:920px;margin:2rem auto;padding:0 1rem;color:#1f2937;background:#fff}header{margin-bottom:1.5rem}.entry{border:1px solid #e5e7eb;border-radius:8px;padding:1rem;margin:.75rem 0}.role{font-size:.8rem;font-weight:600;text-transform:uppercase;color:#6b7280;margin-bottom:.5rem}.text{white-space:pre-wrap;overflow-wrap:anywhere;line-height:1.5}</style>
</head><body><header><h1>{{.Title}}</h1></header><main>
{{range .Entries}}<article class="entry"><div class="role">{{.Role}}</div><div class="text">{{.Text}}</div></article>
{{end}}</main></body></html>`))

func (r *Runtime) exportSessionHTML(ctx context.Context, id string) (string, error) {
	data := struct {
		Title   string
		Entries []SessionActionEntry
	}{Entries: make([]SessionActionEntry, 0)}
	err := r.tx(ctx, func(t *sql.Tx) error {
		src, err := loadSessionRow(t, id)
		if err != nil {
			return err
		}
		data.Title = src.Title
		if data.Title == "" {
			data.Title = src.ID
		}
		leaf, err := currentSessionLeafTx(t, id)
		if err != nil {
			return err
		}
		chain, err := loadBranchChainTx(t, id, leaf)
		if err != nil {
			return err
		}
		for _, entry := range chain {
			role := entry.Message.Role
			if entry.Kind != "" && entry.Kind != "message" {
				role = entry.Kind
			}
			text := entry.Message.Content
			if text == "" && len(entry.Message.Calls) > 0 {
				parts := make([]string, 0, len(entry.Message.Calls))
				for _, call := range entry.Message.Calls {
					parts = append(parts, call.Function.Name+"("+call.Function.Arguments+")")
				}
				text = strings.Join(parts, "\n")
			}
			data.Entries = append(data.Entries, SessionActionEntry{ID: entry.ID, ParentID: entry.ParentID, Role: role, Text: text})
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	var b strings.Builder
	if err := sessionHTMLTemplate.Execute(&b, data); err != nil {
		return "", err
	}
	return b.String(), nil
}

type piImportID string

func (v *piImportID) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		*v = ""
		return nil
	}
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		*v = piImportID(s)
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(data, &n); err != nil {
		return errors.New("entry id must be a string or number")
	}
	*v = piImportID(n.String())
	return nil
}

type piImportNode struct {
	Type             string          `json:"type"`
	ID               piImportID      `json:"id"`
	ParentID         piImportID      `json:"parentId"`
	Timestamp        string          `json:"timestamp"`
	Message          json.RawMessage `json:"message"`
	Summary          string          `json:"summary"`
	FirstKeptEntryID piImportID      `json:"firstKeptEntryId"`
	TokensBefore     int             `json:"tokensBefore"`
	FirstKeptIndex   *int            `json:"firstKeptEntryIndex"`
	Name             string          `json:"name"`
	Content          json.RawMessage `json:"content"`
	CustomType       string          `json:"customType"`
	Command          string          `json:"command"`
	Output           string          `json:"output"`
}

type piImportMessage struct {
	Role       string          `json:"role"`
	Content    json.RawMessage `json:"content"`
	Summary    string          `json:"summary"`
	ToolCallID string          `json:"toolCallId"`
	CallID     string          `json:"tool_call_id"`
	ToolCalls  []ai.Call       `json:"tool_calls"`
	Reasoning  string          `json:"reasoning"`
	Command    string          `json:"command"`
	Output     string          `json:"output"`
}

func parsePiContent(raw json.RawMessage) (text, reasoning string, images []ai.Image, calls []ai.Call, err error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return "", "", nil, nil, nil
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s, "", nil, nil, nil
	}
	var blocks []json.RawMessage
	if err := json.Unmarshal(raw, &blocks); err != nil {
		return "", "", nil, nil, errors.New("message content must be a string or array")
	}
	var textParts, thinkingParts []string
	for _, blockRaw := range blocks {
		var block struct {
			Type      string          `json:"type"`
			Text      string          `json:"text"`
			Thinking  string          `json:"thinking"`
			Data      string          `json:"data"`
			MimeType  string          `json:"mimeType"`
			ID        string          `json:"id"`
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(blockRaw, &block); err != nil {
			return "", "", nil, nil, err
		}
		switch block.Type {
		case "text", "":
			textParts = append(textParts, block.Text)
		case "thinking":
			thinkingParts = append(thinkingParts, block.Thinking)
		case "image":
			mimeType := block.MimeType
			if mimeType == "" {
				mimeType = "image/png"
			}
			data := block.Data
			if idx := strings.Index(data, ","); strings.HasPrefix(data, "data:") && idx >= 0 {
				data = data[idx+1:]
			}
			images = append(images, ai.Image{MediaType: mimeType, Base64: data})
		case "toolCall", "tool_call":
			args := strings.TrimSpace(string(block.Arguments))
			if args == "" || args == "null" {
				args = "{}"
			} else {
				var argStr string
				if json.Unmarshal(block.Arguments, &argStr) == nil {
					args = argStr
				}
			}
			calls = append(calls, ai.Call{
				ID: block.ID, Type: "function",
				Function: ai.Function{Name: block.Name, Arguments: args},
			})
		}
	}
	return strings.Join(textParts, "\n"), strings.Join(thinkingParts, "\n"), images, calls, nil
}

func convertPiMessage(raw json.RawMessage) (ai.Message, string, error) {
	var m piImportMessage
	if len(raw) == 0 || json.Unmarshal(raw, &m) != nil {
		return ai.Message{}, "", errors.New("invalid Pi message entry")
	}
	text, reasoning, images, calls, err := parsePiContent(m.Content)
	if err != nil {
		return ai.Message{}, "", err
	}
	if reasoning == "" {
		reasoning = m.Reasoning
	}
	calls = append(calls, m.ToolCalls...)
	switch m.Role {
	case "user":
		return ai.Message{Role: "user", Content: text, Images: images}, "message", nil
	case "assistant":
		return ai.Message{Role: "assistant", Content: text, Reasoning: reasoning, Images: images, Calls: calls}, "message", nil
	case "toolResult", "tool":
		callID := m.ToolCallID
		if callID == "" {
			callID = m.CallID
		}
		return ai.Message{Role: "tool", Content: text, CallID: callID}, "message", nil
	case "compactionSummary":
		summary := m.Summary
		if summary == "" {
			summary = text
		}
		return ai.Message{Role: "user", Content: wrapCompactionSummary(summary)}, "compaction", nil
	case "branchSummary":
		summary := m.Summary
		if summary == "" {
			summary = text
		}
		return ai.Message{Role: "user", Content: summary}, "branch_summary", nil
	case "custom", "hookMessage":
		return ai.Message{Role: "user", Content: text}, "message", nil
	case "system":
		return ai.Message{Role: "user", Content: text}, "message", nil
	case "bashExecution":
		return ai.Message{Role: "user", Content: "Ran `" + m.Command + "`\n\n" + m.Output}, "message", nil
	default:
		return ai.Message{}, "", fmt.Errorf("unsupported Pi message role %q", m.Role)
	}
}

type importedCompactionMeta struct {
	rawID      string
	newEntryID int64
	summary    string
	rawKeptID  string
	tokens     int
}

func (r *Runtime) importSessionJSONL(ctx context.Context, targetID, text, title string) (string, string, error) {
	if strings.TrimSpace(text) == "" {
		return "", "", errors.New("import JSONL is empty")
	}
	if len(text) > maxSessionImportBytes {
		return "", "", errors.New("import JSONL is too large")
	}
	lines := strings.Split(text, "\n")
	var headerLine string
	headerVersion := 1
	var nodes []piImportNode
	byID := make(map[string]int)
	rawParent := make(map[string]string)
	importedTitle := ""
	headerCreated := time.Now().Unix()
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if headerLine == "" {
			headerLine = trimmed
			var hdr struct {
				Type      string `json:"type"`
				Version   int    `json:"version"`
				ID        string `json:"id"`
				Timestamp string `json:"timestamp"`
			}
			if err := json.Unmarshal([]byte(trimmed), &hdr); err != nil || hdr.Type != "session" {
				return "", "", errors.New("import JSONL requires a Pi session header")
			}
			if hdr.Version < 0 || hdr.Version > 3 {
				return "", "", fmt.Errorf("unsupported Pi session version %d", hdr.Version)
			}
			if hdr.Version > 0 {
				headerVersion = hdr.Version
			}
			if ts, err := time.Parse(time.RFC3339Nano, hdr.Timestamp); err == nil {
				headerCreated = ts.Unix()
			} else if ts, err := time.Parse(time.RFC3339, hdr.Timestamp); err == nil {
				headerCreated = ts.Unix()
			}
			continue
		}
		var node piImportNode
		if err := json.Unmarshal([]byte(trimmed), &node); err != nil {
			return "", "", fmt.Errorf("invalid JSONL entry: %w", err)
		}
		if node.Type == "" {
			return "", "", errors.New("JSONL entry missing type")
		}
		if node.Type == "session" {
			return "", "", errors.New("duplicate session header")
		}
		if headerVersion < 2 {
			prevParent := ""
			if len(nodes) > 0 {
				prevParent = string(nodes[len(nodes)-1].ID)
			}
			node.ID = piImportID(fmt.Sprintf("v1-entry-%d", len(nodes)+1))
			node.ParentID = piImportID(prevParent)
		}
		rawID := string(node.ID)
		if rawID == "" {
			return "", "", errors.New("JSONL entry missing id")
		}
		if _, exists := byID[rawID]; exists {
			return "", "", fmt.Errorf("duplicate JSONL entry id %q", rawID)
		}
		byID[rawID] = len(nodes)
		parentRaw := string(node.ParentID)
		rawParent[rawID] = parentRaw
		nodes = append(nodes, node)
		if node.Type == "session_info" && strings.TrimSpace(node.Name) != "" {
			importedTitle = strings.TrimSpace(node.Name)
		}
	}
	if headerLine == "" {
		return "", "", errors.New("import JSONL requires a Pi session header")
	}
	if headerVersion < 2 {
		for i := range nodes {
			if nodes[i].Type == "compaction" && nodes[i].FirstKeptIndex != nil {
				target := *nodes[i].FirstKeptIndex
				if target > 0 && target <= len(nodes) {
					nodes[i].FirstKeptEntryID = nodes[target-1].ID
				}
			}
		}
	}
	for id, parent := range rawParent {
		if parent == "" {
			continue
		}
		if _, ok := byID[parent]; !ok {
			return "", "", fmt.Errorf("entry %q references missing parent %q", id, parent)
		}
	}

	retained := make(map[string]bool)
	converted := make(map[string]ai.Message)
	kinds := make(map[string]string)
	for _, node := range nodes {
		rawID := string(node.ID)
		switch node.Type {
		case "message":
			msg, kind, err := convertPiMessage(node.Message)
			if err != nil {
				return "", "", fmt.Errorf("entry %s: %w", rawID, err)
			}
			retained[rawID] = true
			converted[rawID] = msg
			kinds[rawID] = kind
		case "compaction":
			msg := ai.Message{Role: "user", Content: wrapCompactionSummary(node.Summary)}
			retained[rawID] = true
			converted[rawID] = msg
			kinds[rawID] = "compaction"
		case "branch_summary":
			msg := ai.Message{Role: "user", Content: node.Summary}
			retained[rawID] = true
			converted[rawID] = msg
			kinds[rawID] = "branch_summary"
		case "custom_message":
			text, _, _, _, err := parsePiContent(node.Content)
			if err != nil {
				return "", "", err
			}
			retained[rawID] = true
			converted[rawID] = ai.Message{Role: "user", Content: text}
			kinds[rawID] = "message"
		}
	}

	strictParentCache := make(map[string]string)
	var findStrictParent func(string, map[string]bool) (string, error)
	findStrictParent = func(rawID string, visiting map[string]bool) (string, error) {
		if cached, ok := strictParentCache[rawID]; ok {
			return cached, nil
		}
		if visiting[rawID] {
			return "", errors.New("cycle in imported parent chain")
		}
		visiting[rawID] = true
		defer delete(visiting, rawID)
		p := rawParent[rawID]
		for p != "" {
			if retained[p] {
				strictParentCache[rawID] = p
				return p, nil
			}
			if cached, ok := strictParentCache[p]; ok {
				strictParentCache[rawID] = cached
				return cached, nil
			}
			var err error
			p, err = findStrictParent(p, visiting)
			if err != nil {
				return "", err
			}
		}
		strictParentCache[rawID] = ""
		return "", nil
	}

	orderedRaw := make([]string, 0, len(retained))
	state := make(map[string]int)
	var visit func(string) error
	visit = func(rawID string) error {
		if state[rawID] == 2 {
			return nil
		}
		if state[rawID] == 1 {
			return errors.New("cycle in imported retained entries")
		}
		state[rawID] = 1
		parent, err := findStrictParent(rawID, map[string]bool{})
		if err != nil {
			return err
		}
		if parent != "" {
			if err := visit(parent); err != nil {
				return err
			}
		}
		state[rawID] = 2
		orderedRaw = append(orderedRaw, rawID)
		return nil
	}
	for _, node := range nodes {
		rawID := string(node.ID)
		if retained[rawID] {
			if err := visit(rawID); err != nil {
				return "", "", err
			}
		}
	}

	newID := rand.Text()
	runID := rand.Text()
	err := r.tx(ctx, func(t *sql.Tx) error {
		target, err := loadSessionRow(t, targetID)
		if err != nil {
			return err
		}
		if title = strings.TrimSpace(title); title == "" {
			title = importedTitle
		}
		if title == "" {
			title = target.Title
		}
		if title == "" {
			title = "Imported session"
		}
		if err := createSession(t, newID, Session{
			Workspace: target.Workspace,
			Title:     title,
			Model:     target.Model,
			Effort:    target.Effort,
			Mode:      safeSessionActionMode(target.Mode),
		}); err != nil {
			return err
		}
		if _, err := t.Exec(`INSERT INTO run(id,session,key,prompt,status,created,finished)
			VALUES(?,?,?,'','completed',?,?)`, runID, newID, "import-"+runID, headerCreated, time.Now().Unix()); err != nil {
			return err
		}

		dbIDs := make(map[string]int64, len(orderedRaw))
		hashes := make(map[string]string, len(orderedRaw))
		var compactionRows []importedCompactionMeta
		for _, rawID := range orderedRaw {
			parentRaw, err := findStrictParent(rawID, map[string]bool{})
			if err != nil {
				return err
			}
			var parentDB sql.NullInt64
			parentHash := ""
			if parentRaw != "" {
				parentDB = sql.NullInt64{Int64: dbIDs[parentRaw], Valid: true}
				parentHash = hashes[parentRaw]
			}
			msg := converted[rawID]
			kind := kinds[rawID]
			rawBody, err := json.Marshal(msg)
			if err != nil {
				return err
			}
			hash := computePrefixHash(parentHash, kind, string(rawBody))
			stop := ""
			if kind == "compaction" {
				stop = "compaction"
			}
			res, err := t.Exec(`INSERT INTO entry(session,run,body,tokens,stop,parent_id,kind,prefix_hash)
				VALUES(?,?,?,?,?,?,?,?)`,
				newID, runID, string(rawBody), entryEstTokens(Entry{Message: msg}), stop, parentDB, kind, hash)
			if err != nil {
				return err
			}
			newEntryID, err := res.LastInsertId()
			if err != nil {
				return err
			}
			dbIDs[rawID] = newEntryID
			hashes[rawID] = hash
			if kind == "compaction" {
				idx := byID[rawID]
				node := nodes[idx]
				summary := node.Summary
				if summary == "" {
					summary = unwrapCompactionSummary(msg.Content)
				}
				compactionRows = append(compactionRows, importedCompactionMeta{
					rawID: rawID, newEntryID: newEntryID, summary: summary,
					rawKeptID: string(node.FirstKeptEntryID), tokens: node.TokensBefore,
				})
			}
		}
		for _, row := range compactionRows {
			newKeptID := dbIDs[row.rawKeptID]
			if row.rawKeptID == row.rawID || newKeptID == 0 {
				newKeptID = row.newEntryID
			}
			if _, err := t.Exec(`INSERT INTO branch_state(
				entry_id, session, goal, facts_json, done_json, active_json, todo_json, dead_ends_json,
				first_kept_entry_id, tokens_before, summary_md)
				VALUES(?,?,'','[]','[]','[]','[]','[]',?,?,?)`,
				row.newEntryID, newID, newKeptID, row.tokens, row.summary); err != nil {
				return err
			}
		}
		if len(nodes) > 0 {
			lastRaw := string(nodes[len(nodes)-1].ID)
			leafRaw := lastRaw
			if !retained[leafRaw] {
				var perr error
				leafRaw, perr = findStrictParent(lastRaw, map[string]bool{})
				if perr != nil {
					return perr
				}
			}
			if leafID := dbIDs[leafRaw]; leafID != 0 {
				if _, err := t.Exec("UPDATE session SET leaf_id=? WHERE id=?", leafID, newID); err != nil {
					return err
				}
			}
		}
		return (job{Session: newID}).event(t, "session.imported", targetID)
	})
	if err != nil {
		return "", "", err
	}
	return newID, title, nil
}

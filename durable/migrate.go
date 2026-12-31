package durable

import (
	"database/sql"
	"encoding/json"
	"strings"

	"github.com/QinYangWang/brus/ai"
)

type v6Image struct {
	MediaType string `json:"MediaType"`
	Base64    string `json:"Base64"`
}

type v6Call struct {
	ID       string `json:"id"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type v6Message struct {
	Role               string    `json:"role"`
	Content            string    `json:"content"`
	Reasoning          string    `json:"reasoning"`
	ReasoningSignature string    `json:"reasoning_signature"`
	Images             []v6Image `json:"images"`
	Calls              []v6Call  `json:"tool_calls"`
	CallID             string    `json:"tool_call_id"`
}

func v6Images(images []v6Image) ([]ai.ContentBlock, []ai.ImageContent) {
	blocks := make([]ai.ContentBlock, 0, len(images))
	out := make([]ai.ImageContent, 0, len(images))
	for _, im := range images {
		ic := ai.ImageContent{Type: "image", MimeType: im.MediaType, Data: im.Base64}
		out = append(out, ic)
		blocks = append(blocks, ic)
	}
	return blocks, out
}

func convertV6Body(raw, stop string, toolNames map[string]string) (newBody string, role string, newStop string, err error) {
	var old v6Message
	if err = json.Unmarshal([]byte(raw), &old); err != nil || old.Role == "" {
		return raw, "", stop, err
	}
	switch old.Role {
	case "system":
		m := ai.SystemMessage{Role: "system", Content: old.Content}
		b, e := ai.MarshalMessage(m)
		return string(b), "system", stop, e
	case "user":
		_, imgs := v6Images(old.Images)
		m := ai.NewUserMessage(old.Content, imgs...)
		b, e := ai.MarshalMessage(m)
		return string(b), "user", stop, e
	case "assistant":
		blocks := make([]ai.ContentBlock, 0, len(old.Calls)+2)
		if old.Reasoning != "" {
			th := ai.ThinkingBlock(old.Reasoning)
			th.ThinkingSignature = old.ReasoningSignature
			blocks = append(blocks, th)
		}
		if old.Content != "" {
			blocks = append(blocks, ai.TextBlock(old.Content))
		}
		for _, c := range old.Calls {
			parsed := ai.ParseToolCallArguments(c.Function.Arguments)
			tc := ai.ToolCall{
				Type: "toolCall", ID: c.ID, Name: c.Function.Name,
				Arguments: parsed.Arguments, ArgumentsError: parsed.ArgumentsError,
			}
			if c.ID != "" && c.Function.Name != "" {
				toolNames[c.ID] = c.Function.Name
			}
			blocks = append(blocks, tc)
		}
		sr := ai.StopStop
		if len(old.Calls) > 0 || stop == "tool_calls" || stop == string(ai.StopToolUse) {
			sr = ai.StopToolUse
		} else if stop == "length" || stop == string(ai.StopLength) {
			sr = ai.StopLength
		} else if stop == string(ai.StopError) {
			sr = ai.StopError
		} else if stop == string(ai.StopAborted) {
			sr = ai.StopAborted
		}
		m := ai.AssistantMessage{Role: "assistant", Content: blocks, StopReason: sr}
		b, e := ai.MarshalMessage(m)
		return string(b), "assistant", string(sr), e
	case "tool", "toolResult":
		blocks, _ := v6Images(old.Images)
		if old.Content != "" {
			blocks = append([]ai.ContentBlock{ai.TextBlock(old.Content)}, blocks...)
		}
		name := toolNames[old.CallID]
		m := ai.ToolResultMessage{
			Role: "toolResult", ToolCallID: old.CallID, ToolName: name,
			Content: blocks, IsError: strings.HasPrefix(old.Content, "error:"),
		}
		b, e := ai.MarshalMessage(m)
		return string(b), "toolResult", "", e
	default:
		return raw, old.Role, stop, nil
	}
}

func convertV6ImagesJSON(raw string) (string, error) {
	if raw == "" || !strings.Contains(raw, `"Base64"`) {
		return raw, nil
	}
	var imgs []v6Image
	if err := json.Unmarshal([]byte(raw), &imgs); err != nil {
		return "", err
	}
	_, out := v6Images(imgs)
	b, err := json.Marshal(out)
	return string(b), err
}

func migrateV6ToV7(t *sql.Tx) error {
	toolNames := map[string]string{}
	taskRows, err := t.Query("SELECT id, input FROM task WHERE kind='tool' AND input != ''")
	if err != nil {
		return err
	}
	type taskRow struct{ id, input string }
	var tasks []taskRow
	for taskRows.Next() {
		var r taskRow
		if err = taskRows.Scan(&r.id, &r.input); err != nil {
			taskRows.Close()
			return err
		}
		var c v6Call
		if json.Unmarshal([]byte(r.input), &c) == nil {
			if c.ID != "" && c.Function.Name != "" {
				toolNames[c.ID] = c.Function.Name
			}
		}
		tasks = append(tasks, r)
	}
	if err = taskRows.Err(); err != nil {
		taskRows.Close()
		return err
	}
	taskRows.Close()
	for _, tr := range tasks {
		if !strings.Contains(tr.input, `"function"`) {
			continue
		}
		var c v6Call
		if err := json.Unmarshal([]byte(tr.input), &c); err != nil || c.Function.Name == "" {
			continue
		}
		parsed := ai.ParseToolCallArguments(c.Function.Arguments)
		tc := ai.ToolCall{
			Type: "toolCall", ID: c.ID, Name: c.Function.Name,
			Arguments: parsed.Arguments, ArgumentsError: parsed.ArgumentsError,
		}
		b, err := json.Marshal(tc)
		if err != nil {
			return err
		}
		if _, err = t.Exec("UPDATE task SET input=? WHERE id=?", string(b), tr.id); err != nil {
			return err
		}
	}

	for _, table := range []string{"steering", "inbox"} {
		rows, err := t.Query("SELECT rowid, images FROM " + table + " WHERE images LIKE '%\"Base64\"%'")
		if err != nil {
			return err
		}
		type imgRow struct {
			rowid int64
			raw   string
		}
		var imgs []imgRow
		for rows.Next() {
			var ir imgRow
			if err = rows.Scan(&ir.rowid, &ir.raw); err != nil {
				rows.Close()
				return err
			}
			imgs = append(imgs, ir)
		}
		rows.Close()
		for _, ir := range imgs {
			out, err := convertV6ImagesJSON(ir.raw)
			if err != nil {
				return err
			}
			if _, err = t.Exec("UPDATE "+table+" SET images=? WHERE rowid=?", out, ir.rowid); err != nil {
				return err
			}
		}
	}

	var lastID int64
	for {
		rows, err := t.Query(`SELECT e.id, e.parent_id, e.kind, e.stop, coalesce(l.body,e.body), l.entry IS NOT NULL
			FROM entry e LEFT JOIN large_output l ON l.entry=e.id
			WHERE e.id > ? ORDER BY e.id ASC LIMIT 200`, lastID)
		if err != nil {
			return err
		}
		type entryRow struct {
			id, parentID     sql.NullInt64
			kind, stop, body string
			large            bool
		}
		var batch []entryRow
		for rows.Next() {
			var er entryRow
			if err = rows.Scan(&er.id, &er.parentID, &er.kind, &er.stop, &er.body, &er.large); err != nil {
				rows.Close()
				return err
			}
			batch = append(batch, er)
		}
		if err = rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		if len(batch) == 0 {
			break
		}
		for _, er := range batch {
			lastID = er.id.Int64
			body, role, newStop, err := convertV6Body(er.body, er.stop, toolNames)
			if err != nil {
				return err
			}
			if body != er.body || newStop != er.stop || role != "" {
				parentHash := ""
				if er.parentID.Valid {
					_ = t.QueryRow("SELECT coalesce(prefix_hash,'') FROM entry WHERE id=?", er.parentID.Int64).Scan(&parentHash)
				}
				hash := computePrefixHash(parentHash, er.kind, body)
				if er.large {
					if _, err = t.Exec("UPDATE large_output SET body=? WHERE entry=?", body, er.id.Int64); err != nil {
						return err
					}
					if _, err = t.Exec("UPDATE entry SET body='{}', stop=?, prefix_hash=? WHERE id=?", newStop, hash, er.id.Int64); err != nil {
						return err
					}
				} else if _, err = t.Exec("UPDATE entry SET body=?, stop=?, prefix_hash=? WHERE id=?", body, newStop, hash, er.id.Int64); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// Upgrade queued calls before recovery. Completed transcript entries stay immutable.
func (r *Runtime) migratePendingToolNames(tx *sql.Tx) error {
	for old, name := range map[string]string{
		"read": "Read", "write": "Write", "edit": "Edit", "find": "Glob", "grep": "Grep",
		"bash": "Bash", "web_fetch": "WebFetch", "delegate": "Agent", "ask_user": "AskUserQuestion",
	} {
		if _, custom := r.tools[old]; custom || r.tools[name].Name != name {
			continue
		}
		if _, err := tx.Exec(`UPDATE task SET input=json_set(input,'$.name',?)
 WHERE kind='tool' AND state IN ('pending','preparing','running','awaiting','children','waiting','unknown')
 AND json_valid(input) AND json_extract(input,'$.name')=?`, name, old); err != nil {
			return err
		}
	}
	return nil
}

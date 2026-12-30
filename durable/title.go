package durable

import (
	"context"
	"database/sql"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/QinYangWang/brus/ai"
)

const autoTitleSystemPrompt = `Write a short, descriptive conversation title for the exchange below.
Match the user's language (6-14 Chinese characters or 4-10 English words).
Output ONLY the plain title on a single line with no quotes, markdown, or trailing punctuation.`

func (r *Runtime) maybeAutoTitle(sessionID, defaultModel string) {
	enabled, titleModel := r.autoTitleConfig()
	if !enabled || r.ctx.Err() != nil || sessionID == "" {
		return
	}
	var userText, assistantText string
	shouldRun := false
	err := r.tx(r.ctx, func(t *sql.Tx) error {
		var parent string
		if e := t.QueryRow("SELECT coalesce(p.parent,'') FROM session s LEFT JOIN profile p ON p.session=s.id WHERE s.id=?", sessionID).Scan(&parent); e != nil {
			return e
		}
		if parent != "" {
			return nil
		}
		var completedRuns int
		if e := t.QueryRow("SELECT count(*) FROM run WHERE session=? AND status='completed'", sessionID).Scan(&completedRuns); e != nil {
			return e
		}
		if completedRuns != 1 {
			return nil
		}
		var renamed int
		if e := t.QueryRow("SELECT count(*) FROM event WHERE session=? AND kind='session.renamed'", sessionID).Scan(&renamed); e != nil {
			return e
		}
		if renamed > 0 {
			return nil
		}
		rows, e := t.Query("SELECT coalesce(l.body,e.body) FROM entry e LEFT JOIN large_output l ON l.entry=e.id WHERE e.session=? ORDER BY e.id ASC LIMIT 20", sessionID)
		if e != nil {
			return e
		}
		defer rows.Close()
		for rows.Next() {
			var raw string
			if e = rows.Scan(&raw); e != nil {
				return e
			}
			msg, err := unmarshalChatMessage([]byte(raw))
			if err != nil {
				continue
			}
			switch messageRole(msg) {
			case "user":
				if userText == "" && strings.TrimSpace(ai.MessageText(msg)) != "" {
					userText = clipTitleExcerpt(ai.MessageText(msg), 400)
				}
			case "assistant":
				if strings.TrimSpace(ai.MessageText(msg)) != "" {
					assistantText = clipTitleExcerpt(ai.MessageText(msg), 300)
				}
			}
		}
		if e = rows.Err(); e != nil {
			return e
		}
		shouldRun = userText != ""
		return nil
	})
	if err != nil || !shouldRun {
		return
	}

	model := titleModel
	if model == "" {
		model = defaultModel
	}
	ep, ok := r.modelEndpoint(model)
	if !ok {
		return
	}

	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		ctx, cancel := context.WithTimeout(r.ctx, 15*time.Second)
		defer cancel()
		var prompt strings.Builder
		prompt.WriteString("User:\n")
		prompt.WriteString(userText)
		if assistantText != "" {
			prompt.WriteString("\n\nAssistant:\n")
			prompt.WriteString(assistantText)
		}
		tc := ai.NormalizeContext(ai.Context{
			SystemPrompt: autoTitleSystemPrompt,
			Messages:     []ai.ChatMessage{userTextMessage(prompt.String())},
		})
		msg, err := modelEndpointMessage(ctx, ep, tc)
		if err != nil || ctx.Err() != nil {
			return
		}
		title := cleanGeneratedTitle(msg.Text())
		if title == "" {
			return
		}
		_ = r.tx(r.ctx, func(t *sql.Tx) error {
			// Never overwrite a manual rename committed while generating.
			var renamed int
			if e := t.QueryRow("SELECT count(*) FROM event WHERE session=? AND kind='session.renamed'", sessionID).Scan(&renamed); e != nil {
				return e
			}
			if renamed > 0 {
				return nil
			}
			if _, e := t.Exec("UPDATE session SET title=? WHERE id=?", title, sessionID); e != nil {
				return e
			}
			_, e := t.Exec("INSERT INTO event(session,run,task,kind,data) VALUES(?,'','','session.renamed',?)", sessionID, title)
			return e
		})
	}()
}

func clipTitleExcerpt(s string, maxRunes int) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	r := []rune(s)
	return string(r[:maxRunes])
}

func cleanGeneratedTitle(raw string) string {
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		line = strings.TrimLeft(line, "#-*•> ")
		line = strings.Trim(line, "\"'`“”‘’* \t\r")
		line = strings.TrimRight(line, "。.!！?？:：;；")
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		r := []rune(line)
		if len(r) > 40 {
			line = strings.TrimSpace(string(r[:40]))
		}
		return line
	}
	return ""
}

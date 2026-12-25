package durable

import (
	"context"
	"database/sql"
	"encoding/json"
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
		rows, e := t.Query("SELECT body FROM entry WHERE session=? ORDER BY id ASC LIMIT 20", sessionID)
		if e != nil {
			return e
		}
		defer rows.Close()
		for rows.Next() {
			var raw string
			if e = rows.Scan(&raw); e != nil {
				return e
			}
			var msg ai.Message
			if json.Unmarshal([]byte(raw), &msg) != nil {
				continue
			}
			switch msg.Role {
			case "user":
				if userText == "" && strings.TrimSpace(msg.Content) != "" {
					userText = clipTitleExcerpt(msg.Content, 400)
				}
			case "assistant":
				if strings.TrimSpace(msg.Content) != "" {
					assistantText = clipTitleExcerpt(msg.Content, 300)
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
	r.modelMu.RLock()
	provider := r.cfg.Engine.Providers[model]
	r.modelMu.RUnlock()
	if provider == nil {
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
		res, err := provider.Stream(ctx, ai.Request{
			Model: model,
			Messages: []ai.Message{
				{Role: "system", Content: autoTitleSystemPrompt},
				{Role: "user", Content: prompt.String()},
			},
		}, func(string) error { return nil })
		if err != nil || ctx.Err() != nil {
			return
		}
		title := cleanGeneratedTitle(res.Message.Content)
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

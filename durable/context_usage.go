package durable

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"github.com/QinYangWang/brus/ai"
)

type ContextUsage struct {
	Window      int `json:"window"`
	System      int `json:"system"`
	Tools       int `json:"tools"`
	User        int `json:"user"`
	Notes       int `json:"notes"`
	Assistant   int `json:"assistant"`
	ToolResults int `json:"toolResults"`
	Buffer      int `json:"buffer"`
}

func (r *Runtime) contextUsage(ctx context.Context, id, model, workspace string) (ContextUsage, error) {
	s := step{model: model, workspace: workspace}
	s.Session = id
	if model == "" {
		model = s.model
	}
	var entries []Entry
	if id != "" {
		err := r.tx(ctx, func(t *sql.Tx) error {
			var ws, m, parent string
			if err := t.QueryRow("SELECT s.workspace, s.model, coalesce(p.parent, '') FROM session s LEFT JOIN profile p ON p.session=s.id WHERE s.id=?", id).Scan(&ws, &m, &parent); err != nil {
				return err
			}
			s.workspace = ws
			if s.model == "" {
				s.model = m
			}
			s.isChild = parent != ""
			var err error
			entries, _, _, err = branchHistoryWithTail(t, id, 0, 600, true, r.compactTailBudget())
			return err
		})
		if err != nil {
			return ContextUsage{}, err
		}
	}
	msgs := make([]ai.ChatMessage, 0, len(entries))
	for _, v := range entries {
		msgs = append(msgs, stripUnsignedThinking(v.Message))
	}
	msgs = orderToolResults(msgs)

	blocks := r.systemPromptBlocks(s)
	sysText := strings.Join(blocks, "\n\n")
	u := ContextUsage{System: messageEstTokens(ai.SystemMessage{Role: "system", Content: sysText})}
	if raw, err := json.Marshal(r.schemas(s)); err == nil {
		u.Tools = 4 + (len(raw)+3)/4
	}
	for _, m := range msgs {
		n := messageEstTokens(m)
		switch messageRole(m) {
		case "user":
			u.User += n
		case "system":
			u.Notes += n
		case "assistant":
			u.Assistant += n
		case "toolResult":
			u.ToolResults += n
		}
	}

	u.Window = 128000
	if ep, ok := r.modelEndpoint(s.model); ok && ep.Model.ContextWindow > 0 {
		u.Window = ep.Model.ContextWindow
	}
	th := r.compactThreshold()
	if th > 0 && th < u.Window {
		u.Buffer = u.Window - th
	} else {
		u.Buffer = u.Window / 7
	}
	if u.Buffer > u.Window/2 {
		u.Buffer = u.Window / 2
	}
	return u, nil
}

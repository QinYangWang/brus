package desktop

import (
	"context"
	"time"

	"github.com/QinYangWang/brus/client"
	"github.com/QinYangWang/brus/components"
	"github.com/QinYangWang/brus/durable"
)

func (a *app) refreshContextUsage(force bool) {
	api, ok := a.c.(client.SessionActions)
	if !ok || a.ctxUsageLoading {
		return
	}
	if !force && !a.ctxUsageAt.IsZero() && time.Since(a.ctxUsageAt) < 3*time.Second {
		return
	}
	model := ""
	if len(a.info.Models) > 0 {
		idx := a.model
		if idx < 0 || idx >= len(a.info.Models) {
			idx = 0
		}
		model = a.info.Models[idx]
	}
	if model == "" {
		model = a.snap.Session.Model
	}
	sid, ws := a.snap.Session.ID, a.currentWorkspaceName()
	base := a.ctx
	if base == nil {
		base = context.Background()
	}
	ctx, cancel := context.WithTimeout(base, 5*time.Second)
	a.ctxUsageLoading = true
	a.runAsync(func() {
		defer cancel()
		res, err := api.SessionAction(ctx, sid, durable.SessionActionRequest{Action: "context", Model: model, Workspace: ws})
		a.postUI(func() {
			a.ctxUsageLoading = false
			a.ctxUsageAt = time.Now()
			if err == nil && res.Context != nil {
				a.ctxUsage = *res.Context
			}
			a.bump()
		})
	})
}

func (a *app) contextMeterProps() *components.ContextMeterProps {
	return &components.ContextMeterProps{
		DataFunc: func() components.ContextBreakdown {
			a.rev.Get()
			u := a.ctxUsage
			if u.Window <= 0 {
				u.Window = 128000
			}
			return components.ContextBreakdown{
				Window: u.Window, System: u.System, Tools: u.Tools, User: u.User,
				Notes: u.Notes, Assistant: u.Assistant, ToolResults: u.ToolResults, Buffer: u.Buffer,
			}
		},
		Labels: components.ContextMeterLabels{
			Trigger:     a.tr("ctxMeterTrigger"),
			Title:       a.tr("ctxTitle"),
			WindowTitle: a.tr("ctxWindowTitle"),
			UsageFormat: a.tr("ctxUsageFormat"),
			System:      a.tr("ctxSystem"),
			Tools:       a.tr("ctxTools"),
			User:        a.tr("ctxUser"),
			Notes:       a.tr("ctxNotes"),
			Assistant:   a.tr("ctxAssistant"),
			ToolResults: a.tr("ctxToolResults"),
			Available:   a.tr("ctxAvailable"),
			Buffer:      a.tr("ctxBuffer"),
			Compact:     a.tr("ctxCompact"),
		},
		OnOpen:    func() { a.refreshContextUsage(true) },
		OnCompact: func() { a.invokeAction("compact") },
	}
}

func (a *app) rememberRecentModel(v string) {
	if v == "" {
		return
	}
	out := []string{v}
	for _, x := range a.recentModels {
		if x != v {
			out = append(out, x)
		}
		if len(out) >= 6 {
			break
		}
	}
	a.recentModels = out
}

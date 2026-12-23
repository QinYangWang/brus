package desktop

import (
	"context"
	"slices"
	"strings"

	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/display"
	"github.com/QinYangWang/brus/components/phosphor"
	dcomp "github.com/QinYangWang/brus/desktop/components"
	"github.com/QinYangWang/brus/durable"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func shortModelName(model string) string {
	if i := strings.LastIndex(model, "/"); i >= 0 {
		return model[i+1:]
	}
	return model
}

func effortIndexFromName(e string) int {
	switch e {
	case "low":
		return 1
	case "medium":
		return 2
	case "high":
		return 3
	default:
		return 0
	}
}

func modeIndexFromName(m string) int {
	switch m {
	case "read":
		return 1
	case "write":
		return 2
	default:
		return 0
	}
}

func (a *app) submissionProfile() durable.SubmissionProfile {
	model := a.info.Models[a.model]
	effort := dcomp.EffortLevels[a.effort]
	if slices.Contains(a.info.ModelsWithoutEffort, model) {
		effort = ""
	}
	return durable.SubmissionProfile{Model: model, Effort: effort, Mode: []string{"ask", "read", "write"}[a.mode]}
}

func (a *app) isActiveSession() bool {
	s := a.snap.Session
	return s.Status == "children" || s.Status == "running" || a.snap.Approval != ""
}

// prompt renders the exact same composer for new and existing sessions. It
// stays mounted outside coarse ui.Dynamic blocks so typing never loses focus.
func (a *app) prompt() {
	a.init()
	ready := func() bool {
		a.rev.Get()
		return len(a.info.Models) > 0 && len(a.info.Workspaces) > 0
	}
	submit := func(text string) {
		if a.busy || a.picking || !ui.Untrack(ready) || strings.TrimSpace(text) == "" && len(a.files) == 0 {
			return
		}
		prompt, err := promptText(text, a.files)
		if err != nil {
			a.notice = err.Error()
			a.bump()
			return
		}
		a.loadRequest(a.snap.Session.ID, prompt, nil, false)
	}

	focus := a.promptFocus
	a.promptFocus = false
	opts := dcomp.PromptOptions{
		Label: a.tr("msgLabel"), Placeholder: a.tr("msgPlaceholder"),
		SendLabel: a.tr("send"), StopLabel: a.tr("stop"), AttachLabel: a.tr("attach"),
		RemovePrefix: a.tr("removePrefix"),
		PickerText: &dcomp.ModelPickerText{
			OtherGroup:        a.tr("pickerOtherGroup"),
			DefaultEffort:     a.tr("effortDefault"),
			ModelFallback:     a.tr("pickerModelFallback"),
			TriggerLabel:      a.tr("pickerTriggerLabel"),
			SearchPlaceholder: a.tr("pickerSearchPh"),
			SearchLabel:       a.tr("pickerSearchLabel"),
			ListLabel:         a.tr("pickerListLabel"),
			EmptyText:         a.tr("pickerEmpty"),
			EffortTitle:       a.tr("pickerEffortTitle"),
			EffortSliderLabel: a.tr("pickerEffortSlider"),
		},
		BusyFunc: func() bool {
			a.rev.Get()
			return a.busy || a.picking
		},
		DisabledFunc: func() bool { return !ready() },
		Attach:       a.attach,
		Focus:        focus,
		Submit:       submit,
		Remove: func(i int) {
			if i >= 0 && i < len(a.files) {
				a.files = append(a.files[:i], a.files[i+1:]...)
				a.bump()
			}
		},
		FilesFunc: func() []string {
			a.rev.Get()
			names := make([]string, len(a.files))
			for i, f := range a.files {
				names[i] = f.name
			}
			return names
		},
		ModelsFunc: func() []dcomp.PromptModel {
			a.rev.Get()
			out := make([]dcomp.PromptModel, len(a.info.Models))
			for i, m := range a.info.Models {
				out[i] = dcomp.PromptModel{Value: m, Label: shortModelName(m), Provider: a.info.ModelProviders[m], NoEffort: slices.Contains(a.info.ModelsWithoutEffort, m)}
			}
			return out
		},
		ModelFunc: func() string {
			a.rev.Get()
			if len(a.info.Models) == 0 {
				return ""
			}
			idx := a.model
			if idx < 0 || idx >= len(a.info.Models) {
				idx = 0
			}
			return a.info.Models[idx]
		},
		OnModel: func(v string) {
			if mi := slices.Index(a.info.Models, v); mi >= 0 {
				a.model = mi
				a.bump()
			}
		},
		EffortFunc: func() string {
			a.rev.Get()
			idx := a.effort
			if idx < 0 || idx >= len(dcomp.EffortLevels) {
				idx = 0
			}
			return dcomp.EffortLevels[idx]
		},
		OnEffort: func(e string) {
			a.effort = effortIndexFromName(e)
			setSig(a.effortSig, a.effort)
			a.bump()
		},
		LockProfileFunc: func() bool {
			a.rev.Get()
			return a.snap.Session.ID != "" && a.isActiveSession()
		},
		HasStopFunc: func() bool {
			a.rev.Get()
			st := a.snap.Session.Status
			return st == "running" || st == "children"
		},
		Stop: func() {
			s := a.snap.Session
			a.load(s.ID, "", func(ctx context.Context) error { return a.c.Abort(ctx, s.Run) })
		},
		State: &a.promptState,
	}

	opts.ModeLabel = a.tr("modeLabel")
	opts.Mode = a.modeSig
	opts.ModeLabels = []string{a.tr("modeAsk"), a.tr("modeRead"), a.tr("modeWrite")}
	opts.Leading = func() {
		ui.Dynamic(func() {
			a.rev.Get()
			if a.snap.Session.ID != "" {
				wsName := a.snap.Session.Workspace
				ui.Row().Style(style.Align(style.Center), style.Gap(5), style.Padding(0, 6, 0, 4), style.MaxWidth(150), style.Shrink(1), style.MinWidth(0)).Children(func() {
					display.IconMuted(phosphor.Folder, 13)
					display.Text(wsName).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.MaxLines(1), style.Ellipsis("…"))
				})
				return
			}
			wsName := ""
			if len(a.info.Workspaces) > 0 {
				idx := a.workspace
				if idx < 0 || idx >= len(a.info.Workspaces) {
					idx = 0
				}
				wsName = a.info.Workspaces[idx]
			}
			action.Button(wsName, action.ButtonProps{Variant: action.Transparent, Size: action.SizeMD, Icon: phosphor.Folder}).Style(style.MaxWidth(136), style.Shrink(1), style.MinWidth(38), style.FontSize(12.5)).Tooltip(a.tr("chooseProjectTip") + wsName).Disabled(a.busy || a.picking).OnClick(func() { a.show("choose-project") })
		})
	}

	dcomp.PromptInput(a.inputSig, opts)
	ui.Shortcut(ui.Cmd, ui.KeyEnter, func() {
		submit(a.inputSig.Peek())
	})
}

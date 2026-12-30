package desktop

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/QinYangWang/brus/client"
	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/choice"
	"github.com/QinYangWang/brus/components/display"
	"github.com/QinYangWang/brus/components/field"
	"github.com/QinYangWang/brus/components/layout"
	"github.com/QinYangWang/brus/components/lucide"
	"github.com/QinYangWang/brus/durable"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type runtimeSettingsState struct {
	loaded          bool
	loading         bool
	saving          bool
	lastLoadAttempt time.Time
	view            durable.SettingsView
	notice          string
	errMsg          string

	beagleEnabledSig *ui.Signal[bool]
	beagleBlockSig   *ui.Signal[bool]
	beagleModelSig   *ui.Signal[string]
	protectedSig     *ui.Signal[string]

	guardURLSig   *ui.Signal[string]
	guardKindSig  *ui.Signal[int] // 0: openai, 1: jev
	guardModelSig *ui.Signal[string]

	maxTurnsSig      *ui.Signal[string]
	compactTokensSig *ui.Signal[string]
	workersSig       *ui.Signal[string]
	defaultMode      string
	defaultEffort    string
	titleModelSig    *ui.Signal[string]
	skillsDirsSig    *ui.Signal[string]
	mcpEndpointSig   *ui.Signal[string]
	autoTitleSig     *ui.Signal[bool]
	delegateSig      *ui.Signal[bool]
	askUserSig       *ui.Signal[bool]
	computerUseSig   *ui.Signal[bool]
}

func (r *runtimeSettingsState) init() {
	if r.beagleEnabledSig != nil {
		return
	}
	r.beagleEnabledSig = ui.NewSignal(true)
	r.beagleBlockSig = ui.NewSignal(true)
	r.beagleModelSig = ui.NewSignal("")
	r.protectedSig = ui.NewSignal("")
	r.guardURLSig = ui.NewSignal("")
	r.guardKindSig = ui.NewSignal(0)
	r.guardModelSig = ui.NewSignal("")
	r.maxTurnsSig = ui.NewSignal(strconv.Itoa(durable.DefaultRuntimeSettings().MaxTurns))
	r.compactTokensSig = ui.NewSignal(strconv.Itoa(durable.DefaultRuntimeSettings().CompactTokens))
	r.workersSig = ui.NewSignal("3")
	r.titleModelSig = ui.NewSignal("")
	r.skillsDirsSig = ui.NewSignal("")
	r.mcpEndpointSig = ui.NewSignal("")
	r.autoTitleSig = ui.NewSignal(true)
	r.delegateSig = ui.NewSignal(true)
	r.askUserSig = ui.NewSignal(false)
	r.computerUseSig = ui.NewSignal(false)
}

func (r *runtimeSettingsState) applyView(v durable.SettingsView) {
	r.init()
	r.view = v
	cfg := v.Settings
	r.beagleEnabledSig.Set(cfg.Beagle.Enabled)
	r.beagleBlockSig.Set(cfg.Beagle.BlockDangerous)
	r.beagleModelSig.Set(cfg.Beagle.ModelPath)
	r.protectedSig.Set(strings.Join(cfg.ProtectedPaths, ", "))
	r.guardURLSig.Set(cfg.Guard.URL)
	if cfg.Guard.Kind == "jev" {
		r.guardKindSig.Set(1)
	} else {
		r.guardKindSig.Set(0)
	}
	r.guardModelSig.Set(cfg.Guard.Model)
	r.maxTurnsSig.Set(strconv.Itoa(cfg.MaxTurns))
	r.compactTokensSig.Set(strconv.Itoa(cfg.CompactTokens))
	r.workersSig.Set(strconv.Itoa(cfg.Workers))
	r.defaultMode = cfg.DefaultMode
	r.defaultEffort = cfg.DefaultEffort
	r.titleModelSig.Set(cfg.TitleModel)
	r.skillsDirsSig.Set(strings.Join(cfg.SkillsDirs, ", "))
	r.mcpEndpointSig.Set(cfg.MCPEndpoint)
	r.autoTitleSig.Set(cfg.AutoTitle)
	r.delegateSig.Set(cfg.Delegate)
	r.askUserSig.Set(cfg.AskUser)
	r.computerUseSig.Set(cfg.ComputerUse)
}

func splitCSV(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func (r *runtimeSettingsState) collect() (durable.RuntimeSettings, error) {
	r.init()
	cfg := r.view.Settings
	cfg.Beagle.Enabled = r.beagleEnabledSig.Peek()
	cfg.Beagle.BlockDangerous = r.beagleBlockSig.Peek()
	cfg.Beagle.ModelPath = strings.TrimSpace(r.beagleModelSig.Peek())
	cfg.ProtectedPaths = splitCSV(r.protectedSig.Peek())

	cfg.Guard.URL = strings.TrimSpace(r.guardURLSig.Peek())
	if r.guardKindSig.Peek() == 1 {
		cfg.Guard.Kind = "jev"
	} else if cfg.Guard.URL != "" {
		cfg.Guard.Kind = "openai"
	} else {
		cfg.Guard.Kind = ""
	}
	cfg.Guard.Model = strings.TrimSpace(r.guardModelSig.Peek())

	if raw := strings.TrimSpace(r.maxTurnsSig.Peek()); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			return cfg, err
		}
		cfg.MaxTurns = n
	} else {
		cfg.MaxTurns = 0
	}
	if raw := strings.TrimSpace(r.compactTokensSig.Peek()); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			return cfg, err
		}
		cfg.CompactTokens = n
	} else {
		cfg.CompactTokens = 0
	}
	if raw := strings.TrimSpace(r.workersSig.Peek()); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			return cfg, err
		}
		cfg.Workers = n
	} else {
		cfg.Workers = 0
	}
	cfg.DefaultMode = r.defaultMode
	cfg.DefaultEffort = r.defaultEffort
	cfg.TitleModel = strings.TrimSpace(r.titleModelSig.Peek())
	cfg.SkillsDirs = splitCSV(r.skillsDirsSig.Peek())
	cfg.MCPEndpoint = strings.TrimSpace(r.mcpEndpointSig.Peek())
	cfg.AutoTitle = r.autoTitleSig.Peek()
	cfg.Delegate = r.delegateSig.Peek()
	cfg.AskUser = r.askUserSig.Peek()
	cfg.ComputerUse = r.computerUseSig.Peek()
	return cfg, durable.ValidateRuntimeSettings(&cfg)
}

func (a *app) loadRuntimeSettings(force bool) {
	a.rt.init()
	if a.rt.loading || (a.rt.loaded && !force) {
		return
	}
	sc, ok := a.c.(client.SettingsClient)
	if !ok {
		return
	}
	a.rt.loading = true
	a.rt.lastLoadAttempt = time.Now()
	a.rt.errMsg = ""
	a.rt.notice = ""
	a.bump()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		v, err := sc.Settings(ctx)
		a.postUI(func() {
			a.rt.loading = false
			if err != nil {
				a.rt.errMsg = err.Error()
			} else {
				a.rt.loaded = true
				a.rt.applyView(v)
			}
			a.bump()
		})
	}()
}

func (a *app) saveRuntimeSettings(cfg durable.RuntimeSettings) {
	sc, ok := a.c.(client.SettingsClient)
	if !ok || a.rt.saving {
		return
	}
	a.rt.saving = true
	a.rt.errMsg = ""
	a.rt.notice = ""
	a.bump()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		v, err := sc.UpdateSettings(ctx, cfg)
		a.postUI(func() {
			a.rt.saving = false
			if err != nil {
				a.rt.errMsg = err.Error()
			} else {
				a.rt.loaded = true
				a.rt.applyView(v)
				if v.RestartRequired {
					a.rt.notice = a.tr("secSavedRestart")
				} else {
					a.rt.notice = a.tr("secSaved")
				}
			}
			a.bump()
		})
	}()
}

func (a *app) securityStatusMeta() (s.Color, string) {
	switch a.rt.view.BeagleStatus {
	case "model":
		return s.Palette.Success, a.tr("beagleStatusModel")
	case "rules":
		return s.Palette.Success, a.tr("beagleStatusRules")
	case "error":
		return s.Palette.Danger, a.tr("beagleStatusError")
	default:
		return s.Palette.TextMuted, a.tr("beagleStatusDisabled")
	}
}

func (a *app) securityPage() {
	a.rt.init()
	if _, ok := a.c.(client.SettingsClient); !ok {
		layout.SettingsIntro(a.tr("secUnsupported"))
		return
	}
	if !a.rt.loaded && !a.rt.loading {
		a.loadRuntimeSettings(false)
	}
	ui.Dynamic(func() {
		a.rev.Get()
		if a.rt.errMsg != "" {
			display.Text(a.rt.errMsg).Style(s.FontSize(12.5), s.TextColor(s.Palette.Danger), s.Margin(4, 0))
		} else if a.rt.notice != "" {
			display.Text(a.rt.notice).Style(s.FontSize(12.5), s.TextColor(s.Palette.Success), s.Margin(4, 0))
		}
	})

	layout.SettingsSection(a.tr("secBeagleSection"), func() {
		ui.Dynamic(func() {
			a.rev.Get()
			dotColor, statusText := a.securityStatusMeta()
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12), s.Padding(12, 14)).Children(func() {
				layout.IconTile(lucide.ShieldCheck, 36, 18)
				ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Center), s.Gap(6)).Children(func() {
					layout.StatusDot(dotColor)
					display.Text(statusText).Style(s.FontSize(13.5), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text))
				})
				action.Button(a.tr("refresh"), action.ButtonProps{Variant: action.Transparent, Size: action.SizeSM, Icon: lucide.Refresh}).Disabled(a.rt.loading || a.rt.saving).OnClick(func() {
					a.loadRuntimeSettings(true)
				})
			})
		})
		layout.SettingsRow(false, a.tr("beagleEnabled"), "", func() {
			choice.Switch(a.rt.beagleEnabledSig, a.tr("beagleEnabled"))
		})
		layout.SettingsRow(false, a.tr("beagleBlock"), "", func() {
			choice.Switch(a.rt.beagleBlockSig, a.tr("beagleBlock"))
		})
		layout.SettingsRow(false, a.tr("beagleModelPath"), "", func() {
			ui.Box().Style(s.Width(280)).Children(func() {
				field.Input(a.rt.beagleModelSig, a.tr("beagleModelPath"), field.InputProps{Size: field.InputMD, Placeholder: "~/.brus/models/beagle.brusm"})
			})
		})
		layout.SettingsRow(false, a.tr("protectedPaths"), "", func() {
			ui.Box().Style(s.Width(280)).Children(func() {
				field.Input(a.rt.protectedSig, a.tr("protectedPaths"), field.InputProps{Size: field.InputMD, Placeholder: "*.prod.yaml, secrets/**"})
			})
		})
	})

	layout.SettingsSection(a.tr("secGuardSection"), func() {
		layout.SettingsRow(true, a.tr("guardURL"), "", func() {
			ui.Box().Style(s.Width(280)).Children(func() {
				field.Input(a.rt.guardURLSig, a.tr("guardURL"), field.InputProps{Size: field.InputMD, Placeholder: "http://127.0.0.1:11434/v1"})
			})
		})
		layout.SettingsRow(false, a.tr("guardKind"), "", func() {
			action.SegmentedControl(a.rt.guardKindSig, []string{"OpenAI / Ollama", "Jev"}, nil).Label(a.tr("guardKind"))
		})
		layout.SettingsRow(false, a.tr("guardModel"), "", func() {
			ui.Box().Style(s.Width(220)).Children(func() {
				field.Input(a.rt.guardModelSig, a.tr("guardModel"), field.InputProps{Size: field.InputMD, Placeholder: "qwen2.5-coder:1.5b"})
			})
		})
	})

	layout.SettingsSection(a.tr("secRuntimeSection"), func() {
		ui.Dynamic(func() {
			a.rev.Get()
			modeOpts := []string{a.tr("optDefault"), "ask", "read", "write", "trust"}
			modeVals := []string{"", "ask", "read", "write", "trust"}
			curMode := modeOpts[0]
			for i, v := range modeVals {
				if a.rt.defaultMode == v {
					curMode = modeOpts[i]
					break
				}
			}
			layout.SettingsRow(true, a.tr("defaultMode"), "", func() {
				field.Select(a.tr("defaultMode"), curMode, modeOpts, 140, func(i int) {
					if i >= 0 && i < len(modeVals) {
						a.rt.defaultMode = modeVals[i]
						a.bump()
					}
				})
			})

			effOpts := []string{a.tr("effortDefault"), a.tr("effortLow"), a.tr("effortMedium"), a.tr("effortHigh")}
			effVals := []string{"", "low", "medium", "high"}
			curEff := effOpts[0]
			for i, v := range effVals {
				if a.rt.defaultEffort == v {
					curEff = effOpts[i]
					break
				}
			}
			layout.SettingsRow(false, a.tr("effortLabel"), "", func() {
				field.Select(a.tr("effortLabel"), curEff, effOpts, 140, func(i int) {
					if i >= 0 && i < len(effVals) {
						a.rt.defaultEffort = effVals[i]
						a.bump()
					}
				})
			})
		})

		layout.SettingsRow(false, a.tr("maxTurns"), "", func() {
			ui.Box().Style(s.Width(110)).Children(func() {
				field.Input(a.rt.maxTurnsSig, a.tr("maxTurns"), field.InputProps{Size: field.InputMD, Placeholder: strconv.Itoa(durable.DefaultRuntimeSettings().MaxTurns)})
			})
		})
		layout.SettingsRow(false, a.tr("compactTokens"), "", func() {
			ui.Box().Style(s.Width(120)).Children(func() {
				field.Input(a.rt.compactTokensSig, a.tr("compactTokens"), field.InputProps{Size: field.InputMD, Placeholder: strconv.Itoa(durable.DefaultRuntimeSettings().CompactTokens)})
			})
		})
		layout.SettingsRow(false, a.tr("workers"), "", func() {
			ui.Box().Style(s.Width(100)).Children(func() {
				field.Input(a.rt.workersSig, a.tr("workers"), field.InputProps{Size: field.InputMD, Placeholder: "3"})
			})
		})
		layout.SettingsRow(false, a.tr("titleModel"), "", func() {
			ui.Box().Style(s.Width(220)).Children(func() {
				field.Input(a.rt.titleModelSig, a.tr("titleModel"), field.InputProps{Size: field.InputMD})
			})
		})
		layout.SettingsRow(false, a.tr("autoTitle"), "", func() {
			choice.Switch(a.rt.autoTitleSig, a.tr("autoTitle"))
		})
		layout.SettingsRow(false, a.tr("delegateEnabled"), "", func() {
			choice.Switch(a.rt.delegateSig, a.tr("delegateEnabled"))
		})
		layout.SettingsRow(false, a.tr("askUserEnabled"), "", func() {
			choice.Switch(a.rt.askUserSig, a.tr("askUserEnabled"))
		})
		layout.SettingsRow(false, a.tr("computerUseEnabled"), "", func() {
			choice.Switch(a.rt.computerUseSig, a.tr("computerUseEnabled"))
		})
	})

	ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8), s.Margin(16, 0, 0, 0)).Children(func() {
		action.Button(a.tr("secResetDefaults"), action.ButtonProps{Variant: action.Secondary, Size: action.SizeLG}).Disabled(a.rt.saving).OnClick(func() {
			def := a.rt.view
			def.Settings = durable.DefaultRuntimeSettings()
			a.rt.applyView(def)
			a.rt.errMsg = ""
			a.rt.notice = ""
			a.bump()
		})
		action.Button(a.tr("secSave"), action.ButtonProps{Variant: action.Primary, Size: action.SizeLG}).Disabled(a.rt.saving).OnClick(func() {
			cfg, err := a.rt.collect()
			if err != nil {
				a.rt.errMsg = err.Error()
				a.rt.notice = ""
				a.bump()
				return
			}
			a.saveRuntimeSettings(cfg)
		})
	})
}

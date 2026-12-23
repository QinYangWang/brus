package desktop

import (
	"fmt"
	"runtime"
	"slices"
	"strings"

	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/field"
	"github.com/QinYangWang/brus/components/layout"
	"github.com/QinYangWang/brus/components/phosphor"
	kitTheme "github.com/QinYangWang/brus/components/theme"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type appearanceOptions struct {
	Verbose bool   `json:"verbose,omitempty"`
	Strong  bool   `json:"strongContrast,omitempty"`
	Font    string `json:"font,omitempty"`
	Size    int    `json:"fontSize,omitempty"`
}

var (
	themeIcons = []*ui.SVG{
		phosphor.Monitor,
		phosphor.Sun,
		phosphor.Moon,
	}
	fontSizes = []string{"12px", "13px", "14px", "15px", "16px", "17px", "18px"}
)

func fontOptions() []string {
	switch runtime.GOOS {
	case "darwin":
		return []string{"系统默认", "Inter Variable", "PingFang SC", "Songti SC", "Helvetica Neue", "Menlo"}
	case "windows":
		return []string{"系统默认", "Inter Variable", "Microsoft YaHei", "SimSun", "Segoe UI", "Consolas"}
	default:
		return []string{"系统默认", "Inter Variable", "Noto Sans CJK SC", "Noto Serif CJK SC", "DejaVu Sans", "DejaVu Sans Mono"}
	}
}

func (a *app) validateAppearance() {
	if a.Font == "系统默认" || !slices.Contains(fontOptions(), a.Font) {
		a.Font = ""
	}
	if a.Size < 12 || a.Size > 18 {
		a.Size = 0
	}
}

func (a *app) bodySize() float32 {
	if a.Size == 0 {
		return 14
	}
	return float32(a.Size)
}

func (a *app) syncWindowButtonTheme(win *mygo.Window) {
	if win == nil {
		return
	}
	src := mygo.ThemeSystem
	switch a.theme {
	case 1:
		src = mygo.ThemeLight
	case 2:
		src = mygo.ThemeDark
	}
	win.SetWindowButtonsTheme(src)
}

func (a *app) applyAppearance() {
	kitTheme.ApplyCustom(a.theme, func(t *ui.Theme) {
		if a.Font != "" {
			t.Font = a.Font
		}
		if a.Strong {
			if t.Dark {
				t.Text, t.TextMuted, t.Border = s.Hex("#ffffff"), s.Hex("#dadada"), s.Hex("#777777")
			} else {
				t.Text, t.TextMuted, t.Border = s.Hex("#111111"), s.Hex("#454545"), s.Hex("#989898")
			}
			t.BorderStrong = t.Border
			t.Accent, t.AccentPressed = t.Text, t.Text
		}
	})
}

func (a *app) appearancePage() {
	a.init()
	layout.SettingsIntro(a.tr("appearanceDesc"))
	layout.SettingsSection(a.tr("secChat"), func() {
		layout.SettingsRow(true, a.tr("chatSteps"), a.tr("chatStepsDesc"), func() {
			selected := 0
			if a.Verbose {
				selected = 1
			}
			action.SegmentedControlControlled([]string{a.tr("optDefault"), a.tr("optVerbose")}, nil, selected, func(i int) {
				a.Verbose = i == 1
				for k := range a.expanded {
					if strings.HasPrefix(k, "trace:") {
						delete(a.expanded, k)
					}
				}
				a.savePreferences()
				a.bump()
			})
		})
	})
	layout.SettingsSection(a.tr("secAppearance"), func() {
		layout.SettingsRow(true, "Bot avatar", "Choose a line-art dog breed and accessories", func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(10)).Children(func() {
				a.botAvatarButton(34, "Customize bot avatar")
				action.Button("Customize", action.ButtonProps{Variant: action.Secondary, Size: action.SizeMD}).OnClick(a.openAvatarPicker)
			})
		})
		layout.SettingsRow(false, a.tr("theme"), "", func() {
			action.SegmentedControl(a.themeSig, []string{a.tr("themeSystem"), a.tr("themeLight"), a.tr("themeDark")}, themeIcons).OnChange(func() {
				a.theme = a.themeSig.Peek()
				a.applyAppearance()
				a.savePreferences()
				a.bump()
			})
		})
		layout.SettingsRow(false, a.tr("contrast"), "", func() {
			selected := 0
			if a.Strong {
				selected = 1
			}
			action.SegmentedControlControlled([]string{a.tr("optDefault"), a.tr("optStrong")}, nil, selected, func(i int) {
				a.Strong = i == 1
				a.applyAppearance()
				a.savePreferences()
				a.bump()
			})
		})
		layout.SettingsRow(false, a.tr("font"), "", func() {
			fonts := slices.Clone(fontOptions())
			fonts[0] = a.tr("fontSystem")
			value := a.Font
			if value == "" {
				value = fonts[0]
			}
			field.Select(a.tr("font"), value, fonts, 136, func(i int) {
				a.Font = fonts[i]
				if i == 0 {
					a.Font = ""
				}
				a.applyAppearance()
				a.savePreferences()
				a.bump()
			})
		})
		layout.SettingsRow(false, a.tr("fontSize"), "", func() {
			field.Select(a.tr("fontSize"), fmt.Sprintf("%.0fpx", a.bodySize()), fontSizes, 136, func(i int) {
				a.Size = 12 + i
				a.savePreferences()
				a.bump()
			})
		})
	})
}

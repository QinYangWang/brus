package desktop

import (
	"fmt"
	"runtime"
	"slices"
	"strings"

	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/field"
	"github.com/QinYangWang/brus/components/layout"
	"github.com/QinYangWang/brus/components/lucide"
	kitTheme "github.com/QinYangWang/brus/components/theme"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type appearanceOptions struct {
	Verbose      bool   `json:"verbose,omitempty"`
	Font         string `json:"font,omitempty"`
	Size         int    `json:"fontSize,omitempty"`
	HideThinking bool   `json:"hideThinking,omitempty"`
}

var (
	themeIcons = []*ui.SVG{
		lucide.Monitor,
		lucide.Sun,
		lucide.Moon,
	}
	fontSizes = []string{"12px", "13px", "14px", "15px", "16px", "17px", "18px"}
)

const fontSystemSentinel = "System default"

func fontOptions() []string {
	switch runtime.GOOS {
	case "darwin":
		return []string{fontSystemSentinel, "Inter Variable", "PingFang SC", "Songti SC", "Helvetica Neue", "Menlo"}
	case "windows":
		return []string{fontSystemSentinel, "Inter Variable", "Microsoft YaHei", "SimSun", "Segoe UI", "Consolas"}
	default:
		return []string{fontSystemSentinel, "Inter Variable", "Noto Sans CJK SC", "Noto Serif CJK SC", "DejaVu Sans", "DejaVu Sans Mono"}
	}
}

func (a *app) validateAppearance() {
	if a.Font == fontSystemSentinel || !slices.Contains(fontOptions(), a.Font) {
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
		layout.SettingsRow(true, a.tr("theme"), "", func() {
			action.SegmentedControl(a.themeSig, []string{a.tr("themeSystem"), a.tr("themeLight"), a.tr("themeDark")}, themeIcons).OnChange(func() {
				a.theme = a.themeSig.Peek()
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

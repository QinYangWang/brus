package theme

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func applyMetrics(t *ui.Theme) {
	t.FontSize = 13
	t.Radius = RadiusMD
	t.DisabledOpacity = 0.5
	t.FocusRingWidth = 1
	t.FocusRingOffset = -1
}

// LightTheme builds the default light *ui.Theme.
func LightTheme() *ui.Theme {
	t := ui.LightTheme()
	t.Background = s.Hex("#f7f7f7")
	t.Surface = s.Hex("#ffffff")
	t.SurfaceHover = s.Hex("#f0f0f0")
	t.SurfacePressed = s.Hex("#e8e8e8")
	t.Border = s.Hex("#e6e6e6")
	t.BorderStrong = s.Hex("#d9d9d9")
	t.Text = s.Hex("#202020")
	t.TextMuted = s.Hex("#646464")
	t.Accent = s.Hex("#202020")
	t.AccentHover = s.Hex("#3a3a3a")
	t.AccentPressed = s.Hex("#4d4d4d")
	t.AccentText = s.Hex("#ffffff")
	t.Focus = s.Hex("#0090ff")
	t.Danger = s.Hex("#e54d2e")
	t.Warning = s.Hex("#f76b15")
	t.Success = s.Hex("#30a46c")
	t.Inverse = s.Hex("#202020")
	t.InverseText = s.Hex("#ffffff")
	applyMetrics(t)
	return t
}

// DarkTheme builds the default dark *ui.Theme.
func DarkTheme() *ui.Theme {
	t := ui.DarkTheme()
	t.Background = s.Hex("#000000")
	t.Surface = s.Hex("#111111")
	t.SurfaceHover = s.Hex("#222222")
	t.SurfacePressed = s.Hex("#2a2a2a")
	t.Border = s.Hex("#262626")
	t.BorderStrong = s.Hex("#3a3a3a")
	t.Text = s.Hex("#eeeeee")
	t.TextMuted = s.Hex("#b4b4b4")
	t.Accent = s.Hex("#eeeeee")
	t.AccentHover = s.Hex("#d4d4d4")
	t.AccentPressed = s.Hex("#bbbbbb")
	t.AccentText = s.Hex("#000000")
	t.Focus = s.Hex("#0090ff")
	t.Danger = s.Hex("#e54d2e")
	t.Warning = s.Hex("#f76b15")
	t.Success = s.Hex("#30a46c")
	t.Inverse = s.Hex("#eeeeee")
	t.InverseText = s.Hex("#111111")
	applyMetrics(t)
	return t
}

// Theme builds the palette for the requested mode and systemDark flag.
func Theme(mode int, systemDark bool) *ui.Theme {
	if mode == Dark || (mode == System && systemDark) {
		return DarkTheme()
	}
	return LightTheme()
}

// ApplyCustom registers both light and dark themes on the current window so
// System mode genuinely tracks live OS appearance changes via SetTheme(nil).
// When customize is non-nil it is called once on each theme before applying.
func ApplyCustom(mode int, customize func(*ui.Theme)) {
	c := ui.Current()
	if c == nil {
		return
	}
	light := LightTheme()
	dark := DarkTheme()
	if customize != nil {
		customize(light)
		customize(dark)
	}
	c.SetThemes(light, dark)
	switch mode {
	case Light:
		c.SetTheme(light)
	case Dark:
		c.SetTheme(dark)
	default:
		// nil tells MyGo to follow the OS appearance using SetThemes(light, dark).
		c.SetTheme(nil)
	}
}

// Apply applies the default Light/Dark/System theme to the current window.
func Apply(mode int) {
	ApplyCustom(mode, nil)
}

// SetTheme is an alias for Apply.
func SetTheme(mode int) {
	Apply(mode)
}

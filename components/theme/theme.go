package theme

import (
	_ "embed"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

//go:embed fonts/InterVariable.ttf
var interVariableTTF []byte

func init() {
	if err := ui.RegisterFont(interVariableTTF, "Inter Variable"); err != nil {
		panic(err)
	}
}

func applyMetrics(t *ui.Theme) {
	t.Font = FontSans
	t.FontSize = 13
	t.Radius = RadiusMD
	t.DisabledOpacity = 0.5
	t.FocusRingWidth = 1
	t.FocusRingOffset = -1
}

// LightTheme builds the default light *ui.Theme.
func LightTheme() *ui.Theme {
	t := ui.LightTheme()
	t.Background = s.Hex("#f5f5f5")
	t.Surface = s.Hex("#ffffff")
	t.SurfaceHover = s.Hex("#f3f3f3")
	t.SurfacePressed = s.Hex("#ebebeb")
	t.Border = s.Hex("#ebebeb")
	t.BorderStrong = s.Hex("#d8d8d8")
	t.Text = s.Hex("#1f1f1f")
	t.TextMuted = s.Hex("#666666")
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
	t.Background = s.Hex("#0a0a0a")
	t.Surface = s.Hex("#121212")
	t.SurfaceHover = s.Hex("#1e1e1e")
	t.SurfacePressed = s.Hex("#282828")
	t.Border = s.Hex("#232323")
	t.BorderStrong = s.Hex("#333333")
	t.Text = s.Hex("#ededed")
	t.TextMuted = s.Hex("#a3a3a3")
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
	// Draw menus in the window so they follow this window's light/dark palette
	// and StyleMenu tokens rather than the OS theme's native menu colors.
	c.SetMenuPresentation(ui.PopoverMenus)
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

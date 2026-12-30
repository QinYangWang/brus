package theme_test

import (
	"testing"

	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestThemeTokensDistinct(t *testing.T) {
	for _, tc := range []struct {
		name string
		mode int
		dark bool
	}{
		{"light", theme.Light, false},
		{"dark", theme.Dark, true},
	} {
		th := theme.Theme(tc.mode, tc.dark)
		if th.Background == th.Border {
			t.Fatalf("%s: Background equals Border (%v)", tc.name, th.Background)
		}
		if th.Surface == th.Border {
			t.Fatalf("%s: Surface equals Border (%v)", tc.name, th.Surface)
		}
		if th.Accent == th.AccentText {
			t.Fatalf("%s: Accent equals AccentText (%v)", tc.name, th.Accent)
		}
		if th.Radius != theme.RadiusMD {
			t.Fatalf("%s: Radius = %v, want %v", tc.name, th.Radius, theme.RadiusMD)
		}
	}
}

func TestApplyTracksSystemAppearance(t *testing.T) {
	mode := ui.NewSignal(theme.System)
	var isDark bool
	var bg s.Color
	v := ui.NewTester(func() {
		ui.Watch(mode.Get, func(m, _ int) {
			theme.Apply(m)
		})
		ui.Text(func() string {
			th := ui.Current().Theme()
			isDark = th.Dark
			bg = th.Background
			if th.Dark {
				return "dark"
			}
			return "light"
		})
	}, 200, 100)

	v.SetDark(false)
	v.Frame()
	if isDark || bg != s.Hex("#f5f5f5") {
		t.Fatalf("system light failed: dark=%v bg=%v", isDark, bg)
	}

	v.SetDark(true)
	v.Frame()
	if !isDark || bg != s.Hex("#0a0a0a") {
		t.Fatalf("system dark failed: dark=%v bg=%v", isDark, bg)
	}

	mode.Set(theme.Light)
	v.Frame()
	if isDark {
		t.Fatal("explicit Light ignored")
	}

	mode.Set(theme.Dark)
	v.Frame()
	if !isDark {
		t.Fatal("explicit Dark ignored")
	}

	v.SetDark(false)
	v.Frame()
	if !isDark {
		t.Fatal("explicit Dark should ignore OS change")
	}

	mode.Set(theme.System)
	v.Frame()
	if isDark {
		t.Fatal("returning to System did not follow OS light appearance")
	}

	v.SetDark(true)
	v.Frame()
	if !isDark {
		t.Fatal("returning to System did not follow OS dark appearance")
	}
}

package components

import (
	"sync"

	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/display"
	"github.com/QinYangWang/brus/components/lucide"
	"github.com/QinYangWang/brus/components/theme"
	"github.com/egoist/mygo/plugins/terminal"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// TerminalSession owns a MyGo Ghostty-backed terminal instance and its reactive
// title, directory, and exit metadata. Call Close when the owning tab or window
// is torn down.
type TerminalSession struct {
	Term     *terminal.Terminal
	Title    *ui.Signal[string]
	Dir      *ui.Signal[string]
	Exited   *ui.Signal[bool]
	ExitCode *ui.Signal[int]
	Err      string

	closeOnce sync.Once
	onClose   func()
}

// Close terminates the underlying terminal process and releases resources once.
func (t *TerminalSession) Close() {
	if t == nil {
		return
	}
	t.closeOnce.Do(func() {
		if t.Term != nil {
			t.Term.Close()
		}
		if t.onClose != nil {
			t.onClose()
		}
	})
}

// NewMockTerminalSession creates a TerminalSession without spawning a shell,
// useful in headless UI tests.
func NewMockTerminalSession(title, dir, errMsg string, onClose func()) *TerminalSession {
	return &TerminalSession{
		Title:    ui.NewSignal(title),
		Dir:      ui.NewSignal(dir),
		Exited:   ui.NewSignal(false),
		ExitCode: ui.NewSignal(0),
		Err:      errMsg,
		onClose:  onClose,
	}
}

func brusTerminalThemes() (light, dark *terminal.Theme) {
	light = terminal.LightTheme()
	light.Background = s.Hex("#ffffff")
	light.Foreground = s.Hex("#1f1f1f")
	light.Cursor = s.Hex("#1f1f1f")
	light.CursorText = s.Hex("#ffffff")

	dark = terminal.DarkTheme()
	dark.Background = s.Hex("#121212")
	dark.Foreground = s.Hex("#ededed")
	dark.Cursor = s.Hex("#ededed")
	dark.CursorText = s.Hex("#121212")
	return light, dark
}

// NewTerminalSession launches the user's login shell in dir using MyGo's pure-Go
// terminal plugin with Brus's light/dark theme colors.
func NewTerminalSession(dir string, onExit func(code int)) (*TerminalSession, error) {
	sess := &TerminalSession{
		Title:    ui.NewSignal(""),
		Dir:      ui.NewSignal(dir),
		Exited:   ui.NewSignal(false),
		ExitCode: ui.NewSignal(0),
	}
	light, dark := brusTerminalThemes()
	term, err := terminal.New(terminal.Options{
		Dir:              dir,
		ShellIntegration: true,
		Theme:            light,
		DarkTheme:        dark,
		Padding:          terminal.Padding{X: 16, Y: 10},
		PaddingColor:     terminal.PaddingBackground,
		OnTitle: func(title string) {
			sess.Title.Set(title)
		},
		OnDirChange: func(next string) {
			sess.Dir.Set(next)
		},
		OnExit: func(code int) {
			sess.ExitCode.Set(code)
			sess.Exited.Set(true)
			if onExit != nil {
				onExit(code)
			}
		},
	})
	if err != nil {
		sess.Err = err.Error()
		return nil, err
	}
	sess.Term = term
	return sess, nil
}

// TerminalPaneProps configures the embedded right-sidebar terminal view.
type TerminalPaneProps struct {
	Session         *TerminalSession
	FallbackTitle   string
	ExitedLabel     string
	RestartLabel    string
	PlaceholderText string
	OnRestart       func()
}

// TerminalPane renders a full-bleed terminal surface without a redundant inner
// header bar. When a process exits, a compact inline status strip appears so
// the user can restart immediately.
func TerminalPane(p TerminalPaneProps) {
	ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Background(s.Palette.Surface)).Children(func() {
		if p.Session != nil && p.Session.Term != nil {
			ui.Show(func() bool {
				return p.Session.Exited != nil && p.Session.Exited.Get()
			}, func() {
				ui.Row().Style(
					s.Width(s.Fill),
					s.Height(32),
					s.Padding(0, 14),
					s.Gap(8),
					s.Align(s.Center),
					s.Background(theme.Colors.Card),
				).Children(func() {
					ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(s.Palette.Warning), s.NoShrink(true))
					display.Text(p.ExitedLabel).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Grow(1))
					if p.OnRestart != nil && p.RestartLabel != "" {
						action.Button(p.RestartLabel, action.ButtonProps{Variant: action.Secondary, Size: action.SizeSM, Icon: lucide.Refresh}).OnClick(p.OnRestart)
					}
				})
				ui.Box().Style(s.Height(1), s.Width(s.Fill), s.Background(theme.Colors.BorderSubtle))
			})
			terminal.View(p.Session.Term).Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.MinHeight(0)).Focus()
			return
		}
		ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(24)).Children(func() {
			// Context-style hairline status card for unavailable/exited launch states.
			ui.Column().Style(
				s.Width(s.Fill), s.MaxWidth(320), s.Radius(6), s.BorderWidth(1), s.BorderColor(theme.Colors.BorderSubtle),
				s.Background(theme.Colors.Card), s.Padding(20), s.Align(s.Center), s.Gap(10),
			).Children(func() {
				display.IconMuted(lucide.Terminal, 20)
				title := func() string {
					if p.Session != nil && p.Session.Title != nil {
						if t := p.Session.Title.Get(); t != "" {
							return t
						}
					}
					return p.FallbackTitle
				}
				if t := title(); t != "" {
					display.Text(t).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text))
				}
				msg := p.PlaceholderText
				if p.Session != nil && p.Session.Err != "" {
					msg = p.Session.Err
				}
				if msg != "" {
					display.Text(msg).Selectable().Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				}
				if p.OnRestart != nil && p.RestartLabel != "" {
					action.Button(p.RestartLabel, action.ButtonProps{Variant: action.Secondary, Size: action.SizeSM, Icon: lucide.Refresh}).OnClick(p.OnRestart)
				}
			})
		})
	})
}

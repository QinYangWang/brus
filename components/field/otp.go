package field

import (
	"strconv"

	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// InputOTPProps configures InputOTP.
type InputOTPProps struct {
	Length   int
	Invalid  bool
	Disabled bool
}

// InputOTP renders a segmented one-time passcode input (6 slots by default).
func InputOTP(value *ui.Signal[string], props ...InputOTPProps) ui.Element {
	if value == nil {
		value = ui.NewSignal("")
	}
	var p InputOTPProps
	if len(props) > 0 {
		p = props[0]
	}
	length := p.Length
	if length <= 0 {
		length = 6
	}
	border := theme.Colors.BorderStrong
	if p.Invalid {
		border = theme.Colors.DangerBorder
	}
	return ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
		slotSigs := make([]*ui.Signal[string], length)
		slotEls := make([]*ui.TextInputElement, length)
		initRunes := []rune(value.Peek())
		for i := 0; i < length; i++ {
			ch := ""
			if i < len(initRunes) {
				ch = string(initRunes[i])
			}
			slotSigs[i] = ui.NewSignal(ch)
		}
		syncFromValue := func(v string) {
			runes := []rune(v)
			for i := 0; i < length; i++ {
				ch := ""
				if i < len(runes) {
					ch = string(runes[i])
				}
				if slotSigs[i].Peek() != ch {
					slotSigs[i].Set(ch)
				}
			}
		}
		rebuild := func() {
			var out []rune
			for i := 0; i < length; i++ {
				r := []rune(slotSigs[i].Peek())
				if len(r) > 0 {
					out = append(out, r[len(r)-1])
				}
			}
			value.Set(string(out))
		}
		for i := 0; i < length; i++ {
			i := i
			sig := slotSigs[i]
			inp := ui.TextInputBase(sig).OnTextKey(func(k ui.TextKey) bool {
				if k.Key == ui.KeyBackspace && sig.Peek() == "" && i > 0 && slotEls[i-1] != nil {
					slotEls[i-1].Focus()
					return true
				}
				if k.Key == ui.KeyLeft && i > 0 && slotEls[i-1] != nil {
					slotEls[i-1].Focus()
					return true
				}
				if k.Key == ui.KeyRight && i < length-1 && slotEls[i+1] != nil {
					slotEls[i+1].Focus()
					return true
				}
				return false
			})
			inp.Label("OTP "+strconv.Itoa(i+1)).Disabled(p.Disabled).Style(
				s.Width(36),
				s.Height(42),
				s.FontSize(16),
				s.FontWeight(s.Semibold),
				s.TextAlign(s.Center),
				s.Background(theme.Colors.ComponentOnContainerStrong),
				s.BorderWidth(1),
				s.BorderColor(border),
				s.Radius(theme.RadiusMD),
				theme.ShadowDefault,
				s.Focused(s.BorderColor(s.Palette.Focus)),
			)
			slotEls[i] = inp
			ui.Watch(sig.Get, func(cur, prev string) {
				if cur == prev {
					return
				}
				r := []rune(cur)
				if len(r) > 1 {
					for j := 0; j < len(r) && i+j < length; j++ {
						slotSigs[i+j].Set(string(r[j]))
					}
					next := min(length-1, i+len(r))
					if slotEls[next] != nil {
						slotEls[next].Focus()
					}
					rebuild()
					return
				}
				rebuild()
				if len(r) == 1 && i < length-1 && slotEls[i+1] != nil {
					slotEls[i+1].Focus()
				}
			})
		}
		ui.Watch(value.Get, func(v, _ string) {
			syncFromValue(v)
		})
	})
}

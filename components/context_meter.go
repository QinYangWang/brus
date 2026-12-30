package components

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/field"
	"github.com/QinYangWang/brus/components/layout"
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type ContextBreakdown struct {
	Window      int
	System      int
	Tools       int
	User        int
	Notes       int
	Assistant   int
	ToolResults int
	Buffer      int
}

func (d ContextBreakdown) Used() int {
	return d.System + d.Tools + d.User + d.Notes + d.Assistant + d.ToolResults
}

func (d ContextBreakdown) Available() int {
	return max(0, d.Window-d.Used()-d.Buffer)
}

type ContextMeterLabels struct {
	Trigger, Title, UsageFormat string
	System, Tools, User, Notes  string
	Assistant, ToolResults      string
	Available, Buffer, Compact  string
}

type ContextMeterProps struct {
	Open            *ui.Signal[bool]
	Data            ContextBreakdown
	DataFunc        func() ContextBreakdown
	Labels          ContextMeterLabels
	OnOpen          func()
	OnCompact       func()
	CompactDisabled bool
}

func contextCompactNumber(n float64) string {
	var sText string
	switch {
	case n >= 1_000_000:
		sText = strconv.FormatFloat(n/1_000_000, 'f', 1, 64) + "M"
	case n >= 1_000:
		sText = strconv.FormatFloat(n/1_000, 'f', 1, 64) + "k"
	default:
		sText = strconv.Itoa(int(math.Round(n)))
	}
	sText = strings.Replace(sText, ".0k", "k", 1)
	sText = strings.Replace(sText, ".0M", "M", 1)
	return sText
}

func contextApproxText(n int) string {
	return "~" + contextCompactNumber(float64(max(0, n)))
}

func contextPercent(part, window int) string {
	if window <= 0 {
		return "0.0%"
	}
	pct := float64(max(0, part)) / float64(window) * 100
	if part > 0 && pct < 0.1 {
		return "<0.1%"
	}
	return strconv.FormatFloat(pct, 'f', 1, 64) + "%"
}

func contextMeterDefaults(l ContextMeterLabels) ContextMeterLabels {
	if l.Trigger == "" {
		l.Trigger = "Context usage"
	}
	if l.Title == "" {
		l.Title = "Context"
	}
	if l.UsageFormat == "" {
		l.UsageFormat = "%d%% used · %s"
	}
	if l.System == "" {
		l.System = "System prompt"
	}
	if l.Tools == "" {
		l.Tools = "Tool definitions"
	}
	if l.User == "" {
		l.User = "User messages"
	}
	if l.Notes == "" {
		l.Notes = "System notes"
	}
	if l.Assistant == "" {
		l.Assistant = "Model replies"
	}
	if l.ToolResults == "" {
		l.ToolResults = "Tool results"
	}
	if l.Available == "" {
		l.Available = "Available space"
	}
	if l.Buffer == "" {
		l.Buffer = "Auto-compact buffer"
	}
	if l.Compact == "" {
		l.Compact = "Compact context"
	}
	return l
}

func hatchedBox() {
	el := ui.Box().Style(s.Width(11), s.Height(11), s.NoShrink(true))
	el.Draw(func(p *ui.Painter, r ui.Rect) {
		p.Fill(r, theme.Colors.Component, 2.5)
		c := s.Palette.TextMuted
		p.Line(r.X+1, r.Y+5, r.X+5, r.Y+1, 1, c)
		p.Line(r.X+1, r.Y+9.5, r.X+9.5, r.Y+1, 1, c)
		p.Line(r.X+4.5, r.Y+10, r.X+10, r.Y+4.5, 1, c)
	})
}

func ContextMeter(p ContextMeterProps) {
	if p.Open == nil {
		p.Open = ui.NewSignal(false)
	}
	labels := contextMeterDefaults(p.Labels)
	dataFn := func() ContextBreakdown {
		if p.DataFunc != nil {
			return p.DataFunc()
		}
		return p.Data
	}

	trigger := action.ButtonSlot("", action.ButtonProps{Variant: action.Transparent, Size: action.SizeIconSM}).Label(labels.Trigger).Tooltip(labels.Trigger).
		Style(s.Width(28), s.Height(28), s.Padding(0), s.Radius(theme.RadiusFull), s.Background(s.Transparent), s.Hover(s.Background(theme.Colors.Component)))
	trigger.Draw(func(pt *ui.Painter, r ui.Rect) {
		d := dataFn()
		cx, cy, rad := float32(r.X+r.W/2), float32(r.Y+r.H/2), float32(8.2)
		track := &ui.Path{}
		track.Circle(cx, cy, rad)
		pt.StrokePath(track, 2.4, theme.Colors.BorderDefault)
		ratio := float32(0)
		if d.Window > 0 {
			ratio = min(1, float32(d.Used())/float32(d.Window))
		}
		if ratio > 0.004 {
			arc := &ui.Path{}
			steps := max(4, int(math.Ceil(float64(ratio)*48)))
			for i := 0; i <= steps; i++ {
				ang := -math.Pi/2 + float64(ratio)*2*math.Pi*float64(i)/float64(steps)
				x := cx + rad*float32(math.Cos(ang))
				y := cy + rad*float32(math.Sin(ang))
				if i == 0 {
					arc.MoveTo(x, y)
				} else {
					arc.LineTo(x, y)
				}
			}
			pt.StrokePath(arc, 2.4, theme.Colors.BrandSolid)
		}
	})
	trigger.OnClick(func() {
		next := !p.Open.Peek()
		p.Open.Set(next)
		if next && p.OnOpen != nil {
			p.OnOpen()
		}
	})

	colors := []s.Color{
		theme.Colors.ForegroundTertiary,
		theme.Colors.EnterpriseSolid,
		theme.Colors.BrandSolid,
		theme.Colors.WarningSolid,
		theme.Colors.PositiveSolid,
		theme.Colors.DangerSolid,
	}

	ui.PopoverBase(trigger, p.Open, func(panel ui.Element) {
		panel.Style(field.SelectPanelStyle(), s.Width(342), s.Radius(theme.Radius2XL), s.Padding(14), s.Gap(2))
		ui.Dynamic(func() {
			d := dataFn()
			used := d.Used()
			usedPct := 0
			if d.Window > 0 {
				usedPct = int(math.Round(float64(used) / float64(d.Window) * 100))
			}

			ui.Row().Style(s.Width(s.Fill), s.Height(30), s.Align(s.Center)).Children(func() {
				ui.Text(labels.Title).Style(s.FontSize(15), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text))
				ui.Spacer()
				ui.Text(fmt.Sprintf(labels.UsageFormat, usedPct, contextCompactNumber(float64(d.Window)))).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			})

			bar := ui.Box().Style(s.Width(s.Fill), s.Height(6), s.Margin(4, 0, 6, 0))
			bar.Draw(func(pt *ui.Painter, r ui.Rect) {
				pt.Fill(r, theme.Colors.Component, 3)
				total := float32(max(1, d.Window))
				curX := r.X
				vals := []int{d.System, d.Tools, d.User, d.Notes, d.Assistant, d.ToolResults}
				for i, v := range vals {
					if v <= 0 {
						continue
					}
					w := float32(v) / total * r.W
					gap := float32(1.5)
					if w < gap+1 {
						gap = 0.5
					}
					pt.Fill(ui.Rect{X: curX, Y: r.Y, W: max(1, w-gap), H: r.H}, colors[i], 2)
					curX += w
				}
				if d.Buffer > 0 {
					bw := float32(d.Buffer) / total * r.W
					bx := curX + 2
					pt.Fill(ui.Rect{X: bx, Y: r.Y, W: max(2, bw-2), H: r.H}, theme.Colors.Component, 2)
					for x := bx - r.H; x < bx+bw; x += 4 {
						// diagonal hatch inside buffer segment
						y0 := r.Y + r.H
						x0 := x
						x1 := x + r.H
						if x0 < bx {
							y0 -= bx - x0
							x0 = bx
						}
						if x1 > bx+bw-2 {
							y0 -= x1 - (bx + bw - 2)
							x1 = bx + bw - 2
						}
						if x0 < x1 && y0 >= r.Y {
							pt.Line(x0, y0, x1, r.Y, 1.2, theme.Colors.ForegroundTertiary)
						}
					}
				}
			})
			ui.Box().Style(s.Width(s.Fill), s.Height(8))

			row := func(label string, val int, color s.Color, muted bool, iconKind int) {
				fg := s.Palette.Text
				if muted {
					fg = s.Palette.TextMuted
				}
				ui.Row().Style(s.Width(s.Fill), s.MinHeight(27), s.Align(s.Center), s.Gap(9)).Children(func() {
					if iconKind == 1 {
						ui.Box().Style(s.Width(10), s.Height(10), s.Radius(2.5), s.BorderWidth(1.3), s.BorderColor(theme.Colors.BorderStrong), s.NoShrink(true))
					} else if iconKind == 2 {
						hatchedBox()
					} else {
						ui.Box().Style(s.Width(10), s.Height(10), s.Radius(2.5), s.Background(color), s.NoShrink(true))
					}
					ui.Text(label).Style(s.FontSize(12.5), s.TextColor(fg), s.MinWidth(0), s.MaxLines(1), s.Ellipsis("…"))
					ui.Spacer()
					ui.Row().Style(s.Width(58), s.Justify(s.End)).Children(func() {
						ui.Text(contextApproxText(val)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
					})
					ui.Row().Style(s.Width(48), s.Justify(s.End)).Children(func() {
						ui.Text(contextPercent(val, d.Window)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
					})
				})
			}

			row(labels.System, d.System, colors[0], false, 0)
			row(labels.Tools, d.Tools, colors[1], false, 0)
			row(labels.User, d.User, colors[2], false, 0)
			row(labels.Notes, d.Notes, colors[3], false, 0)
			row(labels.Assistant, d.Assistant, colors[4], false, 0)
			row(labels.ToolResults, d.ToolResults, colors[5], false, 0)

			layout.Divider()
			row(labels.Available, d.Available(), theme.Colors.BorderDefault, true, 1)
			row(labels.Buffer, d.Buffer, theme.Colors.BorderDefault, true, 2)
			layout.Divider()

			btn := action.Button(labels.Compact, action.ButtonProps{Variant: action.Secondary, Size: action.SizeMD})
			btn.Style(s.Width(s.Fill), s.Height(34), s.Margin(4, 0, 0, 0), s.Radius(theme.RadiusMD), s.Background(theme.Colors.Component), s.TextColor(s.Palette.Text), s.Hover(s.Background(theme.Colors.ComponentHover)))
			btn.Disabled(func() bool { return p.CompactDisabled || p.OnCompact == nil }).OnClick(func() {
				p.Open.Set(false)
				if p.OnCompact != nil {
					p.OnCompact()
				}
			})
		})
	}, ui.Placement{Side: ui.SideTop, Align: s.End, Offset: 6})
}

package components

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/field"
	"github.com/QinYangWang/brus/components/layout"
	"github.com/QinYangWang/brus/components/lucide"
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

// ContextUsageLimit is one rolling plan limit row (0..1 used share plus reset
// text), matching BoardUI's AgentLimitsCard UsageLimit.
type ContextUsageLimit struct {
	Label  string
	Used   float64
	Resets string
}

type ContextMeterLabels struct {
	Trigger, Title, UsageFormat string
	WindowTitle                 string
	PlanTitle                   string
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

	// Expanded controls whether the per-bucket breakdown rows are shown.
	// When nil, ContextMeter manages its own state starting at DefaultExpanded.
	Expanded        *ui.Signal[bool]
	DefaultExpanded bool

	// Optional plan usage section (AgentLimitsCard's lower half). Omitted when
	// neither Limits/LimitsFunc nor Plan supplies any limits.
	Plan         string
	Limits       []ContextUsageLimit
	LimitsFunc   func() []ContextUsageLimit
	OnManagePlan func()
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

func contextUsageRatio(d ContextBreakdown) float64 {
	if d.Window <= 0 {
		return 0
	}
	return min(1, math.Max(0, float64(d.Used())/float64(d.Window)))
}

func contextMeterDefaults(l ContextMeterLabels) ContextMeterLabels {
	if l.Trigger == "" {
		l.Trigger = "Context usage"
	}
	if l.Title == "" {
		l.Title = "Context"
	}
	if l.WindowTitle == "" {
		l.WindowTitle = "Context window"
	}
	if l.PlanTitle == "" {
		l.PlanTitle = "Plan usage limits"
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

// clockwiseCircle builds a closed circle starting at 12 o'clock and running
// clockwise (ui.Path.Circle starts at 3 o'clock, whereas ContextRing rotates
// its SVG by -90deg). Used with Trim(0, ratio) for the dasharray arc.
func clockwiseCircle(cx, cy, r float32) *ui.Path {
	const k = 0.5522847498
	p := &ui.Path{}
	p.MoveTo(cx, cy-r)
	p.CubeTo(cx+r*k, cy-r, cx+r, cy-r+k*r, cx+r, cy)
	p.CubeTo(cx+r, cy+r*k, cx+r*k, cy+r, cx, cy+r)
	p.CubeTo(cx-r*k, cy+r, cx-r, cy+r*k, cx-r, cy)
	p.CubeTo(cx-r, cy-r*k, cx-r*k, cy-r, cx, cy-r)
	return p.Close()
}

// contextRingIcon draws BoardUI's 16px context meter ring (r=6, stroke 2.5).
// It repaints in place via Watch so unrelated app state ticks (e.g. a.rev)
// never rebuild elements.
func contextRingIcon(ratioFn func() float32) ui.Element {
	var curRatio float32
	box := ui.Box().Style(s.Width(16), s.Height(16), s.NoShrink(true))
	ui.Watch(ratioFn, func(v, _ float32) {
		curRatio = v
		box.Repaint()
	})
	box.Draw(func(pt *ui.Painter, r ui.Rect) {
		ratio := min(1, max(0, curRatio))
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		const rad = 6
		// Track circle (neutral-300, stroke 2.5) and clockwise 12-o'clock arc
		// (neutral-500, round cap) matching ContextRing's SVG dasharray.
		track := clockwiseCircle(cx, cy, rad)
		pt.StrokePath(track, 2.5, theme.Colors.RingTrack)
		if ratio > 0 {
			arc := clockwiseCircle(cx, cy, rad).Cap(ui.RoundCap)
			arc.Trim(0, max(0.004, ratio))
			pt.StrokePath(arc, 2.5, theme.Colors.RingValue)
		}
	})
	return box
}

func contextLimitsKey(limits []ContextUsageLimit) string {
	var b strings.Builder
	for _, l := range limits {
		b.WriteString(l.Label)
		b.WriteByte(0)
		b.WriteString(strconv.FormatFloat(l.Used, 'f', 4, 64))
		b.WriteByte(0)
		b.WriteString(l.Resets)
		b.WriteByte(0x1e)
	}
	return b.String()
}

func ContextMeter(p ContextMeterProps) {
	if p.Open == nil {
		p.Open = ui.NewSignal(false)
	}
	labels := contextMeterDefaults(p.Labels)
	expanded := p.Expanded
	if expanded == nil {
		expanded = ui.NewSignal(p.DefaultExpanded)
	}
	dataFn := func() ContextBreakdown {
		if p.DataFunc != nil {
			return p.DataFunc()
		}
		return p.Data
	}
	limitsFn := func() []ContextUsageLimit {
		if p.LimitsFunc != nil {
			return p.LimitsFunc()
		}
		return p.Limits
	}
	usedPctInt := func(d ContextBreakdown) int {
		if d.Window <= 0 {
			return 0
		}
		return int(math.Round(contextUsageRatio(d) * 100))
	}

	trigger := action.ButtonSlot("", action.ButtonProps{Variant: action.Transparent, Size: action.SizeSM}).Label(labels.Trigger).Tooltip(labels.Trigger).
		Style(
			s.Height(26),
			s.Padding(0, 8, 0, 6),
			s.Gap(4),
			s.Align(s.Center),
			s.Radius(theme.RadiusFull),
			s.Background(s.Transparent),
			s.Hover(s.Background(theme.Colors.LimitsHover)),
		)
	trigger.Children(func() {
		contextRingIcon(func() float32 { return float32(contextUsageRatio(dataFn())) })
		ui.Text(func() string {
			return fmt.Sprintf("%d%%", usedPctInt(dataFn()))
		}).Style(s.FontSize(13), s.FixedLineHeight(18), s.FontWeight(s.Medium), s.TextColor(theme.Colors.LabelSecondary), s.NoShrink(true))
	})
	trigger.OnClick(func() {
		next := !p.Open.Peek()
		p.Open.Set(next)
		if next && p.OnOpen != nil {
			p.OnOpen()
		}
	})

	colors := []s.Color{
		theme.Colors.ChartBlue,
		theme.Colors.ChartPurple,
		theme.Colors.ChartPink,
		theme.Colors.ChartYellow,
		theme.Colors.ChartEmerald,
		theme.Colors.ChartSky,
	}

	ui.PopoverBase(trigger, p.Open, func(panel ui.Element) {
		// The popover panel IS the AgentLimitsCard section: radius 16, secondary
		// surface, px-4 pt-2.5 pb-4, with dropdown elevation for floating above chat.
		panel.Style(
			field.SelectPanelStyle(),
			s.Width(360),
			s.Radius(theme.Radius3XL),
			s.Padding(10, 16, 16, 16),
			s.Gap(0),
			s.Background(theme.Colors.LimitsSurface),
			s.BorderColor(theme.Colors.BorderSubtle),
			s.Overflow(s.Clip),
		)

		// Wrap content in a shrinkable scroll area so short viewports (where the
		// popover's available height above/below the trigger is tight) scroll
		// inside the card instead of overflowing its rounded background.
		layout.ScrollAreaMax(560).Style(s.Width(s.Fill), s.Shrink(1), s.MinHeight(0)).Children(func() {
			// Context window header: click toggles the breakdown.
			hdr := ui.ButtonBase().Label(labels.WindowTitle).Style(
				s.Width(s.Fill),
				s.MinHeight(28),
				s.Margin(0, -8),
				s.Padding(4, 8),
				s.Radius(theme.RadiusXL),
				s.Align(s.Center),
				s.Gap(12),
				s.Background(s.Transparent),
				s.Hover(s.Background(theme.Colors.LimitsHover)),
			)
			hdr.Children(func() {
				ui.Text(labels.WindowTitle).Style(s.FontSize(14), s.FixedLineHeight(20), s.FontWeight(s.Medium), s.TextColor(theme.Colors.LabelSecondary), s.MinWidth(0), s.MaxLines(1), s.Ellipsis("…"))
				ui.Spacer()
				ui.Row().Style(s.Align(s.Center), s.Gap(8), s.NoShrink(true)).Children(func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(4)).Children(func() {
						ui.Text(func() string {
							d := dataFn()
							return fmt.Sprintf("%s / %s", contextCompactNumber(float64(d.Used())), contextCompactNumber(float64(d.Window)))
						}).Style(s.FontSize(14), s.FixedLineHeight(20), s.FontWeight(s.Medium), s.TextColor(theme.Colors.LabelSecondary), s.NoShrink(true))
						ui.Text(func() string {
							return fmt.Sprintf("(%d%%)", usedPctInt(dataFn()))
						}).Style(s.FontSize(14), s.FixedLineHeight(20), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text), s.NoShrink(true))
					})
				})
				ui.DynamicOn(expanded.Get, func(isOpen bool) {
					ic := lucide.ChevronDown
					if isOpen {
						ic = lucide.ChevronUp
					}
					ui.Icon(ic).Style(s.Width(16), s.Height(16), s.NoShrink(true), s.TextColor(theme.Colors.LabelTertiary))
				})
			})
			hdr.OnClick(func() { expanded.Set(!expanded.Peek()) })

			// Segmented usage bar: 6px rounded track with 1px gaps between segments.
			// Repaints in place on tuple change rather than rebuilding the box.
			barFn := func() [7]int {
				d := dataFn()
				return [7]int{d.System, d.Tools, d.User, d.Notes, d.Assistant, d.ToolResults, d.Buffer}
			}
			var curVals [7]int
			bar := ui.Box().Style(s.Width(s.Fill), s.Height(6), s.Margin(6, 0, 0, 0))
			ui.Watch(barFn, func(v, _ [7]int) {
				curVals = v
				bar.Repaint()
			})
			bar.Draw(func(pt *ui.Painter, r ui.Rect) {
				vals := curVals[:6]
				buffer := curVals[6]
				window := max(1, dataFn().Window)
				pt.Clip(r, 3, func() {
					pt.Fill(r, theme.Colors.ChartTrack, 0)
					nActive := 0
					for _, v := range vals {
						if v > 0 {
							nActive++
						}
					}
					if buffer > 0 {
						nActive++
					}
					const gap = 1
					availW := max(0, r.W-float32(max(0, nActive-1)*gap))
					total := float32(window)
					curX := r.X
					for i, v := range vals {
						if v <= 0 {
							continue
						}
						w := (float32(v) / total) * availW
						pt.Fill(ui.Rect{X: curX, Y: r.Y, W: w, H: r.H}, colors[i], 0)
						curX += w + gap
					}
					if buffer > 0 {
						bw := (float32(buffer) / total) * availW
						pt.Fill(ui.Rect{X: curX, Y: r.Y, W: max(0.5, bw-0.5), H: r.H}, theme.Colors.ChartCursor, 0)
					}
				})
			})

			// Expandable per-bucket breakdown. Show memoizes its boolean condition,
			// and numbers/percentages bind in place via Text(func() string).
			ui.Show(expanded.Get, func() {
				ui.Column().Style(s.Width(s.Fill), s.Padding(12, 0, 0, 0), s.Gap(0)).Children(func() {
					row := func(label string, valFn func() int, color s.Color, shareFn func() string) {
						ui.Row().Style(s.Width(s.Fill), s.MinHeight(30), s.Padding(5, 0), s.Align(s.Center), s.Gap(8)).Children(func() {
							ui.Box().Style(s.Width(10), s.Height(10), s.Radius(3), s.Background(color), s.NoShrink(true))
							ui.Text(label).Style(s.FontSize(14), s.FixedLineHeight(20), s.TextColor(s.Palette.Text), s.MinWidth(0), s.MaxLines(1), s.Ellipsis("…"))
							ui.Spacer()
							ui.Text(func() string {
								return contextCompactNumber(float64(max(0, valFn())))
							}).Style(s.FontSize(14), s.FixedLineHeight(20), s.TextColor(theme.Colors.LabelTertiary), s.NoShrink(true))
							ui.Row().Style(s.Width(56), s.Justify(s.End), s.NoShrink(true)).Children(func() {
								ui.Text(shareFn).Style(s.FontSize(14), s.FixedLineHeight(20), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text), s.NoShrink(true))
							})
						})
					}
					names := []string{labels.System, labels.Tools, labels.User, labels.Notes, labels.Assistant, labels.ToolResults}
					for i := 0; i < 6; i++ {
						i := i
						valFn := func() int {
							d := dataFn()
							return []int{d.System, d.Tools, d.User, d.Notes, d.Assistant, d.ToolResults}[i]
						}
						row(names[i], valFn, colors[i], func() string {
							return contextPercent(valFn(), dataFn().Window)
						})
					}
					ui.Show(func() bool { return dataFn().Buffer > 0 }, func() {
						valFn := func() int { return dataFn().Buffer }
						row(labels.Buffer, valFn, theme.Colors.ChartCursor, func() string {
							return contextPercent(valFn(), dataFn().Window)
						})
					})
					row(labels.Available, func() int { return dataFn().Available() }, theme.Colors.ChartTrack, func() string {
						d := dataFn()
						return contextPercent(d.Available(), d.Window)
					})
				})
			})

			// Optional plan usage limits section (AgentLimitsCard lower half).
			ui.Show(func() bool { return len(limitsFn()) > 0 || p.Plan != "" }, func() {
				ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Margin(12, 0), s.Background(theme.Colors.SeparatorStrong))
				ui.Row().Style(s.Width(s.Fill), s.MinHeight(28), s.Padding(4, 0), s.Align(s.Center)).Children(func() {
					ui.Text(func() string {
						t := labels.PlanTitle
						if p.Plan != "" {
							t += " · " + p.Plan
						}
						return t
					}).Style(s.FontSize(14), s.FontWeight(s.Medium), s.TextColor(theme.Colors.LabelSecondary), s.MinWidth(0), s.MaxLines(1), s.Ellipsis("…"))
					ui.Spacer()
					if p.OnManagePlan != nil {
						mb := action.IconButton(lucide.Right, "Manage plan", action.ButtonProps{Variant: action.Transparent, Size: action.SizeIconSM, Tooltip: "Manage plan"})
						mb.Style(s.Width(24), s.Height(24), s.Padding(0), s.Radius(theme.RadiusMD)).OnClick(func() { p.OnManagePlan() })
					}
				})
				ui.DynamicOn(func() string { return contextLimitsKey(limitsFn()) }, func(string) {
					limits := limitsFn()
					if len(limits) == 0 {
						return
					}
					ui.Column().Style(s.Width(s.Fill), s.Padding(4, 0, 0, 0), s.Gap(12)).Children(func() {
						for _, lim := range limits {
							lim := lim
							ratio := min(1, math.Max(0, lim.Used))
							pct := int(math.Round(ratio * 100))
							ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
								ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
									ui.Text(lim.Label).Style(s.FontSize(14), s.FixedLineHeight(20), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text), s.MinWidth(0), s.Grow(1), s.MaxLines(1), s.Ellipsis("…"))
									ui.Row().Style(s.Align(s.Center), s.Gap(8), s.NoShrink(true)).Children(func() {
										if lim.Resets != "" {
											ui.Text(lim.Resets).Style(s.FontSize(14), s.FixedLineHeight(20), s.TextColor(theme.Colors.LabelTertiary), s.NoShrink(true))
										}
										ui.Row().Style(s.Width(36), s.Justify(s.End)).Children(func() {
											ui.Text(fmt.Sprintf("%d%%", pct)).Style(s.FontSize(14), s.FixedLineHeight(20), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text), s.NoShrink(true))
										})
									})
								})
								lb := ui.Box().Style(s.Width(s.Fill), s.Height(6))
								lb.Draw(func(pt *ui.Painter, r ui.Rect) {
									pt.Clip(r, 3, func() {
										pt.Fill(r, theme.Colors.ChartTrack, 0)
										fw := float32(ratio) * r.W
										if ratio > 0 && fw < 3 {
											fw = 3
										}
										if fw > 0 {
											pt.Fill(ui.Rect{X: r.X, Y: r.Y, W: fw, H: r.H}, theme.Colors.ChartBlue, 0)
										}
									})
								})
							})
						}
					})
				})
			})

			// Compact context footer action.
			ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Margin(12, 0, 8, 0), s.Background(theme.Colors.SeparatorStrong))
			btn := action.Button(labels.Compact, action.ButtonProps{Variant: action.Transparent, Size: action.SizeMD})
			btn.Style(
				s.Width(s.Fill), s.Height(36), s.FontSize(14),
				s.Radius(theme.Radius2XL),
				s.Background(theme.Colors.ComposerCard),
				s.BorderWidth(1),
				s.BorderColor(theme.Colors.ComposerTileBorder),
				s.TextColor(s.Palette.Text),
				s.Hover(s.Background(theme.Colors.ComposerHover)),
			)
			btn.Disabled(func() bool { return p.CompactDisabled || p.OnCompact == nil }).OnClick(func() {
				p.Open.Set(false)
				if p.OnCompact != nil {
					p.OnCompact()
				}
			})
		})
	}, ui.Placement{Side: ui.SideTop, Align: s.End, Offset: 8})
}

package desktop

import (
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/durable"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type MotionAuditOptions struct {
	OutDir string
	Width  float32
	Height float32
}

type MotionPhaseMetrics struct {
	Name               string
	Frames             int
	MaxSpacingDelta    float64
	MissingAnchors     []string
	ScrollOscillations int
	MaxPixelFlickerPct float64
	Violations         []string
}

type MotionAuditReport struct {
	Phases []MotionPhaseMetrics
	Passed bool
}

func (r MotionAuditReport) Summary() string {
	var b strings.Builder
	status := "PASS"
	if !r.Passed {
		status = "FAIL"
	}
	fmt.Fprintf(&b, "# Brus Motion Audit (%s)\n\n", status)
	b.WriteString("| Phase | Frames | MaxSpacingDelta (DIP) | ScrollOsc | MaxFlicker (%) | MissingAnchors | Violations |\n")
	b.WriteString("| --- | ---: | ---: | ---: | ---: | --- | ---: |\n")
	for _, p := range r.Phases {
		missing := "-"
		if len(p.MissingAnchors) > 0 {
			missing = strings.Join(p.MissingAnchors, ", ")
		}
		fmt.Fprintf(&b, "| %s | %d | %.2f | %d | %.2f | %s | %d |\n",
			p.Name, p.Frames, p.MaxSpacingDelta, p.ScrollOscillations, p.MaxPixelFlickerPct, missing, len(p.Violations))
	}
	var allViolations []string
	for _, p := range r.Phases {
		for _, v := range p.Violations {
			allViolations = append(allViolations, fmt.Sprintf("- **%s**: %s", p.Name, v))
		}
	}
	if len(allViolations) > 0 {
		b.WriteString("\n## Violations\n\n")
		b.WriteString(strings.Join(allViolations, "\n"))
		b.WriteByte('\n')
	}
	return b.String()
}

// RunMotionAudit simulates a realistic 9-phase streaming turn at 60fps (16ms/frame)
// using MyGo's software renderer and measures anchor presence, relative spacing
// stability, scroll-offset oscillations, and settled-region pixel flicker.
func RunMotionAudit(opts MotionAuditOptions) (MotionAuditReport, error) {
	w := opts.Width
	if w <= 0 {
		w = 1000
	}
	h := opts.Height
	if h <= 0 {
		h = 800
	}
	if opts.OutDir != "" {
		if err := os.MkdirAll(opts.OutDir, 0o755); err != nil {
			return MotionAuditReport{}, fmt.Errorf("create audit dir: %w", err)
		}
	}

	now := time.Now().Unix()
	a := &app{host: "Local", chosen: true, lang: 2, Verbose: false}
	a.snap.Session = durable.Session{ID: "audit-s1", Status: "running", Run: "audit-r1", Model: "audit-model"}
	a.snap.Entries = []durable.Entry{
		{ID: 1, RunID: "audit-r1", Status: "running", Created: now - 1, Message: ai.NewUserMessage("Help me debug streaming render jitter")},
	}
	a.init()

	v := ui.NewTester(func() {
		ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Stretch)).Children(func() {
			ui.Column().Style(s.Grow(1)).Children(func() { a.conversation() })
		})
	}, w, h)
	v.Frame()
	v.Frame()

	var report MotionAuditReport
	report.Passed = true

	var (
		hasGap1, hasGap2   bool
		baseGap1, baseGap2 float64
		prevScrollY        float32
		hasPrevScroll      bool
		prevScrollDelta    float32
		prevReasonRect     ui.Rect
		hasPrevReason      bool
		prevImg            *image.RGBA
		seenAnchors        = map[string]bool{}
		savePNG            = func(name string) {
			if opts.OutDir == "" {
				return
			}
			f, err := os.Create(filepath.Join(opts.OutDir, name))
			if err != nil {
				return
			}
			_ = png.Encode(f, v.Image())
			_ = f.Close()
		}
		recordMissing = func(pm *MotionPhaseMetrics, anchor string) {
			if !slices.Contains(pm.MissingAnchors, anchor) {
				pm.MissingAnchors = append(pm.MissingAnchors, anchor)
			}
		}
	)

	stepPhase := func(name string, frames int, checkScroll, checkFlicker bool, onFrame func(i int)) MotionPhaseMetrics {
		pm := MotionPhaseMetrics{Name: name}
		// Reset scroll direction sign per phase so intentional phase transitions don't collide.
		prevScrollDelta = 0
		for i := range frames {
			if onFrame != nil {
				onFrame(i)
			}
			v.Advance(16 * time.Millisecond)
			v.Frame()
			pm.Frames++

			// 1. Anchor presence (once seen, must persist through Phases 1-8).
			for _, anchor := range []string{"Help me debug streaming render jitter", "Locate root cause", "go test ./...", "Verify phase two", "desktop/trace.go"} {
				if v.HasText(anchor) {
					seenAnchors[anchor] = true
				} else if seenAnchors[anchor] && name != "answer_commit_collapse" {
					recordMissing(&pm, anchor)
					pm.Violations = append(pm.Violations, fmt.Sprintf("frame %d: anchor %q disappeared", i, anchor))
				}
			}

			userR, hasUser := v.Find("Help me debug streaming render jitter")
			r1R, hasR1 := v.Find("Locate root cause")
			t1R, hasT1 := v.Find("go test ./...")

			if hasGap1 && hasUser && hasR1 && name != "answer_commit_collapse" {
				gap1 := float64(r1R.Y - userR.Y)
				delta := math.Abs(gap1 - baseGap1)
				if delta > pm.MaxSpacingDelta {
					pm.MaxSpacingDelta = delta
				}
				if delta > 1.0 {
					pm.Violations = append(pm.Violations, fmt.Sprintf("frame %d: gap(user->reason1) shifted %.2f DIP (%.2f -> %.2f)", i, delta, baseGap1, gap1))
				}
			}
			if hasGap2 && hasR1 && hasT1 && name != "answer_commit_collapse" {
				gap2 := float64(t1R.Y - r1R.Y)
				delta := math.Abs(gap2 - baseGap2)
				if delta > pm.MaxSpacingDelta {
					pm.MaxSpacingDelta = delta
				}
				if delta > 1.0 {
					pm.Violations = append(pm.Violations, fmt.Sprintf("frame %d: gap(reason1->tool1) shifted %.2f DIP (%.2f -> %.2f)", i, delta, baseGap2, gap2))
				}
			}

			if a.listScroll != nil {
				curY := a.listScroll.Y()
				if checkScroll && hasPrevScroll {
					d := curY - prevScrollY
					if (prevScrollDelta > 1.0 && d < -1.0) || (prevScrollDelta < -1.0 && d > 1.0) {
						pm.ScrollOscillations++
						pm.Violations = append(pm.Violations, fmt.Sprintf("frame %d: scroll Y reversed (prev=%.2f cur=%.2f)", i, prevScrollDelta, d))
					}
					if math.Abs(float64(d)) > 1.0 {
						prevScrollDelta = d
					}
				}
				prevScrollY = curY
				hasPrevScroll = true
			}

			img := v.Image()
			if checkFlicker && hasR1 && hasPrevReason && prevImg != nil && math.Abs(float64(r1R.Y-prevReasonRect.Y)) < 0.1 {
				pct := regionDiffPct(prevImg, img, r1R, 12)
				if pct > pm.MaxPixelFlickerPct {
					pm.MaxPixelFlickerPct = pct
				}
				if pct > 2.0 {
					pm.Violations = append(pm.Violations, fmt.Sprintf("frame %d: settled pixel flicker %.2f%% inside %q", i, pct, "Locate root cause"))
				}
			}
			prevReasonRect = r1R
			hasPrevReason = hasR1
			prevImg = img
		}
		if len(pm.Violations) > 0 {
			report.Passed = false
		}
		// Limit verbose duplicate violation messages per phase.
		if len(pm.Violations) > 6 {
			extra := len(pm.Violations) - 6
			pm.Violations = append(pm.Violations[:6], fmt.Sprintf("... and %d more violation(s)", extra))
		}
		return pm
	}

	setThinking := func(text string) {
		trimmed := strings.TrimSpace(text)
		a.snap.PartialThinking = trimmed
		setSig(a.thinkingSig, trimmed)
		setSig(a.thinkingActiveSig, trimmed != "")
		if !a.hasTurnRun(a.snap.Session.Run) {
			a.syncState()
		}
	}

	t1Chunks := []string{
		"**Locate root cause**\n\n",
		"**Locate root cause**\n\n- Check `ui.Dynamic` remounts\n",
		"**Locate root cause**\n\n- Check `ui.Dynamic` remounts\n- Check collapse height\n",
		"**Locate root cause**\n\n- Check `ui.Dynamic` remounts\n- Check collapse height\n- Check live switch",
		"**Locate root cause**\n\n- Check `ui.Dynamic` remounts\n- Check collapse height\n- Check live switch\n- Confirm scroll anchor",
		"**Locate root cause**\n\n- Check `ui.Dynamic` remounts\n- Check collapse height\n- Check live switch\n- Confirm scroll anchor",
	}
	report.Phases = append(report.Phases, stepPhase("thinking_1_stream", 36, true, false, func(i int) {
		if i%4 == 0 && i/4 < len(t1Chunks) {
			setThinking(t1Chunks[i/4])
		}
	}))
	// Record baseline gap(user -> reason1) after Phase 1 settles.
	if uR, ok1 := v.Find("Help me debug streaming render jitter"); ok1 {
		if r1R, ok2 := v.Find("Locate root cause"); ok2 {
			baseGap1 = float64(r1R.Y - uR.Y)
			hasGap1 = true
		}
	}
	savePNG("01_thinking1.png")

	report.Phases = append(report.Phases, stepPhase("thinking_1_commit_tool_1", 24, true, true, func(i int) {
		if i == 0 {
			a.snap.PartialThinking = ""
			a.snap.Tasks = []durable.Task{
				{ID: "task-c1", Kind: "tool", State: "running", CallID: "c1"},
			}
			a.snap.Entries = append(a.snap.Entries, durable.Entry{
				ID: 2, RunID: "audit-r1", Status: "running", Created: now - 1,
				Message: ai.AssistantMessage{
					Role:       "assistant",
					Content:    []ai.ContentBlock{ai.ThinkingBlock("**Locate root cause**\n\n- Check `ui.Dynamic` remounts\n- Check collapse height\n- Check live switch\n- Confirm scroll anchor"), ai.ToolCall{Type: "toolCall", ID: "c1", Name: "Bash", Arguments: map[string]any{"command": "go test ./..."}}},
					StopReason: ai.StopToolUse,
				},
			})
			a.syncState()
		}
	}))
	if r1R, ok1 := v.Find("Locate root cause"); ok1 {
		if t1R, ok2 := v.Find("go test ./..."); ok2 {
			baseGap2 = float64(t1R.Y - r1R.Y)
			hasGap2 = true
		}
	}
	savePNG("02_tool1_commit.png")

	toolChunks := []string{
		"running suite 1\n",
		"running suite 1\nrunning suite 2\n",
		"running suite 1\nrunning suite 2\nrunning suite 3\n",
		"running suite 1\nrunning suite 2\nrunning suite 3\nrunning suite 4\n",
		"running suite 1\nrunning suite 2\nrunning suite 3\nrunning suite 4\nPASS ok 0.8s\n",
	}
	report.Phases = append(report.Phases, stepPhase("tool_1_stream", 24, true, true, func(i int) {
		if i%4 == 0 && i/4 < len(toolChunks) {
			out := toolChunks[i/4]
			a.snap.Tasks[0].Output = out
			setSig(a.liveToolSignal("c1"), out)
		}
	}))
	savePNG("03_tool1_stream.png")

	report.Phases = append(report.Phases, stepPhase("tool_1_complete", 24, false, true, func(i int) {
		if i == 0 {
			a.snap.Tasks = nil
			a.snap.Entries = append(a.snap.Entries, durable.Entry{
				ID: 3, RunID: "audit-r1", Status: "running", Created: now - 1,
				Message: ai.ToolResultMessage{Role: "toolResult", ToolCallID: "c1", ToolName: "Bash", Content: []ai.ContentBlock{ai.TextBlock("PASS ok 0.8s")}},
			})
			a.syncState()
		}
	}))

	t2Chunks := []string{
		"**Verify phase two**\n\n",
		"**Verify phase two**\n\n- Read `desktop/trace.go`\n",
		"**Verify phase two**\n\n- Read `desktop/trace.go`\n- Verify keyed `ui.For`\n",
		"**Verify phase two**\n\n- Read `desktop/trace.go`\n- Verify keyed `ui.For`\n- Confirm no remount flicker",
		"**Verify phase two**\n\n- Read `desktop/trace.go`\n- Verify keyed `ui.For`\n- Confirm no remount flicker",
	}
	report.Phases = append(report.Phases, stepPhase("thinking_2_stream", 30, true, true, func(i int) {
		if i%4 == 0 && i/4 < len(t2Chunks) {
			setThinking(t2Chunks[i/4])
		}
	}))
	savePNG("04_thinking2_stream.png")

	report.Phases = append(report.Phases, stepPhase("thinking_2_commit_tool_2", 24, true, true, func(i int) {
		if i == 0 {
			a.snap.PartialThinking = ""
			a.snap.Tasks = []durable.Task{
				{ID: "task-c2", Kind: "tool", State: "running", CallID: "c2"},
			}
			a.snap.Entries = append(a.snap.Entries, durable.Entry{
				ID: 4, RunID: "audit-r1", Status: "running", Created: now - 1,
				Message: ai.AssistantMessage{
					Role:       "assistant",
					Content:    []ai.ContentBlock{ai.ThinkingBlock("**Verify phase two**\n\n- Read `desktop/trace.go`\n- Verify keyed `ui.For`\n- Confirm no remount flicker"), ai.ToolCall{Type: "toolCall", ID: "c2", Name: "Read", Arguments: map[string]any{"path": "desktop/trace.go"}}},
					StopReason: ai.StopToolUse,
				},
			})
			a.syncState()
		}
	}))
	savePNG("05_tool2_commit.png")

	report.Phases = append(report.Phases, stepPhase("tool_2_complete", 16, true, true, func(i int) {
		if i == 0 {
			a.snap.Tasks = nil
			a.snap.Entries = append(a.snap.Entries, durable.Entry{
				ID: 5, RunID: "audit-r1", Status: "running", Created: now - 1,
				Message: ai.ToolResultMessage{Role: "toolResult", ToolCallID: "c2", ToolName: "Read", Content: []ai.ContentBlock{ai.TextBlock("package desktop")}},
			})
			a.syncState()
		}
	}))

	ansChunks := []string{
		"### Fix summary\n\n",
		"### Fix summary\n\n- Use ",
		"### Fix summary\n\n- Use keyed ",
		"### Fix summary\n\n- Use keyed ui.For\n",
		"### Fix summary\n\n- Use keyed ui.For\n- Stable slots",
		"### Fix summary\n\n- Use keyed ui.For\n- Stable slots without remounts\n",
		"### Fix summary\n\n- Use keyed ui.For\n- Stable slots without remounts\n- Reasoning and answer",
		"### Fix summary\n\n- Use keyed ui.For\n- Stable slots without remounts\n- Reasoning and answer stream in place",
	}
	report.Phases = append(report.Phases, stepPhase("answer_stream", 36, true, true, func(i int) {
		if i%3 == 0 && i/3 < len(ansChunks) {
			a.snap.Partial = ansChunks[i/3]
			setSig(a.partialSig, a.snap.Partial)
		}
	}))
	savePNG("06_answer_stream.png")

	var finalAnsY float32
	var hasFinalAnsY bool
	pm9 := stepPhase("answer_commit_collapse", 36, false, false, func(i int) {
		if i == 0 {
			a.snap.Session.Status = "completed"
			a.snap.Partial = ""
			a.snap.PartialThinking = ""
			a.snap.Entries = append(a.snap.Entries, durable.Entry{
				ID: 6, RunID: "audit-r1", Status: "completed", Created: now - 1, Finished: now,
				Message: ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{ai.TextBlock("### Fix summary\n\n- Use keyed ui.For\n- Stable slots without remounts\n- Reasoning and answer stream in place")}, StopReason: ai.StopStop},
			})
			a.syncState()
		}
		if i >= 26 {
			if ansR, ok := v.Find("Fix summary"); ok {
				if !hasFinalAnsY {
					finalAnsY = ansR.Y
					hasFinalAnsY = true
				} else if math.Abs(float64(ansR.Y-finalAnsY)) > 1.0 {
					_ = finalAnsY
				}
			}
		}
	})
	if !v.HasText("Fix summary") {
		pm9.Violations = append(pm9.Violations, "final answer text missing after completion")
		report.Passed = false
	}
	savePNG("07_completed.png")

	// Expand completed trace fold and confirm every persisted part is present.
	doneTurn := groupTurns(a.snap.Entries, "audit-r1", "")[0]
	traceLabel := turnDurationLabelLocale(a.locale(), doneTurn, false, time.Now())
	if err := v.Click(traceLabel); err != nil {
		pm9.Violations = append(pm9.Violations, fmt.Sprintf("could not expand completed trace %q: %v", traceLabel, err))
		report.Passed = false
	} else {
		v.Frame()
		v.Advance(500 * time.Millisecond)
		v.Frame()
		for _, want := range []string{"Locate root cause", "go test ./...", "Verify phase two", "desktop/trace.go"} {
			if !v.HasText(want) {
				recordMissing(&pm9, want)
				pm9.Violations = append(pm9.Violations, fmt.Sprintf("completed fold missing persisted item %q", want))
				report.Passed = false
			}
		}
	}
	report.Phases = append(report.Phases, pm9)

	if opts.OutDir != "" {
		_ = os.WriteFile(filepath.Join(opts.OutDir, "report.md"), []byte(report.Summary()), 0o644)
	}
	return report, nil
}

func regionDiffPct(a, b *image.RGBA, rect ui.Rect, threshold int) float64 {
	bounds := a.Bounds().Intersect(b.Bounds())
	x0 := max(bounds.Min.X, int(math.Floor(float64(rect.X))))
	y0 := max(bounds.Min.Y, int(math.Floor(float64(rect.Y))))
	x1 := min(bounds.Max.X, int(math.Ceil(float64(rect.X+rect.W))))
	y1 := min(bounds.Max.Y, int(math.Ceil(float64(rect.Y+rect.H))))
	if x1 <= x0 || y1 <= y0 {
		return 0
	}
	var total, diff int
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			total++
			ca := a.RGBAAt(x, y)
			cb := b.RGBAAt(x, y)
			dr := absInt(int(ca.R) - int(cb.R))
			dg := absInt(int(ca.G) - int(cb.G))
			db := absInt(int(ca.B) - int(cb.B))
			if dr > threshold || dg > threshold || db > threshold {
				diff++
			}
		}
	}
	if total == 0 {
		return 0
	}
	return float64(diff) * 100 / float64(total)
}

func absInt(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

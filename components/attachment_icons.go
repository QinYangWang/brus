package components

import (
	_ "embed"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"time"

	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/lucide"
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var attachImageFallback = lucide.Icon(`<rect width="18" height="18" x="3" y="3" rx="2" ry="2" /><circle cx="9" cy="9" r="2" /><path d="m21 15-3.086-3.086a2 2 0 0 0-2.828 0L6 21" />`)

// Attachment tile kinds from BoardUI's ComposerAttachment.
const (
	AttachmentImage        = "image"
	AttachmentDocument     = "document"
	AttachmentSpreadsheet  = "spreadsheet"
	AttachmentPresentation = "presentation"
	AttachmentCode         = "code"
	AttachmentVideo        = "video"
)

// PromptAttachment describes one tile above the composer prompt.
type PromptAttachment struct {
	Name string
	// Kind is one of AttachmentImage, AttachmentDocument, AttachmentSpreadsheet,
	// AttachmentPresentation, AttachmentCode or AttachmentVideo. Inferred from
	// Name's extension when empty.
	Kind string
	// Data holds image bytes for the thumbnail when Kind is AttachmentImage.
	Data []byte
	// Progress, when non-nil, drives the tile's upload ring from real transfer
	// progress in 0–100 (nil clears it to landed, just like BoardUI).
	Progress *float32
}

//go:embed attachment_icons/document-light.svg
var attachDocLightSVG []byte

//go:embed attachment_icons/document-dark.svg
var attachDocDarkSVG []byte

//go:embed attachment_icons/spreadsheet.svg
var attachSheetSVG []byte

//go:embed attachment_icons/presentation.svg
var attachPresentSVG []byte

//go:embed attachment_icons/code.svg
var attachCodeSVG []byte

//go:embed attachment_icons/video.svg
var attachVideoSVG []byte

var (
	attachDocLight     = ui.MustParseSVG(attachDocLightSVG)
	attachDocDark      = ui.MustParseSVG(attachDocDarkSVG)
	attachSheetIcon    = ui.MustParseSVG(attachSheetSVG)
	attachPresentIcon  = ui.MustParseSVG(attachPresentSVG)
	attachCodeIcon     = ui.MustParseSVG(attachCodeSVG)
	attachVideoIconSVG = ui.MustParseSVG(attachVideoSVG)
)

func currentUIDark() bool {
	if c := ui.Current(); c != nil {
		if t := c.Theme(); t != nil {
			return t.Dark
		}
	}
	return false
}

func attachmentKindFromName(name string) string {
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".ico", ".avif":
		return AttachmentImage
	case ".xls", ".xlsx", ".csv", ".tsv", ".ods":
		return AttachmentSpreadsheet
	case ".ppt", ".pptx", ".key", ".odp":
		return AttachmentPresentation
	case ".mp4", ".mov", ".mkv", ".webm", ".avi", ".m4v":
		return AttachmentVideo
	case ".go", ".c", ".cc", ".cpp", ".cxx", ".h", ".hpp", ".rs", ".py", ".rb", ".js", ".jsx", ".ts", ".tsx", ".mjs", ".java", ".kt", ".swift", ".cs", ".php", ".sh", ".bash", ".sql", ".json", ".yaml", ".yml", ".toml", ".xml", ".html", ".css", ".scss", ".vue", ".svelte", ".lua", ".zig":
		return AttachmentCode
	default:
		return AttachmentDocument
	}
}

func attachmentKind(a PromptAttachment) string {
	if a.Kind != "" {
		return a.Kind
	}
	return attachmentKindFromName(a.Name)
}

func attachmentIcon(kind string) *ui.SVG {
	switch kind {
	case AttachmentSpreadsheet:
		return attachSheetIcon
	case AttachmentPresentation:
		return attachPresentIcon
	case AttachmentCode:
		return attachCodeIcon
	case AttachmentVideo:
		return attachVideoIconSVG
	default:
		if currentUIDark() {
			return attachDocDark
		}
		return attachDocLight
	}
}

// attachmentThumb returns a cached ~128px decoded bitmap for an image tile so
// frames never re-decode PNG data.
func attachmentThumb(st *PromptState, item PromptAttachment) *ui.Bitmap {
	if len(item.Data) == 0 {
		return nil
	}
	if st.thumbs == nil {
		st.thumbs = make(map[string]*ui.Bitmap)
	}
	key := fmt.Sprintf("%s\x1f%d\x1f%d", item.Name, len(item.Data), len(st.thumbs))
	// Include a short content fingerprint so replaced bytes under the same
	// name+length still refresh the thumbnail.
	key = fmt.Sprintf("%s\x1f%x", key, item.Data[:min(len(item.Data), 64)])
	if b, ok := st.thumbs[key]; ok {
		return b
	}
	b, err := ui.DecodeBitmapScaled(item.Data, 128)
	if err != nil {
		return nil
	}
	st.thumbs[key] = b
	return b
}

const attachmentTileSize = 56

// drawTileRing strokes the clockwise rounded-rect upload trace from the top
// center to ratio (0..1] inside r, matching BoardUI's 2px ringPath at inset 1.
func drawTileRing(pt *ui.Painter, r ui.Rect, ratio float32) {
	const k = 0.5522847498
	const inset = float32(1)
	const rad = float32(11)
	size := float32(attachmentTileSize)
	ox, oy := r.X, r.Y
	x0, y0, x1, y1 := ox+inset, oy+inset, ox+size-inset, oy+size-inset
	p := &ui.Path{}
	p.MoveTo(ox+size/2, y0)
	p.LineTo(x1-rad, y0)
	p.CubeTo(x1-rad+k*rad, y0, x1, y0+rad-k*rad, x1, y0+rad)
	p.LineTo(x1, y1-rad)
	p.CubeTo(x1, y1-rad+k*rad, x1-rad+k*rad, y1, x1-rad, y1)
	p.LineTo(x0+rad, y1)
	p.CubeTo(x0+rad-k*rad, y1, x0, y1-rad+k*rad, x0, y1-rad)
	p.LineTo(x0, y0+rad)
	p.CubeTo(x0, y0+rad-k*rad, x0+rad-k*rad, y0, x0+rad, y0)
	p.Close()
	p.Trim(0, max(0.004, ratio))
	pt.StrokePath(p, 2, theme.Colors.UploadRing)
}

// promptAttachments resolves structured attachments when provided, otherwise
// maps the plain file names.
func promptAttachments(o PromptOptions) []PromptAttachment {
	if o.AttachmentsFunc != nil {
		return o.AttachmentsFunc()
	}
	files := o.files()
	out := make([]PromptAttachment, 0, len(files))
	for _, f := range files {
		out = append(out, PromptAttachment{Name: f})
	}
	return out
}

// attachmentProgressFuncs refreshes the per-key reactive progress readers.
// A NaN reading means landed; 0..100 draws the upload ring and percentage.
func (st *PromptState) attachmentProgressFuncs(list []PromptAttachment) {
	if st.attachSeen == nil {
		st.attachSeen = make(map[string]bool)
		st.attachAnim = make(map[string]*ui.Animated)
		st.attachProg = make(map[string]func() float32)
		// First mount treats pre-existing attachments as already landed.
		for _, k := range attachmentOccKeys(list) {
			st.attachSeen[k] = true
		}
	}

	keys := attachmentOccKeys(list)
	present := make(map[string]bool, len(keys))
	for _, k := range keys {
		present[k] = true
	}
	for k := range st.attachSeen {
		if !present[k] {
			delete(st.attachSeen, k)
		}
	}
	for k := range st.attachAnim {
		if !present[k] {
			delete(st.attachAnim, k)
		}
	}
	for k := range st.attachProg {
		if !present[k] {
			delete(st.attachProg, k)
		}
	}

	const landDuration = 780 * time.Millisecond
	landed := func() float32 { return float32(math.NaN()) }
	queued := 0
	for i, k := range keys {
		if list[i].Progress != nil {
			p := list[i].Progress
			st.attachProg[k] = func() float32 { return max(0, min(100, *p)) }
			continue
		}
		if st.attachSeen[k] {
			st.attachProg[k] = landed
			continue
		}
		anim := st.attachAnim[k]
		if anim == nil {
			delay := time.Duration(queued*120) * time.Millisecond
			anim = ui.NewAnimated(0, ui.Animation{Duration: landDuration, Ease: ui.EaseInOut, Delay: delay})
			anim.Animate(100, ui.Animation{Duration: landDuration, Ease: ui.EaseInOut, Delay: delay})
			st.attachAnim[k] = anim
		}
		queued++
		st.attachProg[k] = landingAnimReader(anim)
	}
}

func landingAnimReader(anim *ui.Animated) func() float32 {
	return func() float32 {
		v := anim.Get()
		if anim.Settled() || v >= 100 {
			return float32(math.NaN())
		}
		return max(0, min(100, v))
	}
}

func attachmentOccKeys(list []PromptAttachment) []string {
	occ := map[string]int{}
	keys := make([]string, len(list))
	for i, it := range list {
		n := occ[it.Name]
		occ[it.Name] = n + 1
		keys[i] = fmt.Sprintf("%s\x1f%d", it.Name, n)
	}
	return keys
}

func attachmentListKey(list []PromptAttachment) string {
	var b strings.Builder
	for _, it := range list {
		b.WriteString(it.Name)
		b.WriteByte(0)
		b.WriteString(attachmentKind(it))
		b.WriteByte(0)
		b.WriteString(fmt.Sprint(it.Progress != nil))
		b.WriteByte(0x1e)
	}
	return b.String()
}

func attachmentTiles(o PromptOptions, st *PromptState) {
	// attachmentTiles is mounted from an untracked view body, so progress
	// tracking must live inside DynamicOn's key cycle rather than in the view
	// body itself (which only runs once at mount). Running it on empty lists
	// too ensures attachments present at first mount count as pre-existing.
	ui.DynamicOn(func() string {
		return attachmentListKey(promptAttachments(o))
	}, func(string) {
		cur := promptAttachments(o)
		st.attachmentProgressFuncs(cur)
		if len(cur) == 0 {
			return
		}
		ui.Row().Style(
			s.Width(s.Fill),
			s.Wrap(true),
			s.Align(s.Start),
			s.Gap(8),
			s.Padding(0, 0, 4, 0),
		).Children(func() {
			occ := map[string]int{}
			for i, item := range cur {
				i, item := i, item
				n := occ[item.Name]
				occ[item.Name] = n + 1
				key := fmt.Sprintf("%s\x1f%d", item.Name, n)
				progFn := st.attachProg[key]
				if progFn == nil {
					progFn = func() float32 { return float32(math.NaN()) }
				}
				attachmentTile(o, st, item, progFn, i).Key(fmt.Sprintf("att-tile:%s:%d", item.Name, i))
			}
		})
	})
}

// closeGlyph2xs is BoardUI CloseButton's "2xs" hand-drawn X: 6.8px box, 1.6px
// stroke, round caps (not a scaled 24px lucide X whose stroke becomes hairline).
var closeGlyph2xs = ui.MustParseSVG([]byte(`<svg width="6.8" height="6.8" viewBox="0 0 6.8 6.8" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round"><path d="M0.57 0.57L6.23 6.23"/><path d="M6.23 0.57L0.57 6.23"/></svg>`))

func attachmentTile(o PromptOptions, st *PromptState, item PromptAttachment, progFn func() float32, index int) ui.Element {
	inFlight := func() bool { return !math.IsNaN(float64(progFn())) }
	kind := attachmentKind(item)
	isImage := kind == AttachmentImage

	// Outer tile owns the 1px tile border and 12px rounded-xl radius so the
	// border stays opaque while in-flight content dims to 60%.
	tile := ui.Box().Style(
		s.Width(attachmentTileSize),
		s.Height(attachmentTileSize),
		s.NoShrink(true),
		s.Radius(theme.Radius2XL),
		s.BorderWidth(1),
		s.BorderColor(theme.Colors.ComposerTileBorder),
		s.Background(theme.Colors.ComposerCard),
	).Tooltip(item.Name)

	tile.Children(func() {
		// Inner 54x54 content box (inside the 1px border): positions below are
		// relative to this box, matching official top-1 start-[3px] / top-9 start-1.5.
		inner := ui.Box().Style(
			s.Width(s.Fill),
			s.Height(s.Fill),
			s.Radius(11),
			s.Overflow(s.Clip),
			s.Opacity(func() float32 {
				if inFlight() {
					return 0.6
				}
				return 1
			}),
		)
		inner.Children(func() {
			if isImage {
				if bmp := attachmentThumb(st, item); bmp != nil {
					ui.Image(bmp).Fit(ui.Cover).Style(s.Width(54), s.Height(54))
				} else {
					ui.Box().Style(s.Width(54), s.Height(54), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						ui.Icon(attachImageFallback).Style(s.Width(24), s.Height(24), s.TextColor(theme.Colors.LabelSecondary))
					})
				}
				return
			}
			ui.Image(attachmentIcon(kind)).Style(
				s.Width(24), s.Height(24),
				s.Position(s.Absolute), s.Top(4), s.Left(3),
			)
			ui.Text(item.Name).Style(
				s.Position(s.Absolute), s.Top(36), s.Left(6),
				s.Width(44), s.FontSize(9), s.FixedLineHeight(15),
				s.FontWeight(s.Medium), s.MaxLines(1), s.Ellipsis("…"),
				s.TextColor(theme.Colors.LabelSecondary),
			)
		})

		// Upload ring + 9px percentage mount only while in flight (Show memoizes
		// the bool). Ring repaints via Watch and percentage updates via text
		// binding, so the 780ms animation rebuilds zero elements per frame.
		ui.Show(inFlight, func() {
			ring := ui.Box().Style(
				s.Position(s.Absolute), s.Top(-1), s.Left(-1),
				s.Width(attachmentTileSize), s.Height(attachmentTileSize),
				s.Radius(theme.Radius2XL),
			).PassThrough(true)
			ui.Watch(progFn, func(_, _ float32) { ring.Repaint() })
			ring.Draw(func(pt *ui.Painter, r ui.Rect) {
				ratio := progFn() / 100
				if math.IsNaN(float64(ratio)) {
					ratio = 1
				}
				drawTileRing(pt, r, ratio)
			})
			pctFg := theme.Colors.AccentBlue
			if isImage {
				pctFg = theme.Colors.IconOnSend
			}
			pctBox := ui.Box().Style(
				s.Position(s.Absolute), s.Top(3), s.Right(3),
				s.Height(16), s.Align(s.Center), s.Justify(s.End),
			).PassThrough(true)
			pctBox.Children(func() {
				ui.Text(func() string {
					v := progFn()
					if math.IsNaN(float64(v)) {
						return "100%"
					}
					return fmt.Sprintf("%d%%", int(math.Round(float64(v))))
				}).Style(s.FontSize(9), s.FontWeight(s.Medium), s.FixedLineHeight(16), s.TextColor(pctFg))
			})
		})

		ui.Show(func() bool { return !inFlight() && o.Remove != nil }, func() {
			prefix := o.RemovePrefix
			if prefix == "" {
				prefix = "Remove "
			}
			closeBg := theme.Colors.BadgeNeutral
			closeFg := theme.Colors.BadgeNeutralIcon
			if isImage {
				closeBg = theme.Colors.BadgeOnImage
				closeFg = theme.Colors.IconOnSend
			}
			b := action.ButtonSlot("", action.ButtonProps{Variant: action.Transparent, Size: action.SizeXS})
			b.Label(prefix+item.Name).Tooltip(prefix+item.Name).Disabled(o.isBusy).Style(
				s.Position(s.Absolute), s.Top(3), s.Left(35),
				s.Width(16), s.Height(16), s.Radius(theme.RadiusFull),
				s.Padding(0), s.Align(s.Center), s.Justify(s.Center),
				s.Background(closeBg),
			).Children(func() {
				ui.Icon(closeGlyph2xs).Style(s.Width(6.8), s.Height(6.8), s.TextColor(closeFg))
			}).OnClick(func() {
				o.Remove(index)
			})
		})
	})
	return tile
}

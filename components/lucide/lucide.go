// Package lucide exposes official Lucide 24x24, 2px stroke SVG icons for MyGo UI.
package lucide

import "github.com/egoist/mygo/ui"

// Icon parses inner Lucide SVG markup into a reusable *ui.SVG.
func Icon(inner string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">` + inner + `</svg>`))
}

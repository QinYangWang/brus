// Package theme provides design tokens, adaptive Light/Dark palettes, radius
// and typography scales, multi-layer elevation shadows, and system-aware theme
// application helpers for MyGo UI applications.
package theme

import s "github.com/egoist/mygo/style"

// Theme mode constants passed to Theme, Apply, ApplyCustom, and SetTheme.
const (
	System = iota
	Light
	Dark
)

// 10-step border radius scale in DIPs.
const (
	RadiusXS   float32 = 2
	RadiusSM   float32 = 4
	RadiusMD   float32 = 6
	RadiusLG   float32 = 8
	RadiusXL   float32 = 10
	Radius2XL  float32 = 12
	Radius3XL  float32 = 16
	Radius4XL  float32 = 20
	Radius5XL  float32 = 24
	RadiusFull float32 = 9999
)

// Font family tokens and intermediate weight.
const (
	FontSans         = "Inter Variable"
	FontMono         = "monospace"
	FontSerif        = "serif"
	WeightSemimedium = s.Weight(450)
)

// ColorTokens exposes semantic Light/Dark color pairs built on neutral gray
// and semantic accent scales. All fields are initialized once at package init.
type ColorTokens struct {
	// Surfaces
	Shell                        s.Color
	Container                    s.Color
	ContainerRecessed            s.Color
	Modal                        s.Color
	Card                         s.Color
	Sunken                       s.Color
	Overlay                      s.Color
	Standout                     s.Color
	Component                    s.Color
	ComponentHover               s.Color
	ComponentActive              s.Color
	ComponentOnContainerSubtle   s.Color
	ComponentOnContainerStrong   s.Color
	ComponentOnContainerStrongHv s.Color
	Disabled                     s.Color

	// Foregrounds
	ForegroundPrimary   s.Color
	ForegroundParagraph s.Color
	ForegroundSecondary s.Color
	ForegroundTertiary  s.Color
	ForegroundDisabled  s.Color
	ForegroundBrand     s.Color
	ForegroundPositive  s.Color
	ForegroundWarning   s.Color
	ForegroundDanger    s.Color
	OnInverted          s.Color
	OnBrandSolid        s.Color

	// Brand (Blue)
	BrandSolid       s.Color
	BrandHover       s.Color
	BrandSubtle      s.Color
	BrandSubtleHover s.Color
	BrandBorder      s.Color

	// Positive (Green)
	PositiveSolid  s.Color
	PositiveHover  s.Color
	PositiveSubtle s.Color
	PositiveBorder s.Color

	// Warning (Orange)
	WarningSolid  s.Color
	WarningHover  s.Color
	WarningSubtle s.Color
	WarningBorder s.Color

	// Danger (Tomato)
	DangerSolid       s.Color
	DangerHover       s.Color
	DangerSubtle      s.Color
	DangerSubtleHover s.Color
	DangerBorder      s.Color

	// Enterprise (Iris / Violet)
	EnterpriseSolid      s.Color
	EnterpriseSubtle     s.Color
	EnterpriseForeground s.Color
	EnterpriseBorder     s.Color

	// Borders
	BorderDefault  s.Color
	BorderSubtle   s.Color
	BorderStrong   s.Color
	BorderInverted s.Color

	// Composer panel & context limits surfaces (BoardUI semantic tokens)
	ComposerCard       s.Color
	ComposerHover      s.Color
	ComposerTab        s.Color
	ComposerAdd        s.Color
	ComposerAddHover   s.Color
	ComposerTileBorder s.Color
	CardEdge           s.Color
	LimitsSurface      s.Color
	LimitsHover        s.Color
	SeparatorStrong    s.Color
	LabelSecondary     s.Color
	LabelTertiary      s.Color
	PlaceholderHint    s.Color
	IconOnSend         s.Color
	AccentBlue         s.Color
	AccentBlueTop      s.Color
	AccentBlueBottom   s.Color
	AccentBlueHoverTop s.Color
	AccentBlueHoverBot s.Color
	UploadRing         s.Color
	RingTrack          s.Color
	RingValue          s.Color
	ChartTrack         s.Color
	ChartCursor        s.Color
	ChartBlue          s.Color
	ChartPurple        s.Color
	ChartPink          s.Color
	ChartYellow        s.Color
	ChartEmerald       s.Color
	ChartSky           s.Color
	ChartTeal          s.Color
	BadgeNeutral       s.Color
	BadgeNeutralIcon   s.Color
	BadgeOnImage       s.Color
}

var Colors = ColorTokens{
	// Surfaces
	Shell:                        s.LightDark(s.Hex("#f5f5f5"), s.Hex("#0a0a0a")),
	Container:                    s.LightDark(s.Hex("#ffffff"), s.Hex("#121212")),
	ContainerRecessed:            s.LightDark(s.Hex("#fcfcfc"), s.Hex("#0f0f0f")),
	Modal:                        s.LightDark(s.Hex("#ffffff"), s.Hex("#1a1a1a")),
	Card:                         s.LightDark(s.RGBA(0, 0, 0, 0.03), s.RGBA(255, 255, 255, 0.045)),
	Sunken:                       s.LightDark(s.RGBA(0, 0, 0, 0.05), s.RGBA(0, 0, 0, 0.40)),
	Overlay:                      s.LightDark(s.RGBA(0, 0, 0, 0.36), s.RGBA(0, 0, 0, 0.62)),
	Standout:                     s.LightDark(s.Hex("#202020"), s.Hex("#222222")),
	Component:                    s.LightDark(s.RGBA(0, 0, 0, 0.055), s.RGBA(255, 255, 255, 0.075)),
	ComponentHover:               s.LightDark(s.RGBA(0, 0, 0, 0.085), s.RGBA(255, 255, 255, 0.11)),
	ComponentActive:              s.LightDark(s.RGBA(0, 0, 0, 0.115), s.RGBA(255, 255, 255, 0.14)),
	ComponentOnContainerSubtle:   s.LightDark(s.Hex("#ffffff"), s.RGBA(255, 255, 255, 0.036)),
	ComponentOnContainerStrong:   s.LightDark(s.Hex("#ffffff"), s.RGBA(255, 255, 255, 0.071)),
	ComponentOnContainerStrongHv: s.LightDark(s.Hex("#f9f9f9"), s.RGBA(255, 255, 255, 0.106)),
	Disabled:                     s.LightDark(s.RGBA(0, 0, 0, 0.058), s.RGBA(255, 255, 255, 0.036)),

	// Foregrounds
	ForegroundPrimary:   s.LightDark(s.RGBA(0, 0, 0, 0.875), s.RGBA(255, 255, 255, 0.929)),
	ForegroundParagraph: s.LightDark(s.RGBA(0, 0, 0, 0.66), s.RGBA(255, 255, 255, 0.72)),
	ForegroundSecondary: s.LightDark(s.Hex("#666666"), s.Hex("#a3a3a3")),
	ForegroundTertiary:  s.LightDark(s.RGBA(0, 0, 0, 0.447), s.RGBA(255, 255, 255, 0.431)),
	ForegroundDisabled:  s.LightDark(s.RGBA(0, 0, 0, 0.267), s.RGBA(255, 255, 255, 0.376)),
	ForegroundBrand:     s.LightDark(s.Hex("#0d74ce"), s.Hex("#70b8ff")),
	ForegroundPositive:  s.LightDark(s.Hex("#218358"), s.Hex("#3dd68c")),
	ForegroundWarning:   s.LightDark(s.Hex("#cc4e00"), s.Hex("#ffa057")),
	ForegroundDanger:    s.LightDark(s.Hex("#d13415"), s.Hex("#ff977d")),
	OnInverted:          s.LightDark(s.Hex("#ffffff"), s.Hex("#000000")),
	OnBrandSolid:        s.Hex("#ffffff"),

	// Brand (Blue)
	BrandSolid:       s.Hex("#0090ff"),
	BrandHover:       s.LightDark(s.Hex("#0588f0"), s.Hex("#3b9eff")),
	BrandSubtle:      s.LightDark(s.Hex("#e6f4fe"), s.Hex("#0d2847")),
	BrandSubtleHover: s.LightDark(s.Hex("#d5efff"), s.Hex("#003362")),
	BrandBorder:      s.LightDark(s.RGBA(0, 144, 255, 0.35), s.RGBA(59, 158, 255, 0.42)),

	// Positive (Green)
	PositiveSolid:  s.Hex("#30a46c"),
	PositiveHover:  s.LightDark(s.Hex("#2b9a66"), s.Hex("#33b074")),
	PositiveSubtle: s.LightDark(s.Hex("#e6f6eb"), s.Hex("#132d21")),
	PositiveBorder: s.LightDark(s.RGBA(48, 164, 108, 0.35), s.RGBA(61, 214, 140, 0.38)),

	// Warning (Orange)
	WarningSolid:  s.Hex("#f76b15"),
	WarningHover:  s.LightDark(s.Hex("#ef5f00"), s.Hex("#ff801f")),
	WarningSubtle: s.LightDark(s.Hex("#ffefd6"), s.Hex("#331e0b")),
	WarningBorder: s.LightDark(s.RGBA(247, 107, 21, 0.35), s.RGBA(255, 160, 87, 0.38)),

	// Danger (Tomato)
	DangerSolid:       s.Hex("#e54d2e"),
	DangerHover:       s.LightDark(s.Hex("#dd4425"), s.Hex("#ec6142")),
	DangerSubtle:      s.LightDark(s.Hex("#feebe7"), s.Hex("#391714")),
	DangerSubtleHover: s.LightDark(s.Hex("#fbdad3"), s.Hex("#4e1c18")),
	DangerBorder:      s.LightDark(s.RGBA(229, 77, 46, 0.38), s.RGBA(255, 151, 125, 0.40)),

	// Enterprise (Iris / Violet)
	EnterpriseSolid:      s.Hex("#5b5bd6"),
	EnterpriseSubtle:     s.LightDark(s.Hex("#f0f1fe"), s.Hex("#1d2042")),
	EnterpriseForeground: s.LightDark(s.Hex("#4d4db8"), s.Hex("#b1a9ff")),
	EnterpriseBorder:     s.LightDark(s.RGBA(91, 91, 214, 0.32), s.RGBA(177, 169, 255, 0.36)),

	// Borders
	BorderDefault:  s.LightDark(s.RGBA(0, 0, 0, 0.08), s.RGBA(255, 255, 255, 0.09)),
	BorderSubtle:   s.LightDark(s.RGBA(0, 0, 0, 0.045), s.RGBA(255, 255, 255, 0.055)),
	BorderStrong:   s.LightDark(s.RGBA(0, 0, 0, 0.15), s.RGBA(255, 255, 255, 0.17)),
	BorderInverted: s.LightDark(s.Hex("#000000"), s.Hex("#ffffff")),

	// Composer panel & context limits surfaces
	ComposerCard:       s.LightDark(s.Hex("#ffffff"), s.Hex("#262626")),
	ComposerHover:      s.LightDark(s.Hex("#f7f7f7"), s.RGBA(64, 64, 64, 0.6)),
	ComposerTab:        s.LightDark(s.Hex("#ebebeb"), s.RGBA(64, 64, 64, 0.5)),
	ComposerAdd:        s.LightDark(s.Hex("#ebebeb"), s.Hex("#404040")),
	ComposerAddHover:   s.LightDark(s.Hex("#d4d4d4"), s.Hex("#525252")),
	ComposerTileBorder: s.LightDark(s.Hex("#ebebeb"), s.RGBA(255, 255, 255, 0.14)),
	CardEdge:           s.LightDark(s.RGBA(0, 0, 0, 0.045), s.RGBA(255, 255, 255, 0.06)),
	LimitsSurface:      s.LightDark(s.Hex("#f7f7f7"), s.Hex("#171717")),
	LimitsHover:        s.LightDark(s.Hex("#ebebeb"), s.Hex("#262626")),
	SeparatorStrong:    s.LightDark(s.Hex("#ebebeb"), s.RGBA(64, 64, 64, 0.6)),
	LabelSecondary:     s.Hex("#737373"),
	LabelTertiary:      s.LightDark(s.Hex("#a3a3a3"), s.Hex("#525252")),
	PlaceholderHint:    s.LightDark(s.Hex("#a3a3a3"), s.Hex("#525252")),
	IconOnSend:         s.Hex("#ffffff"),
	AccentBlue:         s.Hex("#2b7fff"),
	AccentBlueTop:      s.Hex("#2b7fff"),
	AccentBlueBottom:   s.Hex("#155dfc"),
	AccentBlueHoverTop: s.Hex("#3392ff"),
	AccentBlueHoverBot: s.Hex("#2b7fff"),
	UploadRing:         s.Hex("#3392ff"),
	RingTrack:          s.Hex("#d4d4d4"),
	RingValue:          s.Hex("#737373"),
	ChartTrack:         s.LightDark(s.Hex("#ebebeb"), s.Hex("#262626")),
	ChartCursor:        s.LightDark(s.Hex("#d4d4d4"), s.Hex("#404040")),
	ChartBlue:          s.Hex("#3392ff"),
	ChartPurple:        s.Hex("#c27aff"),
	ChartPink:          s.Hex("#fb64b6"),
	ChartYellow:        s.Hex("#fdc700"),
	ChartEmerald:       s.Hex("#00d492"),
	ChartSky:           s.Hex("#00bcff"),
	ChartTeal:          s.Hex("#00d5be"),
	BadgeNeutral:       s.LightDark(s.RGBA(235, 235, 235, 0.5), s.RGBA(38, 38, 38, 0.5)),
	BadgeNeutralIcon:   s.Hex("#737373"),
	BadgeOnImage:       s.RGBA(255, 255, 255, 0.5),
}

// ShadowComposer is BoardUI's raw Figma elevation on the radius-24 composer card:
// shadow-[0_1px_0.5px_rgba(0,0,0,0.02),0_4px_2px_rgba(0,0,0,0.02)].
var ShadowComposer = s.Shadow(
	s.BoxShadow{Y: 1, Blur: 0.5, Color: s.RGBA(0, 0, 0, 0.02)},
	s.BoxShadow{Y: 4, Blur: 2, Color: s.RGBA(0, 0, 0, 0.02)},
)

// Package-level shadow color tokens (allocated once).
var (
	shadowBorderColor = s.LightDark(s.RGBA(0, 0, 0, 0.07), s.RGBA(255, 255, 255, 0.07))
	shadowInnerHi     = s.LightDark(s.RGBA(0, 0, 0, 0), s.RGBA(255, 255, 255, 0.07))
	shadowDrop1       = s.LightDark(s.RGBA(0, 0, 0, 0.06), s.RGBA(0, 0, 0, 0))
	shadowDrop2       = s.LightDark(s.RGBA(0, 0, 0, 0.10), s.RGBA(0, 0, 0, 0))
	shadowDrop3       = s.LightDark(s.RGBA(0, 0, 0, 0.05), s.RGBA(0, 0, 0, 0))
	shadowLargeEdge   = s.LightDark(s.RGBA(0, 0, 0, 0.07), s.RGBA(255, 255, 255, 0.09))
	shadowLarge1      = s.LightDark(s.RGBA(0, 0, 0, 0.05), s.RGBA(0, 0, 0, 0.25))
	shadowLarge2      = s.LightDark(s.RGBA(0, 0, 0, 0.08), s.RGBA(0, 0, 0, 0.40))
	shadowLarge3      = s.LightDark(s.RGBA(0, 0, 0, 0.04), s.RGBA(0, 0, 0, 0.45))
	shadowXLInner     = s.LightDark(s.RGBA(0, 0, 0, 0), s.RGBA(255, 255, 255, 0.08))
	shadowXLDrop1     = s.LightDark(s.RGBA(0, 0, 0, 0.08), s.RGBA(0, 0, 0, 0.40))
	shadowXLDrop2     = s.LightDark(s.RGBA(0, 0, 0, 0.14), s.RGBA(0, 0, 0, 0.55))
	shadowXLDrop3     = s.LightDark(s.RGBA(0, 0, 0, 0.10), s.RGBA(0, 0, 0, 0.50))
)

// Shared multi-layer elevation styles and keyboard focus ring.
var (
	ShadowBorder = s.Shadow(
		s.BoxShadow{Spread: 1, Color: shadowBorderColor},
	)
	ShadowDefault = s.Shadow(
		s.BoxShadow{Spread: 0.5, Color: shadowInnerHi, Inset: true},
		s.BoxShadow{Spread: 0.5, Color: shadowDrop1},
		s.BoxShadow{Y: 1, Blur: 1, Spread: -1, Color: shadowDrop2},
		s.BoxShadow{Y: 1, Blur: 2, Color: shadowDrop3},
	)
	ShadowLarge = s.Shadow(
		s.BoxShadow{Spread: 0.5, Color: shadowLargeEdge},
		s.BoxShadow{Y: 2, Blur: 3, Spread: -2, Color: shadowLarge1},
		s.BoxShadow{Y: 3, Blur: 12, Spread: -4, Color: shadowLarge2},
		s.BoxShadow{Y: 4, Blur: 16, Spread: -8, Color: shadowLarge3},
	)
	ShadowExtraLarge = s.Shadow(
		s.BoxShadow{Spread: 0.5, Color: shadowXLInner, Inset: true},
		s.BoxShadow{Spread: 0.5, Color: shadowXLDrop1},
		s.BoxShadow{Y: 8, Blur: 40, Color: shadowXLDrop2},
		s.BoxShadow{Y: 12, Blur: 32, Spread: -16, Color: shadowXLDrop3},
	)
	FocusRing = s.FocusVisible(s.BorderWidth(1), s.BorderColor(s.Palette.Focus))
)

// Package dogart embeds Nano Banana 3 black-and-white line-art dog assets
// (project logo, animated welcome frames, six dog breeds, and layered
// accessories) and provides cached automatic color inversion for Light and
// Dark themes in MyGo NativeUI.
package dogart

import (
	"bytes"
	"embed"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"sync"

	"github.com/egoist/mygo/ui"
)

//go:embed assets/*.png
var assetFS embed.FS

// BreedInfo describes a selectable line-art dog breed and its accessory anchor offsets.
type BreedInfo struct {
	ID         string
	Label      string
	HatOffsetY int // pixel shift on 256x256 canvas
	EyeOffsetY int
	NeckY      int
}

// Breeds lists all available black-and-white line-art dog breeds.
var Breeds = []BreedInfo{
	{ID: "shiba", Label: "Shiba", HatOffsetY: -6, EyeOffsetY: 0, NeckY: 2},
	{ID: "corgi", Label: "Corgi", HatOffsetY: 2, EyeOffsetY: -6, NeckY: 6},
	{ID: "frenchie", Label: "Frenchie", HatOffsetY: 4, EyeOffsetY: 4, NeckY: 4},
	{ID: "poodle", Label: "Poodle", HatOffsetY: -4, EyeOffsetY: 2, NeckY: 2},
	{ID: "husky", Label: "Husky", HatOffsetY: -6, EyeOffsetY: 0, NeckY: 2},
	{ID: "dachshund", Label: "Dachshund", HatOffsetY: 16, EyeOffsetY: 2, NeckY: 2},
}

// Option describes a selectable accessory item.
type Option struct {
	ID    string
	Label string
}

var Hats = []Option{
	{ID: "none", Label: "None"},
	{ID: "cap", Label: "Cap"},
	{ID: "beanie", Label: "Beanie"},
	{ID: "detective", Label: "Detective"},
	{ID: "crown", Label: "Crown"},
	{ID: "sailor", Label: "Sailor"},
}

var Eyewears = []Option{
	{ID: "none", Label: "None"},
	{ID: "round", Label: "Round"},
	{ID: "shades", Label: "Shades"},
	{ID: "monocle", Label: "Monocle"},
}

var Trinkets = []Option{
	{ID: "none", Label: "None"},
	{ID: "bowtie", Label: "Bowtie"},
	{ID: "scarf", Label: "Scarf"},
	{ID: "sparkle", Label: "Sparkles"},
	{ID: "collar", Label: "Collar"},
}

// Swatch pairs a light-mode backdrop color with a dark-mode backdrop color
// so automatic line-art inversion keeps crisp contrast in both themes.
type Swatch struct {
	ID    string
	Label string
	Light color.RGBA
	Dark  color.RGBA
}

var Swatches = []Swatch{
	{ID: "neutral", Label: "Paper", Light: color.RGBA{0xF4, 0xF4, 0xF5, 0xFF}, Dark: color.RGBA{0x22, 0x22, 0x26, 0xFF}},
	{ID: "blue", Label: "Sky", Light: color.RGBA{0xE3, 0xEE, 0xFF, 0xFF}, Dark: color.RGBA{0x1B, 0x2A, 0x44, 0xFF}},
	{ID: "violet", Label: "Iris", Light: color.RGBA{0xED, 0xE8, 0xFF, 0xFF}, Dark: color.RGBA{0x2A, 0x22, 0x45, 0xFF}},
	{ID: "rose", Label: "Rose", Light: color.RGBA{0xFC, 0xE7, 0xEF, 0xFF}, Dark: color.RGBA{0x3D, 0x1F, 0x2B, 0xFF}},
	{ID: "coral", Label: "Coral", Light: color.RGBA{0xFD, 0xEA, 0xE2, 0xFF}, Dark: color.RGBA{0x3E, 0x23, 0x1B, 0xFF}},
	{ID: "amber", Label: "Amber", Light: color.RGBA{0xFE, 0xF3, 0xD6, 0xFF}, Dark: color.RGBA{0x3A, 0x2D, 0x16, 0xFF}},
	{ID: "sage", Label: "Sage", Light: color.RGBA{0xE4, 0xF4, 0xE9, 0xFF}, Dark: color.RGBA{0x1B, 0x33, 0x25, 0xFF}},
	{ID: "teal", Label: "Mint", Light: color.RGBA{0xDF, 0xF4, 0xF2, 0xFF}, Dark: color.RGBA{0x18, 0x32, 0x33, 0xFF}},
	{ID: "slate", Label: "Slate", Light: color.RGBA{0xE8, 0xEC, 0xF1, 0xFF}, Dark: color.RGBA{0x27, 0x2C, 0x35, 0xFF}},
}

// AvatarConfig holds the customizable Capy-style bot avatar state.
type AvatarConfig struct {
	Breed      string `json:"breed,omitempty"`
	Hat        string `json:"hat,omitempty"`
	Eyewear    string `json:"eyewear,omitempty"`
	Headphones bool   `json:"headphones,omitempty"`
	Trinket    string `json:"trinket,omitempty"`
	Swatch     string `json:"swatch,omitempty"`
}

// DefaultAvatar returns the default Brus bot avatar configuration.
func DefaultAvatar() AvatarConfig {
	return AvatarConfig{
		Breed:   "shiba",
		Hat:     "none",
		Eyewear: "none",
		Trinket: "none",
		Swatch:  "neutral",
	}
}

// Normalize fills empty or invalid fields with safe defaults.
func (c AvatarConfig) Normalize() AvatarConfig {
	if FindBreed(c.Breed).ID != c.Breed {
		c.Breed = Breeds[0].ID
	}
	if !hasOption(Hats, c.Hat) {
		c.Hat = "none"
	}
	if !hasOption(Eyewears, c.Eyewear) {
		c.Eyewear = "none"
	}
	if !hasOption(Trinkets, c.Trinket) {
		c.Trinket = "none"
	}
	if FindSwatch(c.Swatch).ID != c.Swatch {
		c.Swatch = Swatches[0].ID
	}
	return c
}

// Presets are quick one-click character looks inspired by Capy.
type Preset struct {
	Label  string
	Config AvatarConfig
}

var Presets = []Preset{
	{Label: "Detective", Config: AvatarConfig{Breed: "shiba", Hat: "detective", Eyewear: "monocle", Trinket: "bowtie", Swatch: "amber"}},
	{Label: "Studio", Config: AvatarConfig{Breed: "corgi", Hat: "cap", Eyewear: "round", Headphones: true, Trinket: "none", Swatch: "blue"}},
	{Label: "Cozy", Config: AvatarConfig{Breed: "poodle", Hat: "beanie", Eyewear: "none", Trinket: "scarf", Swatch: "rose"}},
	{Label: "Captain", Config: AvatarConfig{Breed: "frenchie", Hat: "sailor", Eyewear: "shades", Trinket: "collar", Swatch: "teal"}},
	{Label: "Royal", Config: AvatarConfig{Breed: "husky", Hat: "crown", Eyewear: "none", Trinket: "sparkle", Swatch: "violet"}},
	{Label: "Classic", Config: AvatarConfig{Breed: "dachshund", Hat: "none", Eyewear: "round", Trinket: "bowtie", Swatch: "sage"}},
}

func FindBreed(id string) BreedInfo {
	for _, b := range Breeds {
		if b.ID == id {
			return b
		}
	}
	return Breeds[0]
}

func FindSwatch(id string) Swatch {
	for _, sw := range Swatches {
		if sw.ID == id {
			return sw
		}
	}
	return Swatches[0]
}

func hasOption(opts []Option, id string) bool {
	for _, o := range opts {
		if o.ID == id {
			return true
		}
	}
	return false
}

// InkColor returns crisp neutral ink: dark charcoal in Light mode, inverted off-white in Dark mode.
func InkColor(dark bool) color.RGBA {
	if dark {
		return color.RGBA{0xF2, 0xF2, 0xF4, 0xFF}
	}
	return color.RGBA{0x18, 0x18, 0x1B, 0xFF}
}

// IsDark reports whether the current MyGo UI theme is dark.
func IsDark() bool {
	if c := ui.Current(); c != nil {
		if t := c.Theme(); t != nil {
			return t.Dark
		}
	}
	return false
}

var (
	rawMu    sync.RWMutex
	rawCache = map[string]*image.RGBA{}

	bmpMu    sync.RWMutex
	bmpCache = map[string]*ui.Bitmap{}
)

func loadRaw(name string) *image.RGBA {
	rawMu.RLock()
	im := rawCache[name]
	rawMu.RUnlock()
	if im != nil {
		return im
	}
	data, err := assetFS.ReadFile("assets/" + name)
	if err != nil {
		panic(fmt.Sprintf("dogart: missing embedded asset %q: %v", name, err))
	}
	decoded, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		panic(fmt.Sprintf("dogart: decode %q: %v", name, err))
	}
	b := decoded.Bounds()
	rgba := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			rgba.Set(x, y, decoded.At(b.Min.X+x, b.Min.Y+y))
		}
	}
	rawMu.Lock()
	rawCache[name] = rgba
	rawMu.Unlock()
	return rgba
}

// tintInk converts an alpha-masked monochrome PNG into crisp Light or Dark ink.
func tintInk(src *image.RGBA, dark bool) *image.RGBA {
	ink := InkColor(dark)
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for i := 0; i < len(src.Pix); i += 4 {
		a := src.Pix[i+3]
		if a == 0 {
			continue
		}
		// Boost subtle stroke alpha so small logo marks stay crisp in both themes
		boosted := uint16(a) * 135 / 100
		if boosted > 255 {
			boosted = 255
		}
		dst.Pix[i+0] = uint8((uint16(ink.R) * boosted) / 255)
		dst.Pix[i+1] = uint8((uint16(ink.G) * boosted) / 255)
		dst.Pix[i+2] = uint8((uint16(ink.B) * boosted) / 255)
		dst.Pix[i+3] = uint8(boosted)
	}
	return dst
}

// LogoBitmap returns the Brus black-and-white line-art dog project logo,
// automatically inverted for dark mode.
func LogoBitmap(dark bool) *ui.Bitmap {
	key := fmt.Sprintf("logo:%v", dark)
	return cachedBitmap(key, func() *image.RGBA {
		return tintInk(loadRaw("logo.png"), dark)
	})
}

// WelcomeFrameBitmap returns frame 0 or 1 of the animated welcome dog illustration,
// automatically inverted for dark mode.
func WelcomeFrameBitmap(frame int, dark bool) *ui.Bitmap {
	idx := 1
	if frame%2 != 0 {
		idx = 2
	}
	key := fmt.Sprintf("welcome:%d:%v", idx, dark)
	return cachedBitmap(key, func() *image.RGBA {
		return tintInk(loadRaw(fmt.Sprintf("welcome_%d.png", idx)), dark)
	})
}

// BreedPreviewBitmap returns a clean breed thumbnail on the theme-adaptive neutral swatch.
func BreedPreviewBitmap(breed string, dark bool) *ui.Bitmap {
	return AvatarBitmap(AvatarConfig{Breed: breed, Swatch: "neutral"}, dark)
}

// AvatarImage renders a 256x256 RGBA image of the customized dog avatar with
// automatic Light/Dark color inversion across backdrop, breed line-art, and accessories.
func AvatarImage(cfg AvatarConfig, dark bool) *image.RGBA {
	cfg = cfg.Normalize()
	breed := FindBreed(cfg.Breed)
	sw := FindSwatch(cfg.Swatch)
	bg := sw.Light
	if dark {
		bg = sw.Dark
	}
	ink := InkColor(dark)

	const size = 256
	dst := image.NewRGBA(image.Rect(0, 0, size, size))
	// Fill background swatch
	for i := 0; i < len(dst.Pix); i += 4 {
		dst.Pix[i+0] = bg.R
		dst.Pix[i+1] = bg.G
		dst.Pix[i+2] = bg.B
		dst.Pix[i+3] = 0xFF
	}

	// Draw breed line-art with automatic ink inversion
	breedImg := loadRaw("breed_" + breed.ID + ".png")
	blendInkOver(dst, breedImg, ink, 0)

	// Layer accessories in natural z-order: headphones -> trinket -> eyewear -> hat
	if cfg.Headphones {
		blendAccessoryOver(dst, loadRaw("acc_headphones.png"), bg, ink, breed.EyeOffsetY)
	}
	if cfg.Trinket != "none" {
		offY := breed.NeckY
		if cfg.Trinket == "sparkle" {
			offY = 0
		}
		blendAccessoryOver(dst, loadRaw("acc_"+cfg.Trinket+".png"), bg, ink, offY)
	}
	if cfg.Eyewear != "none" {
		blendAccessoryOver(dst, loadRaw("acc_"+cfg.Eyewear+".png"), bg, ink, breed.EyeOffsetY)
	}
	if cfg.Hat != "none" {
		blendAccessoryOver(dst, loadRaw("acc_"+cfg.Hat+".png"), bg, ink, breed.HatOffsetY)
	}

	return dst
}

// AvatarBitmap returns a cached *ui.Bitmap for the given avatar configuration and theme.
func AvatarBitmap(cfg AvatarConfig, dark bool) *ui.Bitmap {
	cfg = cfg.Normalize()
	key := fmt.Sprintf("av:%s:%s:%s:%v:%s:%s:%v", cfg.Breed, cfg.Hat, cfg.Eyewear, cfg.Headphones, cfg.Trinket, cfg.Swatch, dark)
	return cachedBitmap(key, func() *image.RGBA {
		return AvatarImage(cfg, dark)
	})
}

func cachedBitmap(key string, build func() *image.RGBA) *ui.Bitmap {
	bmpMu.RLock()
	b := bmpCache[key]
	bmpMu.RUnlock()
	if b != nil {
		return b
	}
	im := build()
	b = ui.NewBitmap(im)
	bmpMu.Lock()
	bmpCache[key] = b
	bmpMu.Unlock()
	return b
}

func blendInkOver(dst, src *image.RGBA, ink color.RGBA, offsetY int) {
	w, h := dst.Bounds().Dx(), dst.Bounds().Dy()
	for y := 0; y < h; y++ {
		sy := y - offsetY
		if sy < 0 || sy >= h {
			continue
		}
		for x := 0; x < w; x++ {
			sa := src.Pix[sy*src.Stride+x*4+3]
			if sa == 0 {
				continue
			}
			di := y*dst.Stride + x*4
			a := uint16(sa)
			inv := 255 - a
			dst.Pix[di+0] = uint8((uint16(ink.R)*a + uint16(dst.Pix[di+0])*inv) / 255)
			dst.Pix[di+1] = uint8((uint16(ink.G)*a + uint16(dst.Pix[di+1])*inv) / 255)
			dst.Pix[di+2] = uint8((uint16(ink.B)*a + uint16(dst.Pix[di+2])*inv) / 255)
		}
	}
}

// blendAccessoryOver composites our 3-channel accessory PNG (R=knockout fill, G=ink, B=shade)
// onto dst so dog lines underneath hats/glasses/bowties are cleanly occluded in both themes.
func blendAccessoryOver(dst, acc *image.RGBA, bg, ink color.RGBA, offsetY int) {
	w, h := dst.Bounds().Dx(), dst.Bounds().Dy()
	for y := 0; y < h; y++ {
		sy := y - offsetY
		if sy < 0 || sy >= h {
			continue
		}
		for x := 0; x < w; x++ {
			si := sy*acc.Stride + x*4
			fillA := uint16(acc.Pix[si+0])
			inkA := uint16(acc.Pix[si+1])
			shadeA := uint16(acc.Pix[si+2])
			if fillA == 0 && inkA == 0 && shadeA == 0 {
				continue
			}
			di := y*dst.Stride + x*4
			r, g, b := uint16(dst.Pix[di+0]), uint16(dst.Pix[di+1]), uint16(dst.Pix[di+2])
			// 1. Knockout fill with active backdrop color
			if fillA > 0 {
				inv := 255 - fillA
				r = (uint16(bg.R)*fillA + r*inv) / 255
				g = (uint16(bg.G)*fillA + g*inv) / 255
				b = (uint16(bg.B)*fillA + b*inv) / 255
			}
			// 2. Lens / shading tint in ink color
			if shadeA > 0 {
				inv := 255 - shadeA
				r = (uint16(ink.R)*shadeA + r*inv) / 255
				g = (uint16(ink.G)*shadeA + g*inv) / 255
				b = (uint16(ink.B)*shadeA + b*inv) / 255
			}
			// 3. Crisp line-art ink stroke (auto-inverted for light/dark)
			if inkA > 0 {
				inv := 255 - inkA
				r = (uint16(ink.R)*inkA + r*inv) / 255
				g = (uint16(ink.G)*inkA + g*inv) / 255
				b = (uint16(ink.B)*inkA + b*inv) / 255
			}
			dst.Pix[di+0] = uint8(r)
			dst.Pix[di+1] = uint8(g)
			dst.Pix[di+2] = uint8(b)
		}
	}
}

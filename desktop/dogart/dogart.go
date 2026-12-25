// Package dogart embeds original black-and-white line-art dog assets
// (project logo, animated welcome frames, ten Big Nose portraits, and layered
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

//go:embed assets/bignose/*.png
var assetFS embed.FS

// BreedInfo describes a selectable line-art dog breed with pre-aligned accessory layers.
type BreedInfo struct {
	ID         string
	Label      string
	HatOffsetY int // pixel shift on 256x256 canvas
	EyeOffsetY int
	NeckY      int
}

// Breeds lists all available black-and-white line-art dog breeds.
var Breeds = []BreedInfo{
	{ID: "shiba", Label: "Shiba"},
	{ID: "corgi", Label: "Corgi"},
	{ID: "frenchie", Label: "Frenchie"},
	{ID: "poodle", Label: "Poodle"},
	{ID: "husky", Label: "Husky"},
	{ID: "dachshund", Label: "Dachshund"},
	{ID: "dahuang", Label: "Dahuang"},
	{ID: "tusong", Label: "Tusong"},
	{ID: "tiebaojin", Label: "Tiebaojin"},
	{ID: "huagou", Label: "Huagou"},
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
	{ID: "neutral", Label: "White", Light: color.RGBA{255, 255, 255, 255}, Dark: color.RGBA{255, 255, 255, 255}},
	{ID: "blue", Label: "Sky", Light: color.RGBA{188, 217, 241, 255}, Dark: color.RGBA{35, 61, 88, 255}},
	{ID: "violet", Label: "Iris", Light: color.RGBA{210, 196, 237, 255}, Dark: color.RGBA{64, 54, 92, 255}},
	{ID: "rose", Label: "Rose", Light: color.RGBA{239, 191, 202, 255}, Dark: color.RGBA{88, 52, 64, 255}},
	{ID: "coral", Label: "Coral", Light: color.RGBA{234, 168, 142, 255}, Dark: color.RGBA{87, 53, 39, 255}},
	{ID: "amber", Label: "Amber", Light: color.RGBA{243, 205, 129, 255}, Dark: color.RGBA{80, 62, 34, 255}},
	{ID: "sage", Label: "Sage", Light: color.RGBA{198, 219, 176, 255}, Dark: color.RGBA{52, 70, 46, 255}},
	{ID: "teal", Label: "Mint", Light: color.RGBA{165, 216, 207, 255}, Dark: color.RGBA{32, 69, 65, 255}},
	{ID: "slate", Label: "Slate", Light: color.RGBA{200, 206, 214, 255}, Dark: color.RGBA{53, 59, 71, 255}},
}

// AvatarConfig holds the customizable line-art bot avatar state.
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

// Presets are quick one-click character looks.
type Preset struct {
	Label  string
	Config AvatarConfig
}

var Presets = []Preset{
	{Label: "Detective", Config: AvatarConfig{Breed: "shiba", Hat: "detective", Eyewear: "none", Trinket: "bowtie", Swatch: "amber"}},
	{Label: "Studio", Config: AvatarConfig{Breed: "corgi", Hat: "none", Eyewear: "round", Headphones: true, Trinket: "none", Swatch: "blue"}},
	{Label: "Cozy", Config: AvatarConfig{Breed: "poodle", Hat: "beanie", Eyewear: "none", Trinket: "scarf", Swatch: "rose"}},
	{Label: "Sailor", Config: AvatarConfig{Breed: "frenchie", Hat: "sailor", Eyewear: "shades", Trinket: "collar", Swatch: "teal"}},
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
	data, err := assetFS.ReadFile("assets/bignose/" + name)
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
		alpha := uint16(a)
		dst.Pix[i+0] = uint8((uint16(ink.R) * alpha) / 255)
		dst.Pix[i+1] = uint8((uint16(ink.G) * alpha) / 255)
		dst.Pix[i+2] = uint8((uint16(ink.B) * alpha) / 255)
		dst.Pix[i+3] = uint8(alpha)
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

// WelcomeFrameBitmap returns a pose from a four-second loop at 15 fps.
func WelcomeFrameBitmap(frame int, dark bool) *ui.Bitmap {
	idx := (frame%60 + 60) % 60
	key := fmt.Sprintf("welcome:%d:%v", idx, dark)
	return cachedBitmap(key, func() *image.RGBA {
		return tintInk(loadRaw(fmt.Sprintf("pose_%d.png", idx)), dark)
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
	if cfg.Swatch == "neutral" {
		ink = InkColor(false)
	}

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
	blendLayer(dst, breedImg, bg, ink)

	// Each breed has its own registered layers. Keep glasses above the band.
	overlay := func(id string) {
		if id != "none" {
			blendLayer(dst, loadRaw(breed.ID+"_"+id+".png"), bg, ink)
		}
	}
	if cfg.Headphones {
		overlay("headphones")
	}
	overlay(cfg.Trinket)
	overlay(cfg.Eyewear)
	overlay(cfg.Hat)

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
	// Each avatar holds a full 256px bitmap. Bound memory during randomization.
	if len(bmpCache) >= 256 {
		bmpCache = make(map[string]*ui.Bitmap)
	}
	bmpCache[key] = b
	bmpMu.Unlock()
	return b
}

// blendLayer treats black as ink and white as a knockout to the active swatch.
// RGBA is premultiplied, so the red channel of each grayscale layer is its
// paper coverage. The remaining alpha is ink coverage. All layers are 256px.
func blendLayer(dst, src *image.RGBA, bg, ink color.RGBA) {
	for i := 0; i < len(src.Pix); i += 4 {
		alpha := uint16(src.Pix[i+3])
		if alpha == 0 {
			continue
		}
		paper := uint16(src.Pix[i])
		stroke := alpha - paper
		keep := 255 - alpha
		dst.Pix[i] = uint8((uint16(dst.Pix[i])*keep + uint16(bg.R)*paper + uint16(ink.R)*stroke + 127) / 255)
		dst.Pix[i+1] = uint8((uint16(dst.Pix[i+1])*keep + uint16(bg.G)*paper + uint16(ink.G)*stroke + 127) / 255)
		dst.Pix[i+2] = uint8((uint16(dst.Pix[i+2])*keep + uint16(bg.B)*paper + uint16(ink.B)*stroke + 127) / 255)
	}
}

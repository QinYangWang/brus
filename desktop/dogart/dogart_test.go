package dogart

import (
	"fmt"
	"image"
	"testing"
)

func TestAutoColorInversion(t *testing.T) {
	if def := DefaultAvatar(); def.Swatch != "neutral" {
		t.Fatalf("expected DefaultAvatar swatch neutral, got %q", def.Swatch)
	}
	cfg := AvatarConfig{
		Breed:      "shiba",
		Hat:        "detective",
		Eyewear:    "monocle",
		Headphones: true,
		Trinket:    "bowtie",
		Swatch:     "neutral",
	}
	lightImg := AvatarImage(cfg, false)
	darkImg := AvatarImage(cfg, true)

	// Neutral swatch is pure white in both Light and Dark modes.
	for _, im := range []*image.RGBA{lightImg, darkImg} {
		c := im.RGBAAt(4, 4)
		if c.R != 255 || c.G != 255 || c.B != 255 {
			t.Fatalf("expected pure white default backdrop, got rgb(%d,%d,%d)", c.R, c.G, c.B)
		}
	}

	darkInkFound := false
	for y := 0; y < 256; y += 2 {
		for x := 0; x < 256; x += 2 {
			lc := lightImg.RGBAAt(x, y)
			dc := darkImg.RGBAAt(x, y)
			if lc.R < 50 && lc.G < 50 && lc.B < 50 && dc.R < 50 && dc.G < 50 && dc.B < 50 {
				darkInkFound = true
			}
		}
	}
	if !darkInkFound {
		t.Fatal("expected dark line-art ink pixels on white backdrop in both themes")
	}
}

func TestAllBreedsAndRenderStill(t *testing.T) {
	for _, b := range Breeds {
		for _, dark := range []bool{false, true} {
			im := AvatarImage(AvatarConfig{
				Breed:      b.ID,
				Hat:        "cap",
				Eyewear:    "round",
				Headphones: true,
				Trinket:    "bowtie",
				Swatch:     "blue",
			}, dark)
			if im.Bounds().Dx() != 256 || im.Bounds().Dy() != 256 {
				t.Fatalf("unexpected avatar size for %s: %v", b.ID, im.Bounds())
			}
		}
	}

	for _, dark := range []bool{false, true} {
		frame, err := RenderWelcomeStill(dark, 20, true)
		if err != nil {
			t.Fatalf("RenderWelcomeStill(dark=%v) failed: %v", dark, err)
		}
		if frame.Bounds().Dx() != 960 || frame.Bounds().Dy() != 540 {
			t.Fatalf("unexpected render still size: %v", frame.Bounds())
		}
	}
}

func TestRegisteredLayers(t *testing.T) {
	for _, id := range []string{"shiba", "corgi", "frenchie", "poodle", "husky", "dachshund", "dahuang", "tusong", "tiebaojin", "huagou"} {
		if FindBreed(id).ID != id {
			t.Fatalf("missing breed %s", id)
		}
	}
	for _, breed := range Breeds {
		names := []string{"breed_" + breed.ID, breed.ID + "_headphones"}
		for _, group := range [][]Option{Hats, Eyewears, Trinkets} {
			for _, opt := range group {
				if opt.ID != "none" {
					names = append(names, breed.ID+"_"+opt.ID)
				}
			}
		}
		for _, name := range names {
			img := loadRaw(name + ".png")
			if img.Bounds().Dx() != 256 || img.Bounds().Dy() != 256 {
				t.Errorf("%s must match the avatar canvas", name)
			}
		}
	}
}

func TestWelcomeLoopAssets(t *testing.T) {
	if logo := loadRaw("logo.png"); logo.Bounds().Dx() != 256 || logo.Bounds().Dy() != 256 {
		t.Fatal("unexpected logo size")
	}
	for i := 0; i < 60; i++ {
		frame := loadRaw(fmt.Sprintf("pose_%d.png", i))
		if frame.Bounds().Dx() != 400 || frame.Bounds().Dy() != 300 {
			t.Fatalf("unexpected pose %d bounds %v", i, frame.Bounds())
		}
	}
}

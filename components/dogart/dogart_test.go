package dogart

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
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

func TestAppIconPNG(t *testing.T) {
	data := AppIconPNG()
	if len(data) == 0 {
		t.Fatal("AppIconPNG returned empty bytes")
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("AppIconPNG decode failed: %v", err)
	}
	if img.Bounds().Dx() != 512 || img.Bounds().Dy() != 512 {
		t.Fatalf("unexpected app icon bounds: %v", img.Bounds())
	}

	rgba := image.NewRGBA(img.Bounds())
	for y := 0; y < 512; y++ {
		for x := 0; x < 512; x++ {
			rgba.Set(x, y, img.At(x, y))
		}
	}

	if c := rgba.RGBAAt(4, 4); c.A != 0 {
		t.Fatalf("expected transparent outer corner (4,4), got %+v", c)
	}
	if c := rgba.RGBAAt(76, 76); c.R <= 240 || c.G <= 240 || c.B <= 240 || c.A != 255 {
		t.Fatalf("expected opaque light tile background at (76,76), got %+v", c)
	}

	darkInkCount := 0
	for y := 72; y <= 440; y += 2 {
		for x := 72; x <= 440; x += 2 {
			c := rgba.RGBAAt(x, y)
			if c.R < 50 && c.G < 50 && c.B < 50 && c.A == 255 {
				darkInkCount++
			}
		}
	}
	if darkInkCount < 3000 {
		t.Fatalf("expected prominent Tiebaojin dark ink coverage inside centered region, got %d sampled pixels", darkInkCount)
	}

	// Verify callers cannot mutate the cached slice.
	data[0] ^= 0xFF
	again := AppIconPNG()
	if _, err := png.Decode(bytes.NewReader(again)); err != nil {
		t.Fatalf("cached AppIconPNG corrupted after caller mutation: %v", err)
	}
}

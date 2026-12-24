package dogart

import (
	"fmt"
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

	// Top-left background pixel must be light in Light mode and dark in Dark mode.
	lr, lg, lb := lightImg.RGBAAt(4, 4).R, lightImg.RGBAAt(4, 4).G, lightImg.RGBAAt(4, 4).B
	dr, dg, db := darkImg.RGBAAt(4, 4).R, darkImg.RGBAAt(4, 4).G, darkImg.RGBAAt(4, 4).B
	if lr != 255 || lg != 255 || lb != 255 {
		t.Fatalf("expected pure white default backdrop in light mode, got rgb(%d,%d,%d)", lr, lg, lb)
	}
	if int(dr)+int(dg)+int(db) > 180 {
		t.Fatalf("expected dark backdrop in dark mode, got rgb(%d,%d,%d)", dr, dg, db)
	}

	// Verify ink strokes invert from dark (<80) in Light mode to bright (>200) in Dark mode.
	darkInkFound, lightInkFound := false, false
	for y := 0; y < 256; y += 2 {
		for x := 0; x < 256; x += 2 {
			lc := lightImg.RGBAAt(x, y)
			dc := darkImg.RGBAAt(x, y)
			if lc.R < 50 && lc.G < 50 && lc.B < 50 {
				darkInkFound = true
			}
			if dc.R > 210 && dc.G > 210 && dc.B > 210 {
				lightInkFound = true
			}
		}
	}
	if !darkInkFound {
		t.Fatal("expected dark line-art ink pixels in light mode")
	}
	if !lightInkFound {
		t.Fatal("expected inverted light line-art ink pixels in dark mode")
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

package desktop

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	dcomp "github.com/QinYangWang/brus/desktop/components"
	"github.com/QinYangWang/brus/durable"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestModelBrandKeyMapping(t *testing.T) {
	cases := map[string]string{
		"remote-magpie/kimi/k3.1-pro":                   "kimi",
		"codex/gpt-6-astra":                             "openai",
		"remote-magpie/openrouter/google/gemini-4-neon": "gemini",
		"deepseek-chat":                                 "deepseek",
	}
	for model, want := range cases {
		if got := dcomp.ModelBrandKey(model, "magpie"); got != want {
			t.Fatalf("ModelBrandKey(%q) = %q, want %q", model, got, want)
		}
	}
	if got := dcomp.ModelBrandKey("custom-local-model", "magpie（本机）"); got != "magpie" {
		t.Fatalf("fallback brand = %q, want magpie", got)
	}
}

func TestModelDropdownBrandLogosAndScrollArrows(t *testing.T) {
	a := &app{host: "Local"}
	models := []string{
		"remote-magpie/kimi/k3.1-pro", "remote-magpie/kimi/k3.2-flash", "deepseek/deepseek-chat",
		"anthropic/claude-sonnet-4", "openai/gpt-4.1", "google/gemini-2.5-pro", "qwen/qwen3-coder",
		"remote-magpie/openrouter/nvidia/nemotron-3.5-super-vl:free", "xai/grok-4",
	}
	a.info = durable.Info{Models: models, ModelProviders: map[string]string{}}
	st := &dcomp.ModelDropdownState{}
	dropText := &dcomp.ModelDropdownText{SelectModels: "Models", SelectedCountFmt: "Selected %d"}
	st.Text = dropText
	v := ui.NewTester(func() {
		ui.Column().Style(s.Width(420)).Children(func() {
			dcomp.ModelDropdown("Pick model", models, models[:2], st, false, false, nil, "magpie")
		})
	}, 640, 700)
	v.SetLocale("en")
	for range 3 {
		v.Frame()
	}
	if err := v.Click("Pick model"); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		v.Frame()
	}
	if _, ok := v.Find("Scroll up"); ok {
		t.Fatal("dropdown at top should not show up arrow")
	}
	if _, ok := v.Find("Scroll down"); !ok {
		t.Fatal("dropdown with 9 models should show down arrow")
	}

	// Verify provider logo pixels are drawn in the left icon slot of the first option.
	optR, ok := v.Find("remote-magpie/kimi/k3.1-pro")
	if !ok || optR.W == 0 {
		t.Fatalf("option row rect missing: %+v", optR)
	}
	// Text column must start well right of the icon (no overlap).
	if textR, okText := v.Find("k3.1-pro"); !okText || textR.X-optR.X < 36 {
		t.Fatalf("brand icon overlaps model text: row=%+v text=%+v", optR, textR)
	}
	img := v.Image()
	// Row left padding 10..26 contains logo; check at least one pixel differs strongly from white.
	logoFound := false
	for y := int(optR.Y) + 8; y < int(optR.Y+optR.H)-8 && !logoFound; y++ {
		for x := int(optR.X) + 8; x < int(optR.X)+28; x++ {
			px := img.RGBAAt(x, y)
			if int(px.R)+int(px.G)+int(px.B) < 650 { // colored or dark logo glyph pixel on white background
				logoFound = true
				break
			}
		}
	}
	if !logoFound {
		t.Fatal("no provider logo pixels found in dropdown row icon area")
	}

	if dir := os.Getenv("BRUS_PREVIEW_DIR"); dir != "" {
		os.MkdirAll(dir, 0755)
		saveImage := func(name string) {
			v.SetScale(2)
			for range 3 {
				v.Frame()
			}
			f, _ := os.Create(filepath.Join(dir, name+".png"))
			png.Encode(f, v.Image())
			f.Close()
			v.SetScale(1)
		}
		saveImage("settings-provider-dropdown-open")
		if err := v.Click("Scroll down"); err != nil {
			t.Fatal(err)
		}
		v.Advance(500 * time.Millisecond)
		for range 4 {
			v.Frame()
		}
		if _, ok := v.Find("Scroll up"); !ok {
			t.Fatal("after scrolling down, up arrow missing")
		}
		saveImage("settings-provider-dropdown-scrolled")
	}
}

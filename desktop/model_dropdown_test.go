package desktop

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/QinYangWang/brus/components"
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
		if got := components.ModelBrandKey(model, "magpie"); got != want {
			t.Fatalf("ModelBrandKey(%q) = %q, want %q", model, got, want)
		}
	}
	if got := components.ModelBrandKey("custom-local-model", "magpie (Local)"); got != "magpie" {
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
	st := &components.ModelDropdownState{}
	dropText := &components.ModelDropdownText{SelectModels: "Models", SelectedCountFmt: "Selected %d"}
	st.Text = dropText
	v := ui.NewTester(func() {
		ui.Column().Style(s.Width(420)).Children(func() {
			components.ModelDropdown("Pick model", models, models[:2], st, false, false, nil, "magpie")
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

func TestProviderBrandIconVerticalCentering(t *testing.T) {
	keys := []string{
		"openai", "claude", "anthropic", "copilot", "github", "grok", "xai",
		"kimi", "moonshot", "vercel", "mimo", "deepseek", "openrouter", "gemini",
		"zhipu", "siliconcloud", "ollama", "magpie", "qwen", "minimax", "mistral",
		"doubao", "hunyuan", "baichuan", "stepfun", "perplexity", "groq", "lobehub",
	}
	for _, key := range keys {
		key := key
		v := ui.NewTester(func() {
			ui.Box().Style(s.Width(48), s.Height(48), s.Background(s.Hex("#ffffff")), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				components.ProviderBrandIcon(key, 24, s.Hex("#000000"))
			})
		}, 48, 48)
		v.Frame()
		img := v.Image()
		top, bot := -1, -1
		for y := 0; y < 48; y++ {
			for x := 0; x < 48; x++ {
				c := img.RGBAAt(x, y)
				if c.R < 245 || c.G < 245 || c.B < 245 {
					if top < 0 {
						top = y
					}
					bot = y
				}
			}
		}
		if top < 0 {
			t.Fatalf("brand icon %q rendered no pixels", key)
		}
		mid := float64(top+bot) / 2
		if dy := mid - 23.5; dy < -0.6 || dy > 0.6 {
			t.Errorf("brand icon %q off-center vertically: y=%d..%d mid=%.1f (dy=%+.1f)", key, top, bot, mid, dy)
		}
	}

	chipModels := []string{
		"codex/gpt-5.6-luna",
		"remote-magpie/google/models/gemini-4-argon",
		"remote-magpie/kimi/k3.1-pro",
		"remote-magpie/openrouter/openrouter/free",
		"vercel/v0",
	}
	for _, model := range chipModels {
		model := model
		v := ui.NewTester(func() {
			ui.Box().Style(s.Width(400), s.Height(46), s.Background(s.Hex("#f5f5f5")), s.Padding(10)).Children(func() {
				components.ModelChip(model, model, "")
			})
		}, 400, 46)
		v.Frame()
		img := v.Image()
		icTop, icBot := -1, -1
		// Chip left padding is 9px inside 10px container padding => icon sits at x=19..32.
		for y := 10; y < 36; y++ {
			for x := 19; x <= 33; x++ {
				c := img.RGBAAt(x, y)
				if c.R < 220 || c.G < 220 || c.B < 220 {
					if icTop < 0 {
						icTop = y
					}
					icBot = y
				}
			}
		}
		if icTop < 0 {
			t.Fatalf("ModelChip(%q) rendered no icon pixels", model)
		}
		mid := float64(icTop+icBot) / 2
		if dy := mid - 22.5; dy < -0.5 || dy > 0.5 {
			t.Errorf("ModelChip(%q) icon off-center vertically: y=%d..%d mid=%.1f (dy=%+.1f, chip mid=22.5)", model, icTop, icBot, mid, dy)
		}
	}
}

package desktop

import (
	"slices"
	"testing"
	"time"

	"github.com/QinYangWang/brus/durable"
	"github.com/egoist/mygo/ui"
)

func TestProviderProtocolKindsAndAzureHint(t *testing.T) {
	if !slices.Equal(providerAPIKinds, []string{"chat", "responses", "anthropic", "gemini", "azure"}) {
		t.Fatalf("providerAPIKinds = %v", providerAPIKinds)
	}
	if len(providerAPILabels) != len(providerAPIKinds) {
		t.Fatal("provider API labels length mismatch")
	}
	for i, kind := range providerAPIKinds {
		if got := providerAPIIndex(kind); got != i {
			t.Fatalf("providerAPIIndex(%q) = %d, want %d", kind, got, i)
		}
		if got := providerAPIKindAt(i); got != kind {
			t.Fatalf("providerAPIKindAt(%d) = %q, want %q", i, got, kind)
		}
	}
	if providerAPIKindAt(-1) != "chat" || providerAPIKindAt(99) != "chat" {
		t.Fatal("out-of-range API index fallback failed")
	}
	if providerBaseURLLabelKey("azure") != "endpointURLAzure" || providerBaseURLLabelKey("gemini") != "endpointURL" {
		t.Fatal("base URL label key mapping wrong")
	}
	azPh := providerBaseURLPlaceholder("azure")
	if want := "https://my-resource.openai.azure.com/openai/deployments/my-deploy/responses?api-version=2025-04-01-preview"; azPh != want {
		t.Fatalf("azure placeholder = %q, want %q", azPh, want)
	}
	foundNative := false
	for _, p := range apiPresets {
		if p.Name == "Google Gemini Native" {
			foundNative = true
			if p.API != "gemini" || p.BaseURL != "https://generativelanguage.googleapis.com/v1beta" {
				t.Fatalf("unexpected native gemini preset: %+v", p)
			}
		}
	}
	if !foundNative {
		t.Fatal("Google Gemini Native preset missing")
	}
}

func TestProviderAzureAndGeminiFormSubmission(t *testing.T) {
	pc := &stubProvidersClient{}
	queue := make(chan func(), 32)
	a := &app{host: "Local", page: "providers", c: pc, ctx: t.Context(), dispatch: func(fn func()) { queue <- fn }, connection: "Connected"}
	a.prov.loaded = true
	a.prov.catalog, _ = durable.SubscriptionCatalog(t.Context())

	v := ui.NewTester(a.preferences, 1280, 1060)
	v.Frame()
	v.Frame()
	if err := v.Click(testTr(a, "addProvider")); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	v.Frame()
	if err := v.Click(testTr(a, "searchProvider")); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	v.Type("Google Gemini Native")
	v.Frame()
	v.Frame()
	if err := v.Click("Google Gemini Native"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	v.Frame()
	if a.prov.mode != "api" || a.providerCustomValue("api", a.prov.selectedPreset, "chat") != "gemini" {
		t.Fatalf("expected gemini api kind on native preset, got %q", a.providerCustomValue("api", a.prov.selectedPreset, "chat"))
	}

	drain := func() {
		for i := 0; i < 10; i++ {
			select {
			case fn := <-queue:
				fn()
			default:
				return
			}
		}
	}

	if err := v.Click("Azure Responses"); err != nil {
		t.Fatalf("click Azure Responses segment: %v (%v)", err, v.Texts())
	}
	v.Frame()
	azureURL := "https://my-resource.openai.azure.com/openai/deployments/my-deploy/responses?api-version=2025-04-01-preview"
	azLabel := testTr(a, "endpointURLAzure")
	if _, ok := v.Find(azLabel); !ok {
		t.Fatalf("azure endpoint label missing: %v", v.Texts())
	}
	if err := v.Click(azLabel); err != nil {
		t.Fatal(err)
	}
	v.Key(ui.Cmd, ui.KeyA)
	v.Type(azureURL)
	v.Frame()

	if err := v.Click(testTr(a, "saveProvider")); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		drain()
		v.Frame()
		pc.mu.Lock()
		n := len(pc.added)
		pc.mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	drain()
	pc.mu.Lock()
	defer pc.mu.Unlock()
	if len(pc.added) != 1 {
		t.Fatalf("AddProvider calls = %d, want 1", len(pc.added))
	}
	in := pc.added[0]
	if in.API != "azure" || in.BaseURL != azureURL {
		t.Fatalf("Azure ProviderInput = API %q BaseURL %q", in.API, in.BaseURL)
	}
}

package desktop

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/QinYangWang/brus/client"
	"github.com/QinYangWang/brus/desktop/components"
	"github.com/QinYangWang/brus/durable"
	"github.com/egoist/mygo/ui"
)

type stubProvidersClient struct {
	client.Client
	mu          sync.Mutex
	items       []durable.ProviderSpec
	setModelsIn []string
	added       []durable.ProviderInput
}

func (s *stubProvidersClient) snapshotModels() ([]string, []durable.ProviderSpec) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.setModelsIn...), append([]durable.ProviderSpec(nil), s.items...)
}

func (s *stubProvidersClient) List(context.Context) ([]durable.Session, error) { return nil, nil }
func (s *stubProvidersClient) Info(context.Context) (durable.Info, error) {
	return durable.Info{Models: []string{"m1"}, Workspaces: []string{"local"}}, nil
}
func (s *stubProvidersClient) Snapshot(context.Context, string, int64) (durable.Snapshot, error) {
	return durable.Snapshot{}, nil
}
func (s *stubProvidersClient) Providers(context.Context) ([]durable.ProviderSpec, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]durable.ProviderSpec(nil), s.items...), nil
}
func (s *stubProvidersClient) SubscriptionCatalog(context.Context) ([]durable.SubscriptionCatalogItem, error) {
	return durable.SubscriptionCatalog(context.Background())
}
func (s *stubProvidersClient) AddProvider(_ context.Context, in durable.ProviderInput) ([]durable.ProviderSpec, error) {
	s.mu.Lock()
	s.added = append(s.added, in)
	s.mu.Unlock()
	return s.items, nil
}
func (s *stubProvidersClient) RemoveProvider(context.Context, string) ([]durable.ProviderSpec, error) {
	return s.items, nil
}
func (s *stubProvidersClient) SetProviderModels(_ context.Context, _ string, models []string) ([]durable.ProviderSpec, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.setModelsIn = append([]string(nil), models...)
	next := make([]durable.ProviderSpec, len(s.items))
	copy(next, s.items)
	for i := range next {
		next[i].Models = append([]string(nil), models...)
	}
	s.items = next
	return append([]durable.ProviderSpec(nil), next...), nil
}
func (s *stubProvidersClient) AddSubscriptionToken(context.Context, string, string) ([]durable.ProviderSpec, error) {
	return s.items, nil
}
func (s *stubProvidersClient) ImportProviderSubscription(context.Context, string) ([]durable.ProviderSpec, error) {
	return s.items, nil
}
func (s *stubProvidersClient) StartProviderLogin(context.Context, string) (durable.ProviderLogin, error) {
	return durable.ProviderLogin{}, nil
}
func (s *stubProvidersClient) ProviderLoginStatus(context.Context, string) (durable.ProviderLogin, error) {
	return durable.ProviderLogin{}, nil
}
func (s *stubProvidersClient) CompleteProviderLogin(context.Context, string, string) (durable.ProviderLogin, error) {
	return durable.ProviderLogin{}, nil
}
func (s *stubProvidersClient) FetchProviderModels(context.Context, string, string) ([]string, error) {
	return nil, nil
}

var _ client.ProvidersClient = (*stubProvidersClient)(nil)

func TestProviderSettingsCardAndAddPopover(t *testing.T) {
	pc := &stubProvidersClient{items: []durable.ProviderSpec{
		{ID: "1", Name: "magpie", Kind: "api", Detail: "API key sk-…7890", QuotaPct: -1},
	}}
	a := &app{host: "Local", page: "providers", c: pc, ctx: t.Context(), dispatch: func(fn func()) { fn() }, connection: "Connected"}
	a.prov.loaded = true
	a.prov.items = pc.items
	a.prov.catalog, _ = durable.SubscriptionCatalog(t.Context())

	v := ui.NewTester(a.preferences, 900, 900)
	v.Frame()
	v.Frame()
	if _, ok := v.Find(testTr(a, "pageProviders")); !ok {
		t.Fatal("provider settings section missing on providers page")
	}
	if _, ok := v.Find("magpie"); !ok {
		t.Fatal("configured provider row missing")
	}
	if err := v.Click(testTr(a, "addProvider")); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	v.Frame()
	if !a.prov.popoverOpen {
		t.Fatal("add provider popover did not open")
	}
	for _, label := range []string{"ChatGPT", "Claude", "GitHub Copilot", "Grok", "Kimi Code", "Vercel Token Pass", "MiMo Token Plan"} {
		if _, ok := v.Find(label); !ok {
			t.Fatalf("subscription option %q missing in popover", label)
		}
	}
	if err := v.Click(testTr(a, "searchProvider")); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	v.Type("magpie")
	v.Frame()
	v.Frame()
	if a.prov.popoverQuery != "magpie" {
		t.Fatalf("popover search query = %q", a.prov.popoverQuery)
	}
	if _, ok := v.Find("OpenAI"); ok {
		t.Fatal("OpenAI should be filtered out by magpie search")
	}
	if err := v.Click(testTr(a, "presetMagpie")); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	v.Frame()
	if a.prov.mode != "api" || a.prov.popoverOpen {
		t.Fatalf("expected api form to open after preset click, mode=%q open=%v", a.prov.mode, a.prov.popoverOpen)
	}
	if _, ok := v.Find(testTr(a, "saveProvider")); !ok {
		t.Fatal("provider save button missing")
	}
	if _, ok := v.Find(testTr(a, "selectModelsEnable")); !ok {
		t.Fatal("model dropdown missing in provider add form")
	}
}

func TestProviderBrandIconsFromLobeHub(t *testing.T) {
	for _, key := range []string{"chatgpt", "claude", "anthropic", "github-copilot", "grok", "kimi", "vercel", "mimo", "deepseek", "openrouter", "gemini", "zhipu", "ollama", "xai", "openai", "magpie", "siliconflow", "qwen", "minimax", "mistral"} {
		icon, _ := components.BrandIcon(key)
		if icon == nil {
			t.Fatalf("expected embedded LobeHub icon for %q", key)
		}
	}
}

func TestProviderModelDropdownTogglesModels(t *testing.T) {
	pc := &stubProvidersClient{items: []durable.ProviderSpec{
		{ID: "p1", Name: "deepseek", Kind: "api", API: "chat", BaseURL: "https://api.deepseek.com", Models: []string{"deepseek-chat", "deepseek-reasoner"}, AvailableModels: []string{"deepseek-chat", "deepseek-reasoner", "deepseek-v4-flash"}, QuotaPct: -1},
	}}
	queue := make(chan func(), 32)
	a := &app{host: "Local", page: translate(localeZhHans, "pageProviders"), c: pc, ctx: t.Context(), dispatch: func(fn func()) { queue <- fn }, connection: "Connected"}
	a.prov.loaded = true
	a.prov.items = pc.items
	a.prov.catalog, _ = durable.SubscriptionCatalog(t.Context())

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

	v := ui.NewTester(a.preferences, 1100, 900)
	v.Frame()
	v.Frame()

	if err := v.Click(testTr(a, "modelsListPrefix") + "deepseek"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	v.Frame()
	if err := v.Click("deepseek-v4-flash"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		drain()
		v.Frame()
		in, items := pc.snapshotModels()
		if len(in) == 3 && len(items) == 1 && len(items[0].Models) == 3 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	drain()
	v.Frame()
	in, items := pc.snapshotModels()
	if len(in) != 3 || in[2] != "deepseek-v4-flash" {
		t.Fatalf("SetProviderModels called with %v", in)
	}
	if len(items[0].Models) != 3 {
		t.Fatalf("backend provider models not updated: %+v", items[0].Models)
	}
}

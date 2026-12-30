package durable

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
)

type countingSecrets struct {
	*MemorySecretStore
	reads atomic.Int32
	deny  atomic.Bool
}

func (s *countingSecrets) Get(key string) ([]byte, error) {
	s.reads.Add(1)
	if s.deny.Load() {
		return nil, errors.New("denied")
	}
	return s.MemorySecretStore.Get(key)
}

const testProviderKey = "sk-test-brush-key-1234567890"

func TestProvidersUseInjectedSecretsAndSurviveRestart(t *testing.T) {
	const modelID = "deepseek-test-model"
	var gotAuth, gotModel string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			gotAuth = r.Header.Get("Authorization")
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]string{{"id": modelID}}})
		case "/v1/chat/completions":
			gotAuth = r.Header.Get("Authorization")
			body, _ := io.ReadAll(r.Body)
			var payload struct {
				Model string `json:"model"`
			}
			_ = json.Unmarshal(body, &payload)
			gotModel = payload.Model
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"来自提供商\"}}]}\n\ndata: {\"choices\":[{\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()

	dir := t.TempDir()
	metaPath := filepath.Join(dir, "providers.json")
	wsDir := filepath.Join(dir, "ws")
	_ = os.MkdirAll(wsDir, 0o700)
	secrets := &countingSecrets{MemorySecretStore: NewMemorySecretStore()}
	ctx := t.Context()

	openRuntime := func() *Runtime {
		r, err := Open(Config{
			Path:          filepath.Join(dir, "brus.db"),
			Roots:         map[string]string{"local": wsDir},
			Workers:       0,
			ProvidersPath: metaPath,
			Secrets:       secrets,
			Engine:        agent.Engine{Providers: map[string]ai.Provider{}},
		})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}

	r := openRuntime()
	items, err := r.AddProvider(ctx, ProviderInput{
		Name: "DeepSeek 测试", BaseURL: upstream.URL + "/v1", Key: testProviderKey,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Detail == "" || gotAuth != "Bearer "+testProviderKey {
		t.Fatalf("unexpected providers or auth: %+v auth=%q", items, gotAuth)
	}
	spec := items[0]
	if spec.KeyPrefix != "sk-" || spec.KeySuffix != "7890" {
		t.Fatalf("expected key hint for display, got prefix=%q suffix=%q", spec.KeyPrefix, spec.KeySuffix)
	}
	if !slices.Contains(mustModels(t, r), modelID) {
		t.Fatalf("model %q not registered: %v", modelID, mustModels(t, r))
	}

	// Metadata file must exist with 0600 permissions and never contain the key.
	raw, err := os.ReadFile(metaPath)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte(testProviderKey)) || bytes.Contains(raw, []byte("sk-test")) {
		t.Fatalf("secret leaked into metadata file: %s", raw)
	}
	if st, _ := os.Stat(metaPath); st.Mode().Perm() != 0o600 {
		t.Fatalf("metadata permissions = %v", st.Mode().Perm())
	}
	if got, err := secrets.Get("provider/" + spec.ID); err != nil || string(got) != testProviderKey {
		t.Fatalf("secret missing from SecretStore: err=%v", err)
	}

	// Live inference against the configured provider.
	p := r.engineSnapshot().Providers[modelID]
	if p == nil {
		t.Fatal("provider missing from engine snapshot")
	}
	res, err := p.Stream(ctx, ai.Request{Model: modelID, Messages: []ai.Message{{Role: "user", Content: "hi"}}}, func(string) error { return nil })
	if err != nil || res.Message.Content != "来自提供商" {
		t.Fatalf("stream result=%+v err=%v", res, err)
	}
	if gotAuth != "Bearer "+testProviderKey || gotModel != modelID {
		t.Fatalf("upstream saw auth=%q model=%q", gotAuth, gotModel)
	}

	// Restart restores models and key from metadata + SecretStore.
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	secrets.reads.Store(0)
	secrets.deny.Store(true)
	r = openRuntime()
	defer r.Close()
	if !slices.Contains(mustModels(t, r), modelID) {
		t.Fatalf("model lost after restart: %v", mustModels(t, r))
	}
	p = r.engineSnapshot().Providers[modelID]
	if secrets.reads.Load() != 0 {
		t.Fatal("startup accessed credentials")
	}
	if _, err := p.Stream(ctx, ai.Request{}, func(string) error { return nil }); err == nil {
		t.Fatal("denied credential accepted")
	}
	secrets.deny.Store(false)
	if _, err := p.Stream(ctx, ai.Request{Model: modelID, Messages: []ai.Message{{Role: "user", Content: "again"}}}, func(string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if gotAuth != "Bearer "+testProviderKey {
		t.Fatalf("after restart auth=%q", gotAuth)
	}

	if _, err := p.Stream(ctx, ai.Request{}, func(string) error { return nil }); err != nil || secrets.reads.Load() != 2 {
		t.Fatal("successful credential read was not cached")
	}
	// Removal deletes both metadata entry and stored secret.
	if _, err := r.RemoveProvider(ctx, spec.ID); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(mustModels(t, r), modelID) {
		t.Fatal("model still registered after removal")
	}
	if _, err := secrets.Get("provider/" + spec.ID); !isSecretMissing(err) {
		t.Fatalf("secret not deleted: %v", err)
	}
}

func TestProvidersMemoryOnlyWhenNoPath(t *testing.T) {
	r, err := Open(Config{
		Path: filepath.Join(t.TempDir(), "m.db"), Roots: map[string]string{"w": t.TempDir()}, Workers: 0,

		Engine: agent.Engine{Providers: map[string]ai.Provider{"builtin": testProviderStatic{}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if _, ok := r.providers.secrets.(*MemorySecretStore); !ok {
		t.Fatal("expected in-memory credentials")
	}
	if _, err := r.AddProvider(t.Context(), ProviderInput{Name: "M", BaseURL: "https://example.invalid", Models: []string{"m1"}, Key: testProviderKey}); err != nil {
		t.Fatal(err)
	}
	// Default provider path must remain empty so unit tests never touch ~/.brus.
	r.providers.mu.Lock()
	p := r.providers.pathLocked()
	r.providers.mu.Unlock()
	if p != "" {
		t.Fatalf("memory-only store unexpectedly wrote to %q", p)
	}
	// Builtin models must survive rebuild.
	if !slices.Contains(mustModels(t, r), "builtin") {
		t.Fatal("rebuild removed non-stored builtin model")
	}
}

type testProviderStatic struct{}

func (testProviderStatic) Stream(_ context.Context, _ ai.Request, emit ai.Emit) (ai.Result, error) {
	_ = emit("ok")
	return ai.Result{Message: ai.Message{Role: "assistant", Content: "ok"}}, nil
}

func mustModels(t *testing.T, r *Runtime) []string {
	t.Helper()
	info, err := r.Info(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return info.Models
}

func TestSetProviderModelsUpdatesEnabledSubset(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]string{{"id": "m-a"}, {"id": "m-b"}}})
	}))
	defer upstream.Close()

	dir := t.TempDir()
	secrets := NewMemorySecretStore()
	r, err := Open(Config{
		Path: filepath.Join(t.TempDir(), "b.db"), Roots: map[string]string{"local": dir}, Workers: 0,
		ProvidersPath: filepath.Join(dir, "providers.json"), Secrets: secrets,
		Engine: agent.Engine{Providers: map[string]ai.Provider{}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	items, err := r.AddProvider(t.Context(), ProviderInput{Name: "multi", BaseURL: upstream.URL, Key: testProviderKey})
	if err != nil || len(items) != 1 {
		t.Fatal(items, err)
	}
	id := items[0].ID
	if len(items[0].AvailableModels) != 2 {
		t.Fatalf("AvailableModels not populated: %+v", items[0])
	}
	items, err = r.SetProviderModels(t.Context(), id, []string{"m-b"})
	if err != nil || len(items[0].Models) != 1 || items[0].Models[0] != "m-b" || len(items[0].AvailableModels) != 2 {
		t.Fatalf("SetProviderModels result: %+v err=%v", items, err)
	}
	models := mustModels(t, r)
	if !slices.Contains(models, "m-b") || slices.Contains(models, "m-a") {
		t.Fatalf("runtime model registry not updated: %v", models)
	}
}

func TestInfoEffortSupport(t *testing.T) {
	r := Runtime{cfg: Config{Engine: agent.Engine{Providers: map[string]ai.Provider{
		"direct": ai.Anthropic{}, "gateway/claude": ai.Chat{}, "responses": ai.Responses{},
		"alias/model": aliasedProvider{noEffort: true, providerName: "Claude"},
	}}}}
	info, err := r.Info(t.Context())
	if err != nil || info.ModelProviders["alias/model"] != "Claude" || !slices.Equal(info.ModelsWithoutEffort, []string{"alias/model", "direct"}) {
		t.Fatal(info, err)
	}
}

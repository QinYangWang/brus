package durable

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QinYangWang/brus/ai"
)

func TestBuildProviderGeminiAzureVertex(t *testing.T) {
	gemURL := "https://generativelanguage.googleapis.com/v1beta"
	p, err := BuildProvider(providerRecord{ProviderSpec: ProviderSpec{API: "gemini", BaseURL: gemURL + "/"}, Secret: "k"}, "gemini-2.5-pro")
	if err != nil {
		t.Fatal(err)
	}
	g, ok := p.(ai.Gemini)
	if !ok || g.Vertex || g.Chat.URL != gemURL || g.Chat.Key != "k" {
		t.Fatalf("gemini provider mismatch: %#v", p)
	}
	p2, err := BuildProvider(providerRecord{ProviderSpec: ProviderSpec{API: "vertex", BaseURL: "https://us-central1-aiplatform.googleapis.com/v1"}, Secret: "tok"}, "m")
	if err != nil {
		t.Fatal(err)
	}
	v, ok := p2.(ai.Gemini)
	if !ok || !v.Vertex {
		t.Fatalf("vertex provider mismatch: %#v", p2)
	}
	azURL := "https://my-resource.openai.azure.com/openai/deployments/d1/responses?api-version=2025-04-01-preview"
	p3, err := BuildProvider(providerRecord{ProviderSpec: ProviderSpec{API: "azure", BaseURL: azURL}, Secret: "ak"}, "d1")
	if err != nil {
		t.Fatal(err)
	}
	az, ok := p3.(ai.Azure)
	if !ok || az.Chat.URL != azURL || az.Chat.Key != "ak" {
		t.Fatalf("azure provider mismatch: %#v", p3)
	}
	if got := fullEndpoint(azURL, "azure"); got != azURL {
		t.Fatalf("azure endpoint rewritten: %q", got)
	}
	if _, err := FetchProviderModels(t.Context(), azURL, "ak"); err == nil || !strings.Contains(err.Error(), "deployment") {
		t.Fatalf("expected azure manual model error, got %v", err)
	}
}

func TestFetchGeminiModelsNative(t *testing.T) {
	var gotKey string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1beta/models" {
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		gotKey = r.Header.Get("x-goog-api-key")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"models": []map[string]string{{"name": "models/gemini-2.5-pro"}, {"name": "models/gemini-2.5-flash"}},
		})
	}))
	defer srv.Close()
	ids, err := fetchGeminiModels(t.Context(), srv.URL+"/v1beta", "secret-key")
	if err != nil {
		t.Fatal(err)
	}
	if gotKey != "secret-key" || strings.Join(ids, ",") != "gemini-2.5-pro,gemini-2.5-flash" {
		t.Fatalf("unexpected models or key: %v %q", ids, gotKey)
	}
}

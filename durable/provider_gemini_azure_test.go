package durable

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QinYangWang/brus/ai"
)

func TestBuildProviderGeminiAzureVertex(t *testing.T) {
	t.Run("gemini native", func(t *testing.T) {
		var gotPath, gotQuery, gotKey string
		var gotBody map[string]any
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotPath = r.URL.Path
			gotQuery = r.URL.RawQuery
			gotKey = r.Header.Get("x-goog-api-key")
			_ = json.NewDecoder(r.Body).Decode(&gotBody)
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, "data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":\"ok\"}]},\"finishReason\":\"STOP\"}]}\n\n")
		}))
		defer srv.Close()
		gemURL := srv.URL + "/v1beta"
		ep, err := BuildProvider(providerRecord{ProviderSpec: ProviderSpec{API: "gemini", BaseURL: gemURL + "/"}, Secret: "k"}, "gemini-2.5-pro")
		if err != nil {
			t.Fatal(err)
		}
		if ep.Model.API != ai.API("google-generative-ai") || ep.Options.APIKey != "k" {
			t.Fatalf("gemini endpoint mismatch: api=%q key=%q", ep.Model.API, ep.Options.APIKey)
		}
		msg, err := modelEndpointMessage(t.Context(), ep, ai.TranscriptContext{Messages: []ai.ChatMessage{userTextMessage("hi")}})
		if err != nil || msg.Text() != "ok" {
			t.Fatalf("gemini stream failed: %q %v", msg.Text(), err)
		}
		if gotPath != "/v1beta/models/gemini-2.5-pro:streamGenerateContent" || !strings.Contains(gotQuery, "alt=sse") || gotKey != "k" || gotBody["contents"] == nil {
			t.Fatalf("unexpected gemini request path=%s query=%s key=%s body=%v", gotPath, gotQuery, gotKey, gotBody)
		}
	})

	t.Run("vertex native", func(t *testing.T) {
		var gotPath, gotAuth string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotPath = r.URL.Path
			gotAuth = r.Header.Get("Authorization")
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, "data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":\"ok\"}]},\"finishReason\":\"STOP\"}]}\n\n")
		}))
		defer srv.Close()
		ep, err := BuildProvider(providerRecord{ProviderSpec: ProviderSpec{API: "vertex", BaseURL: srv.URL + "/v1beta1"}, Secret: "tok"}, "m")
		if err != nil {
			t.Fatal(err)
		}
		if ep.Model.API != ai.APIGoogleVertex {
			t.Fatalf("vertex api mismatch: %q", ep.Model.API)
		}
		if _, err := modelEndpointMessage(t.Context(), ep, ai.TranscriptContext{Messages: []ai.ChatMessage{userTextMessage("hi")}}); err != nil {
			t.Fatal(err)
		}
		if gotPath != "/v1beta1/publishers/google/models/m:streamGenerateContent" || gotAuth != "Bearer tok" {
			t.Fatalf("unexpected vertex request: %s auth=%s", gotPath, gotAuth)
		}
	})

	t.Run("azure native", func(t *testing.T) {
		var gotPath, gotQuery, gotKey string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotPath = r.URL.Path
			gotQuery = r.URL.RawQuery
			gotKey = r.Header.Get("api-key")
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, "data: {\"type\":\"response.output_text.delta\",\"output_index\":0,\"delta\":\"hi\"}\n\ndata: {\"type\":\"response.completed\",\"response\":{\"id\":\"r1\",\"status\":\"completed\"}}\n\n")
		}))
		defer srv.Close()
		azURL := srv.URL + "/openai/deployments/d1/responses?api-version=2025-04-01-preview"
		ep, err := BuildProvider(providerRecord{ProviderSpec: ProviderSpec{API: "azure", BaseURL: azURL}, Secret: "ak"}, "d1")
		if err != nil {
			t.Fatal(err)
		}
		if ep.Model.API != ai.APIAzureOpenAIResponses || ep.Options.BaseURL != azURL || ep.Options.APIKey != "ak" {
			t.Fatalf("azure endpoint mismatch: %+v", ep)
		}
		msg, err := modelEndpointMessage(t.Context(), ep, ai.TranscriptContext{Messages: []ai.ChatMessage{userTextMessage("hi")}})
		if err != nil || msg.Text() != "hi" {
			t.Fatalf("azure stream failed: %q %v", msg.Text(), err)
		}
		if gotPath != "/openai/deployments/d1/responses" || gotQuery != "api-version=2025-04-01-preview" || gotKey != "ak" {
			t.Fatalf("unexpected azure request: path=%s query=%s key=%s", gotPath, gotQuery, gotKey)
		}
		if got := fullEndpoint(azURL, "azure"); got != azURL {
			t.Fatalf("azure endpoint rewritten: %q", got)
		}
		if _, err := FetchProviderModels(t.Context(), azURL, "ak"); err == nil || !strings.Contains(err.Error(), "deployment") {
			t.Fatalf("expected azure manual model error, got %v", err)
		}
	})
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

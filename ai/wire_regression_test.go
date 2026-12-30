package ai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func writeWireSSE(w http.ResponseWriter, events ...string) {
	w.Header().Set("Content-Type", "text/event-stream")
	for _, event := range events {
		_, _ = io.WriteString(w, "data: "+event+"\n\n")
	}
}

func wireObjectList(t *testing.T, v any) []map[string]any {
	t.Helper()
	raw, ok := v.([]any)
	if !ok {
		t.Fatalf("expected array, got %T (%v)", v, v)
	}
	out := make([]map[string]any, len(raw))
	for i, item := range raw {
		m, ok := item.(map[string]any)
		if !ok {
			t.Fatalf("item %d expected object, got %T", i, item)
		}
		out[i] = m
	}
	return out
}

func TestWireRegressionResponsesCompoundIDNativeRoundTrip(t *testing.T) {
	var secondBody map[string]any
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if calls == 1 {
			writeWireSSE(w,
				`{"type":"response.output_item.added","output_index":0,"item":{"type":"function_call","id":"fc_item1","call_id":"call_abc","name":"lookup","arguments":""}}`,
				`{"type":"response.output_item.done","output_index":0,"item":{"type":"function_call","id":"fc_item1","call_id":"call_abc","name":"lookup","arguments":"{\"q\":1}"}}`,
				`{"type":"response.completed","response":{"id":"r1","status":"completed"}}`,
			)
			return
		}
		secondBody = body
		writeWireSSE(w, `{"type":"response.completed","response":{"id":"r2","status":"completed","output":[]}}`)
	}))
	defer srv.Close()
	m := Model{ID: "gpt-5", API: APIOpenAIResponses, Provider: "openai", BaseURL: srv.URL + "/v1", MaxTokens: 1024, ContextWindow: 10000}
	msg1, err := Complete(context.Background(), m, Context{Messages: []ChatMessage{UserMessage{Role: "user", Content: "hi"}}}, StreamOptions{APIKey: "k", HTTPClient: srv.Client()})
	if err != nil {
		t.Fatalf("turn 1: %v", err)
	}
	if len(msg1.ToolCalls()) != 1 || msg1.ToolCalls()[0].ID != "call_abc|fc_item1" {
		t.Fatalf("unexpected turn 1 tool ID: %+v", msg1.ToolCalls())
	}
	next := Context{Messages: []ChatMessage{
		UserMessage{Role: "user", Content: "hi"},
		msg1,
		ToolResultMessage{Role: "toolResult", ToolCallID: msg1.ToolCalls()[0].ID, ToolName: "lookup", Content: []ContentBlock{TextBlock("found")}},
	}}
	if _, err := Complete(context.Background(), m, next, StreamOptions{APIKey: "k", HTTPClient: srv.Client(), MaxTokens: 5}); err != nil {
		t.Fatalf("turn 2: %v", err)
	}
	items := wireObjectList(t, secondBody["input"])
	var fc, out map[string]any
	for _, it := range items {
		switch it["type"] {
		case "function_call":
			fc = it
		case "function_call_output":
			out = it
		}
	}
	if fc == nil || fc["call_id"] != "call_abc" || fc["id"] != "fc_item1" {
		t.Fatalf("function_call not split per upstream rules: %+v", fc)
	}
	if out == nil || out["call_id"] != "call_abc" {
		t.Fatalf("function_call_output call_id not split: %+v", out)
	}
	if _, hasID := out["id"]; hasID {
		t.Fatalf("function_call_output must omit id: %+v", out)
	}
	if secondBody["max_output_tokens"] != float64(16) {
		t.Fatalf("native Responses max_output_tokens floor missing: %v", secondBody["max_output_tokens"])
	}
}

func TestWireRegressionLegacyResponsesCompoundIDRoundTripAndIDGuards(t *testing.T) {
	var secondBody map[string]any
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if calls == 1 {
			writeWireSSE(w,
				`{"type":"response.output_item.done","output_index":0,"item":{"type":"function_call","id":"fc_item1","call_id":"call_abc","name":"lookup","arguments":"{\"q\":1}"}}`,
				`{"type":"response.completed","response":{"id":"r1","status":"completed"}}`,
			)
			return
		}
		secondBody = body
		writeWireSSE(w, `{"type":"response.completed","response":{"id":"r2","status":"completed"}}`)
	}))
	defer srv.Close()
	p := Responses{Chat: Chat{URL: srv.URL + "/v1", Key: "k", Client: srv.Client()}}
	r1, err := p.Stream(context.Background(), Request{Model: "gpt-5", MaxOutputTokens: 32, Messages: []Message{{Role: "user", Content: "hi"}}}, nil)
	if err != nil {
		t.Fatalf("legacy turn 1: %v", err)
	}
	if len(r1.Message.Calls) != 1 || r1.Message.Calls[0].ID != "call_abc|fc_item1" {
		t.Fatalf("legacy decoder lost composite tool ID: %+v", r1.Message.Calls)
	}
	q2 := Request{
		Model: "gpt-5",
		Messages: []Message{
			{Role: "user", Content: "hi"},
			r1.Message,
			{Role: "tool", CallID: r1.Message.Calls[0].ID, Content: "found"},
		},
	}
	if _, err := p.Stream(context.Background(), q2, nil); err != nil {
		t.Fatalf("legacy turn 2: %v", err)
	}
	items := wireObjectList(t, secondBody["input"])
	if items[1]["call_id"] != "call_abc" || items[1]["id"] != "fc_item1" || items[2]["call_id"] != "call_abc" {
		t.Fatalf("legacy replay wire mismatch: %+v", items)
	}
	if _, ok := items[2]["id"]; ok {
		t.Fatalf("legacy function_call_output must not have id: %+v", items[2])
	}

	chat := Chat{}
	body, err := chat.buildGenerateBody(Request{
		Model: "gpt-5",
		Messages: []Message{{Role: "assistant", Calls: []Call{
			{ID: "call_plain", Type: "function", Function: Function{Name: "a", Arguments: "{}"}},
			{ID: "call_x|not_fc_item", Type: "function", Function: Function{Name: "b", Arguments: "{}"}},
		}}},
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	m := bodyBytesToMap(body)
	fcs := wireObjectList(t, m["input"])
	if _, ok := fcs[0]["id"]; ok || fcs[0]["call_id"] != "call_plain" {
		t.Fatalf("plain call ID must omit item id: %+v", fcs[0])
	}
	if _, ok := fcs[1]["id"]; ok || fcs[1]["call_id"] != "call_x" {
		t.Fatalf("non-fc_ item prefix must be omitted while call_id is split: %+v", fcs[1])
	}

	otherModel := Model{ID: "gpt-5", API: APIOpenAIResponses, Provider: "openai"}
	transformed := TransformMessages([]ChatMessage{AssistantMessage{
		Role: "assistant", API: APIOpenAIResponses, Provider: "openai", Model: "gpt-4o",
		Content: []ContentBlock{NewToolCall("call_prev|fc_previtem", "lookup", map[string]any{})},
	}}, otherModel)
	qCross, _ := legacyRequestForPi(otherModel, TranscriptContext{Messages: transformed}, StreamOptions{}, false)
	crossBody, err := (Chat{}).buildGenerateBodyForModel(qCross, false, &otherModel)
	if err != nil {
		t.Fatal(err)
	}
	crossItems := wireObjectList(t, bodyBytesToMap(crossBody)["input"])
	if crossItems[0]["call_id"] != "call_prev" {
		t.Fatalf("different-model call_id changed: %+v", crossItems[0])
	}
	if _, ok := crossItems[0]["id"]; ok {
		t.Fatalf("different-model replay must omit item id: %+v", crossItems[0])
	}
}

func TestWireRegressionLegacyResponsesAndAzureMin16(t *testing.T) {
	for _, api := range []API{APIOpenAIResponses, APIAzureOpenAIResponses} {
		t.Run(string(api), func(t *testing.T) {
			var body map[string]any
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_ = json.NewDecoder(r.Body).Decode(&body)
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, azureResponsesSSE)
			}))
			defer srv.Close()
			p, err := NewProviderForAPI(api, Chat{URL: srv.URL + "/openai/responses?api-version=v1", Key: "k", Client: srv.Client()})
			if err != nil {
				t.Fatal(err)
			}
			_, err = p.Stream(context.Background(), Request{Model: "dep", MaxOutputTokens: 5, Messages: []Message{{Role: "user", Content: "hi"}}}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if body["max_output_tokens"] != float64(16) {
				t.Fatalf("api=%s expected max_output_tokens=16, got %v", api, body["max_output_tokens"])
			}
		})
	}
}

func TestWireRegressionAnthropicToolResultsAndThinkingReplay(t *testing.T) {
	respond := func(w http.ResponseWriter) {
		writeWireSSE(w,
			`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":"ok"}}`,
			`{"type":"content_block_stop","index":0}`,
			`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":1}}`,
			`{"type":"message_stop"}`,
		)
	}
	assertAnthropicTranscriptBody := func(t *testing.T, body map[string]any) {
		t.Helper()
		messages := wireObjectList(t, body["messages"])
		var assistant map[string]any
		toolTurns := []map[string]any{}
		for _, m := range messages {
			if m["role"] == "assistant" {
				assistant = m
			}
			if m["role"] == "user" {
				blocks, _ := m["content"].([]any)
				if len(blocks) > 0 {
					if first, ok := blocks[0].(map[string]any); ok && first["type"] == "tool_result" {
						toolTurns = append(toolTurns, m)
					}
				}
			}
		}
		if len(toolTurns) != 1 {
			t.Fatalf("expected one grouped tool-result user turn, got %d in %+v", len(toolTurns), messages)
		}
		trs := wireObjectList(t, toolTurns[0]["content"])
		if len(trs) != 2 || trs[0]["is_error"] != true {
			t.Fatalf("expected two tool_results with first is_error=true: %+v", trs)
		}
		if _, exists := trs[1]["is_error"]; exists {
			t.Fatalf("is_error should be omitted when false: %+v", trs[1])
		}
		if assistant == nil {
			t.Fatal("assistant message missing")
		}
		blocks := wireObjectList(t, assistant["content"])
		foundUnsigned, foundRedacted := false, false
		for _, b := range blocks {
			if b["type"] == "thinking" && b["thinking"] == "unsigned plan" {
				foundUnsigned = true
				if _, ok := b["signature"]; ok {
					t.Fatalf("unsigned thinking should omit signature: %+v", b)
				}
			}
			if b["type"] == "redacted_thinking" && b["data"] == "opaque-payload" {
				foundRedacted = true
			}
		}
		if !foundUnsigned || !foundRedacted {
			t.Fatalf("unsigned/redacted thinking not preserved: %+v", blocks)
		}
	}

	t.Run("native", func(t *testing.T) {
		var body map[string]any
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewDecoder(r.Body).Decode(&body)
			respond(w)
		}))
		defer srv.Close()
		m := Model{ID: "claude-x", API: APIAnthropicMessages, Provider: "anthropic", BaseURL: srv.URL, MaxTokens: 1024, ContextWindow: 10000}
		prior := AssistantMessage{
			Role: "assistant", API: m.API, Provider: m.Provider, Model: m.ID, StopReason: StopToolUse,
			Content: []ContentBlock{
				&ThinkingContent{Type: "thinking", Thinking: "unsigned plan"},
				&ThinkingContent{Type: "thinking", Redacted: true, ThinkingSignature: "opaque-payload"},
				NewToolCall("toolu_1", "run", map[string]any{}),
				NewToolCall("toolu_2", "run", map[string]any{}),
			},
		}
		_, err := Complete(context.Background(), m, Context{Messages: []ChatMessage{
			prior,
			ToolResultMessage{Role: "toolResult", ToolCallID: "toolu_1", ToolName: "run", IsError: true, Content: []ContentBlock{TextBlock("boom")}},
			ToolResultMessage{Role: "toolResult", ToolCallID: "toolu_2", ToolName: "run", Content: []ContentBlock{TextBlock("fine")}},
		}}, StreamOptions{APIKey: "k", HTTPClient: srv.Client()})
		if err != nil {
			t.Fatal(err)
		}
		assertAnthropicTranscriptBody(t, body)
	})

	t.Run("legacy", func(t *testing.T) {
		var body map[string]any
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewDecoder(r.Body).Decode(&body)
			respond(w)
		}))
		defer srv.Close()
		p := Anthropic{Chat: Chat{URL: srv.URL, Key: "k", Client: srv.Client()}}
		_, err := p.Stream(context.Background(), Request{
			Model: "claude-x",
			Messages: []Message{
				{Role: "assistant", Content: "planning", ThinkingBlocks: []ThinkingContent{
					{Type: "thinking", Thinking: "unsigned plan"},
					{Type: "thinking", Redacted: true, ThinkingSignature: "opaque-payload"},
				}, Calls: []Call{
					{ID: "toolu_1", Type: "function", Function: Function{Name: "run", Arguments: "{}"}},
					{ID: "toolu_2", Type: "function", Function: Function{Name: "run", Arguments: "{}"}},
				}},
				{Role: "tool", CallID: "toolu_1", IsError: true, Content: "boom"},
				{Role: "tool", CallID: "toolu_2", Content: "fine"},
			},
		}, nil)
		if err != nil {
			t.Fatal(err)
		}
		assertAnthropicTranscriptBody(t, body)
	})
}

func TestWireRegressionAnthropicRedactedThinkingDecoderRoundTrip(t *testing.T) {
	bodies := []map[string]any{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		bodies = append(bodies, body)
		if len(bodies) == 1 {
			writeWireSSE(w,
				`{"type":"content_block_start","index":0,"content_block":{"type":"redacted_thinking","data":"opaque-redacted-blob"}}`,
				`{"type":"content_block_stop","index":0}`,
				`{"type":"content_block_start","index":1,"content_block":{"type":"thinking","thinking":"unsigned from wire"}}`,
				`{"type":"content_block_stop","index":1}`,
				`{"type":"message_delta","delta":{"stop_reason":"end_turn"}}`,
			)
			return
		}
		writeWireSSE(w,
			`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":"done"}}`,
			`{"type":"content_block_stop","index":0}`,
			`{"type":"message_delta","delta":{"stop_reason":"end_turn"}}`,
		)
	}))
	defer srv.Close()
	m := Model{ID: "claude-x", API: APIAnthropicMessages, Provider: "anthropic", BaseURL: srv.URL, MaxTokens: 1024, ContextWindow: 10000}
	msg1, err := Complete(context.Background(), m, Context{Messages: []ChatMessage{UserMessage{Role: "user", Content: "hi"}}}, StreamOptions{APIKey: "k", HTTPClient: srv.Client()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Complete(context.Background(), m, Context{Messages: []ChatMessage{msg1, UserMessage{Role: "user", Content: "again"}}}, StreamOptions{APIKey: "k", HTTPClient: srv.Client()}); err != nil {
		t.Fatal(err)
	}
	messages := wireObjectList(t, bodies[1]["messages"])
	var assistantBlocks []map[string]any
	for _, msg := range messages {
		if msg["role"] == "assistant" {
			assistantBlocks = wireObjectList(t, msg["content"])
			break
		}
	}
	foundRedacted, foundUnsigned := false, false
	for _, b := range assistantBlocks {
		if b["type"] == "redacted_thinking" && b["data"] == "opaque-redacted-blob" {
			foundRedacted = true
		}
		if b["type"] == "thinking" && b["thinking"] == "unsigned from wire" {
			foundUnsigned = true
		}
	}
	if !foundRedacted || !foundUnsigned {
		t.Fatalf("decoded thinking blocks not replayed faithfully: %+v", assistantBlocks)
	}
}

func TestWireRegressionAnthropicAuthPriorityAndWireHeaders(t *testing.T) {
	store := NewInMemoryCredentialStore()
	envAuth := func(env map[string]string) *AuthResult {
		res, err := ResolveProviderAuth(context.Background(), "anthropic", ProviderAuth{APIKey: AnthropicAPIKeyAuth()}, nil, &AuthContext{
			Env: func(k string) string { return env[k] },
		}, nil)
		if err != nil {
			t.Fatalf("ResolveProviderAuth: %v", err)
		}
		return res
	}
	if res := envAuth(map[string]string{AnthropicAuthTokenEnv: "auth-tok", AnthropicOAuthTokenEnv: "oauth-tok", AnthropicAPIKeyEnv: "api-key"}); res.Auth.Headers["Authorization"] != "Bearer auth-tok" || res.Auth.APIKey != "" || res.Source != AnthropicAuthTokenEnv {
		t.Fatalf("AUTH_TOKEN priority mismatch: %+v", res)
	}
	if res := envAuth(map[string]string{AnthropicOAuthTokenEnv: "oauth-tok", AnthropicAPIKeyEnv: "api-key"}); res.Auth.APIKey != "oauth-tok" || len(res.Auth.Headers) != 0 {
		t.Fatalf("OAUTH_TOKEN API key priority mismatch: %+v", res)
	}
	if res := envAuth(map[string]string{AnthropicAPIKeyEnv: "api-key"}); res.Auth.APIKey != "api-key" || len(res.Auth.Headers) != 0 {
		t.Fatalf("API_KEY fallback mismatch: %+v", res)
	}
	if _, err := store.Modify(context.Background(), "anthropic", func(*Credential) (*Credential, error) {
		return &Credential{Type: AuthTypeAPIKey, Key: "stored-key"}, nil
	}); err != nil {
		t.Fatal(err)
	}
	storedRes, err := ResolveProviderAuth(context.Background(), "anthropic", ProviderAuth{APIKey: AnthropicAPIKeyAuth()}, store, &AuthContext{
		Env: func(string) string { return "auth-tok" },
	}, nil)
	if err != nil || storedRes.Auth.APIKey != "stored-key" {
		t.Fatalf("stored credential must win: %+v %v", storedRes, err)
	}

	for _, tc := range []struct {
		name       string
		auth       *AuthResult
		wantAuth   string
		wantAPIKey string
		wantBeta   string
	}{
		{"auth token bearer", envAuth(map[string]string{AnthropicAuthTokenEnv: "auth-tok"}), "Bearer auth-tok", "", ""},
		{"oauth token bearer", envAuth(map[string]string{AnthropicOAuthTokenEnv: "sk-ant-oat01-oauth-token"}), "Bearer sk-ant-oat01-oauth-token", "", "oauth-2025-04-20"},
		{"api key header", envAuth(map[string]string{AnthropicAPIKeyEnv: "api-key"}), "", "api-key", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var headers []http.Header
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				headers = append(headers, r.Header.Clone())
				writeWireSSE(w,
					`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":"ok"}}`,
					`{"type":"content_block_stop","index":0}`,
					`{"type":"message_delta","delta":{"stop_reason":"end_turn"}}`,
					`{"type":"message_stop"}`,
				)
			}))
			defer srv.Close()
			m := Model{ID: "claude-x", API: APIAnthropicMessages, Provider: "anthropic", BaseURL: srv.URL, MaxTokens: 1024, ContextWindow: 10000}
			_, err := Complete(context.Background(), m, Context{Messages: []ChatMessage{UserMessage{Role: "user", Content: "hi"}}}, StreamOptions{
				APIKey: tc.auth.Auth.APIKey, Headers: tc.auth.Auth.Headers, HTTPClient: srv.Client(),
			})
			if err != nil {
				t.Fatal(err)
			}
			p := Anthropic{Chat: Chat{URL: srv.URL, Key: tc.auth.Auth.APIKey, Headers: tc.auth.Auth.Headers, Client: srv.Client()}}
			if _, err := p.Stream(context.Background(), Request{Model: "claude-x", Messages: []Message{{Role: "user", Content: "hi"}}}, nil); err != nil {
				t.Fatal(err)
			}
			if len(headers) != 2 {
				t.Fatalf("expected 2 requests, got %d", len(headers))
			}
			for _, h := range headers {
				if got := h.Get("Authorization"); got != tc.wantAuth || h.Get("x-api-key") != tc.wantAPIKey {
					t.Fatalf("headers: Authorization=%q x-api-key=%q, want Authorization=%q x-api-key=%q", got, h.Get("x-api-key"), tc.wantAuth, tc.wantAPIKey)
				}
				if tc.wantBeta != "" && !strings.Contains(h.Get("anthropic-beta"), tc.wantBeta) {
					t.Fatalf("missing OAuth beta header in %v", h)
				}
			}
		})
	}
}

func TestWireRegressionLegacyAnthropicAuthHeaders(t *testing.T) {
	var got []http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Header.Clone())
		writeWireSSE(w, `{"type":"content_block_start","index":0,"content_block":{"type":"text","text":"ok"}}`, `{"type":"content_block_stop","index":0}`, `{"type":"message_delta","delta":{"stop_reason":"end_turn"}}`, `{"type":"message_stop"}`)
	}))
	defer srv.Close()
	for _, headers := range []map[string]string{
		{"authorization": "Bearer custom-bearer"},
		{"authorization": "Bearer oauth-bearer"},
	} {
		p := Anthropic{Chat: Chat{URL: srv.URL, Key: "unused-api-key", Headers: headers, Client: srv.Client()}}
		if _, err := p.Stream(context.Background(), Request{Model: "claude", Messages: []Message{{Role: "user", Content: "hi"}}}, nil); err != nil {
			t.Fatal(err)
		}
	}
	if len(got) != 2 || got[0].Get("Authorization") != "Bearer custom-bearer" || got[0].Get("x-api-key") != "" || got[1].Get("Authorization") != "Bearer oauth-bearer" || got[1].Get("x-api-key") != "" {
		t.Fatalf("legacy Bearer auth left x-api-key set: %v", got)
	}
}

func TestWireRegressionAzureLowercaseAuthorizationHeader(t *testing.T) {
	headersSeen := []http.Header{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		headersSeen = append(headersSeen, r.Header.Clone())
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, `data: {"type":"response.completed","response":{"status":"completed","output":[]}}`+"\n\n")
	}))
	defer srv.Close()
	m := Model{API: APIAzureOpenAIResponses, Provider: "azure-openai-responses", BaseURL: srv.URL, ID: "gpt-4o"}
	if _, err := CompleteSimple(context.Background(), m, Context{Messages: []ChatMessage{UserMessage{Role: "user", Content: "hi"}}},
		SimpleStreamOptions{APIKey: "secret-key", Headers: map[string]string{"authorization": "Bearer native-azure"}, HTTPClient: srv.Client()}); err != nil {
		t.Fatalf("native azure stream: %v", err)
	}
	az := Azure{Chat: Chat{URL: srv.URL, Key: "secret-key", Headers: map[string]string{"authorization": "Bearer legacy-azure"}, Client: srv.Client()}}
	if _, err := az.Stream(context.Background(), Request{Model: "gpt-4o", Messages: []Message{{Role: "user", Content: "hi"}}}, nil); err != nil {
		t.Fatalf("legacy azure stream: %v", err)
	}
	if len(headersSeen) != 2 {
		t.Fatalf("expected 2 requests, got %d", len(headersSeen))
	}
	if headersSeen[0].Get("Authorization") != "Bearer native-azure" || headersSeen[1].Get("Authorization") != "Bearer legacy-azure" {
		t.Fatalf("caller Authorization not preserved: %v", headersSeen)
	}
	for i, h := range headersSeen {
		if h.Get("Authorization") == "" || h.Get("api-key") != "" {
			t.Fatalf("request %d Authorization/api-key conflict: %v", i, h)
		}
	}
}

func TestWireRegressionNamedToolChoiceAcrossProviders(t *testing.T) {
	tools := []Tool{{Name: "lookup", Parameters: map[string]any{"type": "object"}}}
	cases := []struct {
		api  API
		sse  string
		want any
	}{
		{
			APIOpenAICompletions,
			`{"choices":[{"delta":{"content":"ok"},"finish_reason":"stop"}]}` + "\n\ndata: [DONE]",
			map[string]any{"type": "function", "function": map[string]any{"name": "lookup"}},
		},
		{
			APIOpenAIResponses,
			`{"type":"response.completed","response":{"id":"r1","status":"completed","output":[]}}`,
			map[string]any{"type": "function", "name": "lookup"},
		},
		{
			APIAnthropicMessages,
			`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":"ok"}}`,
			map[string]any{"type": "tool", "name": "lookup"},
		},
		{
			APIGoogleGenerativeAI,
			`{"candidates":[{"content":{"role":"model","parts":[{"text":"ok"}]},"finishReason":"STOP"}]}`,
			map[string]any{"mode": "ANY", "allowedFunctionNames": []any{"lookup"}},
		},
	}
	for _, tc := range cases {
		t.Run(string(tc.api), func(t *testing.T) {
			var body map[string]any
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_ = json.NewDecoder(r.Body).Decode(&body)
				w.Header().Set("Content-Type", "text/event-stream")
				if tc.api == APIAnthropicMessages {
					_, _ = io.WriteString(w, "data: "+tc.sse+"\n\ndata: {\"type\":\"content_block_stop\",\"index\":0}\n\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"}}\n\n")
					return
				}
				writeWireSSE(w, strings.Split(strings.TrimSuffix(tc.sse, "\n\ndata: [DONE]"), "\n\ndata: ")...)
				if tc.api == APIOpenAICompletions {
					_, _ = io.WriteString(w, "data: [DONE]\n\n")
				}
			}))
			defer srv.Close()
			m := Model{ID: "m", API: tc.api, Provider: "p", BaseURL: srv.URL, MaxTokens: 100, ContextWindow: 10000}
			if tc.api == APIGoogleGenerativeAI {
				m.Provider = "google"
				m.BaseURL = srv.URL + "/v1beta"
			}
			_, err := CompleteSimple(context.Background(), m, Context{Tools: tools, Messages: []ChatMessage{UserMessage{Role: "user", Content: "x"}}},
				SimpleStreamOptions{APIKey: "k", HTTPClient: srv.Client(), ToolChoice: ToolChoice("lookup")})
			if err != nil {
				t.Fatal(err)
			}
			got := body["tool_choice"]
			if tc.api == APIGoogleGenerativeAI {
				got = body["toolConfig"].(map[string]any)["functionCallingConfig"]
			}
			gotJSON, _ := json.Marshal(got)
			wantJSON, _ := json.Marshal(tc.want)
			if string(gotJSON) != string(wantJSON) {
				t.Fatalf("tool_choice got %s want %s", gotJSON, wantJSON)
			}
		})
	}

	q := Request{Model: "m", Tools: tools, ToolChoiceName: "forced_lookup", Messages: []Message{{Role: "user", Content: "x"}}}
	c, _ := (Chat{}).buildChatBody(q)
	cb := bodyBytesToMap(c)
	wantChatName := map[string]any{"type": "function", "function": map[string]any{"name": "forced_lookup"}}
	if got, _ := json.Marshal(cb["tool_choice"]); string(got) != mustJSON(wantChatName) {
		t.Fatalf("legacy chat ToolChoiceName: %s", got)
	}
	rb, _ := (Chat{}).buildGenerateBody(q, false)
	if got := bodyBytesToMap(rb)["tool_choice"]; !reflect.DeepEqual(got, map[string]any{"type": "function", "name": "forced_lookup"}) {
		t.Fatalf("responses named ToolChoiceName: %+v", got)
	}
	ab, _ := (Chat{}).buildGenerateBody(q, true)
	if got := bodyBytesToMap(ab)["tool_choice"]; !reflect.DeepEqual(got, map[string]any{"type": "tool", "name": "forced_lookup"}) {
		t.Fatalf("anthropic named ToolChoiceName: %+v", got)
	}
	gp := map[string]any{}
	applyGeminiToolChoice(gp, tools, ToolChoice(""), "forced_lookup")
	fcCfg := gp["toolConfig"].(map[string]any)["functionCallingConfig"].(map[string]any)
	if fcCfg["mode"] != "ANY" || !reflect.DeepEqual(fcCfg["allowedFunctionNames"], []string{"forced_lookup"}) {
		t.Fatalf("gemini ToolChoiceName: %+v", fcCfg)
	}

	if wireChatToolChoice(ToolChoice("AUTO"), "") != "auto" || wireChatToolChoice(ToolChoiceAny, "") != "required" {
		t.Fatal("chat standard tool choices not normalized case-insensitively")
	}
	if wireResponsesToolChoice(ToolChoiceRequired, "") != "required" || wireResponsesToolChoice(ToolChoiceNone, "") != "none" {
		t.Fatal("responses standard tool choices mismatch")
	}
	if got := wireAnthropicToolChoice(ToolChoiceRequired, ""); !reflect.DeepEqual(got, object{"type": "any"}) {
		t.Fatalf("anthropic required tool choice: %+v", got)
	}
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestWireRegressionRecursiveRefCoercionAndNoDefaults(t *testing.T) {
	tool := Tool{Name: "tree", Parameters: map[string]any{
		"$ref": "#/$defs/node",
		"$defs": map[string]any{
			"node": map[string]any{
				"type":       "object",
				"properties": map[string]any{"val": map[string]any{"type": "integer"}, "child": map[string]any{"$ref": "#/$defs/node"}},
				"required":   []any{"val"},
			},
		},
	}}
	validLeaf := map[string]any{"val": 1}
	deep := validLeaf
	for i := 0; i < 6; i++ {
		deep = map[string]any{"val": 1, "child": deep}
	}
	if _, err := ValidateToolArguments(tool, deep); err != nil {
		t.Fatalf("deep valid tree rejected: %v", err)
	}
	for _, badDepth := range []int{2, 5} {
		root := map[string]any{"val": 1}
		cur := root
		for i := 1; i < badDepth; i++ {
			child := map[string]any{"val": 1}
			cur["child"] = child
			cur = child
		}
		cur["val"] = "not-a-number"
		if _, err := ValidateToolArguments(tool, root); err == nil {
			t.Fatalf("invalid leaf at depth %d bypassed validation", badDepth)
		}
	}

	cyc := map[string]any{"val": 1}
	cyc["child"] = cyc
	done := make(chan error, 1)
	go func() {
		_, err := ValidateToolArguments(tool, cyc)
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("cyclic Go map must return a validation error")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cyclic Go map validation did not return promptly")
	}

	primTool := Tool{Name: "coerce", Parameters: map[string]any{
		"type": "object",
		"properties": map[string]any{
			"i":  map[string]any{"type": "integer"},
			"b":  map[string]any{"type": "boolean"},
			"b0": map[string]any{"type": "boolean"},
			"n":  map[string]any{"type": "number"},
			"nz": map[string]any{"type": "number"},
			"s":  map[string]any{"type": "string"},
			"d":  map[string]any{"type": "integer", "default": 3},
		},
		"required": []any{"i", "b", "b0", "n", "nz", "s"},
	}}
	got, err := ValidateToolArguments(primTool, map[string]any{
		"i": "3.5", "b": "1", "b0": 0, "n": true, "nz": nil, "s": nil,
	})
	if err != nil {
		t.Fatalf("coercion failed: %v", err)
	}
	if got["i"] != float64(3) || got["b"] != true || got["b0"] != false || got["n"] != float64(1) || got["nz"] != float64(0) || got["s"] != "null" {
		t.Fatalf("upstream coercion rules mismatch: %#v", got)
	}
	if _, exists := got["d"]; exists {
		t.Fatalf("default annotation must not be injected: %#v", got)
	}

	var hits atomic.Int32
	remoteSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
	defer remoteSrv.Close()
	remoteTool := Tool{Name: "remote", Parameters: map[string]any{
		"type": "object", "properties": map[string]any{"r": map[string]any{"$ref": remoteSrv.URL + "/schema"}},
	}}
	if _, err := ValidateToolArguments(remoteTool, map[string]any{"r": 1}); err == nil || hits.Load() != 0 {
		t.Fatalf("remote $ref must fail without network fetch: err=%v hits=%d", err, hits.Load())
	}
}

func TestWireRegressionHandoffRemovedToolsAndSystemPrompt(t *testing.T) {
	target := Model{ID: "m", API: APIOpenAICompletions, Provider: "p", Input: []string{"text"}}
	tool := Tool{Name: "t1", Parameters: map[string]any{"type": "object"}}
	ctx := Context{
		SystemPrompt: "base",
		Tools:        []Tool{tool},
		Messages: []ChatMessage{
			SystemMessage{Role: "system", Content: "update", ToolsRemoved: []ToolReference{{Name: "t1"}}},
			UserMessage{Role: "user", Content: "hi"},
		},
	}
	h := HandoffContext(ctx, target)
	if len(h.Tools) != 0 {
		t.Fatalf("HandoffContext resurrected removed tools: %+v", h.Tools)
	}
	if strings.Count(h.SystemPrompt, "base") != 1 || strings.Count(h.SystemPrompt, "update") != 1 {
		t.Fatalf("system prompt sections duplicated: %q", h.SystemPrompt)
	}
	norm := NormalizeContext(h)
	if countSystemMessages(norm.Messages) != 1 {
		t.Fatalf("expected one normalized system message, got %d", countSystemMessages(norm.Messages))
	}
	if got := GetCurrentSystemPrompt(norm.Messages); got != h.SystemPrompt || strings.Count(got, "base") != 1 || strings.Count(got, "update") != 1 {
		t.Fatalf("normalized system prompt doubled: %q", got)
	}
	if len(GetCurrentTools(norm.Messages)) != 0 {
		t.Fatal("removed tools resurrected after NormalizeContext")
	}
}

func TestWireRegressionFactoryUnsupportedAPIErrorType(t *testing.T) {
	for _, args := range [][]any{nil, {42}, {"https://example.test"}} {
		_, err := NewProviderForAPI(APIBedrockConverseStream, args...)
		var me *ModelsError
		if !errors.As(err, &me) || me.Code != ErrCodeProvider {
			t.Fatalf("args %v: expected ErrCodeProvider ModelsError, got %T %v", args, err, err)
		}
	}
}

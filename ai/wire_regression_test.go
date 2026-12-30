package ai

import (
	"context"
	"encoding/json"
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
	if maps, ok := v.([]map[string]any); ok {
		return maps
	}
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
	bodyCh := make(chan map[string]any, 2)
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		bodyCh <- body
		if calls.Add(1) == 1 {
			writeWireSSE(w,
				`{"type":"response.output_item.added","output_index":0,"item":{"type":"function_call","id":"fc_item1","call_id":"call_abc","name":"lookup","arguments":""}}`,
				`{"type":"response.output_item.done","output_index":0,"item":{"type":"function_call","id":"fc_item1","call_id":"call_abc","name":"lookup","arguments":"{\"q\":1}"}}`,
				`{"type":"response.completed","response":{"id":"r1","status":"completed"}}`,
			)
			return
		}
		writeWireSSE(w, `{"type":"response.completed","response":{"id":"r2","status":"completed","output":[]}}`)
	}))
	defer srv.Close()
	m := Model{ID: "gpt-5", API: APIOpenAIResponses, Provider: "openai", BaseURL: srv.URL + "/v1", MaxTokens: 1024, ContextWindow: 10000}
	msg1, err := Complete(m, TranscriptContext{Messages: []ChatMessage{NewUserMessage("hi")}}, StreamOptions{APIKey: "k", HTTPClient: srv.Client()})
	if err != nil {
		t.Fatalf("turn 1: %v", err)
	}
	if len(msg1.ToolCalls()) != 1 || msg1.ToolCalls()[0].ID != "call_abc|fc_item1" {
		t.Fatalf("unexpected turn 1 tool ID: %+v", msg1.ToolCalls())
	}
	<-bodyCh
	next := TranscriptContext{Messages: []ChatMessage{
		NewUserMessage("hi"),
		msg1,
		ToolResultMessage{Role: "toolResult", ToolCallID: msg1.ToolCalls()[0].ID, ToolName: "lookup", Content: []ContentBlock{TextBlock("found")}},
	}}
	if _, err := Complete(m, next, StreamOptions{APIKey: "k", HTTPClient: srv.Client(), MaxTokens: 5}); err != nil {
		t.Fatalf("turn 2: %v", err)
	}
	secondBody := <-bodyCh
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

	guardModel := Model{ID: "gpt-5", API: APIOpenAIResponses, Provider: "openai"}
	guardBody := buildResponsesPayload(guardModel, TranscriptContext{Messages: []ChatMessage{AssistantMessage{
		Role: "assistant", API: APIOpenAIResponses, Provider: "openai", Model: "gpt-5", StopReason: StopToolUse,
		Content: []ContentBlock{
			NewToolCall("call_plain", "a", map[string]any{}),
			NewToolCall("call_x|not_fc_item", "b", map[string]any{}),
			NewToolCall("call_prev|fc_previtem", "c", map[string]any{}),
		},
	}}}, StreamOptions{}, false)
	fcs := wireObjectList(t, guardBody["input"])
	if _, ok := fcs[0]["id"]; ok || fcs[0]["call_id"] != "call_plain" {
		t.Fatalf("plain call ID must omit item id: %+v", fcs[0])
	}
	if _, ok := fcs[1]["id"]; ok || fcs[1]["call_id"] != "call_x" {
		t.Fatalf("non-fc_ item prefix must be omitted while call_id is split: %+v", fcs[1])
	}

	priorOtherModel := AssistantMessage{
		Role: "assistant", API: APIOpenAIResponses, Provider: "openai", Model: "gpt-4o", StopReason: StopToolUse,
		Content: []ContentBlock{NewToolCall("call_prev|fc_previtem", "lookup", map[string]any{})},
	}
	crossBody := buildResponsesPayload(guardModel, TranscriptContext{Messages: []ChatMessage{priorOtherModel}}, StreamOptions{}, false)
	crossItems := wireObjectList(t, crossBody["input"])
	var crossFC map[string]any
	for _, it := range crossItems {
		if it["type"] == "function_call" {
			crossFC = it
		}
	}
	if crossFC == nil || crossFC["call_id"] != "call_prev" {
		t.Fatalf("different-model call_id changed: %+v", crossFC)
	}
	if _, ok := crossFC["id"]; ok {
		t.Fatalf("different-model replay must omit item id: %+v", crossFC)
	}
}

func TestWireRegressionAnthropicToolResultsAndThinkingReplay(t *testing.T) {
	bodyCh := make(chan map[string]any, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		bodyCh <- body
		writeWireSSE(w,
			`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":"ok"}}`,
			`{"type":"content_block_stop","index":0}`,
			`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":1}}`,
			`{"type":"message_stop"}`,
		)
	}))
	defer srv.Close()
	m := Model{ID: "claude-x", API: APIAnthropicMessages, Provider: "anthropic", BaseURL: srv.URL, MaxTokens: 1024, ContextWindow: 10000}
	prior := AssistantMessage{
		Role: "assistant", API: m.API, Provider: m.Provider, Model: m.ID, StopReason: StopToolUse,
		Content: []ContentBlock{
			ThinkingContent{Type: "thinking", Thinking: "unsigned plan"},
			ThinkingContent{Type: "thinking", Redacted: true, ThinkingSignature: "opaque-payload"},
			NewToolCall("toolu_1", "run", map[string]any{}),
			NewToolCall("toolu_2", "run", map[string]any{}),
		},
	}
	_, err := Complete(m, TranscriptContext{Messages: []ChatMessage{
		prior,
		ToolResultMessage{Role: "toolResult", ToolCallID: "toolu_1", ToolName: "run", IsError: true, Content: []ContentBlock{TextBlock("boom")}},
		ToolResultMessage{Role: "toolResult", ToolCallID: "toolu_2", ToolName: "run", Content: []ContentBlock{TextBlock("fine")}},
	}}, StreamOptions{APIKey: "k", HTTPClient: srv.Client()})
	if err != nil {
		t.Fatal(err)
	}
	body := <-bodyCh
	messages := wireObjectList(t, body["messages"])
	var assistant map[string]any
	toolTurns := []map[string]any{}
	for _, msg := range messages {
		if msg["role"] == "assistant" {
			assistant = msg
		}
		if msg["role"] == "user" {
			blocks, _ := msg["content"].([]any)
			if len(blocks) > 0 {
				if first, ok := blocks[0].(map[string]any); ok && first["type"] == "tool_result" {
					toolTurns = append(toolTurns, msg)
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

func TestNativeAnthropicCacheAndMultimodalToolResults(t *testing.T) {
	model := Model{ID: "claude-x", API: APIAnthropicMessages, Provider: "anthropic", MaxTokens: 1024, ContextWindow: 10000, Input: []string{"text", "image"}}
	tc := TranscriptContext{Messages: []ChatMessage{
		SystemMessage{Role: "system", Content: "system"},
		AssistantMessage{Role: "assistant", API: model.API, Provider: model.Provider, Model: model.ID, StopReason: StopToolUse,
			Content: []ContentBlock{NewToolCall("c1", "snap", map[string]any{})}},
		ToolResultMessage{Role: "toolResult", ToolCallID: "c1", ToolName: "snap", Content: []ContentBlock{TextBlock(`{"ok":true}`), NewImageContent("AA==", "image/jpeg")}},
	}}
	body := buildAnthropicPayload(model, tc, StreamOptions{CacheAnchors: []int{2}}, false)
	sys := body["system"].([]object)
	if sys[len(sys)-1]["cache_control"] == nil {
		t.Fatalf("system cache control missing: %+v", sys)
	}
	items := body["messages"].([]object)
	if items[1]["role"] != "user" {
		t.Fatalf("expected tool result user turn at index 1: %+v", items)
	}
	toolResults := items[1]["content"].([]object)
	blocks := toolResults[0]["content"].([]object)
	if len(blocks) != 2 || blocks[1]["type"] != "image" {
		t.Fatalf("anthropic multimodal tool result: %+v", blocks)
	}
	if toolResults[0]["cache_control"] == nil {
		t.Fatalf("anchored tool result cache control missing: %+v", toolResults[0])
	}
}

func TestWireRegressionAnthropicRedactedThinkingDecoderRoundTrip(t *testing.T) {
	bodyCh := make(chan map[string]any, 2)
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		bodyCh <- body
		if calls.Add(1) == 1 {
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
	msg1, err := Complete(m, TranscriptContext{Messages: []ChatMessage{NewUserMessage("hi")}}, StreamOptions{APIKey: "k", HTTPClient: srv.Client()})
	if err != nil {
		t.Fatal(err)
	}
	<-bodyCh
	if _, err := Complete(m, TranscriptContext{Messages: []ChatMessage{msg1, NewUserMessage("again")}}, StreamOptions{APIKey: "k", HTTPClient: srv.Client()}); err != nil {
		t.Fatal(err)
	}
	body := <-bodyCh
	messages := wireObjectList(t, body["messages"])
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
		headers    map[string]string
		wantAuth   string
		wantAPIKey string
		wantBeta   string
	}{
		{"auth token bearer", envAuth(map[string]string{AnthropicAuthTokenEnv: "auth-tok"}), nil, "Bearer auth-tok", "", ""},
		{"oauth token bearer", envAuth(map[string]string{AnthropicOAuthTokenEnv: "sk-ant-oat-test"}), nil, "Bearer sk-ant-oat-test", "", "oauth-2025-04-20"},
		{"api key header", envAuth(map[string]string{AnthropicAPIKeyEnv: "api-key"}), nil, "", "api-key", ""},
		{"lowercase bearer header", nil, map[string]string{"authorization": "Bearer lower"}, "Bearer lower", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			headerCh := make(chan http.Header, 1)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				headerCh <- r.Header.Clone()
				writeWireSSE(w,
					`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":"ok"}}`,
					`{"type":"content_block_stop","index":0}`,
					`{"type":"message_delta","delta":{"stop_reason":"end_turn"}}`,
					`{"type":"message_stop"}`,
				)
			}))
			defer srv.Close()
			m := Model{ID: "claude-x", API: APIAnthropicMessages, Provider: "anthropic", BaseURL: srv.URL, MaxTokens: 1024, ContextWindow: 10000}
			var opts StreamOptions
			if tc.auth != nil {
				opts = StreamOptions{APIKey: tc.auth.Auth.APIKey, Headers: tc.auth.Auth.Headers, HTTPClient: srv.Client()}
			} else {
				opts = StreamOptions{APIKey: "unused-api-key", Headers: tc.headers, HTTPClient: srv.Client()}
			}
			if _, err := Complete(m, TranscriptContext{Messages: []ChatMessage{NewUserMessage("hi")}}, opts); err != nil {
				t.Fatal(err)
			}
			h := <-headerCh
			if got := h.Get("Authorization"); got != tc.wantAuth || h.Get("x-api-key") != tc.wantAPIKey {
				t.Fatalf("headers: Authorization=%q x-api-key=%q, want Authorization=%q x-api-key=%q", got, h.Get("x-api-key"), tc.wantAuth, tc.wantAPIKey)
			}
			if tc.wantBeta != "" && !strings.Contains(h.Get("anthropic-beta"), tc.wantBeta) {
				t.Fatalf("missing OAuth beta header in %v", h)
			}
		})
	}
}

func TestWireRegressionAzureLowercaseAuthorizationHeader(t *testing.T) {
	headerCh := make(chan http.Header, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		headerCh <- r.Header.Clone()
		writeWireSSE(w, `{"type":"response.completed","response":{"status":"completed","output":[]}}`)
	}))
	defer srv.Close()
	m := Model{API: APIAzureOpenAIResponses, Provider: "azure-openai-responses", BaseURL: srv.URL, ID: "gpt-4o"}
	if _, err := CompleteSimple(m, TranscriptContext{Messages: []ChatMessage{NewUserMessage("hi")}},
		SimpleStreamOptions{APIKey: "secret-key", Headers: map[string]string{"authorization": "Bearer custom"}, HTTPClient: srv.Client()}); err != nil {
		t.Fatal(err)
	}
	h := <-headerCh
	if h.Get("Authorization") != "Bearer custom" || h.Get("api-key") != "" {
		t.Fatalf("Authorization/api-key conflict: %v", h)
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
			`{"choices":[{"delta":{"content":"ok"},"finish_reason":"stop"}]}`,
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
			bodyCh := make(chan map[string]any, 1)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				_ = json.NewDecoder(r.Body).Decode(&body)
				bodyCh <- body
				if tc.api == APIAnthropicMessages {
					writeWireSSE(w, tc.sse,
						`{"type":"content_block_stop","index":0}`,
						`{"type":"message_delta","delta":{"stop_reason":"end_turn"}}`)
					return
				}
				writeWireSSE(w, tc.sse)
			}))
			defer srv.Close()
			m := Model{ID: "m", API: tc.api, Provider: "p", BaseURL: srv.URL, MaxTokens: 100, ContextWindow: 10000, Input: []string{"text"}}
			if tc.api == APIGoogleGenerativeAI {
				m.Provider = "google"
				m.BaseURL = srv.URL + "/v1beta"
			}
			_, err := CompleteSimple(m, NormalizeContext(Context{Tools: tools, Messages: []ChatMessage{NewUserMessage("x")}}),
				SimpleStreamOptions{APIKey: "k", HTTPClient: srv.Client(), ToolChoice: ToolChoice("lookup")})
			if err != nil {
				t.Fatal(err)
			}
			body := <-bodyCh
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

	if wireChatToolChoice(ToolChoice("AUTO"), "") != "auto" || wireChatToolChoice(ToolChoiceAny, "") != "required" {
		t.Fatal("chat standard tool choices not normalized case-insensitively")
	}
	if !reflect.DeepEqual(wireResponsesToolChoice(ToolChoice("forced"), ""), map[string]any{"type": "function", "name": "forced"}) {
		t.Fatal("named tool choice mismatch")
	}
	if got := wireAnthropicToolChoice(ToolChoiceRequired, ""); !reflect.DeepEqual(got, object{"type": "any"}) {
		t.Fatalf("anthropic required tool choice: %+v", got)
	}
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
			NewUserMessage("hi"),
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

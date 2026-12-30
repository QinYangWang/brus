package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
	"sync/atomic"
	"time"
)

type Gemini struct {
	Chat   Chat
	Vertex bool
}

var geminiToolCallCounter atomic.Uint64

type geminiUsageMetadata struct {
	PromptTokenCount        int `json:"promptTokenCount"`
	CandidatesTokenCount    int `json:"candidatesTokenCount"`
	ThoughtsTokenCount      int `json:"thoughtsTokenCount"`
	CachedContentTokenCount int `json:"cachedContentTokenCount"`
	TotalTokenCount         int `json:"totalTokenCount"`
}

type geminiFunctionCall struct {
	ID   string         `json:"id"`
	Name string         `json:"name"`
	Args map[string]any `json:"args"`
}

type geminiInlineData struct {
	MimeType string `json:"mimeType"`
	Data     string `json:"data"`
}

type geminiPart struct {
	Text             *string             `json:"text"`
	Thought          bool                `json:"thought"`
	ThoughtSignature string              `json:"thoughtSignature"`
	FunctionCall     *geminiFunctionCall `json:"functionCall"`
	InlineData       *geminiInlineData   `json:"inlineData"`
}

type geminiChunk struct {
	Candidates []struct {
		Content *struct {
			Role  string       `json:"role"`
			Parts []geminiPart `json:"parts"`
		} `json:"content"`
		FinishReason string `json:"finishReason"`
		Index        int    `json:"index"`
	} `json:"candidates"`
	UsageMetadata  *geminiUsageMetadata `json:"usageMetadata"`
	PromptFeedback *struct {
		BlockReason        string `json:"blockReason"`
		BlockReasonMessage string `json:"blockReasonMessage"`
	} `json:"promptFeedback"`
	ResponseID string `json:"responseId"`
}

type geminiCallbacks struct {
	onText       func(text, signature string)
	onThinking   func(text, signature string)
	onImage      func(im ImageContent)
	onToolCall   func(tc ToolCall, rawArgs string)
	onUsage      func(u Usage)
	onResponseID func(id string)
	onRaw        func(data map[string]any)
}

type geminiDecodeResult struct {
	Result     Result
	StopReason StopReason
	RawStop    string
	Chunks     int
}

func mapGeminiStopReason(reason string) (StopReason, error) {
	switch reason {
	case "STOP":
		return StopStop, nil
	case "MAX_TOKENS", "CONTINUATION":
		return StopLength, nil
	case "BLOCKLIST", "PROHIBITED_CONTENT", "SPII", "SAFETY", "IMAGE_SAFETY",
		"IMAGE_PROHIBITED_CONTENT", "IMAGE_RECITATION", "IMAGE_OTHER", "RECITATION",
		"FINISH_REASON_UNSPECIFIED", "OTHER", "LANGUAGE", "MALFORMED_FUNCTION_CALL",
		"UNEXPECTED_TOOL_CALL", "TOO_MANY_TOOL_CALLS", "NO_IMAGE", "MISSING_THOUGHT_SIGNATURE",
		"MALFORMED_RESPONSE", "ESCALATION", "PUP_LIMITED_DISABLED", "MODEL_ARMOR":
		return StopError, nil
	default:
		return "", fmt.Errorf("unhandled Gemini finish reason %q", reason)
	}
}

func decodeGeminiSSE(ctx context.Context, src io.Reader, model Model, cb geminiCallbacks) (geminiDecodeResult, error) {
	out := geminiDecodeResult{}
	out.Result.Message.Role = "assistant"
	out.Result.Message.Content = ""
	seenToolIDs := map[string]bool{}
	var lastThoughtSig string
	var promptBlockReason string
	var finishSeen bool
	var stopReason StopReason

	err := forEachSSEData(src, func(data []byte) error {
		if strings.TrimSpace(string(data)) == "[DONE]" {
			return errSSEDone
		}
		var chunk geminiChunk
		if err := json.Unmarshal(data, &chunk); err != nil {
			return errors.New("invalid model stream")
		}
		out.Chunks++
		if cb.onRaw != nil {
			var raw map[string]any
			if json.Unmarshal(data, &raw) == nil {
				cb.onRaw(raw)
			}
		}
		if chunk.ResponseID != "" {
			if cb.onResponseID != nil {
				cb.onResponseID(chunk.ResponseID)
			}
		}
		if chunk.PromptFeedback != nil && chunk.PromptFeedback.BlockReason != "" && promptBlockReason == "" {
			promptBlockReason = chunk.PromptFeedback.BlockReason
		}
		if chunk.UsageMetadata != nil {
			u := chunk.UsageMetadata
			cached := u.CachedContentTokenCount
			input := u.PromptTokenCount - cached
			if input < 0 {
				input = 0
			}
			output := u.CandidatesTokenCount + u.ThoughtsTokenCount
			thoughts := u.ThoughtsTokenCount
			total := u.TotalTokenCount
			if total == 0 {
				total = u.PromptTokenCount + output
			}
			usage := Usage{
				Input: input, Output: output, CacheRead: cached, CachedInput: cached,
				Reasoning: &thoughts, TotalTokens: total,
			}
			CalculateCost(model, &usage)
			out.Result.Usage = usage
			out.Result.Tokens = total
			if cb.onUsage != nil {
				cb.onUsage(usage)
			}
		}
		if len(chunk.Candidates) == 0 {
			return nil
		}
		candidate := chunk.Candidates[0]
		if candidate.Content != nil {
			for _, part := range candidate.Content.Parts {
				if part.Text != nil {
					if part.Thought {
						text := *part.Text
						out.Result.Message.Reasoning += text
						if part.ThoughtSignature != "" {
							lastThoughtSig = part.ThoughtSignature
							out.Result.Message.ReasoningSignature = lastThoughtSig
						}
						if cb.onThinking != nil {
							cb.onThinking(text, part.ThoughtSignature)
						}
					} else {
						text := *part.Text
						out.Result.Message.Content += text
						if cb.onText != nil {
							cb.onText(text, part.ThoughtSignature)
						}
					}
				}
				if part.InlineData != nil && part.InlineData.Data != "" {
					im := ImageContent{Type: "image", Data: part.InlineData.Data, MimeType: part.InlineData.MimeType}
					out.Result.Message.Images = append(out.Result.Message.Images, Image{MediaType: im.MimeType, Base64: im.Data})
					if cb.onImage != nil {
						cb.onImage(im)
					}
				}
				if part.FunctionCall != nil {
					fc := part.FunctionCall
					args := fc.Args
					if args == nil {
						args = map[string]any{}
					}
					id := fc.ID
					if id == "" || seenToolIDs[id] {
						id = fmt.Sprintf("%s_%d_%d", fc.Name, time.Now().UnixMilli(), geminiToolCallCounter.Add(1))
					}
					seenToolIDs[id] = true
					rawArgs, _ := json.Marshal(args)
					out.Result.Message.Calls = append(out.Result.Message.Calls, Call{
						ID: id, Type: "function", Function: Function{Name: fc.Name, Arguments: string(rawArgs)},
					})
					if cb.onToolCall != nil {
						cb.onToolCall(ToolCall{
							Type: "toolCall", ID: id, Name: fc.Name, Arguments: cloneJSONMap(args),
							ThoughtSignature: part.ThoughtSignature,
						}, string(rawArgs))
					}
				}
			}
		}
		if candidate.FinishReason != "" {
			mapped, err := mapGeminiStopReason(candidate.FinishReason)
			if err != nil {
				return err
			}
			finishSeen = true
			stopReason = mapped
			out.RawStop = candidate.FinishReason
			out.StopReason = mapped
			out.Result.Stop = legacyStopFromReason(mapped)
			if len(out.Result.Message.Calls) > 0 && mapped == StopStop {
				stopReason = StopToolUse
				out.StopReason = StopToolUse
				out.Result.Stop = "tool_calls"
			}
		}
		return nil
	})
	if err != nil {
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		return out, err
	}
	if !finishSeen {
		if promptBlockReason != "" {
			return out, fmt.Errorf("Google prompt blocked: %s", promptBlockReason)
		}
		label := "chunks"
		if out.Chunks == 1 {
			label = "chunk"
		}
		return out, fmt.Errorf("Google stream ended without a finish reason after receiving %d %s", out.Chunks, label)
	}
	if stopReason == StopError {
		return out, fmt.Errorf("Provider stopped with: %s", out.RawStop)
	}
	return out, nil
}

func legacyStopFromReason(reason StopReason) string {
	switch reason {
	case StopStop:
		return "stop"
	case StopLength:
		return "length"
	case StopToolUse:
		return "tool_calls"
	case StopAborted:
		return "aborted"
	default:
		return "error"
	}
}

func geminiEndpoint(baseURL, modelID string, vertex bool) (string, error) {
	base := strings.TrimSpace(baseURL)
	if base == "" {
		return "", errors.New("invalid model URL")
	}
	u, err := url.Parse(base)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", errors.New("invalid model URL")
	}
	q := u.Query()
	q.Set("alt", "sse")
	clean := strings.TrimRight(u.Path, "/")
	if !strings.HasSuffix(clean, ":streamGenerateContent") {
		modelID = strings.TrimPrefix(strings.TrimSpace(modelID), "models/")
		if modelID == "" {
			return "", errors.New("model ID is required")
		}
		if vertex {
			clean += "/publishers/google/models/" + url.PathEscape(modelID) + ":streamGenerateContent"
		} else {
			clean += "/models/" + url.PathEscape(modelID) + ":streamGenerateContent"
		}
	}
	u.Path = clean
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func geminiHeaders(chat Chat, vertex bool) map[string]string {
	headers := map[string]string{}
	key := strings.TrimSpace(chat.Key)
	if vertex {
		if key != "" {
			headers["Authorization"] = "Bearer " + trimOAuthPrefix(key)
		}
	} else if key != "" {
		if strings.HasPrefix(key, "oauth:") || strings.HasPrefix(key, "ya29.") || isJWTToken(key) {
			headers["Authorization"] = "Bearer " + trimOAuthPrefix(key)
		} else {
			headers["x-goog-api-key"] = key
		}
	}
	return MergeHeaders(headers, chat.Headers)
}

func sanitizeGeminiSchemaValue(v any, isNameMap bool) any {
	switch x := v.(type) {
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = sanitizeGeminiSchemaValue(item, false)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			if !isNameMap {
				switch k {
				case "$schema", "$id", "$anchor", "$dynamicAnchor", "$vocabulary", "$comment", "$defs", "definitions":
					continue
				}
			}
			childIsNameMap := !isNameMap && (k == "properties" || k == "patternProperties" || k == "dependentSchemas" || k == "dependencies")
			out[k] = sanitizeGeminiSchemaValue(val, childIsNameMap)
		}
		if !isNameMap {
			if c, ok := out["const"]; ok {
				if _, hasEnum := out["enum"]; !hasEnum {
					switch c.(type) {
					case string, float64, int:
						out["enum"] = []any{c}
						delete(out, "const")
					}
				}
			}
		}
		return out
	default:
		return v
	}
}

func geminiRequiresToolCallID(modelID string) bool {
	id := strings.ToLower(modelID)
	return geminiMajorVersion(id) >= 3 || strings.HasPrefix(id, "claude-") || strings.HasPrefix(id, "gpt-oss-")
}

func validThoughtSignature(sig string) bool {
	if sig == "" || len(sig)%4 != 0 {
		return false
	}
	for _, r := range sig {
		if !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '+' || r == '/' || r == '_' || r == '-' || r == '=') {
			return false
		}
	}
	return true
}

func geminiThoughtSignature(sameModel bool, sig string) string {
	if !sameModel || !validThoughtSignature(sig) {
		return ""
	}
	return sig
}

func convertGeminiContents(msgs []ChatMessage, model Model) []object {
	requiresID := geminiRequiresToolCallID(model.ID)
	conversation := WithoutInitialSystemMessage(ResolveTranscript(TranscriptContext{Messages: msgs}, false).Messages)
	conversation = TransformMessages(conversation, model)
	contents := []object{}
	for _, msg := range conversation {
		if msg == nil {
			continue
		}
		if u, ok := AsUser(msg); ok && u != nil {
			var parts []object
			for _, b := range BlocksFromContent(u.Content) {
				if tx, ok := asText(b); ok {
					parts = append(parts, object{"text": tx.Text})
				} else if im, ok := asImage(b); ok {
					parts = append(parts, object{"inlineData": object{"mimeType": im.MimeType, "data": im.Data}})
				}
			}
			if len(parts) > 0 {
				contents = append(contents, object{"role": "user", "parts": parts})
			}
			continue
		}
		if am, ok := AsAssistant(msg); ok && am != nil {
			sameModel := am.Provider == model.Provider && am.API == model.API && am.Model == model.ID
			var parts []object
			for _, b := range am.Content {
				if tx, ok := asText(b); ok {
					sig := geminiThoughtSignature(sameModel, tx.TextSignature)
					if strings.TrimSpace(tx.Text) == "" && sig == "" {
						continue
					}
					p := object{"text": tx.Text}
					if sig != "" {
						p["thoughtSignature"] = sig
					}
					parts = append(parts, p)
				} else if th, ok := asThinking(b); ok {
					sig := ""
					if sameModel {
						sig = geminiThoughtSignature(true, th.ThinkingSignature)
					}
					if strings.TrimSpace(th.Thinking) == "" && sig == "" {
						continue
					}
					p := object{"text": th.Thinking}
					if sameModel {
						p["thought"] = true
						if sig != "" {
							p["thoughtSignature"] = sig
						}
					}
					parts = append(parts, p)
				} else if tc, ok := asToolCall(b); ok {
					args := tc.Arguments
					if args == nil {
						args = map[string]any{}
					}
					fc := object{"name": tc.Name, "args": args}
					if requiresID {
						fc["id"] = tc.ID
					}
					p := object{"functionCall": fc}
					if sig := geminiThoughtSignature(sameModel, tc.ThoughtSignature); sig != "" {
						p["thoughtSignature"] = sig
					}
					parts = append(parts, p)
				}
			}
			if len(parts) > 0 {
				contents = append(contents, object{"role": "model", "parts": parts})
			}
			continue
		}
		if tr, ok := AsToolResult(msg); ok && tr != nil {
			var texts []string
			var images []object
			for _, b := range tr.Content {
				if tx, ok := asText(b); ok {
					texts = append(texts, tx.Text)
				} else if im, ok := asImage(b); ok && model.HasImageInput() {
					images = append(images, object{"inlineData": object{"mimeType": im.MimeType, "data": im.Data}})
				}
			}
			textResult := strings.Join(texts, "\n")
			respText := textResult
			if strings.TrimSpace(respText) == "" && len(images) > 0 {
				respText = "(see attached image)"
			}
			respKey := "output"
			if tr.IsError {
				respKey = "error"
			}
			fr := object{"name": tr.ToolName, "response": object{respKey: respText}}
			if requiresID {
				fr["id"] = tr.ToolCallID
			}
			multimodalNested := geminiMajorVersion(model.ID) >= 3
			if len(images) > 0 && multimodalNested {
				fr["parts"] = images
			}
			frPart := object{"functionResponse": fr}
			if n := len(contents); n > 0 && contents[n-1]["role"] == "user" {
				if parts, ok := contents[n-1]["parts"].([]object); ok && len(parts) > 0 {
					if _, hasFR := parts[0]["functionResponse"]; hasFR {
						contents[n-1]["parts"] = append(parts, frPart)
						if len(images) > 0 && !multimodalNested {
							contents = append(contents, object{"role": "user", "parts": append([]object{{"text": "Tool result image:"}}, images...)})
						}
						continue
					}
				}
			}
			contents = append(contents, object{"role": "user", "parts": []object{frPart}})
			if len(images) > 0 && !multimodalNested {
				contents = append(contents, object{"role": "user", "parts": append([]object{{"text": "Tool result image:"}}, images...)})
			}
		}
	}
	return contents
}

func geminiThinkingConfig(model Model, level ThinkingLevel, budgets *ThinkingBudgets, enabled bool, explicit bool) map[string]any {
	if !model.Reasoning {
		return nil
	}
	usesLevel := false
	if model.Compat != nil {
		if format, ok := model.Compat["thinkingConfig"].(string); ok {
			usesLevel = format == "level"
		} else {
			usesLevel = geminiUsesThinkingLevel(model.ID)
		}
	} else {
		usesLevel = geminiUsesThinkingLevel(model.ID)
	}
	if !enabled || level == "" || level == ThinkingOff {
		if !explicit && !usesLevel {
			return nil
		}
		if usesLevel {
			clamped := ClampThinkingLevel(model, ThinkingOff)
			if clamped != ThinkingOff {
				mapped := string(clamped)
				if v, ok := model.ThinkingLevelMap[clamped]; ok && v != nil {
					mapped = *v
				}
				return map[string]any{"thinkingLevel": strings.ToUpper(mapped)}
			}
		}
		return map[string]any{"thinkingBudget": 0}
	}
	clamped := ClampThinkingLevel(model, level)
	mapped := string(clamped)
	if v, ok := model.ThinkingLevelMap[clamped]; ok {
		if v == nil {
			return nil
		}
		mapped = *v
	}
	resolved := strings.ToLower(mapped)
	if usesLevel {
		switch resolved {
		case "minimal", "low", "medium", "high", "xhigh":
			return map[string]any{"includeThoughts": true, "thinkingLevel": strings.ToUpper(resolved)}
		default:
			resolved = string(ThinkingHigh)
			return map[string]any{"includeThoughts": true, "thinkingLevel": strings.ToUpper(resolved)}
		}
	}
	budget := googleThinkingBudget(model, resolved, budgets)
	return map[string]any{"includeThoughts": true, "thinkingBudget": budget}
}

func googleThinkingBudget(model Model, resolved string, custom *ThinkingBudgets) int {
	level := resolved
	if level == "xhigh" {
		level = "high"
	}
	if custom != nil {
		switch level {
		case "minimal":
			if custom.Minimal != 0 {
				return custom.Minimal
			}
		case "low":
			if custom.Low != 0 {
				return custom.Low
			}
		case "medium":
			if custom.Medium != 0 {
				return custom.Medium
			}
		case "high":
			if custom.High != 0 {
				return custom.High
			}
		}
	}
	switch level {
	case "minimal":
		if strings.Contains(model.ID, "2.5-flash-lite") {
			return 512
		}
		return 128
	case "low":
		return 2048
	case "medium":
		return 8192
	case "high":
		if strings.Contains(model.ID, "2.5-pro") {
			return 32768
		}
		if strings.Contains(model.ID, "2.5-flash-lite") {
			return 24576
		}
		if strings.Contains(model.ID, "2.5-flash") {
			return 24576
		}
		return 16384
	default:
		return -1
	}
}

func buildGeminiPayloadFromParts(model Model, system string, contents []object, tools []Tool, maxTokens int, temp *float64, level ThinkingLevel, budgets *ThinkingBudgets, thinkingExplicit bool, toolChoice ToolChoice) map[string]any {
	payload := map[string]any{
		"contents": contents,
	}
	if strings.TrimSpace(system) != "" {
		payload["systemInstruction"] = map[string]any{"parts": []object{{"text": system}}}
	}
	gen := map[string]any{}
	if maxTokens > 0 {
		gen["maxOutputTokens"] = maxTokens
	}
	if temp != nil {
		gen["temperature"] = *temp
	}
	if tc := geminiThinkingConfig(model, level, budgets, level != "" && level != ThinkingOff, thinkingExplicit); tc != nil {
		gen["thinkingConfig"] = tc
	}
	if len(gen) > 0 {
		payload["generationConfig"] = gen
	}
	if len(tools) > 0 {
		decls := make([]object, 0, len(tools))
		for _, tool := range tools {
			f := tool.ToolSchema()
			params := f.Parameters
			if params == nil {
				params = map[string]any{"type": "object", "properties": map[string]any{}}
			}
			decl := object{"name": f.Name, "description": f.Description, "parametersJsonSchema": sanitizeGeminiSchemaValue(params, false)}
			decls = append(decls, decl)
		}
		payload["tools"] = []object{{"functionDeclarations": decls}}
		applyGeminiToolChoice(payload, tools, toolChoice, "")
	}
	return payload
}

func applyGeminiToolChoice(payload map[string]any, tools []Tool, choice ToolChoice, name string) {
	if len(tools) == 0 {
		return
	}
	kind, toolName := resolveToolChoice(choice, name)
	cfg := map[string]any{}
	switch kind {
	case "":
		return
	case "tool":
		cfg["mode"] = "ANY"
		cfg["allowedFunctionNames"] = []string{toolName}
	case "none":
		cfg["mode"] = "NONE"
	case "any", "required":
		cfg["mode"] = "ANY"
	default:
		cfg["mode"] = "AUTO"
	}
	payload["toolConfig"] = map[string]any{"functionCallingConfig": cfg}
}

func legacyMessagesToPiForTarget(msgs []Message, model Model) (string, []ChatMessage, []Tool) {
	chatMsgs := make([]ChatMessage, 0, len(msgs))
	names := map[string]string{}
	for _, m := range msgs {
		for _, c := range m.Calls {
			names[c.ID] = c.Function.Name
		}
	}
	now := time.Now().UnixMilli()
	var systemParts []string
	for _, m := range msgs {
		switch m.Role {
		case "system":
			if m.Content != "" {
				systemParts = append(systemParts, m.Content)
			}
		case "user":
			blocks := []ContentBlock{}
			if m.Content != "" {
				blocks = append(blocks, TextBlock(m.Content))
			}
			for _, im := range m.Images {
				blocks = append(blocks, NewImageContent(im.Base64, im.MediaType))
			}
			chatMsgs = append(chatMsgs, UserMessage{Role: "user", Content: blocks, Timestamp: now})
		case "assistant":
			am := AssistantMessage{Role: "assistant", API: model.API, Provider: model.Provider, Model: model.ID, StopReason: StopStop, Timestamp: now}
			if m.Reasoning != "" || m.ReasoningSignature != "" {
				am.Content = append(am.Content, &ThinkingContent{Type: "thinking", Thinking: m.Reasoning, ThinkingSignature: m.ReasoningSignature})
			}
			if m.Content != "" {
				am.Content = append(am.Content, TextBlock(m.Content))
			}
			for _, c := range m.Calls {
				parsed := ParseToolCallArguments(c.Function.Arguments)
				tc := NewToolCall(c.ID, c.Function.Name, parsed.Arguments)
				am.Content = append(am.Content, &tc)
				am.StopReason = StopToolUse
			}
			chatMsgs = append(chatMsgs, am)
		case "tool":
			blocks := []ContentBlock{}
			if m.Content != "" || len(m.Images) == 0 {
				blocks = append(blocks, TextBlock(m.Content))
			}
			for _, im := range m.Images {
				blocks = append(blocks, NewImageContent(im.Base64, im.MediaType))
			}
			toolName := m.ToolName
			if toolName == "" {
				toolName = names[m.CallID]
			}
			chatMsgs = append(chatMsgs, ToolResultMessage{Role: "toolResult", ToolCallID: m.CallID, ToolName: toolName, Content: blocks, IsError: m.IsError, Timestamp: now})
		}
	}
	return strings.Join(systemParts, "\n\n"), chatMsgs, nil
}

func (p Gemini) Stream(ctx context.Context, q Request, emit Emit) (Result, error) {
	base := p.Chat.URL
	if base == "" {
		base = "https://generativelanguage.googleapis.com/v1beta"
	}
	endpoint, err := geminiEndpoint(base, q.Model, p.Vertex)
	if err != nil {
		return Result{}, err
	}
	model := Model{
		ID: q.Model, API: APIGoogleGenerativeAI, Provider: "google", Input: []string{"text", "image"}, Reasoning: true,
		Cost: ModelCost{Input: p.Chat.Rate.Input, Output: p.Chat.Rate.Output, CacheRead: p.Chat.Rate.CacheRead, CacheWrite: p.Chat.Rate.CacheWrite},
	}
	if p.Vertex {
		model.API, model.Provider = APIGoogleVertex, "google-vertex"
	}
	msgs := normalizeTranscript(q.Messages)
	if q.DisableTools {
		msgs = flattenToolMessages(msgs)
	}
	system, chatMsgs, _ := legacyMessagesToPiForTarget(msgs, model)
	contents := convertGeminiContents(chatMsgs, model)
	tools := q.Tools
	if q.DisableTools {
		tools = nil
	}
	maxTokens := q.MaxOutputTokens
	payload := buildGeminiPayloadFromParts(model, system, contents, tools, maxTokens, q.Temperature, ThinkingLevel(q.Effort), nil, q.Effort != "", q.ToolChoice)
	applyGeminiToolChoice(payload, tools, q.ToolChoice, q.ToolChoiceName)
	chat := p.Chat
	headers := geminiHeaders(chat, p.Vertex)
	opts := StreamOptions{HTTPClient: chat.Client, MaxRetries: 2, Headers: headers}
	res, cancel, err := postJSONStream(ctx, endpoint, payload, model, opts, headers)
	if err != nil {
		return Result{}, err
	}
	defer cancel()
	defer res.Body.Close()
	var callbackErr error
	out, err := decodeGeminiSSE(ctx, res.Body, model, geminiCallbacks{
		onText: func(text, _ string) {
			if callbackErr == nil && emit != nil {
				callbackErr = emit(text)
			}
		},
		onThinking: func(text, _ string) {
			if callbackErr == nil && q.Progress != nil {
				callbackErr = q.Progress(text)
			}
		},
	})
	if err == nil && callbackErr != nil {
		err = callbackErr
	}
	return out.Result, err
}

func streamGeminiPi(model Model, tc TranscriptContext, opts StreamOptions, vertex bool, simple bool) *AssistantEventStream {
	if model.API == "" {
		if vertex {
			model.API = APIGoogleVertex
		} else {
			model.API = APIGoogleGenerativeAI
		}
	}
	b := newAssistantStreamBuilder(model, model.API)
	go func() {
		ctx := opts.Context
		if ctx == nil {
			ctx = context.Background()
		}
		if err := ctx.Err(); err != nil {
			b.fail(err)
			return
		}
		base := opts.BaseURL
		if base == "" {
			base = model.BaseURL
		}
		if base == "" {
			if vertex {
				base = "https://aiplatform.googleapis.com/v1beta1"
			} else {
				base = "https://generativelanguage.googleapis.com/v1beta"
			}
		}
		endpoint, err := geminiEndpoint(base, model.ID, vertex)
		if err != nil {
			b.fail(err)
			return
		}
		level := opts.ThinkingLevel
		if level == "" {
			level = ThinkingOff
		}
		level = ClampThinkingLevel(model, level)
		maxTokens := opts.MaxTokens
		if maxTokens <= 0 {
			maxTokens = model.MaxTokens
		}
		if maxTokens > 0 {
			maxTokens = ClampMaxTokensToContext(model, tc, maxTokens)
		}
		resolved := ResolveTranscript(tc, false)
		contents := convertGeminiContents(resolved.Messages, model)
		tools := GetCurrentTools(resolved.Messages)
		system := GetCurrentSystemPrompt(resolved.Messages)
		payload := buildGeminiPayloadFromParts(model, system, contents, tools, maxTokens, opts.Temperature, level, &opts.ThinkingBudgets, simple || opts.ThinkingLevel != "", opts.ToolChoice)
		headers := MergeHeaders(model.Headers, opts.Headers)
		authHeaders := geminiHeaders(Chat{Key: opts.APIKey}, vertex)
		headers = MergeHeaders(authHeaders, headers)
		if headers["Authorization"] != "" {
			delete(headers, "x-goog-api-key")
		}
		if opts.APIKey == "" && headers["x-goog-api-key"] == "" && headers["Authorization"] == "" {
			b.fail(fmt.Errorf("No API key for provider: %s", model.Provider))
			return
		}
		res, cancel, err := postJSONStream(ctx, endpoint, payload, model, opts, headers)
		if err != nil {
			b.fail(err)
			return
		}
		defer cancel()
		defer res.Body.Close()
		b.start()
		out, err := decodeGeminiSSE(ctx, res.Body, model, geminiCallbacks{
			onText:       b.textDelta,
			onThinking:   b.thinkingDelta,
			onImage:      b.addImageBlock,
			onResponseID: b.setResponseID,
			onToolCall: func(tc ToolCall, rawArgs string) {
				idx := b.addToolCall(tc)
				b.toolCallDelta(idx, rawArgs)
				b.endToolCall(idx, tc)
			},
			onUsage: b.updateUsage,
			onRaw: func(data map[string]any) {
				if opts.OnProviderStreamEvent != nil {
					opts.OnProviderStreamEvent(data, model)
				}
			},
		})
		if err != nil {
			b.fail(err)
			return
		}
		b.done(out.StopReason, out.RawStop)
	}()
	return b.stream
}

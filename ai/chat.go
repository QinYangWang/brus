package ai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Chat uses the full Chat Completions endpoint. Retry only before accepting a stream.
type Chat struct {
	URL, Key string
	Rate     Rate
	Client   *http.Client
	// Headers adds provider-specific request headers (for example subscription
	// account routing headers). It never overrides Content-Type or auth below.
	Headers  map[string]string
	authMode chatAuthMode
}

// normalizeTranscript repairs interrupted or incomplete tool-call turns at the
// LLM wire boundary without mutating persisted history or caller slices (Pi's
// transformMessages semantics): any assistant tool_call lacking a matching tool
// result before the next user/assistant turn or end of history receives a
// synthetic "No result provided" tool result, and empty assistant turns are skipped.
func normalizeTranscript(msgs []Message) []Message {
	if len(msgs) == 0 {
		return nil
	}
	out := make([]Message, 0, len(msgs))
	var pendingCalls []Call
	var answered map[string]bool
	flushMissing := func() {
		if len(pendingCalls) == 0 {
			return
		}
		for _, c := range pendingCalls {
			if c.ID != "" && !answered[c.ID] {
				out = append(out, Message{
					Role:    "tool",
					CallID:  c.ID,
					Content: "No result provided",
				})
			}
		}
		pendingCalls = nil
		answered = nil
	}
	for _, m := range msgs {
		switch m.Role {
		case "tool":
			if m.CallID != "" && answered != nil {
				answered[m.CallID] = true
			}
			out = append(out, m)
		case "assistant":
			flushMissing()
			if strings.TrimSpace(m.Content) == "" && len(m.Calls) == 0 && m.Reasoning == "" && m.ReasoningSignature == "" && len(m.ThinkingBlocks) == 0 {
				continue
			}
			out = append(out, m)
			if len(m.Calls) > 0 {
				pendingCalls = m.Calls
				answered = make(map[string]bool, len(m.Calls))
			}
		default:
			flushMissing()
			out = append(out, m)
		}
	}
	flushMissing()
	return out
}

type chatCompat struct {
	isKimi                   bool
	isDeepSeek               bool
	requiresReasoningContent bool
	useMaxTokens             bool
}

func detectChatCompat(url, model string) chatCompat {
	u := strings.ToLower(url)
	m := strings.ToLower(model)
	has := func(subs ...string) bool {
		for _, s := range subs {
			if strings.Contains(u, s) || strings.Contains(m, s) {
				return true
			}
		}
		return false
	}
	isKimi := has("kimi", "moonshot")
	isDeepSeek := has("deepseek")
	useMaxTokens := isKimi || isDeepSeek || has(
		"bigmodel.cn", "glm-", "z.ai", "together", "chutes",
		"mistral", "dashscope", "qwen", "siliconflow", "minimax",
	)
	return chatCompat{
		isKimi:                   isKimi,
		isDeepSeek:               isDeepSeek,
		requiresReasoningContent: isKimi || isDeepSeek,
		useMaxTokens:             useMaxTokens,
	}
}

// flattenToolMessages converts tool_calls and role=tool history into plain
// text turns so strict OpenAI/Anthropic/Responses gateways accept requests
// with DisableTools=true and no tool schemas.
func flattenToolMessages(msgs []Message) []Message {
	hasTools := false
	for _, m := range msgs {
		if len(m.Calls) > 0 || m.Role == "tool" {
			hasTools = true
			break
		}
	}
	if !hasTools {
		return msgs
	}
	callNames := make(map[string]string)
	for _, m := range msgs {
		for _, c := range m.Calls {
			if c.ID != "" && c.Function.Name != "" {
				callNames[c.ID] = c.Function.Name
			}
		}
	}
	out := make([]Message, 0, len(msgs))
	appendUser := func(content string, images []Image) {
		if len(out) > 0 && out[len(out)-1].Role == "user" {
			if content != "" {
				if out[len(out)-1].Content != "" {
					out[len(out)-1].Content += "\n\n" + content
				} else {
					out[len(out)-1].Content = content
				}
			}
			out[len(out)-1].Images = append(out[len(out)-1].Images, images...)
			return
		}
		var imgs []Image
		if len(images) > 0 {
			imgs = append([]Image(nil), images...)
		}
		out = append(out, Message{Role: "user", Content: content, Images: imgs})
	}
	for _, m := range msgs {
		if m.Role == "tool" {
			header := "[Tool result]"
			if name := callNames[m.CallID]; name != "" {
				header = "[Tool result (" + name + ")]"
			}
			content := header
			if m.Content != "" {
				content += "\n" + m.Content
			}
			appendUser(content, m.Images)
			continue
		}
		if m.Role == "user" {
			appendUser(m.Content, m.Images)
			continue
		}
		if m.Role == "assistant" && len(m.Calls) > 0 {
			names := make([]string, 0, len(m.Calls))
			for _, c := range m.Calls {
				if c.Function.Name != "" {
					names = append(names, c.Function.Name)
				}
			}
			note := "[Called tools]"
			if len(names) > 0 {
				note = "[Called tools: " + strings.Join(names, ", ") + "]"
			}
			content := m.Content
			if content != "" {
				content += "\n\n" + note
			} else {
				content = note
			}
			out = append(out, Message{Role: "assistant", Content: content})
			continue
		}
		out = append(out, m)
	}
	return out
}

// classifyStreamError sanitizes and classifies provider SSE error payloads
// without leaking raw gateway text or private metadata.
func classifyStreamError(raw string) error {
	msg := strings.ToLower(raw)
	if strings.Contains(msg, "429") || strings.Contains(msg, "rate limit") || strings.Contains(msg, "too many requests") || strings.Contains(msg, "usage limit") || strings.Contains(msg, "quota") {
		return errors.New("model HTTP 429: rate limit or quota reached")
	}
	for _, pat := range []string{
		"context_length",
		"context length",
		"maximum context",
		"context window",
		"too many tokens",
		"prompt is too long",
		"prompt too long",
		"prompt exceeds max",
		"exceeded model token limit",
		"token limit exceeded",
		"request_too_large",
		"decoded body exceeds",
		"exceeds the available context size",
		"maximum prompt length",
		"reduce the length of the messages",
		"input is too long",
		"input token count",
		"range of input length should be",
		"model_context_window_exceeded",
	} {
		if strings.Contains(msg, pat) {
			return errors.New("model context length exceeded")
		}
	}
	if strings.Contains(msg, "tool") && (strings.Contains(msg, "required") || strings.Contains(msg, "without") || strings.Contains(msg, "not allowed") || strings.Contains(msg, "unsupported") || strings.Contains(msg, "mismatch") || strings.Contains(msg, "invalid")) {
		return errors.New("model rejected tool history")
	}
	if (strings.Contains(msg, "reasoning_content") || strings.Contains(msg, "thinking")) && (strings.Contains(msg, "missing") || strings.Contains(msg, "required") || strings.Contains(msg, "invalid")) {
		return errors.New("model rejected reasoning history")
	}
	if strings.Contains(msg, "500") || strings.Contains(msg, "502") || strings.Contains(msg, "503") || strings.Contains(msg, "504") || strings.Contains(msg, "overloaded") || strings.Contains(msg, "unavailable") || strings.Contains(msg, "internal_error") || strings.Contains(msg, "server_error") || strings.Contains(msg, "timeout") || strings.Contains(msg, "bad gateway") || strings.Contains(msg, "temporarily") {
		return errors.New("model stream error (transient)")
	}
	return errors.New("invalid model stream")
}

func (p Chat) Stream(ctx context.Context, q Request, emit Emit) (Result, error) {
	body, err := p.buildChatBody(q)
	if err != nil {
		return Result{}, err
	}
	return p.post(ctx, body, false, func(src io.Reader) (Result, error) { return parse(src, emit, q.Progress) }, q.CacheKey)
}

func (p Chat) buildChatBody(q Request) ([]byte, error) {
	compat := detectChatCompat(p.URL, q.Model)
	msgs := normalizeTranscript(q.Messages)
	if q.DisableTools {
		msgs = flattenToolMessages(msgs)
	}
	wire := make([]object, 0, len(msgs))
	var pendingSystem []string
	var pendingImages []Image
	flushSystem := func() {
		if len(pendingSystem) == 0 {
			return
		}
		wire = append(wire, object{"role": "system", "content": strings.Join(pendingSystem, "\n\n")})
		pendingSystem = nil
	}
	flushImages := func() {
		if len(pendingImages) == 0 {
			return
		}
		parts := make([]object, 0, len(pendingImages)+1)
		parts = append(parts, object{"type": "text", "text": "Images returned by the preceding tool call(s)."})
		for _, im := range pendingImages {
			parts = append(parts, object{"type": "image_url", "image_url": object{"url": im.URL()}})
		}
		wire = append(wire, object{"role": "user", "content": parts})
		pendingImages = nil
	}
	leadingSystem := true
	for _, m := range msgs {
		if leadingSystem && m.Role == "system" {
			if m.Content != "" {
				pendingSystem = append(pendingSystem, m.Content)
			}
			continue
		}
		leadingSystem = false
		flushSystem()
		if m.Role == "tool" {
			// OpenAI Chat Completions rejects image_url inside role=tool messages.
			// Emit the string tool output first and flush images as a user message
			// right after consecutive tool messages.
			content := m.Content
			if content == "" && len(m.Images) > 0 {
				content = "(see attached image)"
			}
			v := object{"role": "tool", "content": content}
			if m.CallID != "" {
				v["tool_call_id"] = m.CallID
			}
			wire = append(wire, v)
			pendingImages = append(pendingImages, m.Images...)
			continue
		}
		flushImages()
		v := object{"role": m.Role, "content": m.Content}
		if len(m.Images) > 0 {
			parts := []object{{"type": "text", "text": m.Content}}
			for _, im := range m.Images {
				parts = append(parts, object{"type": "image_url", "image_url": object{"url": im.URL()}})
			}
			v["content"] = parts
		}
		if m.Role == "assistant" {
			if m.Reasoning != "" {
				field := m.ReasoningField
				if field != "reasoning" && field != "reasoning_content" {
					field = "reasoning_content"
				}
				v[field] = m.Reasoning
			} else if compat.requiresReasoningContent {
				// Kimi Coding, Moonshot, and DeepSeek require reasoning_content (even "")
				// on every assistant message when thinking is active.
				v["reasoning_content"] = ""
			}
			if m.ReasoningSignature != "" && m.ReasoningField == "reasoning_opaque" {
				v["reasoning_opaque"] = m.ReasoningSignature
			}
		}
		if len(m.Calls) > 0 {
			v["tool_calls"] = m.Calls
		}
		if m.CallID != "" {
			v["tool_call_id"] = m.CallID
		}
		wire = append(wire, v)
	}
	flushSystem()
	flushImages()
	reqBody := object{
		"model":          q.Model,
		"messages":       wire,
		"stream":         true,
		"stream_options": map[string]bool{"include_usage": true},
	}
	if len(q.Tools) > 0 && !q.DisableTools {
		wireTools := make([]Tool, 0, len(q.Tools))
		for _, tool := range q.Tools {
			wireTools = append(wireTools, legacyTool(tool))
		}
		reqBody["tools"] = wireTools
	}
	if len(q.Tools) > 0 && !q.DisableTools {
		if tc := wireChatToolChoice(q.ToolChoice, q.ToolChoiceName); tc != nil {
			reqBody["tool_choice"] = tc
		}
	}
	if q.Temperature != nil {
		reqBody["temperature"] = *q.Temperature
	}
	if q.MaxOutputTokens > 0 {
		if compat.useMaxTokens {
			reqBody["max_tokens"] = q.MaxOutputTokens
		} else {
			reqBody["max_completion_tokens"] = q.MaxOutputTokens
		}
	}
	effort := q.Effort
	// Kimi Coding enables default thinking when reasoning_effort is omitted
	// (Pi's thinkingLevelMap maps "medium" -> null).
	if compat.isKimi && (strings.EqualFold(effort, "medium") || strings.EqualFold(effort, "minimal") || strings.EqualFold(effort, "off")) {
		effort = ""
	}
	if effort != "" {
		reqBody["reasoning_effort"] = effort
	}
	return json.Marshal(reqBody)
}

func resolveToolChoice(choice ToolChoice, name string) (string, string) {
	if n := strings.TrimSpace(name); n != "" {
		return "tool", n
	}
	raw := strings.TrimSpace(string(choice))
	switch strings.ToLower(raw) {
	case "":
		return "", ""
	case "auto":
		return "auto", ""
	case "none":
		return "none", ""
	case "any":
		return "any", ""
	case "required":
		return "required", ""
	default:
		return "tool", raw
	}
}

func wireChatToolChoice(choice ToolChoice, name string) any {
	kind, toolName := resolveToolChoice(choice, name)
	switch kind {
	case "":
		return nil
	case "tool":
		return object{"type": "function", "function": object{"name": toolName}}
	case "any", "required":
		return "required"
	case "none":
		return "none"
	default:
		return "auto"
	}
}

func wireResponsesToolChoice(choice ToolChoice, name string) any {
	kind, toolName := resolveToolChoice(choice, name)
	switch kind {
	case "":
		return nil
	case "tool":
		return object{"type": "function", "name": toolName}
	case "any", "required":
		return "required"
	case "none":
		return "none"
	default:
		return "auto"
	}
}

func wireAnthropicToolChoice(choice ToolChoice, name string) any {
	kind, toolName := resolveToolChoice(choice, name)
	switch kind {
	case "":
		return nil
	case "tool":
		return object{"type": "tool", "name": toolName}
	case "none":
		return object{"type": "none"}
	case "any", "required":
		return object{"type": "any"}
	default:
		return object{"type": "auto"}
	}
}
func (p Chat) post(ctx context.Context, body []byte, claude bool, decode func(io.Reader) (Result, error), cacheKey ...string) (Result, error) {
	var zero Result
	key := ""
	if len(cacheKey) > 0 {
		key = cacheKey[0]
	}
	c := p.Client
	if c == nil {
		c = &http.Client{Timeout: 5 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, "POST", p.URL, bytes.NewReader(body))
		if err != nil {
			return zero, errors.New("invalid model URL")
		}
		req.Header.Set("Content-Type", "application/json")
		if claude {
			if strings.HasPrefix(p.Key, "oauth:") || strings.HasPrefix(p.Key, "sk-ant-oat") {
				req.Header.Set("Authorization", "Bearer "+strings.TrimPrefix(p.Key, "oauth:"))
				req.Header.Set("anthropic-beta", "oauth-2025-04-20")
			} else if p.Key != "" {
				req.Header.Set("x-api-key", p.Key)
			}
			req.Header.Set("anthropic-version", "2023-06-01")
		} else if p.authMode == chatAuthAzure {
			trimmed := strings.TrimSpace(p.Key)
			if strings.HasPrefix(strings.ToLower(trimmed), "bearer ") {
				req.Header.Set("Authorization", trimmed)
			} else if isJWTToken(trimmed) {
				req.Header.Set("Authorization", "Bearer "+trimmed)
			} else if trimmed != "" {
				req.Header.Set("api-key", trimmed)
			}
		} else if p.Key != "" {
			req.Header.Set("Authorization", "Bearer "+p.Key)
		}
		for k, v := range p.Headers {
			req.Header.Set(k, v)
		}
		if req.Header.Get("Authorization") != "" {
			if claude || p.authMode == chatAuthAzure {
				req.Header.Del("x-api-key")
				req.Header.Del("api-key")
			}
		}
		if key != "" {
			if req.Header.Get("x-session-affinity") == "" {
				req.Header.Set("x-session-affinity", key)
			}
			if req.Header.Get("x-client-request-id") == "" {
				req.Header.Set("x-client-request-id", key)
			}
		}
		res, err := c.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return zero, ctx.Err()
			}
			return zero, errors.New("model connection failed")
		}
		if res.StatusCode == 200 {
			defer res.Body.Close()
			r, e := decode(res.Body)
			if r.Usage.CacheRead == 0 {
				r.Usage.CacheRead = r.Usage.CachedInput
			}
			r.Usage.Cost = CostBreakdown{
				Input:      float64(r.Usage.Input) * p.Rate.Input / 1e6,
				Output:     float64(r.Usage.Output) * p.Rate.Output / 1e6,
				CacheRead:  float64(r.Usage.CacheRead) * p.Rate.CacheRead / 1e6,
				CacheWrite: float64(r.Usage.CacheWrite) * p.Rate.CacheWrite / 1e6,
			}
			r.Usage.Cost.Total = r.Usage.Cost.Input + r.Usage.Cost.Output + r.Usage.Cost.CacheRead + r.Usage.Cost.CacheWrite
			r.Usage.CostUSD = (float64(r.Usage.Input)*p.Rate.Input + float64(r.Usage.Output)*p.Rate.Output + float64(r.Usage.CacheRead)*p.Rate.CacheRead) / 1e6
			return r, e
		}
		if res.StatusCode == 400 || res.StatusCode == 413 || res.StatusCode == 422 {
			errBody, _ := io.ReadAll(io.LimitReader(res.Body, 4<<10))
			res.Body.Close()
			if err := classifyStreamError(string(errBody)); err.Error() != "invalid model stream" {
				return zero, err
			}
			if res.StatusCode == 413 {
				return zero, errors.New("model context length exceeded")
			}
			return zero, fmt.Errorf("model HTTP %d", res.StatusCode)
		}
		res.Body.Close()
		if attempt >= 2 || (res.StatusCode != 429 && res.StatusCode < 500) {
			return zero, fmt.Errorf("model HTTP %d", res.StatusCode)
		}
		select {
		case <-ctx.Done():
			return zero, ctx.Err()
		case <-time.After(time.Duration(1<<attempt) * 200 * time.Millisecond):
		}
	}
}
func parse(src io.Reader, emit Emit, progress ...Emit) (Result, error) {
	var prog Emit
	if len(progress) > 0 {
		prog = progress[0]
	}
	var r Result
	r.Message.Role = "assistant"
	s := bufio.NewScanner(io.LimitReader(src, 32<<20))
	s.Buffer(nil, 2<<20)
	var content strings.Builder
	var reasoning strings.Builder
	reasoningField := ""
	finalize := func() {
		r.Message.Content = content.String()
		if reasoning.Len() > 0 {
			r.Message.Reasoning = reasoning.String()
			r.Message.ReasoningField = reasoningField
		}
	}
	finishStream := func() (Result, error) {
		if r.Stop == "length" {
			// The output limit can cut a tool call's arguments; keep the
			// partial calls so the runtime can reject them instead of running them.
			finalize()
			return r, nil
		}
		if r.Stop != "stop" && r.Stop != "tool_calls" {
			return r, errors.New("incomplete generation")
		}
		for _, c := range r.Message.Calls {
			if c.ID == "" || c.Function.Name == "" || !json.Valid([]byte(c.Function.Arguments)) {
				return r, errors.New("invalid tool call")
			}
		}
		finalize()
		return r, nil
	}
	for s.Scan() {
		line, ok := strings.CutPrefix(s.Text(), "data:")
		if !ok {
			continue
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if line == "[DONE]" {
			return finishStream()
		}
		type chunkUsage struct {
			Input               int `json:"prompt_tokens"`
			Output              int `json:"completion_tokens"`
			Total               int `json:"total_tokens"`
			CachedTokens        int `json:"cached_tokens"`
			CacheRead           int `json:"cache_read_input_tokens"`
			PromptTokensDetails struct {
				CachedTokens int `json:"cached_tokens"`
			} `json:"prompt_tokens_details"`
		}
		var chunk struct {
			Error   any
			Usage   chunkUsage
			Choices []struct {
				Usage  chunkUsage
				Finish string `json:"finish_reason"`
				Delta  struct {
					Content          string
					Reasoning        string `json:"reasoning"`
					ReasoningContent string `json:"reasoning_content"`
					Calls            []struct {
						Index int
						Call
					} `json:"tool_calls"`
				}
			}
		}
		if json.Unmarshal([]byte(line), &chunk) != nil {
			return r, errors.New("invalid model stream")
		}
		if chunk.Error != nil {
			// Never surface raw gateway errors, which can include provider metadata.
			raw, _ := json.Marshal(chunk.Error)
			return r, classifyStreamError(string(raw))
		}
		applyUsage := func(u chunkUsage) {
			if u.Total > 0 {
				r.Tokens = u.Total
				r.Usage.Input = u.Input
				r.Usage.Output = u.Output
			} else if u.Input > 0 || u.Output > 0 {
				r.Usage.Input = u.Input
				r.Usage.Output = u.Output
				r.Tokens = u.Input + u.Output
			}
			cached := u.PromptTokensDetails.CachedTokens
			if cached == 0 {
				cached = u.CachedTokens
			}
			if cached == 0 {
				cached = u.CacheRead
			}
			if cached > 0 {
				r.Usage.CachedInput = cached
			}
		}
		if chunk.Usage.Total > 0 || chunk.Usage.Input > 0 || chunk.Usage.Output > 0 {
			applyUsage(chunk.Usage)
		}
		for _, v := range chunk.Choices {
			if chunk.Usage.Total == 0 && (v.Usage.Total > 0 || v.Usage.Input > 0 || v.Usage.Output > 0) {
				applyUsage(v.Usage)
			}
			if v.Finish != "" {
				r.Stop = v.Finish
			}
			think := ""
			field := ""
			if v.Delta.ReasoningContent != "" {
				think = v.Delta.ReasoningContent
				field = "reasoning_content"
			} else if v.Delta.Reasoning != "" {
				think = v.Delta.Reasoning
				field = "reasoning"
			}
			if think != "" {
				if reasoningField == "" {
					reasoningField = field
				}
				reasoning.WriteString(think)
				if prog != nil {
					if err := prog(think); err != nil {
						return r, err
					}
				}
			}
			if d := v.Delta.Content; d != "" {
				content.WriteString(d)
				if emit != nil {
					if err := emit(d); err != nil {
						return r, err
					}
				}
			}
			for _, d := range v.Delta.Calls {
				if d.Index < 0 || d.Index >= 32 {
					return r, errors.New("invalid tool index")
				}
				for len(r.Message.Calls) <= d.Index {
					r.Message.Calls = append(r.Message.Calls, Call{Type: "function"})
				}
				c := &r.Message.Calls[d.Index]
				c.ID += d.ID
				c.Function.Name += d.Function.Name
				c.Function.Arguments += d.Function.Arguments
				if len(c.Function.Arguments) > 128<<10 {
					return r, errors.New("tool arguments too large")
				}
			}
		}
	}
	if s.Err() != nil {
		return r, s.Err()
	}
	if r.Stop != "" {
		return finishStream()
	}
	return r, io.ErrUnexpectedEOF
}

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
	Headers map[string]string
}

func (p Chat) Stream(ctx context.Context, q Request, emit Emit) (Result, error) {
	var zero Result
	wire := make([]object, 0, len(q.Messages))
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
	for _, m := range q.Messages {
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
			v := object{"role": "tool", "content": m.Content}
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
	body, err := json.Marshal(struct {
		Messages []object `json:"messages"`
		Request
		Stream  bool            `json:"stream"`
		Options map[string]bool `json:"stream_options"`
	}{wire, q, true, map[string]bool{"include_usage": true}})
	if err != nil {
		return zero, err
	}
	return p.post(ctx, body, false, func(src io.Reader) (Result, error) { return parse(src, emit, q.Progress) }, q.CacheKey)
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
			if strings.HasPrefix(p.Key, "oauth:") {
				req.Header.Set("Authorization", "Bearer "+strings.TrimPrefix(p.Key, "oauth:"))
				req.Header.Set("anthropic-beta", "oauth-2025-04-20")
			} else {
				req.Header.Set("x-api-key", p.Key)
			}
			req.Header.Set("anthropic-version", "2023-06-01")
		} else if p.Key != "" {
			req.Header.Set("Authorization", "Bearer "+p.Key)
		}
		for k, v := range p.Headers {
			req.Header.Set(k, v)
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
			r.Usage.CostUSD = (float64(r.Usage.Input)*p.Rate.Input + float64(r.Usage.Output)*p.Rate.Output) / 1e6
			return r, e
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
	for s.Scan() {
		line, ok := strings.CutPrefix(s.Text(), "data:")
		if !ok {
			continue
		}
		line = strings.TrimSpace(line)
		if line == "[DONE]" {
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
			msg := strings.ToLower(string(raw))
			if strings.Contains(msg, "429") || strings.Contains(msg, "rate limit") || strings.Contains(msg, "usage limit") {
				return r, errors.New("model HTTP 429: rate limit or quota reached")
			}

			return r, errors.New("invalid model stream")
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
				if err := emit(d); err != nil {
					return r, err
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
	return r, io.ErrUnexpectedEOF
}

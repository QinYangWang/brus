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
	var pendingImages []Image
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
	for _, m := range q.Messages {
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
		if len(m.Calls) > 0 {
			v["tool_calls"] = m.Calls
		}
		if m.CallID != "" {
			v["tool_call_id"] = m.CallID
		}
		wire = append(wire, v)
	}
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
	return p.post(ctx, body, false, func(src io.Reader) (Result, error) { return parse(src, emit, q.Progress) })
}
func (p Chat) post(ctx context.Context, body []byte, claude bool, decode func(io.Reader) (Result, error)) (Result, error) {
	var zero Result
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
				r.Message.Content = content.String()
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
			r.Message.Content = content.String()
			return r, nil
		}
		var chunk struct {
			Error any
			Usage struct {
				Input  int `json:"prompt_tokens"`
				Output int `json:"completion_tokens"`
				Total  int `json:"total_tokens"`
			}
			Choices []struct {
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
		if chunk.Usage.Total > 0 {
			r.Tokens = chunk.Usage.Total
			r.Usage.Input = chunk.Usage.Input
			r.Usage.Output = chunk.Usage.Output
		}
		for _, v := range chunk.Choices {
			if v.Finish != "" {
				r.Stop = v.Finish
			}
			think := v.Delta.ReasoningContent
			if think == "" {
				think = v.Delta.Reasoning
			}
			if think != "" && prog != nil {
				if err := prog(think); err != nil {
					return r, err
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

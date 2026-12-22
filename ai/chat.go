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
	Client   *http.Client
}

func (p Chat) Stream(ctx context.Context, q Request, emit Emit) (Result, error) {
	var zero Result
	body, err := json.Marshal(struct {
		Request
		Stream  bool            `json:"stream"`
		Options map[string]bool `json:"stream_options"`
	}{q, true, map[string]bool{"include_usage": true}})
	if err != nil {
		return zero, err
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
		if p.Key != "" {
			req.Header.Set("Authorization", "Bearer "+p.Key)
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
			return parse(res.Body, emit)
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
func parse(src io.Reader, emit Emit) (Result, error) {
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
				Total int `json:"total_tokens"`
			}
			Choices []struct {
				Finish string `json:"finish_reason"`
				Delta  struct {
					Content string
					Calls   []struct {
						Index int
						Call
					} `json:"tool_calls"`
				}
			}
		}
		if json.Unmarshal([]byte(line), &chunk) != nil || chunk.Error != nil {
			return r, errors.New("invalid model stream")
		}
		if chunk.Usage.Total > 0 {
			r.Tokens = chunk.Usage.Total
		}
		for _, v := range chunk.Choices {
			if v.Finish != "" {
				r.Stop = v.Finish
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

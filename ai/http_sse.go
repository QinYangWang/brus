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

func forEachSSEData(src io.Reader, fn func([]byte) error) error {
	scanner := bufio.NewScanner(io.LimitReader(src, 64<<20))
	scanner.Buffer(make([]byte, 32*1024), 4<<20)
	var data strings.Builder
	hasData := false
	dispatch := func() error {
		if !hasData {
			return nil
		}
		payload := []byte(data.String())
		data.Reset()
		hasData = false
		return fn(payload)
	}
	for scanner.Scan() {
		line := strings.TrimSuffix(scanner.Text(), "\r")
		if line == "" {
			if err := dispatch(); err != nil {
				if errors.Is(err, errSSEDone) {
					return nil
				}
				return err
			}
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		field, value, ok := strings.Cut(line, ":")
		if !ok || field != "data" {
			continue
		}
		if strings.HasPrefix(value, " ") {
			value = value[1:]
		}
		if hasData {
			data.WriteByte('\n')
		}
		if data.Len()+len(value) > 8<<20 {
			return errors.New("SSE event too large")
		}
		data.WriteString(value)
		hasData = true
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	if err := dispatch(); errors.Is(err, errSSEDone) {
		return nil
	} else {
		return err
	}
}

var errSSEDone = errors.New("sse done")

func applyHeaders(req *http.Request, headers map[string]string) {
	for k, v := range headers {
		req.Header.Set(k, v)
	}
}

func postJSONStream(ctx context.Context, rawURL string, payload map[string]any, model Model, opts StreamOptions, headers map[string]string) (*http.Response, context.CancelFunc, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if opts.OnPayload != nil {
		next, err := opts.OnPayload(payload, model)
		if err != nil {
			return nil, nil, err
		}
		if next != nil {
			payload = next
		}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, nil, err
	}
	if opts.TransformHeaders != nil {
		headers = opts.TransformHeaders(mergeStringMaps(nil, headers))
	}
	client := opts.HTTPClient
	if client == nil {
		client = defaultHTTPClient()
	}
	maxRetries := opts.MaxRetries
	if maxRetries < 0 {
		maxRetries = 0
	}
	for attempt := 0; ; attempt++ {
		reqCtx := ctx
		cancel := func() {}
		if opts.Timeout > 0 {
			reqCtx, cancel = context.WithTimeout(ctx, opts.Timeout)
		}
		req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, rawURL, bytes.NewReader(body))
		if err != nil {
			cancel()
			return nil, nil, errors.New("invalid model URL")
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "text/event-stream")
		applyHeaders(req, headers)
		res, err := client.Do(req)
		if err != nil {
			cancel()
			if ctx.Err() != nil {
				return nil, nil, ctx.Err()
			}
			if attempt < maxRetries {
				if !sleepRetry(ctx, attempt, opts.MaxRetryDelay) {
					return nil, nil, ctx.Err()
				}
				continue
			}
			return nil, nil, errors.New("model connection failed")
		}
		if opts.OnResponse != nil {
			h := map[string]string{}
			for k, vals := range res.Header {
				if len(vals) > 0 {
					h[k] = vals[0]
				}
			}
			opts.OnResponse(ProviderResponse{Status: res.StatusCode, Headers: h}, model)
		}
		if res.StatusCode >= 200 && res.StatusCode < 300 {
			return res, cancel, nil
		}
		errBody, _ := io.ReadAll(io.LimitReader(res.Body, 16<<10))
		res.Body.Close()
		cancel()
		retryable := res.StatusCode == http.StatusRequestTimeout || res.StatusCode == http.StatusConflict ||
			res.StatusCode == http.StatusTooManyRequests || res.StatusCode >= 500
		if retryable && attempt < maxRetries {
			if !sleepRetry(ctx, attempt, opts.MaxRetryDelay) {
				return nil, nil, ctx.Err()
			}
			continue
		}
		if classified := classifyStreamError(string(errBody)); classified.Error() != "invalid model stream" {
			return nil, nil, classified
		}
		if res.StatusCode == http.StatusRequestEntityTooLarge {
			return nil, nil, errors.New("model context length exceeded")
		}
		return nil, nil, fmt.Errorf("model HTTP %d", res.StatusCode)
	}
}

func sleepRetry(ctx context.Context, attempt int, maxDelay time.Duration) bool {
	d := time.Duration(1<<minInt(attempt, 5)) * 200 * time.Millisecond
	if maxDelay > 0 && d > maxDelay {
		d = maxDelay
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

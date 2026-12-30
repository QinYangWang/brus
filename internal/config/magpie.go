package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/QinYangWang/brus/ai"
)

const magpieBase = "http://127.0.0.1:3425/v1"

// Discover only routes explicitly advertised as free. A subscription route
// requires the caller to select its exact ID before starting the runtime.
func magpieProviders(base, key, model string) (map[string]ai.Provider, error) {
	if key == "" {
		return nil, errors.New("MAGPIE_API_KEY is required")
	}
	base = strings.TrimRight(base, "/")
	if !valid(base) {
		return nil, errors.New("invalid Magpie base URL")
	}
	provider := ai.Chat{URL: base + "/chat/completions", Key: key}
	providers := map[string]ai.Provider{}
	if model != "" {
		providers[model] = provider
		return providers, nil
	}
	client := http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequest(http.MethodGet, base+"/models", nil)
	if err != nil {
		return nil, errors.New("invalid Magpie URL")
	}
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("Magpie connection failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("Magpie models HTTP %d", resp.StatusCode)
	}
	var catalog struct{ Data []struct{ ID string } }
	if json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&catalog) != nil {
		return nil, errors.New("invalid Magpie model list")
	}
	for _, m := range catalog.Data {
		if strings.HasSuffix(m.ID, "-free") || strings.HasSuffix(m.ID, ":free") || strings.HasSuffix(m.ID, "/free") {
			providers[m.ID] = provider
		}
	}
	if len(providers) == 0 {
		return nil, errors.New("Magpie returned no free models")
	}
	return providers, nil
}

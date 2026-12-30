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
	"github.com/QinYangWang/brus/durable"
)

const magpieBase = "http://127.0.0.1:3425/v1"

func magpieProviders(base, key, model string) (map[string]durable.ModelEndpoint, error) {
	if key == "" {
		return nil, errors.New("MAGPIE_API_KEY is required")
	}
	base = strings.TrimRight(base, "/")
	if !valid(base) {
		return nil, errors.New("invalid Magpie base URL")
	}
	provider := ai.Model{API: ai.APIOpenAICompletions, Provider: "Magpie", BaseURL: base, Input: []string{"text", "image"}, ContextWindow: 128000, MaxTokens: 16384}
	endpoint := durable.ModelEndpoint{Options: ai.StreamOptions{APIKey: key, BaseURL: base}}
	models := map[string]durable.ModelEndpoint{}
	if model != "" {
		provider.ID, provider.Name = model, model
		endpoint.Model = provider
		models[model] = endpoint
		return models, nil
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
			mc := provider
			mc.ID, mc.Name = m.ID, m.ID
			ep := endpoint
			ep.Model = mc
			models[m.ID] = ep
		}
	}
	if len(models) == 0 {
		return nil, errors.New("Magpie returned no free models")
	}
	return models, nil
}

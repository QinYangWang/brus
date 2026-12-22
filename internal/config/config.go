package config

import (
	"encoding/json"
	"errors"
	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/client"
	"github.com/QinYangWang/brus/durable"
	"github.com/QinYangWang/brus/tools"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

func valid(s string) bool {
	u, e := url.Parse(s)
	return e == nil && u.Host != "" && u.User == nil && (u.Scheme == "https" || u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1"))
}
func Open() (client.Client, func(), error) {
	if s := os.Getenv("BRUS_URL"); s != "" {
		if !valid(s) {
			return nil, nil, errors.New("use HTTPS or SSH loopback")
		}
		return client.Remote{URL: strings.TrimRight(s, "/"), Token: os.Getenv("BRUS_TOKEN")}, func() {}, nil
	}
	r, e := Local()
	return r, func() { r.Close() }, e
}
func Local() (*durable.Runtime, error) {
	roots := map[string]string{"local": "."}
	if s := os.Getenv("BRUS_ROOTS"); s != "" {
		roots = nil
		if e := json.Unmarshal([]byte(s), &roots); e != nil {
			return nil, e
		}
	}
	path := os.Getenv("BRUS_DB")
	if path == "" {
		home, e := os.UserHomeDir()
		if e != nil {
			return nil, e
		}
		path = filepath.Join(home, ".brus", "brus.db")
	}
	providers := map[string]ai.Provider{"fake": ai.Fake{}}
	if m := os.Getenv("BRUS_MODEL"); m != "" && m != "fake" {
		endpoint := os.Getenv("BRUS_ENDPOINT")
		if endpoint == "" {
			endpoint = "https://api.openai.com/v1/chat/completions"
		}
		if !valid(endpoint) {
			return nil, errors.New("invalid endpoint")
		}
		providers[m] = ai.Chat{URL: endpoint, Key: os.Getenv("OPENAI_API_KEY")}
	}
	return durable.Open(durable.Config{Path: path, Roots: roots, ReadOnly: os.Getenv("BRUS_READ_ONLY") == "1", Engine: agent.Engine{Providers: providers, Tools: tools.Files()}})
}

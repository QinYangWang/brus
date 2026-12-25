package config

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/client"
	"github.com/QinYangWang/brus/durable"
	"github.com/QinYangWang/brus/tools"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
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
	return local(os.Getenv("MAGPIE_API_KEY"))
}

func local(magpieKey string) (*durable.Runtime, error) {
	roots := map[string]string{}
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
	providers := map[string]ai.Provider{}
	var providerName string
	m, api := os.Getenv("BRUS_MODEL"), os.Getenv("BRUS_API")
	if api == "magpie" || api == "" && m == "" && magpieKey != "" {
		providerName = "Magpie"
		base := magpieBase
		if api == "magpie" && os.Getenv("BRUS_ENDPOINT") != "" {
			base = os.Getenv("BRUS_ENDPOINT")
		}
		var err error
		providers, err = magpieProviders(base, magpieKey, m)
		if err != nil {
			return nil, err
		}
	} else if m != "" {
		endpoint := os.Getenv("BRUS_ENDPOINT")
		key := os.Getenv("OPENAI_API_KEY")
		defaults := map[string]string{"": "https://api.openai.com/v1/chat/completions", "chat": "https://api.openai.com/v1/chat/completions", "responses": "https://api.openai.com/v1/responses", "anthropic": "https://api.anthropic.com/v1/messages"}
		for k, v := range map[string]string{"gemini": "https://generativelanguage.googleapis.com/v1beta/openai/chat/completions", "deepseek": "https://api.deepseek.com/chat/completions", "openrouter": "https://openrouter.ai/api/v1/chat/completions", "ollama": "http://127.0.0.1:11434/v1/chat/completions"} {
			defaults[k] = v
			if api == k {
				key = os.Getenv(strings.ToUpper(k) + "_API_KEY")
			}
		}
		if defaults[api] == "" {
			return nil, errors.New("unsupported BRUS_API")
		}
		if endpoint == "" {
			endpoint = defaults[api]
			providerName = map[string]string{"": "OpenAI", "chat": "OpenAI", "responses": "OpenAI", "anthropic": "Anthropic", "gemini": "Gemini", "ollama": "Ollama", "deepseek": "DeepSeek", "openrouter": "OpenRouter"}[api]
		} else {
			providerName = "自定义接口"
		}
		if !valid(endpoint) {
			return nil, errors.New("invalid endpoint")
		}
		if api == "anthropic" {
			key = os.Getenv("ANTHROPIC_API_KEY")
		}
		var rate ai.Rate
		if s := os.Getenv("BRUS_RATE"); s != "" {
			if e := json.Unmarshal([]byte(s), &rate); e != nil {
				return nil, e
			}
		}
		base := ai.Chat{URL: endpoint, Key: key, Rate: rate}
		switch api {
		case "responses":
			providers[m] = ai.Responses{Chat: base}
		case "anthropic":
			providers[m] = ai.Anthropic{Chat: base}
		default:
			providers[m] = base
		}
	}
	registry := tools.Files()
	if os.Getenv("BRUS_DELEGATE") != "0" {
		registry["delegate"] = tools.Delegate()
	}
	registry["ask_user"] = tools.AskUser()
	if os.Getenv("BRUS_SHELL") != "0" && (os.Getenv("BRUS_SHELL") == "1" || tools.SandboxAvailable()) {
		registry["shell"] = tools.Shell()
	}
	if os.Getenv("BRUS_COMPUTER_USE") == "1" {
		for k, v := range tools.Computer(nil) {
			registry[k] = v
		}
	}
	if dir := os.Getenv("BRUS_SKILLS"); dir != "" {
		skills, e := tools.Skills(dir)
		if e != nil {
			return nil, e
		}
		for k, v := range skills {
			registry[k] = v
		}
	}
	if endpoint := os.Getenv("BRUS_MCP"); endpoint != "" {
		if !valid(endpoint) {
			return nil, errors.New("invalid MCP endpoint")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		remote, e := tools.MCP(ctx, endpoint)
		if e != nil {
			return nil, errors.New("MCP discovery failed")
		}
		for k, v := range remote {
			registry[k] = v
		}
	}
	var extraProtected []string
	if raw := os.Getenv("BRUS_PROTECTED_PATHS"); raw != "" {
		extraProtected = strings.Split(raw, ",")
	}
	gates := []agent.ToolGate{tools.ProtectedPathsGate(extraProtected...)}
	beaglePath := os.Getenv("BRUS_BEAGLE_MODEL")
	explicitBeagle := beaglePath != ""
	if beaglePath == "" {
		cand := filepath.Join(filepath.Dir(path), "models", "beagle.brusm")
		if st, err := os.Stat(cand); err == nil && !st.IsDir() {
			beaglePath = cand
		}
	}
	if beaglePath != "" {
		if beagle, err := tools.OpenBeagleJudge(beaglePath); err != nil {
			if explicitBeagle {
				return nil, errors.New("failed to load Beagle model")
			}
			slog.Warn("skipping invalid Beagle model", "path", beaglePath, "err", err)
		} else {
			gates = append(gates, tools.NewJudgeGate(beagle, tools.JudgeGateOptions{}))
		}
	}
	if guardURL := os.Getenv("BRUS_GUARD_URL"); guardURL != "" {
		if !valid(guardURL) {
			return nil, errors.New("invalid BRUS_GUARD_URL")
		}
		guardKey := os.Getenv("BRUS_GUARD_API_KEY")
		if os.Getenv("BRUS_GUARD_KIND") == "jev" {
			gates = append(gates, tools.NewJudgeGate(&tools.JevHTTPJudge{
				Endpoint: guardURL,
				APIKey:   guardKey,
			}, tools.JudgeGateOptions{}))
		} else {
			guardModel := os.Getenv("BRUS_GUARD_MODEL")
			if guardModel == "" {
				guardModel = "qwen2.5-coder:1.5b"
			}
			gates = append(gates, tools.NewJudgeGate(&tools.OpenAICompatJudge{
				Endpoint: guardURL,
				Model:    guardModel,
				APIKey:   guardKey,
			}, tools.JudgeGateOptions{}))
		}
	}
	workers, _ := strconv.Atoi(os.Getenv("BRUS_WORKERS"))
	providersPath := os.Getenv("BRUS_PROVIDERS_FILE")
	if providersPath == "" {
		providersPath = filepath.Join(filepath.Dir(path), "providers.json")
	}
	configDir := filepath.Dir(path)
	if abs, e := filepath.Abs(configDir); e == nil {
		configDir = abs
	}
	prompt := agent.LoadAgentPrompt(configDir)
	if s := os.Getenv("BRUS_SYSTEM_PROMPT"); s != "" {
		prompt.Preamble = s
	}
	if s := os.Getenv("BRUS_APPEND_SYSTEM_PROMPT"); s != "" {
		prompt.Append = s
	}
	return durable.Open(durable.Config{
		Path:          path,
		Workers:       workers,
		Roots:         roots,
		ReadOnly:      os.Getenv("BRUS_READ_ONLY") == "1",
		ProvidersPath: providersPath,
		ProviderName:  providerName,
		Prompt:        prompt,
		AutoTitle:     os.Getenv("BRUS_AUTO_TITLE") != "0",
		TitleModel:    os.Getenv("BRUS_TITLE_MODEL"),
		Engine:        agent.Engine{Providers: providers, Tools: registry, BeforeToolCall: agent.ChainGates(gates...)},
	})
}

func Servers() (map[string]client.Remote, error) {
	var raw map[string]struct{ URL, TokenEnv string }
	out := map[string]client.Remote{}
	if s := os.Getenv("BRUS_SERVERS"); s != "" {
		if e := json.Unmarshal([]byte(s), &raw); e != nil {
			return nil, e
		}
	}
	for name, v := range raw {
		if name == "" || name == "Local" || name == "Remote" || !valid(v.URL) || os.Getenv(v.TokenEnv) == "" {
			return nil, errors.New("invalid server configuration")
		}
		out[name] = client.Remote{URL: strings.TrimRight(v.URL, "/"), Token: os.Getenv(v.TokenEnv)}
	}
	return out, nil
}

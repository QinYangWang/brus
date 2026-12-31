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
	models := map[string]durable.ModelEndpoint{}
	var providerName string
	m, api := os.Getenv("BRUS_MODEL"), os.Getenv("BRUS_API")
	if api == "magpie" || api == "" && m == "" && magpieKey != "" {
		providerName = "Magpie"
		base := magpieBase
		if api == "magpie" && os.Getenv("BRUS_ENDPOINT") != "" {
			base = os.Getenv("BRUS_ENDPOINT")
		}
		var err error
		models, err = magpieProviders(base, magpieKey, m)
		if err != nil {
			return nil, err
		}
	} else if m != "" {
		endpoint := os.Getenv("BRUS_ENDPOINT")
		key := os.Getenv("OPENAI_API_KEY")
		defaults := map[string]string{"": "https://api.openai.com/v1/chat/completions", "chat": "https://api.openai.com/v1/chat/completions", "responses": "https://api.openai.com/v1/responses", "anthropic": "https://api.anthropic.com/v1/messages", "gemini-native": "https://generativelanguage.googleapis.com/v1beta", "azure": ""}
		for k, v := range map[string]string{"gemini": "https://generativelanguage.googleapis.com/v1beta/openai/chat/completions", "deepseek": "https://api.deepseek.com/chat/completions", "openrouter": "https://openrouter.ai/api/v1/chat/completions", "ollama": "http://127.0.0.1:11434/v1/chat/completions"} {
			defaults[k] = v
			if api == k {
				key = os.Getenv(strings.ToUpper(k) + "_API_KEY")
			}
		}
		if _, ok := defaults[api]; !ok {
			return nil, errors.New("unsupported BRUS_API")
		}
		if endpoint == "" {
			if api == "azure" {
				return nil, errors.New("BRUS_ENDPOINT (full Azure responses endpoint URL) is required for BRUS_API=azure")
			}
			endpoint = defaults[api]
			providerName = map[string]string{"": "OpenAI", "chat": "OpenAI", "responses": "OpenAI", "anthropic": "Anthropic", "gemini": "Gemini", "gemini-native": "Gemini", "azure": "Azure", "ollama": "Ollama", "deepseek": "DeepSeek", "openrouter": "OpenRouter"}[api]
		} else {
			providerName = "Custom endpoint"
		}
		if !valid(endpoint) {
			return nil, errors.New("invalid endpoint")
		}
		if api == "anthropic" {
			key = os.Getenv("ANTHROPIC_API_KEY")
		}
		switch api {
		case "gemini-native":
			if key = os.Getenv("GEMINI_API_KEY"); key == "" {
				key = os.Getenv("GOOGLE_API_KEY")
			}
		case "azure":
			if k := os.Getenv("AZURE_API_KEY"); k != "" {
				key = k
			}
		}
		nativeAPI := ai.APIOpenAICompletions
		switch api {
		case "responses":
			nativeAPI = ai.APIOpenAIResponses
		case "anthropic":
			nativeAPI = ai.APIAnthropicMessages
		case "gemini-native":
			nativeAPI = ai.API("google-generative-ai")
		case "azure":
			nativeAPI = ai.APIAzureOpenAIResponses
		}
		models[m] = durable.ModelEndpoint{
			Model: ai.Model{
				ID: m, Name: m, API: nativeAPI, Provider: providerName, BaseURL: endpoint,
				Input: []string{"text", "image"}, ContextWindow: 128000, MaxTokens: 16384,
			},
			Options: ai.StreamOptions{APIKey: key, BaseURL: endpoint},
		}
	}
	var skillsDirs []string
	if dir := os.Getenv("BRUS_SKILLS"); dir != "" {
		skillsDirs = append(skillsDirs, dir)
	}
	configDir := filepath.Dir(path)
	if abs, e := filepath.Abs(configDir); e == nil {
		configDir = abs
	}
	configPath := os.Getenv("BRUS_CONFIG")
	if configPath == "" {
		configPath = filepath.Join(configDir, "config.json")
	}
	settings, _, err := durable.LoadRuntimeSettingsFile(configPath)
	if err != nil {
		return nil, err
	}
	applyEnvOverrides(&settings)
	if err := durable.ValidateRuntimeSettings(&settings); err != nil {
		return nil, err
	}
	if len(skillsDirs) > 0 {
		settings.SkillsDirs = skillsDirs
	}
	allSkillDirs := append([]string(nil), settings.SkillsDirs...)
	allSkillDirs = append(allSkillDirs, filepath.Join(configDir, "skills"))
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		allSkillDirs = append(allSkillDirs, filepath.Join(home, ".agents", "skills"))
	}
	registry := tools.Builtins(tools.Options{SkillsDirs: allSkillDirs})
	if settings.Delegate {
		registry["Agent"] = tools.Delegate()
	}
	if settings.AskUser {
		registry["AskUserQuestion"] = tools.AskUser()
	}
	if settings.ComputerUse {
		for k, v := range tools.Computer(nil) {
			registry[k] = v
		}
	}
	if settings.MCPEndpoint != "" {
		if !valid(settings.MCPEndpoint) {
			return nil, errors.New("invalid MCP endpoint")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		remote, e := tools.MCP(ctx, settings.MCPEndpoint)
		if e != nil {
			return nil, errors.New("MCP discovery failed")
		}
		for k, v := range remote {
			registry[k] = v
		}
	}
	gateChain, beagleStatus, beagleDetail, err := buildGateChain(configDir, settings)
	if err != nil {
		return nil, err
	}
	providersPath := os.Getenv("BRUS_PROVIDERS_FILE")
	if providersPath == "" {
		providersPath = filepath.Join(configDir, "providers.json")
	}
	prompt := agent.LoadAgentPrompt(configDir)
	if settings.SystemPrompt != "" {
		prompt.Preamble = settings.SystemPrompt
	}
	if settings.AppendPrompt != "" {
		prompt.Append = settings.AppendPrompt
	}
	return durable.Open(durable.Config{
		Path:          path,
		Workers:       settings.Workers,
		Roots:         roots,
		ProvidersPath: providersPath,
		ProviderName:  providerName,
		Prompt:        prompt,
		MaxTurns:      settings.MaxTurns,
		CompactTokens: settings.CompactTokens,
		SkillsDirs:    settings.SkillsDirs,
		AutoTitle:     settings.AutoTitle,
		TitleModel:    settings.TitleModel,
		ConfigPath:    configPath,
		Settings:      &settings,
		BeagleStatus:  beagleStatus,
		BeagleDetail:  beagleDetail,
		ApplySettings: func(next durable.RuntimeSettings) (agent.ToolGate, string, string, error) {
			return buildGateChain(configDir, next)
		},
		Tools:          registry,
		Models:         models,
		BeforeToolCall: gateChain,
	})
}

func parseEnvBool(raw string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes", "on":
		return true, true
	case "0", "false", "no", "off":
		return false, true
	default:
		return false, false
	}
}

func expandHomePath(p string) string {
	p = strings.TrimSpace(p)
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			if p == "~" {
				return home
			}
			return filepath.Join(home, p[2:])
		}
	}
	return p
}

func applyEnvOverrides(s *durable.RuntimeSettings) {
	if raw, ok := os.LookupEnv("BRUS_BEAGLE_ENABLED"); ok {
		if b, valid := parseEnvBool(raw); valid {
			s.Beagle.Enabled = b
		}
	}
	if raw, ok := os.LookupEnv("BRUS_BEAGLE_BLOCK_DANGEROUS"); ok {
		if b, valid := parseEnvBool(raw); valid {
			s.Beagle.BlockDangerous = b
		}
	}
	if raw, ok := os.LookupEnv("BRUS_BEAGLE_MODEL"); ok && strings.TrimSpace(raw) != "" {
		s.Beagle.ModelPath = strings.TrimSpace(raw)
	}
	if raw, ok := os.LookupEnv("BRUS_GUARD_URL"); ok {
		s.Guard.URL = strings.TrimSpace(raw)
	}
	if raw, ok := os.LookupEnv("BRUS_GUARD_KIND"); ok {
		s.Guard.Kind = strings.TrimSpace(raw)
	}
	if raw, ok := os.LookupEnv("BRUS_GUARD_MODEL"); ok {
		s.Guard.Model = strings.TrimSpace(raw)
	}
	if raw, ok := os.LookupEnv("BRUS_PROTECTED_PATHS"); ok {
		s.ProtectedPaths = strings.Split(raw, ",")
	}
	if raw, ok := os.LookupEnv("BRUS_MAX_TURNS"); ok {
		if n, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil && n > 0 {
			s.MaxTurns = n
		}
	}
	if raw, ok := os.LookupEnv("BRUS_COMPACT_TOKENS"); ok {
		if n, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil && n > 0 {
			s.CompactTokens = n
		}
	}
	if raw, ok := os.LookupEnv("BRUS_WORKERS"); ok {
		if n, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil && n > 0 {
			s.Workers = n
		}
	}
	if raw, ok := os.LookupEnv("BRUS_AUTO_TITLE"); ok {
		if b, valid := parseEnvBool(raw); valid {
			s.AutoTitle = b
		}
	}
	if raw, ok := os.LookupEnv("BRUS_TITLE_MODEL"); ok {
		s.TitleModel = strings.TrimSpace(raw)
	}
	if raw, ok := os.LookupEnv("BRUS_DELEGATE"); ok {
		if b, valid := parseEnvBool(raw); valid {
			s.Delegate = b
		}
	}
	if raw, ok := os.LookupEnv("BRUS_ASK_USER"); ok {
		if b, valid := parseEnvBool(raw); valid {
			s.AskUser = b
		}
	}
	if raw, ok := os.LookupEnv("BRUS_COMPUTER_USE"); ok {
		if b, valid := parseEnvBool(raw); valid {
			s.ComputerUse = b
		}
	}
	if raw, ok := os.LookupEnv("BRUS_MCP"); ok {
		s.MCPEndpoint = strings.TrimSpace(raw)
	}
	if raw, ok := os.LookupEnv("BRUS_SYSTEM_PROMPT"); ok {
		s.SystemPrompt = raw
	}
	if raw, ok := os.LookupEnv("BRUS_APPEND_SYSTEM_PROMPT"); ok {
		s.AppendPrompt = raw
	}
	if raw, ok := os.LookupEnv("BRUS_MODE"); ok {
		s.DefaultMode = strings.TrimSpace(raw)
	}
	if raw, ok := os.LookupEnv("BRUS_EFFORT"); ok {
		s.DefaultEffort = strings.TrimSpace(raw)
	}
}

func buildGateChain(configDir string, s durable.RuntimeSettings) (agent.ToolGate, string, string, error) {
	gates := []agent.ToolGate{tools.ProtectedPathsGate(s.ProtectedPaths...)}
	beagleStatus := "disabled"
	beagleDetail := ""
	if s.Beagle.Enabled {
		explicit := strings.TrimSpace(s.Beagle.ModelPath) != ""
		modelPath := filepath.Join(configDir, "models", "beagle.brusm")
		if explicit {
			modelPath = expandHomePath(s.Beagle.ModelPath)
		}
		beagle, err := tools.OpenBeagleJudge(modelPath)
		if err == nil {
			beagleStatus = "model"
			beagleDetail = modelPath
			gates = append(gates, tools.NewBeagleGate(beagle, tools.BeagleGateOptions{
				Enabled:        true,
				BlockDangerous: s.Beagle.BlockDangerous,
			}))
		} else if explicit {
			return nil, "error", "failed to load Beagle model", errors.New("failed to load Beagle model")
		} else {
			if !errors.Is(err, os.ErrNotExist) {
				slog.Warn("skipping invalid Beagle model", "path", modelPath, "err", err)
			}
			beagleStatus = "rules"
			beagleDetail = modelPath
			gates = append(gates, tools.NewBeagleGate(nil, tools.BeagleGateOptions{
				Enabled:        true,
				BlockDangerous: s.Beagle.BlockDangerous,
			}))
		}
	}
	if s.Guard.URL != "" {
		if !valid(s.Guard.URL) {
			return nil, beagleStatus, beagleDetail, errors.New("invalid guard URL")
		}
		guardKey := os.Getenv("BRUS_GUARD_API_KEY")
		if s.Guard.Kind == "jev" {
			gates = append(gates, tools.NewJudgeGate(&tools.JevHTTPJudge{
				Endpoint: s.Guard.URL,
				APIKey:   guardKey,
			}, tools.JudgeGateOptions{BlockDangerous: s.Beagle.Enabled && s.Beagle.BlockDangerous}))
		} else {
			guardModel := s.Guard.Model
			if guardModel == "" {
				guardModel = "qwen2.5-coder:1.5b"
			}
			gates = append(gates, tools.NewJudgeGate(&tools.OpenAICompatJudge{
				Endpoint: s.Guard.URL,
				Model:    guardModel,
				APIKey:   guardKey,
			}, tools.JudgeGateOptions{BlockDangerous: s.Beagle.Enabled && s.Beagle.BlockDangerous}))
		}
	}
	return agent.ChainGates(gates...), beagleStatus, beagleDetail, nil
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

package durable

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/QinYangWang/brus/ai"
)

// ProviderSpec is a provider configured in Brus itself. Magpie is one API
// preset among others; Brus never requires it. Secrets stay only in SecretStore
// on the Brus runtime host and are never returned by Providers().
type ProviderSpec struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	Kind            string   `json:"kind"`                      // "api" or "subscription"
	API             string   `json:"api"`                       // chat, responses, anthropic, gemini, vertex, azure
	BaseURL         string   `json:"baseUrl"`                   // base URL, e.g. https://api.deepseek.com
	Models          []string `json:"models"`                    // enabled upstream model IDs
	AvailableModels []string `json:"availableModels,omitempty"` // all known upstream model IDs for dropdowns
	Detail          string   `json:"detail"`                    // non-secret subtitle
	Email           string   `json:"email,omitempty"`           // subscription account email/login
	Plan            string   `json:"plan,omitempty"`            // subscription plan label
	QuotaText       string   `json:"quotaText,omitempty"`
	QuotaPct        int      `json:"quotaPct"` // 0..100, or -1 when unknown
	KeyPrefix       string   `json:"keyPrefix,omitempty"`
	KeySuffix       string   `json:"keySuffix,omitempty"`
	SubType         string   `json:"subType,omitempty"` // chatgpt, claude, copilot, grok, kimi, vercel, mimo
}

// ProviderInput is sent by clients to add a provider. Key is write-only.
type ProviderInput struct {
	Name    string   `json:"name"`
	Kind    string   `json:"kind,omitempty"`
	API     string   `json:"api,omitempty"`
	BaseURL string   `json:"baseUrl,omitempty"`
	Models  []string `json:"models,omitempty"`
	Key     string   `json:"key,omitempty"`
}

type providerRecord struct {
	readMu *sync.Mutex // shared by all models of a restored provider
	ProviderSpec
	SecretID    string            `json:"secretId,omitempty"` // key in SecretStore, never a secret value
	Secret      string            `json:"-"`                  // memory only, excluded from metadata
	ModelMap    map[string]string `json:"modelMap,omitempty"`
	GitHubToken string            `json:"-"` // stored inside Secret JSON in SecretStore
}

type providerFile struct {
	Providers []providerRecord `json:"providers"`
}

type providerStore struct {
	mu      sync.Mutex
	path    string
	secrets SecretStore
	records []providerRecord
}

func newProviderStore() *providerStore { return &providerStore{} }

func (s *providerStore) setPath(path string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.path = path
}

// pathLocked requires s.mu to be held by the caller. When no path is
// configured the store is memory-only so tests and embedded runtimes never
// touch the user's real ~/.brus/providers.json.
func (s *providerStore) pathLocked() string {
	return s.path
}

func (s *providerStore) loadLocked() error {
	if s.records == nil {
		s.records = []providerRecord{}
	}
	path := s.pathLocked()
	if path == "" {
		return nil
	}
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var f providerFile
	if err := json.Unmarshal(b, &f); err != nil {
		return errors.New("invalid provider configuration file format")
	}
	s.records = f.Providers
	for i := range s.records {
		rec := &s.records[i]
		if rec.SecretID != "" {
			if rec.SecretID != s.secretKey(rec.ID) {
				return errors.New("invalid provider credential identifier")
			}
			rec.readMu = new(sync.Mutex)
		}
	}
	return nil
}

func (s *providerStore) lookup(id string) (providerRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, rec := range s.records {
		if rec.ID == id {
			return rec, nil
		}
	}
	return providerRecord{}, errors.New("provider does not exist")
}

// Never hold the model or metadata lock across credential I/O.
func (s *providerStore) resolve(ctx context.Context, id string) (providerRecord, error) {
	rec, err := s.lookup(id)
	if err != nil || rec.readMu == nil || rec.Secret != "" {
		return rec, err
	}
	rec.readMu.Lock()
	defer rec.readMu.Unlock()
	rec, err = s.lookup(id)
	if err != nil || rec.Secret != "" {
		return rec, err
	}
	if err := ctx.Err(); err != nil {
		return providerRecord{}, err
	}
	raw, err := s.secrets.Get(rec.SecretID)
	if isSecretMissing(err) {
		return providerRecord{}, errors.New("local credentials missing; remove this provider in Settings and add it again")
	}
	if err != nil || len(raw) == 0 {
		return providerRecord{}, errors.New("cannot read provider credentials; check the master key or reconfigure the provider")
	}
	if err := ctx.Err(); err != nil {
		return providerRecord{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.records {
		current := &s.records[i]
		if current.ID == id && current.readMu == rec.readMu {
			if current.Secret == "" {
				current.Secret = string(raw)
			}
			return *current, nil
		}
	}
	return providerRecord{}, errors.New("provider has been removed")
}

func (s *providerStore) saveLocked() error {
	if s.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(providerFile{Providers: s.records}, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".providers-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), s.path)
}

func validateProviderURL(u string) error {
	low := strings.ToLower(strings.TrimSpace(u))
	if strings.HasPrefix(low, "https://") {
		return nil
	}
	for _, h := range []string{"http://127.0.0.1:", "http://localhost:", "http://[::1]:"} {
		if strings.HasPrefix(low, h) {
			return nil
		}
	}
	return errors.New("base URL must use HTTPS or point to a loopback address (e.g. http://127.0.0.1:3425/v1)")
}

func normalizeProviderBase(raw string) (string, error) {
	raw = strings.TrimSpace(strings.TrimRight(raw, "/"))
	for _, suffix := range []string{"/chat/completions", "/responses", "/messages"} {
		raw = strings.TrimSuffix(raw, suffix)
	}
	if raw == "" {
		return "", errors.New("base URL cannot be empty")
	}
	return raw, nil
}

func fullEndpoint(base, api string) string {
	base = strings.TrimRight(base, "/")
	switch api {
	case "azure", "gemini", "vertex", "google-generative-ai", "azure-openai-responses", "google-vertex":
		return strings.TrimSpace(base)
	}
	if strings.HasSuffix(strings.Split(base, "?")[0], "/chat/completions") ||
		strings.HasSuffix(strings.Split(base, "?")[0], "/responses") ||
		strings.HasSuffix(strings.Split(base, "?")[0], "/messages") {
		return base
	}
	switch api {
	case "anthropic", "anthropic-messages":
		return base + "/messages"
	case "responses", "openai-responses", "openai-codex-responses":
		return base + "/responses"
	default:
		return base + "/chat/completions"
	}
}

func cleanModelList(models []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, m := range models {
		m = strings.TrimSpace(m)
		if m == "" || strings.ContainsAny(m, " \t\n") || seen[m] {
			continue
		}
		seen[m] = true
		out = append(out, m)
	}
	return out
}

func shortKeyHint(key string) (string, string) {
	if len(key) <= 8 {
		return "***", ""
	}
	return key[:3], key[len(key)-4:]
}

func newProviderID(name, base string) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s\x00%d", name, base, time.Now().UnixNano())))
	return hex.EncodeToString(sum[:])[:10]
}

// FetchProviderModels calls GET {baseURL}/models with the given bearer key.
func FetchProviderModels(ctx context.Context, baseURL, key string) ([]string, error) {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	u, err := url.Parse(base)
	if err != nil || u.Host == "" {
		return nil, errors.New("invalid base URL")
	}
	if u.Query().Get("api-version") != "" || strings.Contains(strings.ToLower(u.Host), "openai.azure.com") {
		return nil, errors.New("Azure endpoints cannot list models automatically; enter the deployment model name manually")
	}
	if strings.Contains(strings.ToLower(u.Host), "generativelanguage.googleapis.com") {
		return fetchGeminiModels(ctx, base, key)
	}
	if err := validateProviderURL(base + "/models"); err != nil {
		return nil, err
	}
	client := &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/models", nil)
	if err != nil {
		return nil, errors.New("invalid base URL")
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("cannot connect to the model service")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("model service returned HTTP %d; check the API key or base URL", resp.StatusCode)
	}
	var body struct {
		Data []struct {
			ID string `json:"id"`
		}
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&body); err != nil {
		return nil, errors.New("model service did not return a valid model list")
	}
	ids := make([]string, 0, len(body.Data))
	for _, m := range body.Data {
		ids = append(ids, m.ID)
	}
	ids = cleanModelList(ids)
	if len(ids) == 0 {
		return nil, errors.New("provider returned no available models; enter a model name manually")
	}
	return ids, nil
}

func fetchGeminiModels(ctx context.Context, base, key string) ([]string, error) {
	if err := validateProviderURL(base); err != nil {
		return nil, err
	}
	u, err := url.Parse(base)
	if err != nil {
		return nil, errors.New("invalid base URL")
	}
	if !strings.HasSuffix(strings.TrimRight(u.Path, "/"), "/models") {
		u.Path = strings.TrimRight(u.Path, "/") + "/models"
	}
	q := u.Query()
	q.Set("pageSize", "1000")
	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, errors.New("invalid base URL")
	}
	if key != "" {
		req.Header.Set("x-goog-api-key", key)
	}
	client := &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("cannot connect to the model service")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("model service returned HTTP %d; check the API key or base URL", resp.StatusCode)
	}
	var body struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&body); err != nil {
		return nil, errors.New("model service did not return a valid model list")
	}
	ids := make([]string, 0, len(body.Models))
	for _, m := range body.Models {
		ids = append(ids, strings.TrimPrefix(m.Name, "models/"))
	}
	ids = cleanModelList(ids)
	if len(ids) == 0 {
		return nil, errors.New("provider returned no available models; enter a model name manually")
	}
	return ids, nil
}

func nativeAPIForRecord(rec providerRecord) (ai.API, string, error) {
	if rec.Kind == "subscription" {
		switch rec.SubType {
		case "chatgpt":
			return ai.APIOpenAICodexResponses, "https://chatgpt.com/backend-api/codex", nil
		case "claude":
			return ai.APIAnthropicMessages, "https://api.anthropic.com/v1", nil
		case "copilot":
			return ai.APIOpenAICompletions, "https://api.githubcopilot.com", nil
		}
	}
	base := strings.TrimRight(strings.TrimSpace(rec.BaseURL), "/")
	switch rec.API {
	case "chat", "openai", "openai-completions":
		return ai.APIOpenAICompletions, base, nil
	case "responses", "openai-responses":
		return ai.APIOpenAIResponses, base, nil
	case "codex", "openai-codex-responses":
		return ai.APIOpenAICodexResponses, base, nil
	case "anthropic", "anthropic-messages":
		return ai.APIAnthropicMessages, base, nil
	case "gemini", "google-generative-ai":
		return ai.API("google-generative-ai"), base, nil
	case "vertex", "google-vertex":
		return ai.APIGoogleVertex, base, nil
	case "azure", "azure-openai-responses":
		return ai.APIAzureOpenAIResponses, strings.TrimSpace(rec.BaseURL), nil
	default:
		return "", "", fmt.Errorf("unsupported API protocol %q", rec.API)
	}
}

func providerHeaders(subType string) map[string]string {
	headers := map[string]string{}
	switch subType {
	case "copilot":
		headers["Editor-Version"] = "vscode/1.99.0"
		headers["Editor-Plugin-Version"] = "copilot/1.300.0"
		headers["Copilot-Integration-Id"] = "vscode-chat"
	case "chatgpt":
		headers["OpenAI-Beta"] = "responses=experimental"
		headers["originator"] = "codex_cli_rs"
	}
	return headers
}

func endpointStreamForRecord(subType string) ai.StreamFunc {
	return func(ctx context.Context, m ai.Model, tc ai.TranscriptContext, opts ai.StreamOptions) *ai.AssistantEventStream {
		opts.Context = ctx
		switch subType {
		case "chatgpt":
			tc.Messages = ensureLeadingSystem(tc.Messages, "You are Brus, a helpful coding agent.")
		case "claude":
			tc.Messages = ensureClaudeSystem(tc.Messages)
		}
		return ai.Stream(m, tc, opts)
	}
}

// BuildProvider constructs a native ModelEndpoint from a provider record.
func BuildProvider(rec providerRecord, model string) (ModelEndpoint, error) {
	api, baseURL, err := nativeAPIForRecord(rec)
	if err != nil {
		return ModelEndpoint{}, err
	}
	secret := rec.Secret
	headers := providerHeaders(rec.SubType)
	if rec.Kind == "subscription" {
		var cred subscriptionCredentials
		if json.Unmarshal([]byte(rec.Secret), &cred) == nil && cred.AccessToken != "" {
			secret = cred.AccessToken
		}
		switch rec.SubType {
		case "claude":
			if secret != "" && !strings.HasPrefix(secret, "oauth:") {
				secret = "oauth:" + secret
			}
		case "chatgpt", "copilot":
			// These backends use bearer tokens directly.
		}
	}
	var noEffort bool
	if rec.API == "anthropic" || rec.API == "anthropic-messages" || (rec.Kind == "subscription" && rec.SubType == "claude") {
		noEffort = true
	}
	opts := ai.StreamOptions{APIKey: secret, BaseURL: baseURL, Headers: headers}
	if noEffort {
		opts.ThinkingLevel = ai.ThinkingOff
	}
	maxTokens := 16384
	if rec.Kind == "subscription" && rec.SubType == "chatgpt" {
		maxTokens = 0
	}
	return ModelEndpoint{
		Model: ai.Model{
			ID: model, Name: model, API: api, Provider: rec.ID, BaseURL: baseURL,
			Input: []string{"text", "image"}, ContextWindow: 128000, MaxTokens: maxTokens, Reasoning: !noEffort,
		},
		Options: opts,
		Stream:  endpointStreamForRecord(rec.SubType),
	}, nil
}

func (r *Runtime) storedEndpointForRecord(rec providerRecord, upstreamModel string) (ModelEndpoint, error) {
	ep, err := BuildProvider(rec, upstreamModel)
	if err != nil {
		return ModelEndpoint{}, err
	}
	ep.Options.APIKey = ""
	providerID := rec.ID
	ep.Resolve = func(ctx context.Context, opts ai.StreamOptions) (ai.StreamOptions, error) {
		opts.Headers = ai.MergeHeaders(nil, opts.Headers)
		fresh, err := r.providers.resolve(ctx, providerID)
		if err != nil {
			return opts, err
		}
		headers := ai.MergeHeaders(providerHeaders(fresh.SubType), opts.Headers)
		baseURL := fresh.BaseURL
		if _, b, e := nativeAPIForRecord(fresh); e == nil {
			baseURL = b
		}
		secret := fresh.Secret
		if fresh.Kind == "subscription" {
			var cred subscriptionCredentials
			_ = json.Unmarshal([]byte(fresh.Secret), &cred)
			cred, err = r.ensureSubscriptionToken(ctx, fresh, cred)
			if err != nil {
				return opts, err
			}
			switch fresh.SubType {
			case "chatgpt":
				secret = cred.AccessToken
				if cred.AccountID != "" {
					headers["chatgpt-account-id"] = cred.AccountID
				}
			case "claude":
				secret = "oauth:" + cred.AccessToken
				baseURL = "https://api.anthropic.com/v1"
			case "copilot":
				secret = cred.AccessToken
				if cred.GitHubToken != "" {
					claims := decodeJWTClaims(secret)
					exp, _ := claims["exp"].(float64)
					if exp == 0 || time.Now().Unix() > int64(exp)-120 {
						if tok, _, _, exErr := exchangeCopilotToken(ctx, cred.GitHubToken); exErr == nil {
							secret = tok
						}
					}
				}
				baseURL = "https://api.githubcopilot.com"
			default:
				if cred.AccessToken != "" {
					secret = cred.AccessToken
				}
			}
		}
		opts.APIKey = secret
		opts.BaseURL = baseURL
		opts.Headers = headers
		return opts, nil
	}
	return ep, nil
}

func (r *Runtime) hasModelLocked(name string) bool {
	return r.hasModel(name)
}

func (r *Runtime) hasModel(name string) bool {
	r.modelMu.RLock()
	defer r.modelMu.RUnlock()
	_, ok := r.models[name]
	return ok
}

func (r *Runtime) modelEndpoint(name string) (ModelEndpoint, bool) {
	r.modelMu.RLock()
	defer r.modelMu.RUnlock()
	ep, ok := r.models[name]
	return ep, ok
}

func defaultEndpointStream(ctx context.Context, m ai.Model, tc ai.TranscriptContext, opts ai.StreamOptions) *ai.AssistantEventStream {
	opts.Context = ctx
	return ai.Stream(m, tc, opts)
}

func modelStreamOptions(ctx context.Context, ep ModelEndpoint) (ai.StreamOptions, error) {
	opts := ep.Options
	opts.Headers = ai.MergeHeaders(nil, ep.Options.Headers)
	opts.Context = ctx
	if ep.Resolve != nil {
		var err error
		opts, err = ep.Resolve(ctx, opts)
		if err != nil {
			return opts, err
		}
	}
	opts.Context = ctx
	if opts.Headers != nil {
		opts.Headers = ai.MergeHeaders(nil, opts.Headers)
	}
	return opts, nil
}

func modelEndpointMessage(ctx context.Context, ep ModelEndpoint, tc ai.TranscriptContext) (ai.AssistantMessage, error) {
	opts, err := modelStreamOptions(ctx, ep)
	if err != nil {
		return ai.AssistantMessage{}, err
	}
	fn := ep.Stream
	if fn == nil {
		fn = defaultEndpointStream
	}
	stream := fn(ctx, ep.Model, tc, opts)
	if stream == nil {
		return ai.AssistantMessage{}, errors.New("model endpoint returned nil stream")
	}
	for range stream.Events(ctx) {
	}
	msg, err := stream.Result(ctx)
	if err != nil {
		return msg, err
	}
	if msg.StopReason == ai.StopError {
		if msg.ErrorMessage != "" {
			return msg, errors.New(msg.ErrorMessage)
		}
		return msg, errors.New("model stream error")
	}
	if msg.StopReason == ai.StopAborted {
		return msg, context.Canceled
	}
	return msg, nil
}

func (r *Runtime) rebuildProviders() {
	r.modelMu.Lock()
	defer r.modelMu.Unlock()
	r.providers.mu.Lock()
	defer r.providers.mu.Unlock()
	for k := range r.storedModels {
		delete(r.models, k)
		delete(r.modelProviders, k)
		delete(r.noEffortModels, k)
	}
	r.storedModels = map[string]bool{}
	multiple := len(r.providers.records) > 1
	for _, rec := range r.providers.records {
		models := rec.Models
		if len(models) == 0 {
			continue
		}
		for _, m := range models {
			noEffort := rec.API == "anthropic" || rec.API == "anthropic-messages" || (rec.Kind == "subscription" && rec.SubType == "claude")
			ep, err := r.storedEndpointForRecord(rec, m)
			if err != nil {
				continue
			}
			alias := m
			if multiple || r.storedModels[m] {
				alias = rec.ID + "/" + m
			}
			if _, exists := r.models[alias]; exists && !r.storedModels[alias] {
				alias = rec.ID + "/" + m
			}
			if _, exists := r.models[alias]; exists {
				alias = rec.ID + "/" + m
			}
			r.models[alias] = ep
			r.modelProviders[alias] = rec.Name
			if noEffort {
				r.noEffortModels[alias] = true
			}
			r.storedModels[alias] = true
		}
	}
}

func (r *Runtime) initProviders(path string, secrets SecretStore) error {
	if secrets == nil {
		if path == "" {
			secrets = NewMemorySecretStore()
		} else {
			config, err := os.UserConfigDir()
			if err != nil {
				return err
			}
			abs, err := filepath.Abs(path)
			if err != nil {
				return err
			}
			secrets = &localSecrets{dir: abs + ".secrets", keyDir: filepath.Join(config, "brus", "keys"), rootsFn: r.workspaceRootsSnapshot}
		}
	}
	p := newProviderStore()
	p.secrets = secrets
	p.setPath(path)
	p.mu.Lock()
	err := p.loadLocked()
	p.mu.Unlock()
	if err != nil {
		return err
	}
	r.providers = p
	r.rebuildProviders()
	return nil
}

// Providers lists non-secret provider metadata for the desktop UI.
func (r *Runtime) Providers(context.Context) ([]ProviderSpec, error) {
	r.providers.mu.Lock()
	defer r.providers.mu.Unlock()
	out := make([]ProviderSpec, len(r.providers.records))
	for i, rec := range r.providers.records {
		out[i] = rec.ProviderSpec
		if len(out[i].AvailableModels) == 0 {
			out[i].AvailableModels = out[i].Models
		}
	}
	return out, nil
}

// AddProvider validates input, probes or normalizes its models, stores the key
// in SecretStore, persists non-secret metadata with 0600 permissions, and
// makes its models immediately available.
func (r *Runtime) AddProvider(ctx context.Context, in ProviderInput) ([]ProviderSpec, error) {
	kind := in.Kind
	if kind == "" {
		kind = "api"
	}
	if kind != "api" && kind != "subscription" {
		return nil, errors.New("unsupported provider type")
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, errors.New("enter a provider name")
	}
	api := in.API
	if api == "" {
		api = "chat"
	}
	switch api {
	case "chat", "responses", "anthropic", "gemini", "azure", "vertex", "codex",
		"openai", "openai-completions", "openai-responses", "openai-codex-responses",
		"anthropic-messages", "google-generative-ai", "azure-openai-responses", "google-vertex":
	default:
		return nil, errors.New("unsupported API protocol")
	}
	base := strings.TrimSpace(in.BaseURL)
	if base == "" {
		return nil, errors.New("enter a base URL")
	}
	if err := validateProviderURL(base); err != nil {
		return nil, err
	}
	key := strings.TrimSpace(in.Key)
	if key == "" && !strings.Contains(base, "127.0.0.1:11434") && !strings.Contains(base, "localhost:11434") {
		return nil, errors.New("enter an API key")
	}
	manualModels := len(cleanModelList(in.Models)) > 0
	models := cleanModelList(in.Models)
	if len(models) == 0 {
		var err error
		models, err = FetchProviderModels(ctx, base, key)
		if err != nil {
			return nil, err
		}
	}
	// Verify the endpoint/model actually answers before saving when a key is given.
	rec := providerRecord{
		ProviderSpec: ProviderSpec{
			ID: newProviderID(name, base), Name: name, Kind: kind, API: api, BaseURL: base,
			Models: models, AvailableModels: models, QuotaPct: -1,
		},
		Secret: key,
	}
	if key != "" {
		rec.KeyPrefix, rec.KeySuffix = shortKeyHint(key)
		rec.Detail = "API key " + rec.KeyPrefix + "…" + rec.KeySuffix
	} else {
		rec.Detail = "API key · Local (no key required)"
	}
	rec.Models = models[:min(len(models), 200)]
	if key != "" && !manualModels {
		probeEP, perr := BuildProvider(rec, rec.Models[0])
		if perr != nil {
			return nil, perr
		}
		probeOpts := probeEP.Options
		probeOpts.Context = ctx
		probeOpts.MaxTokens = 16
		probeOpts.ThinkingLevel = ai.ThinkingOff
		probeTC := ai.NormalizeContext(ai.Context{Messages: []ai.ChatMessage{userTextMessage("Reply with ok")}})
		if _, perr = ai.Complete(probeEP.Model, probeTC, probeOpts); perr != nil {
			return nil, errors.New("model connectivity check failed: " + perr.Error())
		}
	}
	if key != "" {
		rec.SecretID = r.providers.secretKey(rec.ID)
		if err := r.providers.storeSecret(rec.ID, []byte(key)); err != nil {
			return nil, err
		}
	}

	r.providers.mu.Lock()
	r.providers.records = append(r.providers.records, rec)
	err := r.providers.saveLocked()
	if err != nil {
		r.providers.records = r.providers.records[:len(r.providers.records)-1]
		if rec.SecretID != "" {
			_ = r.providers.secrets.Delete(rec.SecretID)
		}
	}
	r.providers.mu.Unlock()
	if err != nil {
		return nil, err
	}
	r.rebuildProviders()
	return r.Providers(ctx)
}

// RemoveProvider removes a configured provider and its registered models.
func (r *Runtime) RemoveProvider(ctx context.Context, id string) ([]ProviderSpec, error) {
	r.providers.mu.Lock()
	found := false
	var kept []providerRecord
	for _, rec := range r.providers.records {
		if rec.ID == id {
			found = true
			continue
		}
		kept = append(kept, rec)
	}
	var removedID string
	if found {
		prev := r.providers.records
		r.providers.records = kept
		if err := r.providers.saveLocked(); err != nil {
			r.providers.records = prev
			found = false
		} else {
			for _, old := range prev {
				if old.ID == id {
					removedID = old.SecretID
				}
			}
		}
	}
	r.providers.mu.Unlock()
	r.rebuildProviders()
	if removedID != "" {
		if err := r.providers.secrets.Delete(removedID); err != nil && !isSecretMissing(err) {
			return nil, errors.New("provider removed, but local credential cleanup failed")
		}
	}
	if !found {
		return nil, errors.New("provider not found")
	}
	return r.Providers(ctx)
}

// SetProviderModels replaces the enabled model subset of a configured provider
// and immediately rebuilds the runtime model registry. Models not in
// AvailableModels (e.g. manually typed) are also accepted and appended.
func (r *Runtime) SetProviderModels(ctx context.Context, id string, models []string) ([]ProviderSpec, error) {
	cleaned := cleanModelList(models)
	r.providers.mu.Lock()
	found := false
	for i := range r.providers.records {
		if r.providers.records[i].ID != id {
			continue
		}
		found = true
		prev := r.providers.records[i]
		avail := append([]string(nil), prev.AvailableModels...)
		if len(avail) == 0 {
			avail = append(avail, prev.Models...)
		}
		for _, m := range cleaned {
			if !containsStringCI(avail, m) {
				avail = append(avail, m)
			}
		}
		r.providers.records[i].Models = cleaned
		r.providers.records[i].AvailableModels = avail
		if err := r.providers.saveLocked(); err != nil {
			r.providers.records[i] = prev
			r.providers.mu.Unlock()
			return nil, err
		}
		break
	}
	r.providers.mu.Unlock()
	if !found {
		return nil, errors.New("provider not found")
	}
	r.rebuildProviders()
	return r.Providers(ctx)
}

func containsStringCI(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}

// FetchProviderModels implements client.ProvidersClient on Runtime.
func (r *Runtime) FetchProviderModels(ctx context.Context, baseURL, key string) ([]string, error) {
	return FetchProviderModels(ctx, baseURL, key)
}

// SubscriptionCatalog implements client.ProvidersClient on Runtime.
func (r *Runtime) SubscriptionCatalog(ctx context.Context) ([]SubscriptionCatalogItem, error) {
	return SubscriptionCatalog(ctx)
}

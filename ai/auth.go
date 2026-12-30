package ai

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type AuthType string

const (
	AuthTypeAPIKey AuthType = "api_key"
	AuthTypeOAuth  AuthType = "oauth"
)

const (
	AnthropicAuthTokenEnv  = "ANTHROPIC_AUTH_TOKEN"
	AnthropicOAuthTokenEnv = "ANTHROPIC_OAUTH_TOKEN"
	AnthropicAPIKeyEnv     = "ANTHROPIC_API_KEY"
)

type Credential struct {
	Type    AuthType          `json:"type"`
	Key     string            `json:"key,omitempty"`
	Access  string            `json:"access,omitempty"`
	Refresh string            `json:"refresh,omitempty"`
	Expires int64             `json:"expires,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
	Extra   map[string]any    `json:"extra,omitempty"`
}

func (c *Credential) Clone() *Credential {
	if c == nil {
		return nil
	}
	cp := *c
	cp.Env = mergeStringMaps(nil, c.Env)
	if c.Extra != nil {
		cp.Extra = cloneJSONMap(c.Extra)
	}
	return &cp
}

type CredentialInfo struct {
	ProviderID string   `json:"providerId"`
	Type       AuthType `json:"type"`
}

type CredentialStore interface {
	Read(ctx context.Context, providerID string) (*Credential, error)
	List(ctx context.Context) ([]CredentialInfo, error)
	Modify(ctx context.Context, providerID string, fn func(current *Credential) (*Credential, error)) (*Credential, error)
	Delete(ctx context.Context, providerID string) error
}

type InMemoryCredentialStore struct {
	mu      sync.Mutex
	entries map[string]*Credential
	locks   map[string]*sync.Mutex
}

func NewInMemoryCredentialStore() *InMemoryCredentialStore {
	return &InMemoryCredentialStore{
		entries: make(map[string]*Credential),
		locks:   make(map[string]*sync.Mutex),
	}
}

func (s *InMemoryCredentialStore) providerLock(id string) *sync.Mutex {
	s.mu.Lock()
	defer s.mu.Unlock()
	if l, ok := s.locks[id]; ok {
		return l
	}
	l := &sync.Mutex{}
	s.locks[id] = l
	return l
}

func (s *InMemoryCredentialStore) Read(ctx context.Context, providerID string) (*Credential, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	l := s.providerLock(providerID)
	l.Lock()
	defer l.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.entries[providerID].Clone(), nil
}

func (s *InMemoryCredentialStore) List(ctx context.Context) ([]CredentialInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]CredentialInfo, 0, len(s.entries))
	for id, cred := range s.entries {
		out = append(out, CredentialInfo{ProviderID: id, Type: cred.Type})
	}
	return out, nil
}

func (s *InMemoryCredentialStore) Modify(ctx context.Context, providerID string, fn func(current *Credential) (*Credential, error)) (*Credential, error) {
	l := s.providerLock(providerID)
	l.Lock()
	defer l.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	cur := s.entries[providerID].Clone()
	s.mu.Unlock()
	next, err := fn(cur)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if next != nil {
		if next.Type == "" {
			cp := next.Clone()
			cp.Type = AuthTypeAPIKey
			next = cp
		}
		s.entries[providerID] = next.Clone()
	}
	return s.entries[providerID].Clone(), nil
}

func (s *InMemoryCredentialStore) Delete(ctx context.Context, providerID string) error {
	l := s.providerLock(providerID)
	l.Lock()
	defer l.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.entries, providerID)
	return ctx.Err()
}

type AuthContext struct {
	Env        func(name string) string
	FileExists func(path string) bool
}

func DefaultAuthContext() AuthContext {
	return AuthContext{
		Env: os.Getenv,
		FileExists: func(path string) bool {
			if strings.HasPrefix(path, "~/") {
				if home, err := os.UserHomeDir(); err == nil {
					path = filepath.Join(home, path[2:])
				}
			}
			_, err := os.Stat(path)
			return err == nil
		},
	}
}

func (a AuthContext) LookupEnv(name string) string {
	if a.Env != nil {
		return a.Env(name)
	}
	return os.Getenv(name)
}

func (a AuthContext) HasFile(path string) bool {
	if a.FileExists != nil {
		return a.FileExists(path)
	}
	return DefaultAuthContext().FileExists(path)
}

type ModelAuth struct {
	APIKey  string            `json:"apiKey,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
	BaseURL string            `json:"baseUrl,omitempty"`
}

type AuthResult struct {
	Auth   ModelAuth         `json:"auth"`
	Env    map[string]string `json:"env,omitempty"`
	Source string            `json:"source,omitempty"`
}

type AuthCheck struct {
	Source string   `json:"source,omitempty"`
	Type   AuthType `json:"type"`
}

type AuthPrompt struct {
	Type        string             `json:"type"`
	Message     string             `json:"message"`
	Placeholder string             `json:"placeholder,omitempty"`
	Options     []AuthSelectOption `json:"options,omitempty"`
}

type AuthSelectOption struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

type AuthEvent struct {
	Type                    string `json:"type"`
	Message                 string `json:"message,omitempty"`
	URL                     string `json:"url,omitempty"`
	UserCode                string `json:"userCode,omitempty"`
	VerificationURI         string `json:"verificationUri,omitempty"`
	VerificationURIComplete string `json:"verificationUriComplete,omitempty"`
	Instructions            string `json:"instructions,omitempty"`
}

type AuthInteraction struct {
	Prompt func(ctx context.Context, prompt AuthPrompt) (string, error)
	Notify func(event AuthEvent)
}

type LoginOptions struct {
	GetDeviceID func() string
	AgentName   string
}

type APIKeyAuth struct {
	Name    string
	Login   func(ctx context.Context, interaction AuthInteraction) (*Credential, error)
	Check   func(ctx context.Context, authCtx AuthContext, credential *Credential) (*AuthCheck, error)
	Resolve func(ctx context.Context, authCtx AuthContext, credential *Credential) (*AuthResult, error)
}

func (a APIKeyAuth) configured() bool {
	return a.Resolve != nil || a.Login != nil || a.Name != ""
}

type OAuthAuth struct {
	Name           string
	IsSubscription bool
	LoginLabel     string
	Login          func(ctx context.Context, interaction AuthInteraction, options *LoginOptions) (*Credential, error)
	Refresh        func(ctx context.Context, credential *Credential) (*Credential, error)
	ToAuth         func(ctx context.Context, credential *Credential) (ModelAuth, error)
}

func (o OAuthAuth) configured() bool {
	return o.Refresh != nil || o.ToAuth != nil || o.Login != nil || o.Name != ""
}

type ProviderAuth struct {
	APIKey APIKeyAuth
	OAuth  OAuthAuth
}

func (p ProviderAuth) HasAPIKey() bool { return p.APIKey.configured() }
func (p ProviderAuth) HasOAuth() bool  { return p.OAuth.configured() }

type AuthResolutionOverrides struct {
	APIKey             string
	HasAPIKey          bool
	Env                map[string]string
	MinOAuthValidity   time.Duration
	MinOAuthValidityMS int64
}

func (o *AuthResolutionOverrides) explicitKey() bool {
	return o != nil && (o.HasAPIKey || o.APIKey != "")
}

func EnvAPIKeyAuth(name string, envVars ...string) APIKeyAuth {
	find := func(authCtx AuthContext) (string, string) {
		for _, ev := range envVars {
			if v := authCtx.LookupEnv(ev); v != "" {
				return v, ev
			}
		}
		return "", ""
	}
	return APIKeyAuth{
		Name: name,
		Check: func(ctx context.Context, authCtx AuthContext, cred *Credential) (*AuthCheck, error) {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if cred != nil && cred.Key != "" {
				return &AuthCheck{Type: AuthTypeAPIKey, Source: "stored credential"}, nil
			}
			if key, src := find(authCtx); key != "" {
				return &AuthCheck{Type: AuthTypeAPIKey, Source: src}, nil
			}
			return nil, nil
		},
		Login: func(ctx context.Context, interaction AuthInteraction) (*Credential, error) {
			if interaction.Prompt == nil {
				return nil, errors.New("API key prompt is not available")
			}
			key, err := interaction.Prompt(ctx, AuthPrompt{Type: "secret", Message: "Enter " + name})
			if err != nil {
				return nil, err
			}
			return &Credential{Type: AuthTypeAPIKey, Key: key}, nil
		},
		Resolve: func(ctx context.Context, authCtx AuthContext, cred *Credential) (*AuthResult, error) {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if cred != nil && cred.Key != "" {
				return &AuthResult{Auth: ModelAuth{APIKey: cred.Key}, Env: mergeStringMaps(nil, cred.Env), Source: "stored credential"}, nil
			}
			if key, src := find(authCtx); key != "" {
				return &AuthResult{Auth: ModelAuth{APIKey: key}, Source: src}, nil
			}
			return nil, nil
		},
	}
}

func overlayAuthContext(base AuthContext, env map[string]string) AuthContext {
	if len(env) == 0 {
		return base
	}
	out := base
	baseEnv := base.Env
	out.Env = func(name string) string {
		if v := env[name]; v != "" {
			return v
		}
		if baseEnv != nil {
			return baseEnv(name)
		}
		return os.Getenv(name)
	}
	return out
}

func readStoredCredential(ctx context.Context, store CredentialStore, providerID string) (*Credential, error) {
	if store == nil {
		return nil, nil
	}
	cred, err := store.Read(ctx, providerID)
	if err != nil {
		return nil, NewModelsError(ErrCodeAuth, "Credential store read failed for "+providerID, err)
	}
	return cred, nil
}

func ResolveProviderAuth(ctx context.Context, providerID string, auth ProviderAuth, store CredentialStore, authCtx *AuthContext, overrides *AuthResolutionOverrides) (*AuthResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	baseCtx := DefaultAuthContext()
	if authCtx != nil {
		baseCtx = *authCtx
	}
	var envOverride map[string]string
	if overrides != nil {
		envOverride = overrides.Env
	}
	reqCtx := overlayAuthContext(baseCtx, envOverride)
	if overrides.explicitKey() && auth.HasAPIKey() {
		return resolveAPIKeyAuth(ctx, reqCtx, auth.APIKey, providerID, &Credential{Type: AuthTypeAPIKey, Key: overrides.APIKey, Env: envOverride})
	}
	stored, err := readStoredCredential(ctx, store, providerID)
	if err != nil {
		return nil, err
	}
	if stored != nil {
		switch stored.Type {
		case AuthTypeOAuth:
			if !auth.HasOAuth() {
				return nil, nil
			}
			return resolveStoredOAuth(ctx, store, providerID, auth.OAuth, stored, overrides)
		case AuthTypeAPIKey:
			if !auth.HasAPIKey() {
				return nil, nil
			}
			cred := stored.Clone()
			cred.Env = mergeStringMaps(cred.Env, envOverride)
			return resolveAPIKeyAuth(ctx, reqCtx, auth.APIKey, providerID, cred)
		default:
			return nil, nil
		}
	}
	if auth.HasAPIKey() {
		return resolveAPIKeyAuth(ctx, reqCtx, auth.APIKey, providerID, nil)
	}
	return nil, nil
}

func resolveAPIKeyAuth(ctx context.Context, authCtx AuthContext, apiKey APIKeyAuth, providerID string, cred *Credential) (*AuthResult, error) {
	if apiKey.Resolve == nil {
		if cred != nil && cred.Key != "" {
			return &AuthResult{Auth: ModelAuth{APIKey: cred.Key}, Env: cred.Env, Source: "stored credential"}, nil
		}
		return nil, nil
	}
	res, err := apiKey.Resolve(ctx, authCtx, cred)
	if err != nil {
		return nil, NewModelsError(ErrCodeAuth, "API key auth failed for provider "+providerID, err)
	}
	return res, nil
}

func oauthMinValidity(overrides *AuthResolutionOverrides) (time.Duration, bool) {
	const base = 5 * time.Minute
	if overrides == nil {
		return base, false
	}
	explicit := overrides.MinOAuthValidity != 0 || overrides.MinOAuthValidityMS != 0
	d := overrides.MinOAuthValidity
	if overrides.MinOAuthValidityMS != 0 {
		d = time.Duration(overrides.MinOAuthValidityMS) * time.Millisecond
	}
	if d > base {
		return d, explicit
	}
	return base, explicit
}

func resolveStoredOAuth(ctx context.Context, store CredentialStore, providerID string, oauth OAuthAuth, stored *Credential, overrides *AuthResolutionOverrides) (*AuthResult, error) {
	minValidity, explicitMin := oauthMinValidity(overrides)
	expiresSoon := func(c *Credential) bool {
		return time.Now().Add(minValidity).UnixMilli() >= c.Expires
	}
	cred := stored.Clone()
	if expiresSoon(cred) {
		post, err := refreshOAuthLocked(ctx, store, providerID, oauth, expiresSoon)
		if err != nil {
			return nil, err
		}
		if post == nil {
			return nil, nil
		}
		cred = post
		if explicitMin && expiresSoon(cred) {
			return nil, NewModelsError(ErrCodeOAuth, "OAuth refresh returned a token that expires too soon for "+providerID)
		}
	}
	if oauth.ToAuth == nil {
		return &AuthResult{Auth: ModelAuth{APIKey: cred.Access}, Source: "OAuth"}, nil
	}
	ma, err := oauth.ToAuth(ctx, cred)
	if err != nil {
		return nil, NewModelsError(ErrCodeOAuth, "OAuth auth derivation failed for "+providerID, err)
	}
	return &AuthResult{Auth: ma, Source: "OAuth"}, nil
}

func refreshOAuthLocked(ctx context.Context, store CredentialStore, providerID string, oauth OAuthAuth, needsRefresh func(*Credential) bool) (*Credential, error) {
	if store == nil {
		return nil, NewModelsError(ErrCodeAuth, "Credential store is not configured")
	}
	post, err := store.Modify(ctx, providerID, func(current *Credential) (*Credential, error) {
		if current == nil || current.Type != AuthTypeOAuth {
			return nil, nil
		}
		if !needsRefresh(current) {
			return nil, nil
		}
		if oauth.Refresh == nil {
			return nil, NewModelsError(ErrCodeOAuth, "OAuth refresh failed for "+providerID, errors.New("refresh handler is not configured"))
		}
		refreshCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		defer cancel()
		next, rerr := oauth.Refresh(refreshCtx, current.Clone())
		if rerr != nil {
			return nil, NewModelsError(ErrCodeOAuth, "OAuth refresh failed for "+providerID, rerr)
		}
		if next == nil {
			return nil, NewModelsError(ErrCodeOAuth, "OAuth refresh failed for "+providerID, errors.New("refresh returned no credential"))
		}
		out := next.Clone()
		out.Type = AuthTypeOAuth
		return out, nil
	})
	if err != nil {
		var me *ModelsError
		if errors.As(err, &me) {
			return nil, me
		}
		return nil, NewModelsError(ErrCodeAuth, "Credential store modify failed for "+providerID, err)
	}
	if post == nil || post.Type != AuthTypeOAuth {
		return nil, nil
	}
	return post, nil
}

func RefreshStoredOAuthCredential(ctx context.Context, store CredentialStore, providerID string, oauth OAuthAuth, needsRefresh func(*Credential) bool) (*Credential, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return refreshOAuthLocked(ctx, store, providerID, oauth, needsRefresh)
}

var providerEnvKeys = map[string][]string{
	"ant-ling":                      {"ANT_LING_API_KEY"},
	"qwen-token-plan":               {"QWEN_TOKEN_PLAN_TEAM_API_KEY", "QWEN_TOKEN_PLAN_API_KEY"},
	"qwen-token-plan-cn":            {"QWEN_TOKEN_PLAN_TEAM_CN_API_KEY", "QWEN_TOKEN_PLAN_CN_API_KEY"},
	"qwen-token-plan-individual":    {"QWEN_TOKEN_PLAN_INDIVIDUAL_API_KEY", "QWEN_TOKEN_PLAN_API_KEY"},
	"qwen-token-plan-individual-cn": {"QWEN_TOKEN_PLAN_INDIVIDUAL_CN_API_KEY", "QWEN_TOKEN_PLAN_CN_API_KEY"},
	"openai":                        {"OPENAI_API_KEY"},
	"azure":                         {"AZURE_OPENAI_API_KEY"},
	"nvidia":                        {"NVIDIA_API_KEY"},
	"deepseek":                      {"DEEPSEEK_API_KEY"},
	"google":                        {"GEMINI_API_KEY"},
	"google-vertex":                 {"GOOGLE_CLOUD_API_KEY"},
	"groq":                          {"GROQ_API_KEY"},
	"cerebras":                      {"CEREBRAS_API_KEY"},
	"xai":                           {"XAI_API_KEY"},
	"typesafe":                      {"TYPESAFE_API_KEY"},
	"radius":                        {"RADIUS_API_KEY"},
	"openrouter":                    {"OPENROUTER_API_KEY"},
	"vercel-ai-gateway":             {"AI_GATEWAY_API_KEY"},
	"zai":                           {"ZAI_API_KEY"},
	"zai-coding-cn":                 {"ZAI_CODING_CN_API_KEY"},
	"mistral":                       {"MISTRAL_API_KEY"},
	"minimax":                       {"MINIMAX_API_KEY"},
	"minimax-cn":                    {"MINIMAX_CN_API_KEY"},
	"moonshotai":                    {"MOONSHOT_API_KEY"},
	"moonshotai-cn":                 {"MOONSHOT_API_KEY"},
	"huggingface":                   {"HF_TOKEN"},
	"fireworks":                     {"FIREWORKS_API_KEY"},
	"together":                      {"TOGETHER_API_KEY"},
	"baseten":                       {"BASETEN_API_KEY"},
	"opencode":                      {"OPENCODE_API_KEY"},
	"opencode-go":                   {"OPENCODE_API_KEY"},
	"kimi-coding":                   {"KIMI_API_KEY"},
	"meta":                          {"META_API_KEY"},
	"cloudflare-workers-ai":         {"CLOUDFLARE_API_KEY"},
	"cloudflare-ai-gateway":         {"CLOUDFLARE_API_KEY"},
	"xiaomi":                        {"XIAOMI_API_KEY"},
	"xiaomi-token-plan-cn":          {"XIAOMI_TOKEN_PLAN_API_KEY"},
	"xiaomi-token-plan-ams":         {"XIAOMI_TOKEN_PLAN_API_KEY"},
	"xiaomi-token-plan-sgp":         {"XIAOMI_TOKEN_PLAN_API_KEY"},
	"github-copilot":                {"COPILOT_GITHUB_TOKEN"},
	"anthropic":                     {AnthropicAuthTokenEnv, AnthropicOAuthTokenEnv, AnthropicAPIKeyEnv},
}

func lookupProviderEnv(env []map[string]string, name string) string {
	if len(env) > 0 && env[0] != nil {
		if v := env[0][name]; v != "" {
			return v
		}
		return ""
	}
	return os.Getenv(name)
}

func FindEnvKeys(provider string, env ...map[string]string) []string {
	vars := providerEnvKeys[provider]
	if len(vars) == 0 {
		return nil
	}
	var found []string
	for _, v := range vars {
		if lookupProviderEnv(env, v) != "" {
			found = append(found, v)
		}
	}
	if len(found) == 0 {
		return nil
	}
	return found
}

func GetEnvAPIKey(provider string, env ...map[string]string) string {
	if keys := FindEnvKeys(provider, env...); len(keys) > 0 {
		key := keys[0]
		if provider == "anthropic" {
			for _, k := range keys {
				if k != AnthropicAuthTokenEnv {
					key = k
					break
				}
			}
			if key == AnthropicAuthTokenEnv {
				key = ""
			}
		}
		if key != "" {
			return lookupProviderEnv(env, key)
		}
	}
	get := func(name string) string { return lookupProviderEnv(env, name) }
	if provider == "google-vertex" {
		hasCred := get("GOOGLE_APPLICATION_CREDENTIALS") != "" || DefaultAuthContext().HasFile("~/.config/gcloud/application_default_credentials.json")
		if len(env) > 0 && env[0] != nil {
			hasCred = get("GOOGLE_APPLICATION_CREDENTIALS") != "" || (env[0]["__ADC_FILE_EXISTS"] == "1")
		}
		hasProject := get("GOOGLE_CLOUD_PROJECT") != "" || get("GCLOUD_PROJECT") != ""
		if hasCred && hasProject && get("GOOGLE_CLOUD_LOCATION") != "" {
			return "<authenticated>"
		}
	}
	if provider == "amazon-bedrock" {
		hasIAM := get("AWS_ACCESS_KEY_ID") != "" && get("AWS_SECRET_ACCESS_KEY") != ""
		if get("AWS_PROFILE") != "" || hasIAM || get("AWS_BEARER_TOKEN_BEDROCK") != "" ||
			get("AWS_CONTAINER_CREDENTIALS_RELATIVE_URI") != "" || get("AWS_CONTAINER_CREDENTIALS_FULL_URI") != "" ||
			get("AWS_WEB_IDENTITY_TOKEN_FILE") != "" {
			return "<authenticated>"
		}
	}
	return ""
}

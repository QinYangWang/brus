package ai

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	AnthropicOAuthClientID     = "9d1c250a-e61b-44d9-88ed-5944d1962f5e"
	AnthropicOAuthAuthorizeURL = "https://claude.ai/oauth/authorize"
	AnthropicOAuthTokenURL     = "https://platform.claude.com/v1/oauth/token"
	AnthropicOAuthScope        = "org:create_api_key user:profile user:inference user:sessions:claude_code user:mcp_servers user:file_upload"
	AnthropicOAuthRedirectURI  = "http://localhost:53692/callback"

	OpenAICodexOAuthClientID     = "app_EMoamEEZ73f0CkXaXp7hrann"
	OpenAICodexOAuthAuthorizeURL = "https://auth.openai.com/oauth/authorize"
	OpenAICodexOAuthTokenURL     = "https://auth.openai.com/oauth/token"
	OpenAICodexOAuthScope        = "openid profile email offline_access"
	OpenAICodexOAuthRedirectURI  = "http://localhost:1455/auth/callback"
)

type OAuthClientConfig struct {
	ClientID               string
	AuthorizeURL           string
	TokenURL               string
	RedirectURI            string
	Scope                  string
	ExtraAuthParams        map[string]string
	HTTPClient             *http.Client
	TokenExpirySkew        time.Duration
	Timeout                time.Duration
	FormEncoded            bool
	RequireRefresh         bool
	RequireExpiresIn       bool
	IncludeStateInExchange bool
}

func AnthropicOAuthClientConfig() OAuthClientConfig {
	return OAuthClientConfig{
		ClientID:               AnthropicOAuthClientID,
		AuthorizeURL:           AnthropicOAuthAuthorizeURL,
		TokenURL:               AnthropicOAuthTokenURL,
		RedirectURI:            AnthropicOAuthRedirectURI,
		Scope:                  AnthropicOAuthScope,
		ExtraAuthParams:        map[string]string{"code": "true"},
		TokenExpirySkew:        5 * time.Minute,
		Timeout:                30 * time.Second,
		RequireRefresh:         true,
		RequireExpiresIn:       true,
		IncludeStateInExchange: true,
	}
}

func OpenAICodexOAuthClientConfig() OAuthClientConfig {
	return OAuthClientConfig{
		ClientID:         OpenAICodexOAuthClientID,
		AuthorizeURL:     OpenAICodexOAuthAuthorizeURL,
		TokenURL:         OpenAICodexOAuthTokenURL,
		RedirectURI:      OpenAICodexOAuthRedirectURI,
		Scope:            OpenAICodexOAuthScope,
		TokenExpirySkew:  0,
		Timeout:          30 * time.Second,
		RequireRefresh:   true,
		RequireExpiresIn: true,
	}
}

func GeneratePKCE() (verifier string, challenge string, err error) {
	b := make([]byte, 32)
	if _, err = rand.Read(b); err != nil {
		return "", "", err
	}
	verifier = base64.RawURLEncoding.EncodeToString(b)
	return verifier, PKCEChallenge(verifier), nil
}

func PKCEChallenge(verifier string) string {
	return sha256Base64URL(verifier)
}

func (c OAuthClientConfig) client() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return defaultHTTPClient()
}

func (c OAuthClientConfig) timeoutCtx(ctx context.Context) (context.Context, context.CancelFunc) {
	t := c.Timeout
	if t <= 0 {
		t = 30 * time.Second
	}
	return context.WithTimeout(ctx, t)
}

func BuildOAuthAuthorizeURL(cfg OAuthClientConfig, state, challenge string) (string, error) {
	if cfg.AuthorizeURL == "" || cfg.ClientID == "" || cfg.RedirectURI == "" {
		return "", errors.New("OAuth authorize URL, client ID, and redirect URI are required")
	}
	u, err := url.Parse(cfg.AuthorizeURL)
	if err != nil {
		return "", err
	}
	q := u.Query()
	q.Set("response_type", "code")
	q.Set("client_id", cfg.ClientID)
	q.Set("redirect_uri", cfg.RedirectURI)
	if cfg.Scope != "" {
		q.Set("scope", cfg.Scope)
	}
	if state != "" {
		q.Set("state", state)
	}
	if challenge != "" {
		q.Set("code_challenge", challenge)
		q.Set("code_challenge_method", "S256")
	}
	for k, v := range cfg.ExtraAuthParams {
		q.Set(k, v)
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

type oauthTokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int64  `json:"expires_in"`
	TokenType    string `json:"token_type"`
	Scope        string `json:"scope"`
	Error        string `json:"error"`
	ErrorDesc    string `json:"error_description"`
}

func (c OAuthClientConfig) postToken(ctx context.Context, fields map[string]string, requireRefresh, requireExpires bool) (*Credential, error) {
	ctx, cancel := c.timeoutCtx(ctx)
	defer cancel()
	var body io.Reader
	headers := map[string]string{"Accept": "application/json"}
	if c.FormEncoded {
		vals := url.Values{}
		for k, v := range fields {
			vals.Set(k, v)
		}
		body = strings.NewReader(vals.Encode())
		headers["Content-Type"] = "application/x-www-form-urlencoded"
	} else {
		data, err := json.Marshal(fields)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(data)
		headers["Content-Type"] = "application/json"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.TokenURL, body)
	if err != nil {
		return nil, errors.New("OAuth token request could not be constructed")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.client().Do(req)
	if err != nil {
		return nil, fmt.Errorf("OAuth token request failed: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("OAuth token response read failed (status %d)", resp.StatusCode)
	}
	var tr oauthTokenResponse
	_ = json.Unmarshal(raw, &tr)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		detail := tr.Error
		if tr.ErrorDesc != "" {
			detail = strings.TrimSpace(detail + ": " + tr.ErrorDesc)
		}
		if detail != "" {
			return nil, fmt.Errorf("OAuth token endpoint returned HTTP %d (%s)", resp.StatusCode, detail)
		}
		return nil, fmt.Errorf("OAuth token endpoint returned HTTP %d", resp.StatusCode)
	}
	if tr.AccessToken == "" {
		return nil, errors.New("OAuth token response missing access_token")
	}
	if requireRefresh && tr.RefreshToken == "" {
		return nil, errors.New("OAuth token response missing refresh_token")
	}
	if requireExpires && tr.ExpiresIn <= 0 {
		return nil, errors.New("OAuth token response missing valid expires_in")
	}
	now := time.Now()
	expiresAt := now.Add(time.Duration(tr.ExpiresIn) * time.Second)
	if skew := c.TokenExpirySkew; skew > 0 && tr.ExpiresIn > 0 {
		expiresAt = expiresAt.Add(-skew)
	}
	return &Credential{
		Type:    AuthTypeOAuth,
		Access:  tr.AccessToken,
		Refresh: tr.RefreshToken,
		Expires: expiresAt.UnixMilli(),
	}, nil
}

func ExchangeOAuthAuthorizationCode(ctx context.Context, cfg OAuthClientConfig, code, state, verifier, redirectURI string) (*Credential, error) {
	if code == "" {
		return nil, errors.New("OAuth authorization code is required")
	}
	if cfg.TokenURL == "" || cfg.ClientID == "" {
		return nil, errors.New("OAuth token URL and client ID are required")
	}
	if redirectURI == "" {
		redirectURI = cfg.RedirectURI
	}
	fields := map[string]string{
		"grant_type":    "authorization_code",
		"client_id":     cfg.ClientID,
		"code":          code,
		"redirect_uri":  redirectURI,
		"code_verifier": verifier,
	}
	if cfg.IncludeStateInExchange && state != "" {
		fields["state"] = state
	}
	return cfg.postToken(ctx, fields, cfg.RequireRefresh, cfg.RequireExpiresIn)
}

func RefreshOAuthToken(ctx context.Context, cfg OAuthClientConfig, refreshToken string) (*Credential, error) {
	if refreshToken == "" {
		return nil, errors.New("OAuth refresh token is required")
	}
	if cfg.TokenURL == "" || cfg.ClientID == "" {
		return nil, errors.New("OAuth token URL and client ID are required")
	}
	fields := map[string]string{
		"grant_type":    "refresh_token",
		"client_id":     cfg.ClientID,
		"refresh_token": refreshToken,
	}
	cred, err := cfg.postToken(ctx, fields, false, false)
	if err != nil {
		return nil, err
	}
	if cred.Refresh == "" {
		cred.Refresh = refreshToken
	}
	if cred.Expires <= 0 {
		cred.Expires = time.Now().Add(time.Hour).UnixMilli()
	}
	return cred, nil
}

type DeviceCodeGrant struct {
	DeviceCode              string
	UserCode                string
	VerificationURI         string
	VerificationURIComplete string
	ExpiresIn               time.Duration
	Interval                time.Duration
}

func RequestDeviceCodeGrant(ctx context.Context, client *http.Client, endpoint, clientID, scope string) (*DeviceCodeGrant, error) {
	if endpoint == "" || clientID == "" {
		return nil, errors.New("Device code endpoint and client ID are required")
	}
	if client == nil {
		client = defaultHTTPClient()
	}
	vals := url.Values{"client_id": {clientID}}
	if scope != "" {
		vals.Set("scope", scope)
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(vals.Encode()))
	if err != nil {
		return nil, errors.New("Device code request could not be constructed")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Device code request failed: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("Device code endpoint returned HTTP %d", resp.StatusCode)
	}
	var payload struct {
		DeviceCode              string          `json:"device_code"`
		UserCode                string          `json:"user_code"`
		VerificationURI         string          `json:"verification_uri"`
		VerificationURIComplete string          `json:"verification_uri_complete"`
		ExpiresIn               json.Number     `json:"expires_in"`
		Interval                json.RawMessage `json:"interval"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil || payload.DeviceCode == "" || payload.UserCode == "" {
		return nil, errors.New("Invalid device code response from server")
	}
	intervalSec := 5.0
	if len(payload.Interval) > 0 {
		var num float64
		if err := json.Unmarshal(payload.Interval, &num); err == nil {
			intervalSec = num
		} else {
			var str string
			if err := json.Unmarshal(payload.Interval, &str); err == nil {
				_, _ = fmt.Sscanf(strings.TrimSpace(str), "%f", &intervalSec)
			}
		}
	}
	expSec, _ := payload.ExpiresIn.Float64()
	if expSec <= 0 {
		expSec = 300
	}
	if intervalSec <= 0 {
		intervalSec = 5
	}
	return &DeviceCodeGrant{
		DeviceCode:              payload.DeviceCode,
		UserCode:                payload.UserCode,
		VerificationURI:         payload.VerificationURI,
		VerificationURIComplete: payload.VerificationURIComplete,
		ExpiresIn:               time.Duration(expSec * float64(time.Second)),
		Interval:                time.Duration(intervalSec * float64(time.Second)),
	}, nil
}

type DevicePollResult struct {
	Credential      *Credential
	Failed          bool
	Message         string
	SlowDown        bool
	IntervalSeconds float64
}

type DevicePollOptions struct {
	Interval            time.Duration
	ExpiresIn           time.Duration
	WaitBeforeFirstPoll bool
	Poll                func(ctx context.Context) (DevicePollResult, error)
}

func sleepContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

var oauthSleepContext = sleepContext
var oauthNow = time.Now

func PollOAuthDeviceCode(ctx context.Context, opts DevicePollOptions) (*Credential, error) {
	if opts.Poll == nil {
		return nil, errors.New("Device flow poll function is required")
	}
	deadline := time.Time{}
	if opts.ExpiresIn > 0 {
		deadline = oauthNow().Add(opts.ExpiresIn)
	}
	interval := opts.Interval
	if interval <= 0 {
		interval = 5 * time.Second
	}
	if interval < time.Second {
		interval = time.Second
	}
	if opts.WaitBeforeFirstPoll {
		if err := oauthSleepContext(ctx, interval); err != nil {
			return nil, err
		}
	}
	slowDowns := 0
	for deadline.IsZero() || oauthNow().Before(deadline) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		res, err := opts.Poll(ctx)
		if err != nil {
			return nil, err
		}
		if res.Credential != nil {
			return res.Credential, nil
		}
		if res.Failed {
			if res.Message == "" {
				res.Message = "Device flow authorization failed"
			}
			return nil, errors.New(res.Message)
		}
		if res.SlowDown {
			slowDowns++
			if res.IntervalSeconds > 0 {
				interval = time.Duration(res.IntervalSeconds * float64(time.Second))
			} else {
				interval += 5 * time.Second
			}
			if interval < time.Second {
				interval = time.Second
			}
		}
		wait := interval
		if !deadline.IsZero() {
			rem := deadline.Sub(oauthNow())
			if rem <= 0 {
				break
			}
			if rem < wait {
				wait = rem
			}
		}
		if err := oauthSleepContext(ctx, wait); err != nil {
			return nil, err
		}
	}
	if slowDowns > 0 {
		return nil, errors.New("Device flow timed out after one or more slow_down responses")
	}
	return nil, errors.New("Device flow timed out")
}

func PollDeviceCodeToken(ctx context.Context, client *http.Client, cfg OAuthClientConfig, grant *DeviceCodeGrant) (DevicePollResult, error) {
	if grant == nil || grant.DeviceCode == "" {
		return DevicePollResult{}, errors.New("Device code grant is required")
	}
	if client == nil {
		client = defaultHTTPClient()
	}
	vals := url.Values{
		"grant_type":  {"urn:ietf:params:oauth:grant-type:device_code"},
		"device_code": {grant.DeviceCode},
		"client_id":   {cfg.ClientID},
	}
	reqCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, cfg.TokenURL, strings.NewReader(vals.Encode()))
	if err != nil {
		return DevicePollResult{}, errors.New("Device token request could not be constructed")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return DevicePollResult{}, fmt.Errorf("Device token request failed: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var payload struct {
		AccessToken  string          `json:"access_token"`
		RefreshToken string          `json:"refresh_token"`
		ExpiresIn    int64           `json:"expires_in"`
		Error        string          `json:"error"`
		ErrorDesc    string          `json:"error_description"`
		Interval     json.RawMessage `json:"interval"`
	}
	_ = json.Unmarshal(raw, &payload)
	if resp.StatusCode >= 200 && resp.StatusCode < 300 && payload.AccessToken != "" {
		exp := time.Duration(payload.ExpiresIn) * time.Second
		if exp <= 0 {
			exp = time.Hour
		}
		expAt := time.Now().Add(exp)
		if cfg.TokenExpirySkew > 0 {
			expAt = expAt.Add(-cfg.TokenExpirySkew)
		}
		return DevicePollResult{Credential: &Credential{
			Type: AuthTypeOAuth, Access: payload.AccessToken, Refresh: payload.RefreshToken, Expires: expAt.UnixMilli(),
		}}, nil
	}
	switch payload.Error {
	case "authorization_pending":
		return DevicePollResult{}, nil
	case "slow_down":
		var sec float64
		if len(payload.Interval) > 0 {
			_ = json.Unmarshal(payload.Interval, &sec)
		}
		return DevicePollResult{SlowDown: true, IntervalSeconds: sec}, nil
	case "expired_token":
		return DevicePollResult{Failed: true, Message: "Device authorization code expired"}, nil
	case "access_denied":
		return DevicePollResult{Failed: true, Message: "Device authorization was denied"}, nil
	}
	return DevicePollResult{Failed: true, Message: fmt.Sprintf("Device token endpoint returned HTTP %d", resp.StatusCode)}, nil
}

func ParseAuthorizationCodeInput(input string) (code, state string) {
	v := strings.TrimSpace(input)
	if v == "" {
		return "", ""
	}
	if u, err := url.Parse(v); err == nil && u.Scheme != "" {
		q := u.Query()
		return q.Get("code"), q.Get("state")
	}
	if strings.Contains(v, "#") {
		parts := strings.SplitN(v, "#", 2)
		return parts[0], parts[1]
	}
	if strings.Contains(v, "code=") {
		if vals, err := url.ParseQuery(v); err == nil {
			return vals.Get("code"), vals.Get("state")
		}
	}
	return v, ""
}

func oauthLoginWithPKCE(ctx context.Context, cfg OAuthClientConfig, interaction AuthInteraction, loginTitle string) (*Credential, error) {
	verifier, challenge, err := GeneratePKCE()
	if err != nil {
		return nil, err
	}
	state := randomHex(16)
	authURL, err := BuildOAuthAuthorizeURL(cfg, state, challenge)
	if err != nil {
		return nil, err
	}
	if interaction.Notify != nil {
		interaction.Notify(AuthEvent{Type: "auth_url", Message: loginTitle, URL: authURL, Instructions: "Open this URL in your browser and paste the authorization code or redirect URL."})
	}
	if interaction.Prompt == nil {
		return nil, errors.New("OAuth login prompt is not available")
	}
	input, err := interaction.Prompt(ctx, AuthPrompt{Type: "text", Message: "Paste the authorization code or redirect URL"})
	if err != nil {
		return nil, err
	}
	code, returnedState := ParseAuthorizationCodeInput(input)
	if code == "" {
		return nil, errors.New("No authorization code found in input")
	}
	if returnedState != "" && returnedState != state {
		return nil, errors.New("OAuth state mismatch")
	}
	return ExchangeOAuthAuthorizationCode(ctx, cfg, code, state, verifier, cfg.RedirectURI)
}

func NewAnthropicOAuth(cfg OAuthClientConfig) OAuthAuth {
	return OAuthAuth{
		Name:           "Anthropic (Claude Pro/Max)",
		IsSubscription: true,
		LoginLabel:     "Claude Pro/Max subscription",
		Login: func(ctx context.Context, interaction AuthInteraction, _ *LoginOptions) (*Credential, error) {
			return oauthLoginWithPKCE(ctx, cfg, interaction, "Authorize Anthropic")
		},
		Refresh: func(ctx context.Context, credential *Credential) (*Credential, error) {
			if credential == nil {
				return nil, errors.New("Missing OAuth credential")
			}
			return RefreshOAuthToken(ctx, cfg, credential.Refresh)
		},
		ToAuth: func(_ context.Context, credential *Credential) (ModelAuth, error) {
			if credential == nil || credential.Access == "" {
				return ModelAuth{}, errors.New("Missing OAuth access token")
			}
			return ModelAuth{APIKey: credential.Access}, nil
		},
	}
}

func AnthropicOAuthAuth() OAuthAuth { return NewAnthropicOAuth(AnthropicOAuthClientConfig()) }

func NewOpenAICodexOAuth(cfg OAuthClientConfig) OAuthAuth {
	return OAuthAuth{
		Name:           "OpenAI Codex (ChatGPT Plus/Pro)",
		IsSubscription: true,
		LoginLabel:     "ChatGPT Plus/Pro subscription",
		Login: func(ctx context.Context, interaction AuthInteraction, _ *LoginOptions) (*Credential, error) {
			return oauthLoginWithPKCE(ctx, cfg, interaction, "Authorize OpenAI Codex")
		},
		Refresh: func(ctx context.Context, credential *Credential) (*Credential, error) {
			if credential == nil {
				return nil, errors.New("Missing OAuth credential")
			}
			return RefreshOAuthToken(ctx, cfg, credential.Refresh)
		},
		ToAuth: func(_ context.Context, credential *Credential) (ModelAuth, error) {
			if credential == nil || credential.Access == "" {
				return ModelAuth{}, errors.New("Missing OAuth access token")
			}
			return ModelAuth{APIKey: credential.Access}, nil
		},
	}
}

func OpenAICodexOAuthAuth() OAuthAuth { return NewOpenAICodexOAuth(OpenAICodexOAuthClientConfig()) }

// Workload identity federation is not implemented.
func AnthropicAPIKeyAuth() APIKeyAuth {
	resolve := func(authCtx AuthContext, cred *Credential) *AuthResult {
		if cred != nil && cred.Key != "" {
			return &AuthResult{Auth: ModelAuth{APIKey: cred.Key}, Env: mergeStringMaps(nil, cred.Env), Source: "stored credential"}
		}
		if v := authCtx.LookupEnv(AnthropicAuthTokenEnv); v != "" {
			return &AuthResult{Auth: ModelAuth{Headers: map[string]string{"Authorization": "Bearer " + v}}, Source: AnthropicAuthTokenEnv}
		}
		if v := authCtx.LookupEnv(AnthropicOAuthTokenEnv); v != "" {
			return &AuthResult{Auth: ModelAuth{APIKey: v}, Source: AnthropicOAuthTokenEnv}
		}
		if v := authCtx.LookupEnv(AnthropicAPIKeyEnv); v != "" {
			return &AuthResult{Auth: ModelAuth{APIKey: v}, Source: AnthropicAPIKeyEnv}
		}
		return nil
	}
	return APIKeyAuth{
		Name: "Anthropic API key",
		Check: func(ctx context.Context, authCtx AuthContext, cred *Credential) (*AuthCheck, error) {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if res := resolve(authCtx, cred); res != nil {
				return &AuthCheck{Type: AuthTypeAPIKey, Source: res.Source}, nil
			}
			return nil, nil
		},
		Login: func(ctx context.Context, interaction AuthInteraction) (*Credential, error) {
			if interaction.Prompt == nil {
				return nil, errors.New("API key prompt is not available")
			}
			key, err := interaction.Prompt(ctx, AuthPrompt{Type: "secret", Message: "Enter Anthropic API key"})
			if err != nil {
				return nil, err
			}
			return &Credential{Type: AuthTypeAPIKey, Key: key}, nil
		},
		Resolve: func(ctx context.Context, authCtx AuthContext, cred *Credential) (*AuthResult, error) {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			return resolve(authCtx, cred), nil
		},
	}
}

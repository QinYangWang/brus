package durable

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/QinYangWang/brus/ai"
)

// SubscriptionCatalogItem describes a subscription provider Brus can add.
type SubscriptionCatalogItem struct {
	Key       string `json:"key"`
	Name      string `json:"name"`
	Auth      string `json:"auth"` // oauth-pkce, device, token (plus local import where available)
	API       string `json:"api"`
	BaseURL   string `json:"baseUrl"`
	CanImport bool   `json:"canImport"`
}

var subscriptionCatalog = []SubscriptionCatalogItem{
	{Key: "chatgpt", Name: "ChatGPT", Auth: "oauth-pkce", API: "responses", BaseURL: "https://chatgpt.com/backend-api/codex", CanImport: true},
	{Key: "claude", Name: "Claude", Auth: "oauth-pkce", API: "anthropic", BaseURL: "https://api.anthropic.com/v1", CanImport: true},
	{Key: "copilot", Name: "GitHub Copilot", Auth: "device", API: "chat", BaseURL: "https://api.githubcopilot.com", CanImport: true},
	{Key: "grok", Name: "Grok", Auth: "token", API: "chat", BaseURL: "https://api.x.ai/v1", CanImport: true},
	{Key: "kimi", Name: "Kimi Code", Auth: "token", API: "chat", BaseURL: "https://api.kimi.com/coding/v1", CanImport: true},
	{Key: "vercel", Name: "Vercel Token Pass", Auth: "token", API: "responses", BaseURL: "https://ai-gateway.vercel.sh/v1", CanImport: true},
	{Key: "mimo", Name: "MiMo Token Plan", Auth: "token", API: "chat", BaseURL: "https://token-plan-sgp.xiaomimimo.com/v1", CanImport: true},
}

// SubscriptionCatalog returns the supported subscription presets.
func SubscriptionCatalog(context.Context) ([]SubscriptionCatalogItem, error) {
	out := make([]SubscriptionCatalogItem, len(subscriptionCatalog))
	copy(out, subscriptionCatalog)
	return out, nil
}

func subscriptionItem(key string) (SubscriptionCatalogItem, bool) {
	for _, it := range subscriptionCatalog {
		if it.Key == key {
			return it, true
		}
	}
	return SubscriptionCatalogItem{}, false
}

// ProviderLogin is the client-visible state of a subscription sign-in.
type ProviderLogin struct {
	ID       string `json:"id"`
	Catalog  string `json:"catalog"`
	Auth     string `json:"auth"`
	Status   string `json:"status"` // pending, done, error
	URL      string `json:"url,omitempty"`
	UserCode string `json:"userCode,omitempty"`
	Hint     string `json:"hint,omitempty"`
	Message  string `json:"message,omitempty"`
}

type oauthFlowState struct {
	id          string
	catalog     string
	verifier    string
	state       string
	redirectURI string
	deviceCode  string
	interval    time.Duration
}

type providerLoginManager struct {
	mu    sync.Mutex
	flows map[string]*oauthFlowState
	views map[string]ProviderLogin
}

func (m *providerLoginManager) ensure() {
	if m.flows == nil {
		m.flows = map[string]*oauthFlowState{}
		m.views = map[string]ProviderLogin{}
	}
}

type subscriptionCredentials struct {
	AccessToken  string `json:"accessToken"`
	RefreshToken string `json:"refreshToken,omitempty"`
	ExpiresAt    int64  `json:"expiresAt,omitempty"`
	AccountID    string `json:"accountId,omitempty"`
	GitHubToken  string `json:"githubToken,omitempty"`
	Email        string `json:"email,omitempty"`
	Plan         string `json:"plan,omitempty"`
}

var oauthHTTPClient = &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func pkcePair() (verifier, challenge string) {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	verifier = base64.RawURLEncoding.EncodeToString(b)
	sum := sha256.Sum256([]byte(verifier))
	challenge = base64.RawURLEncoding.EncodeToString(sum[:])
	return
}

func randomToken(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func decodeJWTClaims(tok string) map[string]any {
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		return nil
	}
	b, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil
	}
	var claims map[string]any
	_ = json.Unmarshal(b, &claims)
	return claims
}

func chatGPTAccountID(accessToken string) string {
	claims := decodeJWTClaims(accessToken)
	if claims == nil {
		return ""
	}
	if auth, ok := claims["https://api.openai.com/auth"].(map[string]any); ok {
		if id, ok := auth["chatgpt_account_id"].(string); ok {
			return id
		}
	}
	if id, ok := claims["chatgpt_account_id"].(string); ok {
		return id
	}
	return ""
}

func postJSONForm(ctx context.Context, endpoint string, jsonBody any, form url.Values, headers map[string]string) (int, []byte, error) {
	var body io.Reader
	if jsonBody != nil {
		raw, _ := json.Marshal(jsonBody)
		body = bytes.NewReader(raw)
	} else {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, body)
	if err != nil {
		return 0, nil, err
	}
	if jsonBody != nil {
		req.Header.Set("Content-Type", "application/json")
	} else {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	req.Header.Set("Accept", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := oauthHTTPClient.Do(req)
	if err != nil {
		return 0, nil, errors.New("cannot reach the login server; check your network connection")
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	return resp.StatusCode, b, nil
}

func (r *Runtime) StartProviderLogin(ctx context.Context, catalog string) (ProviderLogin, error) {
	item, ok := subscriptionItem(catalog)
	if !ok {
		return ProviderLogin{}, errors.New("unknown subscription provider")
	}
	r.logins.mu.Lock()
	r.logins.ensure()
	id := randomToken(8)
	f := &oauthFlowState{id: id, catalog: catalog}
	r.logins.flows[id] = f
	view := ProviderLogin{ID: id, Catalog: catalog, Auth: item.Auth, Status: "pending"}
	r.logins.views[id] = view
	r.logins.mu.Unlock()

	setView := func(v ProviderLogin) {
		r.logins.mu.Lock()
		r.logins.views[id] = v
		r.logins.mu.Unlock()
	}

	switch item.Auth {
	case "oauth-pkce":
		verifier, challenge := pkcePair()
		state := randomToken(16)
		f.verifier, f.state = verifier, state
		switch catalog {
		case "chatgpt":
			f.redirectURI = "http://localhost:1455/auth/callback"
			q := url.Values{
				"response_type": {"code"}, "client_id": {"app_EMoamEEZ73f0CkXaXp7hrann"},
				"redirect_uri": {f.redirectURI}, "scope": {"openid email profile offline_access"},
				"code_challenge": {challenge}, "code_challenge_method": {"S256"},
				"state": {state}, "id_token_add_organizations": {"true"},
				"codex_cli_simplified_flow": {"true"}, "originator": {"codex_cli_rs"},
			}
			view.URL = "https://auth.openai.com/oauth/authorize?" + q.Encode()
			view.Hint = "After authorization your browser will redirect back to Brus. If your browser cannot open localhost, copy the full URL from the address bar and paste it below."
		case "claude":
			f.redirectURI = "https://console.anthropic.com/oauth/code/callback"
			q := url.Values{
				"code": {"true"}, "response_type": {"code"},
				"client_id":    {"9d1c250a-e61b-44d9-88ed-5944d1962f5e"},
				"redirect_uri": {f.redirectURI}, "scope": {"org:create_api_key user:profile user:inference"},
				"code_challenge": {challenge}, "code_challenge_method": {"S256"}, "state": {state},
			}
			view.URL = "https://claude.ai/oauth/authorize?" + q.Encode()
			view.Hint = "After signing in, the page will display an authorization code. Copy and paste it below to finish linking."
		}
		// Try listening on localhost callback in background; non-fatal if port is taken.
		if catalog == "chatgpt" {
			go r.serveChatGPTCallback(f, view, setView)
		}
		setView(view)
		return view, nil
	case "device":
		if catalog != "copilot" {
			return ProviderLogin{}, errors.New("this provider does not support device-code login")
		}
		code, b, err := postJSONForm(ctx, "https://github.com/login/device/code", nil, url.Values{
			"client_id": {"Iv1.b507a08c87ecfe98"}, "scope": {"read:user"},
		}, nil)
		if err != nil || code != 200 {
			view.Status, view.Message = "error", "failed to request a device login code from GitHub"
			setView(view)
			return view, errors.New(view.Message)
		}
		var resp struct {
			DeviceCode      string `json:"device_code"`
			UserCode        string `json:"user_code"`
			VerificationURI string `json:"verification_uri"`
			ExpiresIn       int    `json:"expires_in"`
			Interval        int    `json:"interval"`
		}
		_ = json.Unmarshal(b, &resp)
		if resp.DeviceCode == "" || resp.UserCode == "" {
			view.Status, view.Message = "error", "GitHub did not return a valid device code"
			setView(view)
			return view, errors.New(view.Message)
		}
		f.deviceCode = resp.DeviceCode
		f.interval = time.Duration(max(resp.Interval, 5)) * time.Second
		view.URL = resp.VerificationURI
		if view.URL == "" {
			view.URL = "https://github.com/login/device"
		}
		view.UserCode = resp.UserCode
		view.Hint = "Open the GitHub link and enter the device code. Brus will detect the login result automatically."
		setView(view)
		go r.pollCopilotDevice(f, resp.ExpiresIn, view, setView)
		return view, nil
	default:
		view.Status = "pending"
		view.Hint = "Paste your subscription token, or import credentials from a locally signed-in tool."
		setView(view)
		return view, nil
	}
}

func (r *Runtime) ProviderLoginStatus(ctx context.Context, id string) (ProviderLogin, error) {
	r.logins.mu.Lock()
	defer r.logins.mu.Unlock()
	r.logins.ensure()
	if v, ok := r.logins.views[id]; ok {
		return v, nil
	}
	return ProviderLogin{}, errors.New("login session expired; please start again")
}

// CompleteProviderLogin finishes PKCE OAuth with a pasted callback URL or code.
func (r *Runtime) CompleteProviderLogin(ctx context.Context, id, pasted string) (ProviderLogin, error) {
	r.logins.mu.Lock()
	r.logins.ensure()
	f := r.logins.flows[id]
	v := r.logins.views[id]
	r.logins.mu.Unlock()
	if f == nil {
		return v, errors.New("login session expired; please reopen the login window")
	}
	pasted = strings.TrimSpace(pasted)
	if pasted == "" {
		return v, errors.New("paste the full URL from the browser address bar or the authorization code")
	}
	code := pasted
	if u, err := url.Parse(pasted); err == nil && u.Scheme != "" {
		code = u.Query().Get("code")
	}
	// Claude callback returns "code#state"
	if idx := strings.Index(code, "#"); idx >= 0 {
		code = code[:idx]
	}
	if code == "" {
		return v, errors.New("authorization code not found in the URL")
	}
	view, err := r.finishPKCE(ctx, f, code)
	r.logins.mu.Lock()
	r.logins.views[id] = view
	r.logins.mu.Unlock()
	return view, err
}

func (r *Runtime) serveChatGPTCallback(f *oauthFlowState, view ProviderLogin, setView func(ProviderLogin)) {
	ln, err := net.Listen("tcp", "127.0.0.1:1455")
	if err != nil {
		return // manual paste remains available
	}
	done := make(chan struct{})
	mux := http.NewServeMux()
	mux.HandleFunc("/auth/callback", func(w http.ResponseWriter, req *http.Request) {
		code := req.URL.Query().Get("code")
		state := req.URL.Query().Get("state")
		if state != f.state || code == "" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte("Invalid state"))
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte("<html><body style='font-family:system-ui;padding:40px'>Brus sign-in complete. You can close this page and return to the app.</body></html>"))
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			v, _ := r.finishPKCE(ctx, f, code)
			setView(v)
			close(done)
		}()
	})
	srv := &http.Server{Handler: mux}
	go func() { _ = srv.Serve(ln) }()
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Minute):
	}
}

func (r *Runtime) finishPKCE(ctx context.Context, f *oauthFlowState, code string) (ProviderLogin, error) {
	view := ProviderLogin{ID: f.id, Catalog: f.catalog, Auth: "oauth-pkce"}
	switch f.catalog {
	case "chatgpt":
		codeStatus, b, err := postJSONForm(ctx, "https://auth.openai.com/oauth/token", map[string]string{
			"client_id": "app_EMoamEEZ73f0CkXaXp7hrann", "grant_type": "authorization_code",
			"code": code, "redirect_uri": f.redirectURI, "code_verifier": f.verifier,
		}, nil, nil)
		if err != nil || codeStatus != 200 {
			view.Status, view.Message = "error", "failed to exchange the ChatGPT authorization code; please sign in again"
			return view, errors.New(view.Message)
		}
		var tok struct {
			AccessToken  string `json:"access_token"`
			RefreshToken string `json:"refresh_token"`
		}
		_ = json.Unmarshal(b, &tok)
		cred := subscriptionCredentials{AccessToken: tok.AccessToken, RefreshToken: tok.RefreshToken, AccountID: chatGPTAccountID(tok.AccessToken)}
		if claims := decodeJWTClaims(tok.AccessToken); claims != nil {
			cred.Email, _ = claims["email"].(string)
		}
		models := localCodexModels()
		_, err = r.saveSubscriptionRecord(ctx, subscriptionCatalogMust("chatgpt"), cred, models, nil, "")
		if err != nil {
			view.Status, view.Message = "error", err.Error()
			return view, err
		}
	case "claude":
		codeStatus, b, err := postJSONForm(ctx, "https://console.anthropic.com/v1/oauth/token", map[string]string{
			"grant_type": "authorization_code", "client_id": "9d1c250a-e61b-44d9-88ed-5944d1962f5e",
			"code": code, "state": f.state, "redirect_uri": f.redirectURI, "code_verifier": f.verifier,
		}, nil, nil)
		if err != nil || codeStatus != 200 {
			// fallback to platform.claude.com host
			codeStatus, b, err = postJSONForm(ctx, "https://platform.claude.com/v1/oauth/token", map[string]string{
				"grant_type": "authorization_code", "client_id": "9d1c250a-e61b-44d9-88ed-5944d1962f5e",
				"code": code, "state": f.state, "redirect_uri": f.redirectURI, "code_verifier": f.verifier,
			}, nil, nil)
		}
		if err != nil || codeStatus != 200 {
			view.Status, view.Message = "error", "failed to exchange the Claude authorization code; verify the code and state match"
			return view, errors.New(view.Message)
		}
		var tok struct {
			AccessToken  string `json:"access_token"`
			RefreshToken string `json:"refresh_token"`
			ExpiresIn    int64  `json:"expires_in"`
		}
		_ = json.Unmarshal(b, &tok)
		cred := subscriptionCredentials{AccessToken: tok.AccessToken, RefreshToken: tok.RefreshToken, ExpiresAt: time.Now().Add(time.Duration(tok.ExpiresIn) * time.Second).Unix()}
		models := []string{"claude-sonnet-4-5", "claude-opus-4-5", "claude-haiku-4-5"}
		_, err = r.saveSubscriptionRecord(ctx, subscriptionCatalogMust("claude"), cred, models, nil, "")
		if err != nil {
			view.Status, view.Message = "error", err.Error()
			return view, err
		}
	default:
		return view, errors.New("unsupported login type")
	}
	view.Status = "done"
	view.Message = "Signed in"
	return view, nil
}

func subscriptionCatalogMust(key string) SubscriptionCatalogItem {
	it, _ := subscriptionItem(key)
	return it
}

func localCodexModels() []string {
	home, _ := os.UserHomeDir()
	b, err := os.ReadFile(filepath.Join(home, ".codex", "models_cache.json"))
	if err == nil {
		var cache struct {
			Models []struct {
				Slug       string `json:"slug"`
				Visibility string `json:"visibility"`
			} `json:"models"`
		}
		if json.Unmarshal(b, &cache) == nil {
			var slugs []string
			for _, m := range cache.Models {
				if (m.Visibility == "" || m.Visibility == "list") && strings.HasPrefix(m.Slug, "gpt-") && !strings.Contains(m.Slug, "/") {
					slugs = append(slugs, m.Slug)
				}
			}
			if len(slugs) > 0 {
				if len(slugs) > 12 {
					slugs = slugs[:12]
				}
				return slugs
			}
		}
	}
	return []string{"gpt-5.1-codex-max", "gpt-5.1-codex-mini"}
}

func (r *Runtime) pollCopilotDevice(f *oauthFlowState, expiresIn int, view ProviderLogin, setView func(ProviderLogin)) {
	if expiresIn <= 0 {
		expiresIn = 600
	}
	deadline := time.Now().Add(time.Duration(expiresIn) * time.Second)
	for time.Now().Before(deadline) {
		time.Sleep(f.interval)
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		code, b, err := postJSONForm(ctx, "https://github.com/login/oauth/access_token", nil, url.Values{
			"client_id": {"Iv1.b507a08c87ecfe98"}, "device_code": {f.deviceCode},
			"grant_type": {"urn:ietf:params:oauth:grant-type:device_code"},
		}, nil)
		cancel()
		if err != nil || code != 200 {
			continue
		}
		var tok struct {
			AccessToken string `json:"access_token"`
			Error       string `json:"error"`
		}
		_ = json.Unmarshal(b, &tok)
		if tok.AccessToken != "" {
			ctx2, cancel2 := context.WithTimeout(context.Background(), 20*time.Second)
			sessTok, user, plan, err := exchangeCopilotToken(ctx2, tok.AccessToken)
			if err != nil {
				cancel2()
				view.Status, view.Message = "error", err.Error()
				setView(view)
				return
			}
			cred := subscriptionCredentials{AccessToken: sessTok, GitHubToken: tok.AccessToken, Email: user, Plan: plan}
			models := copilotModels(ctx2, sessTok)
			cancel2()
			_, err = r.saveSubscriptionRecord(ctx, subscriptionCatalogMust("copilot"), cred, models, nil, tok.AccessToken)
			if err != nil {
				view.Status, view.Message = "error", err.Error()
			} else {
				view.Status, view.Message = "done", "GitHub Copilot signed in"
			}
			setView(view)
			return
		}
		if tok.Error == "expired_token" || tok.Error == "access_denied" {
			view.Status, view.Message = "error", "device code expired or was canceled; please add again"
			setView(view)
			return
		}
	}
	view.Status, view.Message = "error", "device login timed out; please try again"
	setView(view)
}

func exchangeCopilotToken(ctx context.Context, ghToken string) (token, user, plan string, err error) {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/copilot_internal/v2/token", nil)
	req.Header.Set("Authorization", "token "+ghToken)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Editor-Version", "vscode/1.99.0")
	req.Header.Set("Editor-Plugin-Version", "copilot/1.300.0")
	resp, err := oauthHTTPClient.Do(req)
	if err != nil {
		return "", "", "", errors.New("cannot exchange a Copilot session token")
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != 200 {
		return "", "", "", fmt.Errorf("current GitHub account has no active Copilot subscription (HTTP %d)", resp.StatusCode)
	}
	var body struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(b, &body)
	if body.Token == "" {
		return "", "", "", errors.New("GitHub did not return a Copilot token")
	}
	user, plan = ghUserInfo(ctx, ghToken)
	return body.Token, user, plan, nil
}

func ghUserInfo(ctx context.Context, ghToken string) (string, string) {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/copilot_internal/user", nil)
	req.Header.Set("Authorization", "token "+ghToken)
	resp, err := oauthHTTPClient.Do(req)
	if err != nil {
		return "GitHub account", ""
	}
	defer resp.Body.Close()
	var body struct {
		Login string `json:"login"`
		Plan  string `json:"copilot_plan"`
	}
	_ = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&body)
	if body.Login != "" {
		return body.Login, body.Plan
	}
	return "GitHub account", ""
}

func copilotModels(ctx context.Context, sessionToken string) []string {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.githubcopilot.com/models", nil)
	req.Header.Set("Authorization", "Bearer "+sessionToken)
	headers := map[string]string{"Editor-Version": "vscode/1.99.0", "Editor-Plugin-Version": "copilot/1.300.0"}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := oauthHTTPClient.Do(req)
	if err == nil {
		defer resp.Body.Close()
		var body struct {
			Data []struct {
				ID string `json:"id"`
			}
		}
		if resp.StatusCode == 200 && json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&body) == nil {
			var ids []string
			for _, m := range body.Data {
				ids = append(ids, m.ID)
			}
			if out := cleanModelList(ids); len(out) > 0 {
				return out
			}
		}
	}
	return []string{"gpt-4.1", "gpt-4o", "claude-sonnet-4"}
}

// AddSubscriptionToken saves a subscription provider from an explicit token
// (used by token-based subscriptions and manual override for OAuth ones).
func (r *Runtime) AddSubscriptionToken(ctx context.Context, catalog, token string) ([]ProviderSpec, error) {
	item, ok := subscriptionItem(catalog)
	if !ok {
		return nil, errors.New("unknown subscription provider")
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, errors.New("paste a subscription token")
	}
	cred := subscriptionCredentials{AccessToken: token, AccountID: chatGPTAccountID(token)}
	models := []string{}
	switch item.Key {
	case "chatgpt":
		models = localCodexModels()
	case "claude":
		models = []string{"claude-sonnet-4-5", "claude-opus-4-5", "claude-haiku-4-5"}
	case "copilot":
		sessTok, user, plan, err := exchangeCopilotToken(ctx, token)
		if err == nil {
			cred.GitHubToken = token
			cred.AccessToken = sessTok
			cred.Email, cred.Plan = user, plan
			models = copilotModels(ctx, sessTok)
		} else {
			return nil, err
		}
	case "grok":
		models = fetchOrDefaultModels(ctx, item.BaseURL, token, []string{"grok-4-0709", "grok-3", "grok-3-mini"})
	case "kimi":
		models = fetchOrDefaultModels(ctx, item.BaseURL, token, []string{"kimi-for-coding", "kimi-k2-thinking", "kimi-k2-turbo-preview"})
	case "vercel":
		models = fetchOrDefaultModels(ctx, item.BaseURL, token, []string{"openai/gpt-5.1-codex", "anthropic/claude-sonnet-4", "openai/gpt-5"})
	case "mimo":
		models = fetchOrDefaultModels(ctx, item.BaseURL, token, []string{"mimo-v2-flash", "mimo-v2-pro"})
	}
	if _, err := r.saveSubscriptionRecord(ctx, item, cred, models, nil, cred.GitHubToken); err != nil {
		return nil, err
	}
	return r.Providers(ctx)
}

func fetchOrDefaultModels(ctx context.Context, base, key string, fallback []string) []string {
	models, err := FetchProviderModels(ctx, base, key)
	if err == nil && len(models) > 0 {
		return models
	}
	return fallback
}

// ImportProviderSubscription imports an existing local credential for catalog.
func (r *Runtime) ImportProviderSubscription(ctx context.Context, catalog string) ([]ProviderSpec, error) {
	item, ok := subscriptionItem(catalog)
	if !ok {
		return nil, errors.New("unknown subscription provider")
	}
	cred, models, ghToken, err := importLocalCredential(ctx, catalog)
	if err != nil {
		return nil, err
	}
	if _, err := r.saveSubscriptionRecord(ctx, item, cred, models, nil, ghToken); err != nil {
		return nil, err
	}
	return r.Providers(ctx)
}

func importLocalCredential(ctx context.Context, catalog string) (subscriptionCredentials, []string, string, error) {
	home, _ := os.UserHomeDir()
	switch catalog {
	case "chatgpt":
		b, err := os.ReadFile(filepath.Join(home, ".codex", "auth.json"))
		if err != nil {
			return subscriptionCredentials{}, nil, "", errors.New("Codex login credentials not found locally (~/.codex/auth.json)")
		}
		var auth struct {
			Tokens struct {
				AccessToken  string `json:"access_token"`
				RefreshToken string `json:"refresh_token"`
				AccountID    string `json:"account_id"`
			} `json:"tokens"`
		}
		if json.Unmarshal(b, &auth) != nil || auth.Tokens.AccessToken == "" {
			return subscriptionCredentials{}, nil, "", errors.New("no login token in local Codex credentials")
		}
		cred := subscriptionCredentials{AccessToken: auth.Tokens.AccessToken, RefreshToken: auth.Tokens.RefreshToken, AccountID: auth.Tokens.AccountID}
		if claims := decodeJWTClaims(cred.AccessToken); claims != nil {
			cred.Email, _ = claims["email"].(string)
			if a, ok := claims["https://api.openai.com/auth"].(map[string]any); ok {
				cred.Plan, _ = a["chatgpt_plan_type"].(string)
			}
		}
		return cred, localCodexModels(), "", nil
	case "claude":
		b, err := os.ReadFile(filepath.Join(home, ".claude", ".credentials.json"))
		if err != nil {
			return subscriptionCredentials{}, nil, "", errors.New("Claude Code login credentials not found locally; sign in with a browser")
		}
		var body struct {
			ClaudeAiOauth struct {
				AccessToken  string `json:"accessToken"`
				RefreshToken string `json:"refreshToken"`
				ExpiresAt    int64  `json:"expiresAt"`
			} `json:"claudeAiOauth"`
		}
		if json.Unmarshal(b, &body) != nil || body.ClaudeAiOauth.AccessToken == "" {
			return subscriptionCredentials{}, nil, "", errors.New("no valid token in Claude Code credentials")
		}
		return subscriptionCredentials{AccessToken: body.ClaudeAiOauth.AccessToken, RefreshToken: body.ClaudeAiOauth.RefreshToken, ExpiresAt: body.ClaudeAiOauth.ExpiresAt / 1000}, []string{"claude-sonnet-4-5", "claude-opus-4-5", "claude-haiku-4-5"}, "", nil
	case "copilot":
		out, err := exec.CommandContext(ctx, "gh", "auth", "token").Output()
		ghToken := strings.TrimSpace(string(out))
		if err != nil || ghToken == "" {
			// Try hosts.yml without printing it
			if b, e := os.ReadFile(filepath.Join(home, ".config", "gh", "hosts.yml")); e == nil {
				for _, line := range strings.Split(string(b), "\n") {
					line = strings.TrimSpace(line)
					if strings.HasPrefix(line, "oauth_token:") {
						ghToken = strings.Trim(strings.TrimSpace(strings.TrimPrefix(line, "oauth_token:")), `"'`)
					}
				}
			}
		}
		if ghToken == "" {
			return subscriptionCredentials{}, nil, "", errors.New("GitHub CLI login token not found locally; use device-code login")
		}
		tok, user, plan, err := exchangeCopilotToken(ctx, ghToken)
		if err != nil {
			return subscriptionCredentials{}, nil, "", err
		}
		return subscriptionCredentials{AccessToken: tok, GitHubToken: ghToken, Email: user, Plan: plan}, copilotModels(ctx, tok), ghToken, nil
	case "grok":
		for _, p := range []string{filepath.Join(home, ".grok", "auth.json"), filepath.Join(home, ".config", "grok", "auth.json")} {
			if b, err := os.ReadFile(p); err == nil {
				var m map[string]any
				if json.Unmarshal(b, &m) == nil {
					for _, k := range []string{"access_token", "accessToken", "token"} {
						if tok, ok := m[k].(string); ok && tok != "" {
							return subscriptionCredentials{AccessToken: tok}, []string{"grok-4-0709", "grok-3", "grok-3-mini"}, "", nil
						}
					}
				}
			}
		}
		return subscriptionCredentials{}, nil, "", errors.New("Grok CLI login not detected locally; paste a subscription token")
	case "kimi":
		for _, p := range []string{filepath.Join(home, ".kimi", "auth.json"), filepath.Join(home, ".config", "kimi", "auth.json")} {
			if b, err := os.ReadFile(p); err == nil {
				var m map[string]any
				if json.Unmarshal(b, &m) == nil {
					for _, k := range []string{"access_token", "api_key", "apiKey", "token"} {
						if tok, ok := m[k].(string); ok && tok != "" {
							return subscriptionCredentials{AccessToken: tok}, []string{"kimi-for-coding", "kimi-k2-thinking"}, "", nil
						}
					}
				}
			}
		}
		return subscriptionCredentials{}, nil, "", errors.New("Kimi Code CLI login not detected locally; paste a subscription key")
	default:
		return subscriptionCredentials{}, nil, "", errors.New("paste a token to add this subscription")
	}
}

func (r *Runtime) saveSubscriptionRecord(ctx context.Context, item SubscriptionCatalogItem, cred subscriptionCredentials, models []string, modelMap map[string]string, ghToken string) (ProviderSpec, error) {
	if ghToken != "" {
		cred.GitHubToken = ghToken
	}
	rawSecret, _ := json.Marshal(cred)
	name := item.Name
	if cred.Email != "" {
		// Keep subscription card title identical to the provider preset, like the reference.
	}
	subtitle := "Subscription connected"
	if cred.Email != "" {
		subtitle = cred.Email
	} else {
		prefix, _ := shortKeyHint(cred.AccessToken)
		subtitle = "Subscription token " + prefix + "…"
	}
	spec := ProviderSpec{
		ID: newProviderID(name, item.BaseURL), Name: name, Kind: "subscription", API: item.API,
		BaseURL: item.BaseURL, Models: cleanModelList(models), AvailableModels: cleanModelList(models), Detail: subtitle,
		Email: cred.Email, Plan: cred.Plan, SubType: item.Key, QuotaPct: -1,
	}
	rec := providerRecord{ProviderSpec: spec, Secret: string(rawSecret), ModelMap: modelMap}
	rec.SecretID = r.providers.secretKey(rec.ID)
	if err := r.providers.storeSecret(rec.ID, []byte(rawSecret)); err != nil {
		return ProviderSpec{}, err
	}
	r.providers.mu.Lock()
	// Replace an existing subscription with same SubType+Email to avoid accidental duplicates.
	filtered := r.providers.records[:0]
	for _, existing := range r.providers.records {
		if existing.Kind == "subscription" && existing.SubType == spec.SubType && existing.Email == spec.Email {
			continue
		}
		filtered = append(filtered, existing)
	}
	r.providers.records = append(filtered, rec)
	err := r.providers.saveLocked()
	r.providers.mu.Unlock()
	if err != nil {
		_ = r.providers.secrets.Delete(rec.SecretID)
		return ProviderSpec{}, err
	}
	r.rebuildProviders()
	return spec, nil
}

// --- Subscription provider adapter with token refresh ---

type subscriptionProvider struct {
	runtime *Runtime
	recID   string
	spec    ProviderSpec
}

func (s *subscriptionProvider) Stream(ctx context.Context, q ai.Request, emit ai.Emit) (ai.Result, error) {
	rec, err := s.runtime.providers.resolve(ctx, s.recID)
	if err != nil {
		return ai.Result{}, err
	}
	var cred subscriptionCredentials
	_ = json.Unmarshal([]byte(rec.Secret), &cred)
	cred, err = s.runtime.ensureSubscriptionToken(ctx, rec, cred)
	if err != nil {
		return ai.Result{}, err
	}
	switch rec.SubType {
	case "chatgpt":
		headers := map[string]string{
			"OpenAI-Beta": "responses=experimental",
			"originator":  "codex_cli_rs",
		}
		if cred.AccountID != "" {
			headers["chatgpt-account-id"] = cred.AccountID
		}
		p := ai.Responses{Chat: ai.Chat{
			URL:     "https://chatgpt.com/backend-api/codex/responses",
			Key:     cred.AccessToken,
			Headers: headers,
		}}
		// The subscription backend accepts a subset of Responses fields.
		q.MaxOutputTokens = 0
		q.Messages = ensureLeadingSystem(q.Messages, "You are Brus, a helpful coding agent.")
		return p.Stream(ctx, q, emit)
	case "claude":
		p := ai.Anthropic{Chat: ai.Chat{URL: "https://api.anthropic.com/v1/messages", Key: "oauth:" + cred.AccessToken}}
		q.Messages = ensureClaudeSystem(q.Messages)
		return p.Stream(ctx, q, emit)
	case "copilot":
		secret := cred.AccessToken
		if cred.GitHubToken != "" {
			// Session tokens last ~30m; re-exchange when near expiry.
			claims := decodeJWTClaims(secret)
			exp, _ := claims["exp"].(float64)
			if exp == 0 || time.Now().Unix() > int64(exp)-120 {
				if tok, _, _, err := exchangeCopilotToken(ctx, cred.GitHubToken); err == nil {
					secret = tok
				}
			}
		}
		headers := map[string]string{
			"Editor-Version":         "vscode/1.99.0",
			"Editor-Plugin-Version":  "copilot/1.300.0",
			"Copilot-Integration-Id": "vscode-chat",
		}
		p := ai.Chat{URL: "https://api.githubcopilot.com/chat/completions", Key: secret, Headers: headers}
		return p.Stream(ctx, q, emit)
	default:
		p, err := BuildProvider(rec, q.Model)
		if err != nil {
			return ai.Result{}, err
		}
		return p.Stream(ctx, q, emit)
	}
}

func ensureLeadingSystem(msgs []ai.Message, fallback string) []ai.Message {
	for _, m := range msgs {
		if m.Role == "system" && strings.TrimSpace(m.Content) != "" {
			return msgs
		}
	}
	return append([]ai.Message{{Role: "system", Content: fallback}}, msgs...)
}

func ensureClaudeSystem(msgs []ai.Message) []ai.Message {
	for _, m := range msgs {
		if m.Role == "system" && strings.Contains(m.Content, "Claude Code") {
			return msgs
		}
	}
	return append([]ai.Message{{Role: "system", Content: "You are Claude Code, Anthropic's official CLI for Claude."}}, msgs...)
}

func (r *Runtime) ensureSubscriptionToken(ctx context.Context, rec providerRecord, cred subscriptionCredentials) (subscriptionCredentials, error) {
	switch rec.SubType {
	case "chatgpt":
		claims := decodeJWTClaims(cred.AccessToken)
		exp, _ := claims["exp"].(float64)
		if exp != 0 && time.Now().Unix() < int64(exp)-120 {
			return cred, nil
		}
		if cred.RefreshToken == "" {
			return cred, nil // let server report 401
		}
		code, b, err := postJSONForm(ctx, "https://auth.openai.com/oauth/token", map[string]string{
			"client_id": "app_EMoamEEZ73f0CkXaXp7hrann", "grant_type": "refresh_token", "refresh_token": cred.RefreshToken,
		}, nil, nil)
		if err != nil || code != 200 {
			return cred, errors.New("ChatGPT login expired and renewal failed; sign in again in Settings > Providers")
		}
		var tok struct {
			AccessToken  string `json:"access_token"`
			RefreshToken string `json:"refresh_token"`
		}
		_ = json.Unmarshal(b, &tok)
		if tok.AccessToken != "" {
			cred.AccessToken = tok.AccessToken
			if tok.RefreshToken != "" {
				cred.RefreshToken = tok.RefreshToken
			}
			if id := chatGPTAccountID(cred.AccessToken); id != "" {
				cred.AccountID = id
			}
			if err := r.persistSubscriptionCredentials(rec.ID, cred); err != nil {
				return cred, err
			}
		}
	case "claude":
		if cred.ExpiresAt != 0 && time.Now().Unix() < cred.ExpiresAt-120 {
			return cred, nil
		}
		if cred.RefreshToken == "" {
			return cred, nil
		}
		code, b, err := postJSONForm(ctx, "https://console.anthropic.com/v1/oauth/token", map[string]string{
			"grant_type": "refresh_token", "client_id": "9d1c250a-e61b-44d9-88ed-5944d1962f5e", "refresh_token": cred.RefreshToken,
		}, nil, nil)
		if err != nil || code != 200 {
			return cred, errors.New("Claude subscription login expired; sign in again in Settings > Providers")
		}
		var tok struct {
			AccessToken  string `json:"access_token"`
			RefreshToken string `json:"refresh_token"`
			ExpiresIn    int64  `json:"expires_in"`
		}
		_ = json.Unmarshal(b, &tok)
		if tok.AccessToken != "" {
			cred.AccessToken = tok.AccessToken
			if tok.RefreshToken != "" {
				cred.RefreshToken = tok.RefreshToken
			}
			cred.ExpiresAt = time.Now().Add(time.Duration(tok.ExpiresIn) * time.Second).Unix()
			if err := r.persistSubscriptionCredentials(rec.ID, cred); err != nil {
				return cred, err
			}
		}
	}
	return cred, nil
}

func (r *Runtime) persistSubscriptionCredentials(id string, cred subscriptionCredentials) error {
	raw, _ := json.Marshal(cred)
	if err := r.providers.storeSecret(id, raw); err != nil {
		return err
	}
	r.providers.mu.Lock()
	for i := range r.providers.records {
		if r.providers.records[i].ID == id {
			r.providers.records[i].Secret = string(raw)
			r.providers.mu.Unlock()
			return nil
		}
	}
	r.providers.mu.Unlock()
	// Removal raced a refresh. Do not leave the refreshed token on disk.
	_ = r.providers.secrets.Delete(r.providers.secretKey(id))
	return errors.New("provider has been removed")
}

func subscriptionProviderForRecord(r *Runtime, rec providerRecord) ai.Provider {
	return &subscriptionProvider{runtime: r, recID: rec.ID, spec: rec.ProviderSpec}
}

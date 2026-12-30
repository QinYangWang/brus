package ai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestPKCEAndAuthorizeURL(t *testing.T) {
	verifier, challenge, err := GeneratePKCE()
	if err != nil || verifier == "" || challenge == "" {
		t.Fatalf("GeneratePKCE: %q %q %v", verifier, challenge, err)
	}
	if challenge != PKCEChallenge(verifier) {
		t.Fatal("challenge mismatch")
	}
	rfcVerifier := "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	if PKCEChallenge(rfcVerifier) != "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM" {
		t.Fatalf("RFC7636 challenge mismatch: %s", PKCEChallenge(rfcVerifier))
	}
	cfg := AnthropicOAuthClientConfig()
	raw, err := BuildOAuthAuthorizeURL(cfg, "st", challenge)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(raw)
	q := u.Query()
	if q.Get("code_challenge") != challenge || q.Get("code_challenge_method") != "S256" || q.Get("client_id") != AnthropicOAuthClientID || q.Get("code") != "true" {
		t.Fatalf("unexpected authorize params: %v", q)
	}
}

func TestOAuthExchangeAndRefresh(t *testing.T) {
	var lastBody map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&lastBody)
		w.Header().Set("Content-Type", "application/json")
		if lastBody["grant_type"] == "authorization_code" {
			_, _ = io.WriteString(w, `{"access_token":"at-1","refresh_token":"rt-1","expires_in":3600}`)
			return
		}
		_, _ = io.WriteString(w, `{"access_token":"at-2","expires_in":1800}`)
	}))
	defer srv.Close()

	cfg := OAuthClientConfig{
		ClientID: "cid", TokenURL: srv.URL, RedirectURI: "http://localhost/cb",
		HTTPClient: srv.Client(), TokenExpirySkew: time.Minute, Timeout: 5 * time.Second,
		IncludeStateInExchange: true,
	}
	ctx := context.Background()
	cred, err := ExchangeOAuthAuthorizationCode(ctx, cfg, "code-1", "st", "ver", "")
	if err != nil || cred.Access != "at-1" || cred.Refresh != "rt-1" || cred.Type != AuthTypeOAuth {
		t.Fatalf("exchange: %+v %v", cred, err)
	}
	if lastBody["state"] != "st" || lastBody["code_verifier"] != "ver" {
		t.Fatalf("exchange fields: %v", lastBody)
	}
	before := time.Now().Add(29 * time.Minute).UnixMilli()
	refreshed, err := RefreshOAuthToken(ctx, cfg, cred.Refresh)
	if err != nil || refreshed.Access != "at-2" || refreshed.Refresh != "rt-1" {
		t.Fatalf("refresh: %+v %v", refreshed, err)
	}
	if refreshed.Expires < before-5000 {
		t.Fatalf("expected expiry skew applied, got %d want >= %d", refreshed.Expires, before)
	}
}

func TestOAuthTokenErrorDoesNotLeakBody(t *testing.T) {
	const secretEcho = "my-super-secret-refresh-token"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"message":"rejected `+secretEcho+`"}`)
	}))
	defer srv.Close()
	cfg := OAuthClientConfig{ClientID: "cid", TokenURL: srv.URL, HTTPClient: srv.Client()}
	_, err := RefreshOAuthToken(context.Background(), cfg, secretEcho)
	if err == nil {
		t.Fatal("expected error")
	}
	if strings.Contains(err.Error(), secretEcho) {
		t.Fatalf("secret leaked in error: %v", err)
	}
}

func TestDeviceFlowGrantAndTokenPoll(t *testing.T) {
	var polls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/device") {
			_, _ = io.WriteString(w, `{"device_code":"dc","user_code":"ABCD-EFGH","verification_uri":"https://verify.example","expires_in":120,"interval":"0.5"}`)
			return
		}
		n := polls.Add(1)
		switch n {
		case 1:
			_, _ = io.WriteString(w, `{"error":"authorization_pending"}`)
		case 2:
			_, _ = io.WriteString(w, `{"error":"slow_down","interval":2}`)
		default:
			_, _ = io.WriteString(w, `{"access_token":"dev-at","refresh_token":"dev-rt","expires_in":3600}`)
		}
	}))
	defer srv.Close()

	grant, err := RequestDeviceCodeGrant(context.Background(), srv.Client(), srv.URL+"/device", "client", "openid")
	if err != nil || grant.UserCode != "ABCD-EFGH" || grant.Interval != 500*time.Millisecond {
		t.Fatalf("grant: %+v %v", grant, err)
	}
	ctx := context.Background()
	cfg := OAuthClientConfig{ClientID: "client", TokenURL: srv.URL + "/token"}
	r1, err := PollDeviceCodeToken(ctx, srv.Client(), cfg, grant)
	if err != nil || r1.Credential != nil || r1.SlowDown || r1.Failed {
		t.Fatalf("poll 1: %+v %v", r1, err)
	}
	r2, err := PollDeviceCodeToken(ctx, srv.Client(), cfg, grant)
	if err != nil || !r2.SlowDown || r2.IntervalSeconds != 2 {
		t.Fatalf("poll 2: %+v %v", r2, err)
	}
	r3, err := PollDeviceCodeToken(ctx, srv.Client(), cfg, grant)
	if err != nil || r3.Credential == nil || r3.Credential.Access != "dev-at" {
		t.Fatalf("poll 3: %+v %v", r3, err)
	}
}

func TestPollOAuthDeviceCodeTimingAndTimeout(t *testing.T) {
	previousSleep, previousNow := oauthSleepContext, oauthNow
	t.Cleanup(func() {
		oauthSleepContext = previousSleep
		oauthNow = previousNow
	})
	fakeNow := time.Unix(1_700_000_000, 0)
	oauthNow = func() time.Time { return fakeNow }
	var sleeps []time.Duration
	oauthSleepContext = func(ctx context.Context, d time.Duration) error {
		sleeps = append(sleeps, d)
		fakeNow = fakeNow.Add(d)
		return ctx.Err()
	}

	ctx := context.Background()
	calls := 0
	cred, err := PollOAuthDeviceCode(ctx, DevicePollOptions{
		Interval: 10 * time.Millisecond, ExpiresIn: 30 * time.Second, WaitBeforeFirstPoll: true,
		Poll: func(ctx context.Context) (DevicePollResult, error) {
			calls++
			if calls == 1 {
				return DevicePollResult{SlowDown: true}, nil
			}
			return DevicePollResult{Credential: &Credential{Access: "ok", Type: AuthTypeOAuth}}, nil
		},
	})
	if err != nil || cred == nil || cred.Access != "ok" {
		t.Fatalf("poll flow: %+v %v", cred, err)
	}
	if len(sleeps) != 2 || sleeps[0] != time.Second || sleeps[1] != 6*time.Second {
		t.Fatalf("expected interval clamp to 1s then slow_down backoff to 6s, got %v", sleeps)
	}
	sleeps = nil
	_, err = PollOAuthDeviceCode(ctx, DevicePollOptions{
		Interval: time.Second, ExpiresIn: 2500 * time.Millisecond,
		Poll: func(ctx context.Context) (DevicePollResult, error) { return DevicePollResult{}, nil },
	})
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("expected timeout error, got %v", err)
	}
	if len(sleeps) != 3 || sleeps[0] != time.Second || sleeps[1] != time.Second || sleeps[2] != 500*time.Millisecond {
		t.Fatalf("expected deadline-bounded sleeps [1s 1s 0.5s], got %v", sleeps)
	}
}

func TestConcurrentOAuthRefreshSingleFlight(t *testing.T) {
	store := NewInMemoryCredentialStore()
	var refreshes atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		refreshes.Add(1)
		time.Sleep(20 * time.Millisecond)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"access_token":"new-access","refresh_token":"new-refresh","expires_in":3600}`)
	}))
	defer srv.Close()

	_, err := store.Modify(context.Background(), "openai-codex", func(*Credential) (*Credential, error) {
		return &Credential{Type: AuthTypeOAuth, Access: "old-access", Refresh: "old-refresh", Expires: time.Now().Add(time.Second).UnixMilli()}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg := OpenAICodexOAuthClientConfig()
	cfg.TokenURL = srv.URL
	cfg.HTTPClient = srv.Client()
	oauth := NewOpenAICodexOAuth(cfg)

	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := ResolveProviderAuth(context.Background(), "openai-codex", ProviderAuth{OAuth: oauth}, store, nil, nil)
			if err != nil || res == nil || res.Auth.APIKey != "new-access" {
				t.Errorf("ResolveProviderAuth: %+v %v", res, err)
			}
		}()
	}
	wg.Wait()
	if refreshes.Load() != 1 {
		t.Fatalf("expected exactly 1 refresh under concurrency, got %d", refreshes.Load())
	}
}

func TestEnvAndAnthropicAuthResolution(t *testing.T) {
	if GetEnvAPIKey("openai", map[string]string{"OPENAI_API_KEY": "k"}) != "k" {
		t.Fatal("openai env key")
	}
	if GetEnvAPIKey("anthropic", map[string]string{AnthropicAuthTokenEnv: "tok"}) != "" {
		t.Fatal("ANTHROPIC_AUTH_TOKEN should not be returned as API key")
	}
	if GetEnvAPIKey("anthropic", map[string]string{AnthropicAuthTokenEnv: "tok", AnthropicAPIKeyEnv: "sk"}) != "sk" {
		t.Fatal("API key env should win over auth token")
	}
	auth := AnthropicAPIKeyAuth()
	res, err := ResolveProviderAuth(context.Background(), "anthropic", ProviderAuth{APIKey: auth}, nil, &AuthContext{
		Env: func(k string) string {
			if k == AnthropicAuthTokenEnv {
				return "bearer-tok"
			}
			return ""
		},
	}, nil)
	if err != nil || res == nil || res.Auth.Headers["Authorization"] != "Bearer bearer-tok" || res.Auth.APIKey != "" {
		t.Fatalf("expected bearer header auth for ANTHROPIC_AUTH_TOKEN, got %+v err=%v", res, err)
	}
	c, st := ParseAuthorizationCodeInput("https://localhost/cb?code=abc&state=xyz")
	if c != "abc" || st != "xyz" {
		t.Fatalf("code/state parse url: %q %q", c, st)
	}
	c, s := ParseAuthorizationCodeInput("abc#xyz")
	if c != "abc" || s != "xyz" {
		t.Fatalf("code#state parse: %q %q", c, s)
	}
}

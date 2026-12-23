package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/client"
	"github.com/QinYangWang/brus/durable"
	"github.com/QinYangWang/brus/internal/testutil"
)

func TestProviderEndpointsRequireOwnerAndNeverReturnSecrets(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]string{{"id": "provider-model"}}})
	}))
	defer upstream.Close()

	r, err := durable.Open(durable.Config{
		Path: ":memory:", Roots: map[string]string{"w": t.TempDir()}, Workers: 0,
		Secrets: durable.NewMemorySecretStore(),
		Engine:  agent.Engine{Providers: map[string]ai.Provider{"builtin": testutil.Offline{}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	grant := Grant{Token: "scoped-token-123456", Workspaces: []string{"w"}}
	srv := httptest.NewServer(WithGrants(r, "owner-token-123456", "observer-token-1234", []Grant{grant}))
	defer srv.Close()
	ctx := t.Context()

	var items []durable.ProviderSpec
	for _, bad := range []string{"", "observer-token-1234", grant.Token} {
		badC := client.Remote{URL: srv.URL, Token: bad}
		for path, body := range map[string]string{
			"/v1/providers/models":       `{"baseUrl":"` + upstream.URL + `","key":"k"}`,
			"/v1/providers/login/status": `{"id":"x"}`,
		} {
			rq, _ := http.NewRequestWithContext(ctx, "POST", srv.URL+path, strings.NewReader(body))
			rq.Header.Set("Authorization", "Bearer "+bad)
			rs, err := http.DefaultClient.Do(rq)
			if err != nil {
				t.Fatal(err)
			}
			rs.Body.Close()
			want := http.StatusForbidden
			if bad == "" {
				want = http.StatusUnauthorized
			}
			if rs.StatusCode != want {
				t.Fatalf("%s with token %q status=%d, want %d", path, bad, rs.StatusCode, want)
			}
		}
		if _, err := badC.Providers(ctx); err == nil {
			t.Fatalf("token %q could read providers", bad)
		}
		if _, err := badC.AddProvider(ctx, durable.ProviderInput{Name: "x", BaseURL: upstream.URL}); err == nil {
			t.Fatalf("token %q could add provider", bad)
		}
		if _, err := badC.AddSubscriptionToken(ctx, "grok", "secret-token"); err == nil {
			t.Fatalf("token %q could add subscription token", bad)
		}
	}

	const key = "sk-super-secret-key-abcdef"
	req, _ := http.NewRequestWithContext(ctx, "POST", srv.URL+"/v1/providers", bytes.NewBufferString(`{"name":"Magpie Local","baseUrl":"`+upstream.URL+`","key":"`+key+`"}`))
	req.Header.Set("Authorization", "Bearer owner-token-123456")
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("owner add status=%d", res.StatusCode)
	}
	if err := json.NewDecoder(res.Body).Decode(&items); err != nil {
		t.Fatal(err)
	}
	owner := client.Remote{URL: srv.URL, Token: "owner-token-123456"}
	items, err = owner.SetProviderModels(ctx, items[0].ID, []string{items[0].Models[0]})
	if err != nil || len(items) != 1 || len(items[0].Models) != 1 {
		t.Fatalf("owner SetProviderModels failed: %+v %v", items, err)
	}
	if _, err := (client.Remote{URL: srv.URL, Token: grant.Token}).SetProviderModels(ctx, items[0].ID, nil); err == nil {
		t.Fatal("scoped token could SetProviderModels")
	}
	encoded, _ := json.Marshal(items)
	if strings.Contains(string(encoded), key) {
		t.Fatalf("HTTP response leaked API key: %s", encoded)
	}

	// Also verify catalog route is blocked for observer.
	for _, token := range []string{"observer-token-1234", grant.Token} {
		catReq, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+"/v1/providers/catalog", nil)
		catReq.Header.Set("Authorization", "Bearer "+token)
		catRes, err := http.DefaultClient.Do(catReq)
		if err != nil {
			t.Fatal(err)
		}
		catRes.Body.Close()
		if catRes.StatusCode != http.StatusForbidden {
			t.Fatalf("catalog for %s returned %d", token, catRes.StatusCode)
		}
	}
}

type providerInfoClient struct{ client.Client }

func (providerInfoClient) Info(context.Context) (durable.Info, error) {
	return durable.Info{Models: []string{"model"}, ModelProviders: map[string]string{"model": "Private Provider"}}, nil
}

func TestInfoProviderNamesOwnerOnly(t *testing.T) {
	h := WithGrants(providerInfoClient{}, "owner", "observer", []Grant{{Token: "limited-test-grant", Workspaces: []string{"w"}}})
	for _, token := range []string{"owner", "observer", "limited-test-grant"} {
		req := httptest.NewRequest("GET", "/v1/info", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		var info durable.Info
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &info) != nil || len(info.Models) != 1 || (info.ModelProviders["model"] == "Private Provider") != (token == "owner") {
			t.Fatal(w.Code, info)
		}
	}
}

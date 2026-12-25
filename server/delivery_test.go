package server

import (
	"net/http/httptest"
	"testing"

	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/durable"
)

func TestDeliveryEndpointsPermissions(t *testing.T) {
	ws := t.TempDir()
	r, err := durable.Open(durable.Config{
		Path:   ":memory:",
		Roots:  map[string]string{"demo": ws},
		Engine: agent.Engine{Providers: map[string]ai.Provider{"m": ai.Chat{}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	owner := "owner-token-1234567890"
	observer := "observer-token-12345678"
	scopedTok := "scoped-token-1234567890"
	h := WithGrants(r, owner, observer, []Grant{{Token: scopedTok, Workspaces: []string{"demo"}}})

	// Observer cannot POST land/discard.
	req := httptest.NewRequest("POST", "/v1/sessions/missing/delivery/land", nil)
	req.Header.Set("Authorization", "Bearer "+observer)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != 403 {
		t.Fatalf("expected observer 403 on land, got %d", w.Code)
	}

	// Scoped token cannot POST land/discard.
	req = httptest.NewRequest("POST", "/v1/sessions/missing/delivery/discard", nil)
	req.Header.Set("Authorization", "Bearer "+scopedTok)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != 403 {
		t.Fatalf("expected scoped 403 on discard, got %d", w.Code)
	}

	// Owner reaches handler (409 because session has no delivery row).
	req = httptest.NewRequest("GET", "/v1/sessions/missing/delivery", nil)
	req.Header.Set("Authorization", "Bearer "+owner)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != 409 {
		t.Fatalf("expected owner 409 for missing delivery, got %d", w.Code)
	}
}

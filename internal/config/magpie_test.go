package config

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"testing"

	"github.com/QinYangWang/brus/ai"
)

func TestMagpieFreeCatalog(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer example" {
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/v1/models":
			fmt.Fprint(w, `{"data":[{"id":"z:free"},{"id":"a-free"},{"id":"b/free"},{"id":"subscription"},{"id":"paid-model"}]}`)
		case "/v1/chat/completions":
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
		default:
			w.WriteHeader(404)
		}
	}))
	defer s.Close()
	p, err := magpieProviders(s.URL+"/v1/", "example", "")
	if err != nil || len(p) != 3 || p["a-free"].Model.ID != "a-free" || p["z:free"].Model.ID != "z:free" || p["b/free"].Model.ID != "b/free" {
		t.Fatal("free model filtering failed", err)
	}
	msg, err := ai.Complete(p["a-free"].Model, ai.TranscriptContext{Messages: []ai.ChatMessage{ai.NewUserMessage("hi")}}, p["a-free"].Options)
	if err != nil || msg.Text() != "ok" {
		t.Fatal(msg.Text(), err)
	}
	pinned, err := magpieProviders(s.URL+"/v1", "example", "subscription")
	if err != nil || len(pinned) != 1 || pinned["subscription"].Model.ID != "subscription" {
		t.Fatal("explicit model missing")
	}
	if _, err = magpieProviders(s.URL+"/v1", "wrong", ""); err == nil {
		t.Fatal("unauthorized catalog")
	}
	for _, name := range []string{"BRUS_MCP", "BRUS_ROOTS", "BRUS_SKILLS", "BRUS_MODEL"} {
		t.Setenv(name, "")
	}
	t.Setenv("BRUS_DB", filepath.Join(t.TempDir(), "brus.db"))
	t.Setenv("BRUS_API", "magpie")
	t.Setenv("BRUS_ENDPOINT", s.URL+"/v1")
	t.Setenv("MAGPIE_API_KEY", "example")
	r, err := Local()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	info, err := r.Info(t.Context())
	if err != nil || !slices.Equal(info.Models, []string{"a-free", "b/free", "z:free"}) {
		t.Fatal("wrong models", err)
	}
}

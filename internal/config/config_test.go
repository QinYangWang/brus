package config

import (
	"encoding/json"
	"github.com/QinYangWang/brus/durable"
	"path/filepath"
	"testing"
)

func TestProviders(t *testing.T) {
	wsDir := t.TempDir()
	rawRoots, err := json.Marshal(map[string]string{"local": wsDir})
	if err != nil {
		t.Fatal(err)
	}
	for _, api := range []string{"chat", "responses", "anthropic", "ollama", "gemini", "deepseek", "openrouter"} {
		t.Run(api, func(t *testing.T) {
			t.Setenv("BRUS_DB", filepath.Join(t.TempDir(), "data"))
			t.Setenv("BRUS_API", api)
			t.Setenv("BRUS_MODEL", "demo")
			t.Setenv("BRUS_ENDPOINT", "")
			t.Setenv("BRUS_MCP", "")
			t.Setenv("BRUS_SKILLS", "")
			t.Setenv("BRUS_ROOTS", string(rawRoots))
			r, e := Local()
			if e != nil {
				t.Fatal(e)
			}
			defer r.Close()
			if _, e = r.Create(t.Context(), durable.Session{Workspace: "local", Model: "demo"}); e != nil {
				t.Fatal(e)
			}
		})
	}
}

func TestLocalDefaultWorkspacesEmpty(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "brus.db")
	wsDir := t.TempDir()
	t.Setenv("BRUS_DB", dbPath)
	t.Setenv("BRUS_API", "")
	t.Setenv("BRUS_MODEL", "")
	t.Setenv("BRUS_ENDPOINT", "")
	t.Setenv("BRUS_MCP", "")
	t.Setenv("BRUS_SKILLS", "")
	t.Setenv("BRUS_ROOTS", "")
	t.Setenv("MAGPIE_API_KEY", "")

	r, err := Local()
	if err != nil {
		t.Fatal(err)
	}
	info, err := r.Info(t.Context())
	if err != nil {
		r.Close()
		t.Fatal(err)
	}
	if len(info.Workspaces) != 0 {
		r.Close()
		t.Fatalf("expected empty default workspaces, got %v", info.Workspaces)
	}
	if _, err := r.AddWorkspace(t.Context(), "alpha", wsDir); err != nil {
		r.Close()
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}

	r2, err := Local()
	if err != nil {
		t.Fatal(err)
	}
	defer r2.Close()
	info2, err := r2.Info(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(info2.Workspaces) != 1 || info2.Workspaces[0] != "alpha" {
		t.Fatalf("expected persisted workspace [alpha], got %v", info2.Workspaces)
	}
}
func TestTargets(t *testing.T) {
	t.Setenv("BRUS_SERVERS", `{"office":{"URL":"http://127.0.0.1:7000","TokenEnv":"TEST_SERVER_KEY"}}`)
	t.Setenv("TEST_SERVER_KEY", "example")
	m, e := Servers()
	if e != nil || m["office"].Token != "example" {
		t.Fatal(e)
	}
	if valid("http://example.com") {
		t.Fatal("insecure URL")
	}
}

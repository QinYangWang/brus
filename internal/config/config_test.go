package config

import (
	"github.com/QinYangWang/brus/durable"
	"path/filepath"
	"testing"
)

func TestProviders(t *testing.T) {
	for _, api := range []string{"chat", "responses", "anthropic", "ollama", "gemini", "deepseek", "openrouter"} {
		t.Run(api, func(t *testing.T) {
			t.Setenv("BRUS_DB", filepath.Join(t.TempDir(), "data"))
			t.Setenv("BRUS_API", api)
			t.Setenv("BRUS_MODEL", "demo")
			t.Setenv("BRUS_ENDPOINT", "")
			t.Setenv("BRUS_MCP", "")
			t.Setenv("BRUS_SKILLS", "")
			t.Setenv("BRUS_ROOTS", "")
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

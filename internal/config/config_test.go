package config

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/QinYangWang/brus/durable"
	"github.com/QinYangWang/brus/tools"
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

func TestConfigFileDefaultBeagleAndEnvOverrides(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "brus.db")
	cfgPath := filepath.Join(dir, "config.json")
	t.Setenv("BRUS_DB", dbPath)
	t.Setenv("BRUS_CONFIG", cfgPath)
	t.Setenv("BRUS_ROOTS", "")
	t.Setenv("BRUS_MODEL", "")
	t.Setenv("BRUS_API", "")
	t.Setenv("MAGPIE_API_KEY", "")
	t.Setenv("BRUS_BEAGLE_ENABLED", "")
	t.Setenv("BRUS_BEAGLE_BLOCK_DANGEROUS", "")
	t.Setenv("BRUS_BEAGLE_MODEL", "")
	t.Setenv("BRUS_MAX_TURNS", "")

	// 1. Without any env var or config.json, Beagle defaults to enabled + blocking.
	r, err := Local()
	if err != nil {
		t.Fatal(err)
	}
	sv, err := r.Settings(t.Context())
	if err != nil || !sv.Settings.Beagle.Enabled || !sv.Settings.Beagle.BlockDangerous || sv.BeagleStatus != "rules" || sv.ConfigPath != cfgPath {
		r.Close()
		t.Fatalf("unexpected default settings view: %+v err=%v", sv, err)
	}

	// Update via runtime API and verify config.json is written.
	next := sv.Settings
	next.MaxTurns = 64
	next.Beagle.BlockDangerous = false
	if _, err := r.UpdateSettings(t.Context(), next); err != nil {
		r.Close()
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}

	// 2. Restart loads config.json automatically.
	r2, err := Local()
	if err != nil {
		t.Fatal(err)
	}
	sv2, err := r2.Settings(t.Context())
	r2.Close()
	if err != nil || sv2.Settings.MaxTurns != 64 || sv2.Settings.Beagle.BlockDangerous {
		t.Fatalf("config.json did not persist across Local() restart: %+v err=%v", sv2, err)
	}

	// 3. Explicit env vars override config.json.
	t.Setenv("BRUS_MAX_TURNS", "25")
	t.Setenv("BRUS_BEAGLE_BLOCK_DANGEROUS", "1")
	r3, err := Local()
	if err != nil {
		t.Fatal(err)
	}
	defer r3.Close()
	sv3, err := r3.Settings(t.Context())
	if err != nil || sv3.Settings.MaxTurns != 25 || !sv3.Settings.Beagle.BlockDangerous {
		t.Fatalf("env override failed: %+v err=%v", sv3, err)
	}
}

func TestLocalMinimalPiCoreToolset(t *testing.T) {
	dir := t.TempDir()
	ws := t.TempDir()
	rawRoots, _ := json.Marshal(map[string]string{"local": ws})
	t.Setenv("BRUS_DB", filepath.Join(dir, "brus.db"))
	t.Setenv("BRUS_CONFIG", filepath.Join(dir, "config.json"))
	t.Setenv("BRUS_ROOTS", string(rawRoots))
	t.Setenv("BRUS_API", "chat")
	t.Setenv("BRUS_MODEL", "demo")
	t.Setenv("BRUS_ENDPOINT", "")
	t.Setenv("BRUS_MCP", "")
	t.Setenv("BRUS_SKILLS", "")
	t.Setenv("BRUS_SHELL", "")
	t.Setenv("BRUS_DELEGATE", "0")
	t.Setenv("BRUS_ASK_USER", "0")
	t.Setenv("BRUS_COMPUTER_USE", "0")

	r, err := Local()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	// Ensure default tools.Core returns Brus's 5 minimal core tools (read, write, edit, bash, web_fetch).
	core := tools.Core(tools.CoreOptions{})
	if len(core) != 5 {
		t.Fatalf("expected 5 core tools, got %d", len(core))
	}
	for _, want := range []string{"read", "write", "edit", "bash", "web_fetch"} {
		if _, ok := core[want]; !ok {
			t.Fatalf("missing core tool %q", want)
		}
	}
}

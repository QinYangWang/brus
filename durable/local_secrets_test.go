package durable

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestLocalSecretsRestart(t *testing.T) {
	home := t.TempDir()
	for _, name := range []string{"HOME", "XDG_CONFIG_HOME", "AppData"} {
		t.Setenv(name, home)
	}
	cfg := config(t)
	cfg.ProvidersPath = filepath.Join(home, "providers.json")
	r := start(t, cfg)
	list, err := r.AddProvider(t.Context(), ProviderInput{Name: "offline", BaseURL: "https://example.invalid", Key: testProviderKey, Models: []string{"test"}})
	if err != nil {
		t.Fatal(err)
	}
	id := list[0].ID
	s := r.providers.secrets.(*localSecrets)
	file := s.file("provider/" + id)
	r.Close()
	for _, path := range []string{file, cfg.ProvidersPath, filepath.Join(s.keyDir, "master.key")} {
		b, err := readPrivate(path)
		if err != nil || len(b) == 0 || bytes.Contains(b, []byte(testProviderKey)) {
			t.Fatalf("invalid private file: %v", err)
		}
	}
	r = start(t, cfg)
	defer r.Close()
	rec, err := r.providers.resolve(t.Context(), id)
	if err != nil || rec.Secret != testProviderKey {
		t.Fatalf("resolve after restart: %v", err)
	}
	if _, err = r.RemoveProvider(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("ciphertext survived deletion")
	}
}

func TestLocalSecretsIntegrity(t *testing.T) {
	s := &localSecrets{dir: filepath.Join(t.TempDir(), "vault"), keyDir: filepath.Join(t.TempDir(), "keys")}
	value := bytes.Repeat([]byte("test"), 1024)
	for _, id := range []string{"provider/a", "provider/b"} {
		if err := s.Set(id, value); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := s.Get("provider/a"); err != nil || !bytes.Equal(got, value) {
		t.Fatal("credential round trip failed")
	}
	a, b := s.file("provider/a"), s.file("provider/b")
	raw, err := os.ReadFile(a)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(b, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Get("provider/b"); err == nil {
		t.Fatal("accepted swapped ciphertext")
	}
	raw[len(raw)-1] ^= 1
	if err = os.WriteFile(a, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Get("provider/a"); err == nil {
		t.Fatal("accepted tampered ciphertext")
	}
	if err = os.Remove(filepath.Join(s.keyDir, "master.key")); err != nil {
		t.Fatal(err)
	}
	if s.Set("provider/c", value) == nil {
		t.Fatal("regenerated lost key")
	}
}

func TestLocalSecretsPermissions(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := &localSecrets{dir: filepath.Join(root, "vault"), keyDir: filepath.Join(t.TempDir(), "keys"), roots: map[string]string{"w": root}}
	if s.Set("x", []byte("test")) == nil {
		t.Fatal("accepted workspace")
	}
	s.roots = nil
	if err = s.Set("x", []byte("test")); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if err = os.Chmod(filepath.Join(s.keyDir, "master.key"), 0644); err != nil {
			t.Fatal(err)
		}
		if _, err = s.Get("x"); err == nil {
			t.Fatal("accepted public key file")
		}
	}
}

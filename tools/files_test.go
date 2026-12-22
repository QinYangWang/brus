package tools

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBoundary(t *testing.T) {
	d := t.TempDir()
	outside := filepath.Join(t.TempDir(), "secret")
	os.WriteFile(outside, []byte("private"), 0600)
	if e := os.Symlink(outside, d+"/link"); e != nil {
		t.Skip(e)
	}
	for _, name := range []string{"read", "write", "edit"} {
		for _, path := range []string{"link", "../secret"} {
			if _, e := Files()[name].Execute(t.Context(), d, `{"path":"`+path+`","old":"private","content":"changed"}`); e == nil {
				t.Fatal(name, path)
			}
		}
	}
}

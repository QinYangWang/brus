package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAttachments(t *testing.T) {
	root := t.TempDir()
	save := func(name, data string) string {
		p := filepath.Join(root, name)
		if err := os.WriteFile(p, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	files, err := readAttachments([]string{save("one.txt", "content"), save("example.go", "package main")})
	if err != nil {
		t.Fatal(err)
	}
	prompt, err := promptText("check", files)
	if err != nil || !strings.HasSuffix(prompt, "check") || !strings.Contains(prompt, "content") || !strings.Contains(prompt, "example.go") || strings.Contains(prompt, root) {
		t.Fatal(prompt, err)
	}
	for _, path := range []string{root, save("binary", "a\x00b"), save("invalid", "\xff"), save("large", strings.Repeat("x", maxPromptBytes+1))} {
		if _, err := readAttachments([]string{path}); err == nil {
			t.Fatal("unexpected attachment", path)
		}
	}
	if _, err = promptText(strings.Repeat("a", maxPromptBytes), files); err == nil {
		t.Fatal("missing prompt size limit")
	}
}

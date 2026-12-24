package tools

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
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

func TestReadPaginationAndBinary(t *testing.T) {
	d := t.TempDir()
	fs := Files()

	// Small file returns raw content without line numbers when no pagination requested.
	small := filepath.Join(d, "small.txt")
	os.WriteFile(small, []byte("hello\nworld"), 0o600)
	got, err := fs["read"].Execute(t.Context(), d, `{"path":"small.txt"}`)
	if err != nil || got != "hello\nworld" {
		t.Fatalf("small read = %q, err=%v", got, err)
	}

	// Large file (>64 KiB, >400 lines) supports pagination via offset/limit.
	var sb strings.Builder
	for i := 1; i <= 900; i++ {
		fmt.Fprintf(&sb, "line-%04d %s\n", i, strings.Repeat("x", 90))
	}
	os.WriteFile(filepath.Join(d, "big.txt"), []byte(sb.String()), 0o600)
	page1, err := fs["read"].Execute(t.Context(), d, `{"path":"big.txt"}`)
	if err != nil || !strings.Contains(page1, "1: line-0001") || !strings.Contains(page1, "use offset/limit") {
		t.Fatalf("big read page1 unexpected: err=%v len=%d", err, len(page1))
	}
	page2, err := fs["read"].Execute(t.Context(), d, `{"path":"big.txt","offset":500,"limit":10}`)
	if err != nil || !strings.Contains(page2, "500: line-0500") || !strings.Contains(page2, "509: line-0509") || strings.Contains(page2, "510: line-0510") {
		t.Fatalf("big read page2 unexpected: %q (err=%v)", page2, err)
	}

	// Binary file rejected cleanly.
	os.WriteFile(filepath.Join(d, "bin.dat"), []byte{'a', 'b', 0, 'c'}, 0o600)
	if _, err := fs["read"].Execute(t.Context(), d, `{"path":"bin.dat"}`); err == nil {
		t.Fatal("expected binary file rejection")
	}
}

func TestListGlobGrepWriteEditUpgrades(t *testing.T) {
	d := t.TempDir()
	fs := Files()

	// write creates parent directories inside workspace.
	if _, err := fs["write"].Execute(t.Context(), d, `{"path":"pkg/sub/hello.go","content":"package sub\n// needle alpha\n// needle beta\n"}`); err != nil {
		t.Fatalf("write nested failed: %v", err)
	}
	os.WriteFile(filepath.Join(d, ".gitignore"), []byte("ignored/\n*.log\n"), 0o600)
	os.MkdirAll(filepath.Join(d, "ignored"), 0o700)
	os.WriteFile(filepath.Join(d, "ignored", "skip.go"), []byte("package ignored\n// needle skip\n"), 0o600)
	os.WriteFile(filepath.Join(d, "app.log"), []byte("needle log\n"), 0o600)
	os.WriteFile(filepath.Join(d, "binary.bin"), []byte("needle\x00bin"), 0o600)

	// list returns sorted entries with trailing / for directories.
	listed, err := fs["list"].Execute(t.Context(), d, `{"path":"."}`)
	if err != nil {
		t.Fatalf("list failed: %v", err)
	}
	if !strings.Contains(listed, "ignored/\n") || !strings.Contains(listed, "pkg/") {
		t.Fatalf("list missing dir slash markers: %q", listed)
	}

	// glob supports ** and respects .gitignore.
	globOut, err := fs["glob"].Execute(t.Context(), d, `{"path":"**/*.go"}`)
	if err != nil {
		t.Fatalf("glob failed: %v", err)
	}
	if globOut != "pkg/sub/hello.go" {
		t.Fatalf("glob = %q, want pkg/sub/hello.go", globOut)
	}

	// grep single-file mode keeps `line: text`.
	single, err := fs["grep"].Execute(t.Context(), d, `{"path":"pkg/sub/hello.go","query":"needle"}`)
	if err != nil || !strings.Contains(single, "2: // needle alpha") || !strings.Contains(single, "3: // needle beta") {
		t.Fatalf("single grep = %q, err=%v", single, err)
	}

	// grep recursive directory mode respects .gitignore, skips binary, supports regex and include.
	dirGrep, err := fs["grep"].Execute(t.Context(), d, `{"query":"needle (alpha|skip|log)","regex":true,"include":"*.go"}`)
	if err != nil {
		t.Fatalf("dir grep failed: %v", err)
	}
	if !strings.Contains(dirGrep, "pkg/sub/hello.go:2: // needle alpha") || strings.Contains(dirGrep, "ignored/") || strings.Contains(dirGrep, "app.log") || strings.Contains(dirGrep, "binary.bin") {
		t.Fatalf("dir grep unexpected: %q", dirGrep)
	}

	// edit reports match count and supports replace_all.
	if _, err := fs["edit"].Execute(t.Context(), d, `{"path":"pkg/sub/hello.go","old":"needle","content":"target"}`); err == nil || !strings.Contains(err.Error(), "found 2") {
		t.Fatalf("expected match count error, got %v", err)
	}
	if _, err := fs["edit"].Execute(t.Context(), d, `{"path":"pkg/sub/hello.go","old":"needle","content":"target","replace_all":true}`); err != nil {
		t.Fatalf("edit replace_all failed: %v", err)
	}
	updated, _ := os.ReadFile(filepath.Join(d, "pkg/sub/hello.go"))
	if strings.Contains(string(updated), "needle") || strings.Count(string(updated), "target") != 2 {
		t.Fatalf("edit replace_all content unexpected: %q", updated)
	}
}

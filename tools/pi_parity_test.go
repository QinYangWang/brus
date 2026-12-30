package tools

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/QinYangWang/brus/agent"
)

func TestBuiltinsEightSchemasAndGuidelines(t *testing.T) {
	b := Builtins(Options{})
	if len(b) != 8 {
		t.Fatalf("expected 8 built-in tools, got %d: %v", len(b), keysOf(b))
	}
	wantProps := map[string][]string{
		"read":      {"path", "offset", "limit"},
		"bash":      {"command", "timeout"},
		"edit":      {"path", "edits"},
		"write":     {"path", "content"},
		"grep":      {"pattern", "path", "glob", "ignoreCase", "literal", "context", "limit"},
		"find":      {"pattern", "path", "limit"},
		"ls":        {"path", "limit"},
		"web_fetch": {"url", "max_chars"},
	}
	for name, keys := range wantProps {
		tool := b[name]
		if tool.Name != name {
			t.Fatalf("map key %q mismatches tool.Name %q", name, tool.Name)
		}
		props, ok := tool.Parameters["properties"].(map[string]any)
		if !ok || len(props) != len(keys) {
			t.Fatalf("%s schema properties mismatch: %v", name, props)
		}
		for _, k := range keys {
			if _, ok := props[k]; !ok {
				t.Fatalf("%s schema missing property %q", name, k)
			}
		}
		if name != "web_fetch" {
			if _, hasAddProp := tool.Parameters["additionalProperties"]; hasAddProp {
				t.Fatalf("%s Pi schema must not set additionalProperties: %v", name, tool.Parameters)
			}
		}
		if name == "grep" || name == "find" || name == "ls" {
			if len(tool.Guidelines) != 0 {
				t.Fatalf("%s upstream guidelines should be empty, got %v", name, tool.Guidelines)
			}
			continue
		}
		if len(tool.Guidelines) == 0 && name != "web_fetch" {
			t.Fatalf("%s has no guidelines", name)
		}
		for _, g := range tool.Guidelines {
			if !strings.Contains(g, name) {
				t.Fatalf("%s guideline does not name the tool: %q", name, g)
			}
		}
	}
	editReq := b["edit"].Parameters["required"]
	if fmt.Sprint(editReq) != "[path edits]" {
		t.Fatalf("edit required fields = %v, want [path edits]", editReq)
	}
}

func TestBuiltinsEditSchemaAndExecution(t *testing.T) {
	ws := t.TempDir()
	writeTestFile(t, filepath.Join(ws, "sub", "crlf.txt"), "one\r\ntwo\r\nthree\r\n")
	b := Builtins(Options{})

	res := b["edit"].ExecuteCall(t.Context(), ws, `{"path":"sub/crlf.txt","edits":[{"oldText":"two","newText":"TWO"}]}`, nil)
	if res.IsError || strings.HasPrefix(res.Content, "error:") {
		t.Fatalf("edit ExecuteCall failed: %+v", res)
	}
	bb, _ := os.ReadFile(filepath.Join(ws, "sub", "crlf.txt"))
	if string(bb) != "one\r\nTWO\r\nthree\r\n" {
		t.Fatalf("CRLF not preserved: %q", string(bb))
	}
	res2, err := b["edit"].Execute(t.Context(), ws, `{"path":"sub/crlf.txt","edits":[{"oldText":"three","newText":"THREE"}]}`, nil)
	if err != nil || res2.IsError {
		t.Fatalf("edit Execute failed: %v %+v", err, res2)
	}
	det, ok := res2.Details.(EditToolDetails)
	if !ok || !strings.Contains(det.Patch, "@@ -") || det.FirstChangedLine != 3 || !strings.Contains(det.Diff, "+3 THREE") {
		t.Fatalf("unexpected edit details: %+v", res2.Details)
	}
	if _, err := b["edit"].Execute(t.Context(), ws, `{"path":"sub/crlf.txt","edits":[{"oldText":"missing-xyz","newText":"q"}]}`, nil); err == nil || !strings.Contains(err.Error(), "old text not found") {
		t.Fatalf("expected not-found error, got %v", err)
	}
	writeTestFile(t, filepath.Join(ws, "dup.txt"), "same\nsame\n")
	if _, err := b["edit"].Execute(t.Context(), ws, `{"path":"dup.txt","edits":[{"oldText":"same","newText":"x"}]}`, nil); err == nil || !strings.Contains(err.Error(), "expected 1 match, found 2") {
		t.Fatalf("expected ambiguity error, got %v", err)
	}
	if _, err := b["edit"].Execute(t.Context(), ws, `{"path":"does-not-exist.txt","edits":[{"oldText":"a","newText":"b"}]}`, nil); err == nil {
		t.Fatal("edit on missing path must fail")
	}
	wRes := b["write"].ExecuteCall(t.Context(), ws, `{"path":"deep/nested/new.txt","content":"hello"}`, nil)
	if wRes.IsError || !strings.Contains(wRes.Content, "5 bytes") {
		t.Fatalf("write failed: %+v", wRes)
	}
	for _, badTimeout := range []string{`0`, `-1`, `3000000`} {
		r := b["bash"].ExecuteCall(t.Context(), ws, `{"command":"echo x","timeout":`+badTimeout+`}`, nil)
		if !r.IsError || !strings.HasPrefix(r.Content, "error:") {
			t.Fatalf("expected error result for timeout %s, got %+v", badTimeout, r)
		}
	}
	br := b["bash"].ExecuteCall(t.Context(), ws, `{"command":"printf hi","timeout":5}`, nil)
	if br.IsError || br.Content != "hi" {
		t.Fatalf("clean bash output expected, got %+v", br)
	}
	if bdet, ok := br.Details.(BashToolDetails); !ok || bdet.ExitCode != 0 {
		t.Fatalf("bash Details missing exit code: %+v", br.Details)
	}
	failOut := b["bash"].ExecuteCall(t.Context(), ws, `{"command":"echo boom; exit 3"}`, nil)
	if !failOut.IsError || !strings.HasPrefix(failOut.Content, "error: Command exited with code 3") {
		t.Fatalf("nonzero exit result mismatch: %+v", failOut)
	}
}

func TestEditRejectsTopLevelAliases(t *testing.T) {
	ws := t.TempDir()
	writeTestFile(t, filepath.Join(ws, "a.txt"), "alpha beta\n")
	edit := Builtins(Options{})["edit"]
	props := edit.Parameters["properties"].(map[string]any)
	if len(props) != 2 || props["format"] != nil || props["oldText"] != nil || props["newText"] != nil {
		t.Fatalf("edit top-level schema must only expose path and edits: %v", props)
	}
	legacyRaw := `{"path":"a.txt","oldText":"alpha","newText":"ALPHA"}`
	if _, err := agent.ValidateToolArguments(edit, legacyRaw); err == nil {
		t.Fatal("top-level oldText/newText without edits must fail validation")
	}
	res := edit.ExecuteCall(t.Context(), ws, legacyRaw, nil)
	if !res.IsError || !strings.HasPrefix(res.Content, "error: ") {
		t.Fatalf("ExecuteCall must reject legacy top-level alias: %+v", res)
	}
	if _, err := PreviewEdit("alpha beta\n", legacyRaw); err == nil {
		t.Fatal("PreviewEdit must reject top-level oldText/newText alias")
	}
	// If both are present, top-level aliases are ignored and only edits apply.
	both := edit.ExecuteCall(t.Context(), ws, `{"path":"a.txt","oldText":"alpha","newText":"BAD","edits":[{"oldText":"beta","newText":"BETA"}]}`, nil)
	if both.IsError {
		t.Fatalf("unexpected error with extra keys: %+v", both)
	}
	disk, _ := os.ReadFile(filepath.Join(ws, "a.txt"))
	if string(disk) != "alpha BETA\n" {
		t.Fatalf("top-level alias should be ignored, got %q", string(disk))
	}
}

func TestBuiltinsAllSchemasPassAgentValidation(t *testing.T) {
	b := Builtins(Options{})
	cases := map[string][]string{
		"read":      {`{"path":"a.txt"}`, `{"path":"a.txt","offset":2,"limit":10}`},
		"bash":      {`{"command":"ls"}`, `{"command":"ls","timeout":1.5}`},
		"edit":      {`{"path":"a.txt","edits":[{"oldText":"a","newText":"b"}]}`, `{"path":"a.txt","edits":"[{\"oldText\":\"a\",\"newText\":\"b\"}]"}`},
		"write":     {`{"path":"a.txt","content":""}`},
		"grep":      {`{"pattern":"x"}`, `{"pattern":"x","path":"sub","glob":"*.go","ignoreCase":true,"literal":true,"context":2,"limit":5}`, `{"pattern":"x","limit":0}`},
		"find":      {`{"pattern":"*.go"}`, `{"pattern":"*.go","path":"sub","limit":20}`},
		"ls":        {`{}`, `{"path":"sub","limit":10}`},
		"web_fetch": {`{"url":"https://example.com"}`},
	}
	for name, raws := range cases {
		for _, raw := range raws {
			if _, err := agent.ValidateToolArguments(b[name], raw); err != nil {
				t.Fatalf("%s args %s failed schema validation: %v", name, raw, err)
			}
		}
	}
	if _, err := agent.ValidateToolArguments(b["edit"], `{"path":"a.txt"}`); err == nil {
		t.Fatal("edit {path} must fail schema validation without edits")
	}
}

func TestPiTildeAndFileURLInsideWorkspace(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix home expansion test")
	}
	ws := t.TempDir()
	writeTestFile(t, filepath.Join(ws, "note.txt"), "tilde ok\n")
	t.Setenv("HOME", ws)
	read := Builtins(Options{})["read"]
	res, err := read.Execute(t.Context(), ws, `{"path":"~/note.txt"}`, nil)
	if err != nil || !strings.Contains(res.Content, "tilde ok") {
		t.Fatalf("tilde path inside workspace failed: %q %v", res.Content, err)
	}
	urlPath := "file://" + filepath.Join(ws, "note.txt")
	res, err = read.Execute(t.Context(), ws, fmt.Sprintf(`{"path":%q}`, urlPath), nil)
	if err != nil || !strings.Contains(res.Content, "tilde ok") {
		t.Fatalf("file:// path inside workspace failed: %q %v", res.Content, err)
	}
	outsideHome := t.TempDir()
	t.Setenv("HOME", outsideHome)
	if _, err := read.Execute(t.Context(), ws, `{"path":"~/secret.txt"}`, nil); err == nil {
		t.Fatal("tilde outside workspace must stay rejected by brus boundary policy")
	}
}

func TestPiConcurrentFindAndGrepRaceRegression(t *testing.T) {
	ws := t.TempDir()
	for d := 0; d < 12; d++ {
		for f := 0; f < 10; f++ {
			writeTestFile(t, filepath.Join(ws, fmt.Sprintf("dir%02d", d), fmt.Sprintf("file%02d.go", f)), "package p\n// needle value\n")
		}
	}
	b := Builtins(Options{})
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			for n := 0; n < 4; n++ {
				if _, err := b["find"].Execute(t.Context(), ws, `{"pattern":"*.go","limit":50}`, nil); err != nil {
					t.Error(err)
					return
				}
			}
		}()
		go func() {
			defer wg.Done()
			for n := 0; n < 4; n++ {
				if _, err := b["grep"].Execute(t.Context(), ws, `{"pattern":"needle","glob":"*.go","limit":30}`, nil); err != nil {
					t.Error(err)
					return
				}
			}
		}()
	}
	wg.Wait()
}

func TestBuiltinsEndToEndExecuteCall(t *testing.T) {
	ws := t.TempDir()
	writeTestFile(t, filepath.Join(ws, "notes.txt"), "alpha\nbeta\nneedle here\ngamma\n")
	reg := Builtins(Options{})
	for k, v := range reg {
		if k != v.Name {
			t.Fatalf("registry key %q mismatches Name %q", k, v.Name)
		}
	}
	calls := []struct {
		name string
		raw  string
		want string
	}{
		{"write", `{"path":"out/new.txt","content":"hello world\n"}`, "saved"},
		{"edit", `{"path":"out/new.txt","edits":[{"oldText":"hello","newText":"hi"}]}`, "edited"},
		{"read", `{"path":"out/new.txt"}`, "hi world"},
		{"ls", `{"path":"out"}`, "new.txt"},
		{"find", `{"pattern":"*.txt","path":"out"}`, "new.txt"},
		{"grep", `{"pattern":"needle","path":"notes.txt"}`, "notes.txt:3: needle here"},
		{"bash", `{"command":"printf pi-ok"}`, "pi-ok"},
	}
	for _, tc := range calls {
		res := reg[tc.name].ExecuteCall(t.Context(), ws, tc.raw, nil)
		if res.IsError || !strings.Contains(res.Content, tc.want) {
			t.Fatalf("%s returned %+v, want substring %q", tc.name, res, tc.want)
		}
	}
}

func keysOf(m map[string]agent.Tool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func tailOf(s string) string {
	if len(s) > 200 {
		return s[len(s)-200:]
	}
	return s
}

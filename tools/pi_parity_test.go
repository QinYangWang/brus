package tools

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
)

func TestPiSevenSchemasAndGuidelines(t *testing.T) {
	pi := PiBuiltins(CoreOptions{})
	wantProps := map[string][]string{
		"read":  {"path", "offset", "limit"},
		"bash":  {"command", "timeout"},
		"edit":  {"path", "edits"},
		"write": {"path", "content"},
		"grep":  {"pattern", "path", "glob", "ignoreCase", "literal", "context", "limit"},
		"find":  {"pattern", "path", "limit"},
		"ls":    {"path", "limit"},
	}
	for name, keys := range wantProps {
		tool := pi[name]
		props, ok := tool.Schema.Parameters["properties"].(map[string]any)
		if !ok || len(props) != len(keys) {
			t.Fatalf("%s schema properties mismatch: %v", name, props)
		}
		for _, k := range keys {
			if _, ok := props[k]; !ok {
				t.Fatalf("%s schema missing property %q", name, k)
			}
		}
		if _, hasAddProp := tool.Schema.Parameters["additionalProperties"]; hasAddProp {
			t.Fatalf("%s Pi schema must not set additionalProperties: %v", name, tool.Schema.Parameters)
		}
		if name == "grep" || name == "find" || name == "ls" {
			if len(tool.Guidelines) != 0 {
				t.Fatalf("%s upstream guidelines should be empty, got %v", name, tool.Guidelines)
			}
			continue
		}
		if len(tool.Guidelines) == 0 {
			t.Fatalf("%s has no guidelines", name)
		}
		for _, g := range tool.Guidelines {
			if !strings.Contains(g, name) {
				t.Fatalf("%s guideline does not name the tool: %q", name, g)
			}
		}
	}
}

func TestPiCoreAgentArgumentValidationAndRichResults(t *testing.T) {
	ws := t.TempDir()
	writeTestFile(t, filepath.Join(ws, "sub", "crlf.txt"), "one\r\ntwo\r\nthree\r\n")
	pi := PiBuiltins(CoreOptions{})

	rawEdit, parsed, err := agentValidateForTest(pi["edit"], `{"path":"sub/crlf.txt","oldText":"two","newText":"TWO"}`)
	if err != nil {
		t.Fatalf("legacy top-level oldText validation failed: %v", err)
	}
	if _, ok := parsed["edits"]; !ok {
		t.Fatalf("PrepareArguments should normalize edits: %v", parsed)
	}
	eng := agent.Engine{Tools: pi}
	msg := eng.Invoke(t.Context(), ws, ai.Call{Function: ai.Function{Name: "edit", Arguments: rawEdit}}, true)
	if strings.HasPrefix(msg.Content, "error:") {
		t.Fatalf("validated edit failed: %s", msg.Content)
	}
	b, _ := os.ReadFile(filepath.Join(ws, "sub", "crlf.txt"))
	if string(b) != "one\r\nTWO\r\nthree\r\n" {
		t.Fatalf("CRLF not preserved: %q", string(b))
	}
	rich, err := pi["edit"].ExecuteRich(t.Context(), ws, `{"path":"sub/crlf.txt","oldText":"three","newText":"THREE"}`, nil)
	if err != nil {
		t.Fatal(err)
	}
	det, ok := rich.Details.(EditToolDetails)
	if !ok || !strings.Contains(det.Patch, "@@ -") || det.FirstChangedLine != 3 {
		t.Fatalf("unexpected edit details: %+v", rich.Details)
	}
	if _, err := pi["edit"].Execute(t.Context(), ws, `{"path":"sub/crlf.txt","oldText":"missing-xyz","newText":"q"}`); err == nil || !strings.Contains(err.Error(), "old text not found") {
		t.Fatalf("expected not-found error, got %v", err)
	}
	writeTestFile(t, filepath.Join(ws, "dup.txt"), "same\nsame\n")
	if _, err := pi["edit"].Execute(t.Context(), ws, `{"path":"dup.txt","oldText":"same","newText":"x"}`); err == nil || !strings.Contains(err.Error(), "expected 1 match, found 2") {
		t.Fatalf("expected ambiguity error, got %v", err)
	}
	if _, err := pi["edit"].Execute(t.Context(), ws, `{"path":"does-not-exist.txt","oldText":"a","newText":"b"}`); err == nil {
		t.Fatal("edit on missing path must fail")
	}
	wOut, err := pi["write"].Execute(t.Context(), ws, `{"path":"deep/nested/new.txt","content":"hello"}`)
	if err != nil || !strings.Contains(wOut, "5 bytes") {
		t.Fatalf("write byte count missing: %q err=%v", wOut, err)
	}
	for _, badTimeout := range []string{`0`, `-1`, `3000000`} {
		if _, err := pi["bash"].Execute(t.Context(), ws, `{"command":"echo x","timeout":`+badTimeout+`}`); err == nil {
			t.Fatalf("expected invalid timeout error for %s", badTimeout)
		}
	}
	br, err := pi["bash"].ExecuteRich(t.Context(), ws, `{"command":"printf hi","timeout":5}`, nil)
	if err != nil || br.Text != "hi" {
		t.Fatalf("clean bash rich output expected, got %q err=%v", br.Text, err)
	}
	bdet, ok := br.Details.(BashToolDetails)
	if !ok || bdet.ExitCode != 0 {
		t.Fatalf("bash Details missing exit code: %+v", br.Details)
	}
	failOut, err := pi["bash"].ExecuteRich(t.Context(), ws, `{"command":"echo boom; exit 3"}`, nil)
	if err != nil || !failOut.IsError || !strings.HasPrefix(failOut.Text, "error: Command exited with code 3") {
		t.Fatalf("nonzero exit rich result mismatch: %+v err=%v", failOut, err)
	}
}

func TestPiAllSchemasPassAgentValidation(t *testing.T) {
	pi := PiBuiltins(CoreOptions{})
	cases := map[string][]string{
		"read":  {`{"path":"a.txt"}`, `{"path":"a.txt","offset":2,"limit":10}`},
		"bash":  {`{"command":"ls"}`, `{"command":"ls","timeout":1.5}`},
		"edit":  {`{"path":"a.txt","edits":[{"oldText":"a","newText":"b"}]}`, `{"path":"a.txt","oldText":"a","newText":"b"}`, `{"path":"a.txt","edits":"[{\"oldText\":\"a\",\"newText\":\"b\"}]"}`},
		"write": {`{"path":"a.txt","content":""}`},
		"grep":  {`{"pattern":"x"}`, `{"pattern":"x","path":"sub","glob":"*.go","ignoreCase":true,"literal":true,"context":2,"limit":5}`},
		"find":  {`{"pattern":"*.go"}`, `{"pattern":"*.go","path":"sub","limit":20}`},
		"ls":    {`{}`, `{"path":"sub","limit":10}`},
	}
	for name, raws := range cases {
		for _, raw := range raws {
			if _, err := agent.ValidateToolArguments(pi[name], raw); err != nil {
				t.Fatalf("%s args %s failed schema validation: %v", name, raw, err)
			}
		}
	}
	if _, err := agent.ValidateToolArguments(pi["edit"], `{"path":"a.txt"}`); err == nil {
		t.Fatal("edit {path} must fail schema validation without edits or oldText/newText")
	}
}

func TestPiTildeAndFileURLInsideWorkspace(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix home expansion test")
	}
	ws := t.TempDir()
	writeTestFile(t, filepath.Join(ws, "note.txt"), "tilde ok\n")
	t.Setenv("HOME", ws)
	pi := PiBuiltins(CoreOptions{})
	out, err := pi["read"].Execute(t.Context(), ws, `{"path":"~/note.txt"}`)
	if err != nil || !strings.Contains(out, "tilde ok") {
		t.Fatalf("tilde path inside workspace failed: %q %v", out, err)
	}
	urlPath := "file://" + filepath.Join(ws, "note.txt")
	if out, err := pi["read"].Execute(t.Context(), ws, fmt.Sprintf(`{"path":%q}`, urlPath)); err != nil || !strings.Contains(out, "tilde ok") {
		t.Fatalf("file:// path inside workspace failed: %q %v", out, err)
	}
	outsideHome := t.TempDir()
	t.Setenv("HOME", outsideHome)
	if _, err := pi["read"].Execute(t.Context(), ws, `{"path":"~/secret.txt"}`); err == nil {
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
	pi := PiBuiltins(CoreOptions{})
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			for n := 0; n < 4; n++ {
				if _, err := pi["find"].Execute(t.Context(), ws, `{"pattern":"*.go","limit":50}`); err != nil {
					t.Error(err)
					return
				}
			}
		}()
		go func() {
			defer wg.Done()
			for n := 0; n < 4; n++ {
				if _, err := pi["grep"].Execute(t.Context(), ws, `{"pattern":"needle","glob":"*.go","limit":30}`); err != nil {
					t.Error(err)
					return
				}
			}
		}()
	}
	wg.Wait()
}

func agentValidateForTest(tool agent.Tool, raw string) (string, map[string]any, error) {
	validated, err := agent.ValidateToolArguments(tool, raw)
	if err != nil {
		return "", nil, err
	}
	b, err := json.Marshal(validated)
	if err != nil {
		return "", nil, err
	}
	return string(b), validated, nil
}

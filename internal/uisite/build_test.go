package uisite

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExtractAPIGroupsEnumsPerPackage(t *testing.T) {
	root, err := FindRoot(".")
	if err != nil {
		t.Fatal(err)
	}
	out, err := extractAPI(root, []string{"ButtonProps", "PromptOptions", "InputProps"})
	if err != nil {
		t.Fatal(err)
	}
	if len(out["ButtonProps"]) == 0 || len(out["PromptOptions"]) == 0 || len(out["InputProps"]) == 0 {
		t.Fatalf("missing extracted structs: %v", out)
	}
	var bp StructDoc
	for _, s := range out["ButtonProps"] {
		if s.PkgPath == "components/action" {
			bp = s
		}
	}
	foundVariant := false
	for _, f := range bp.Fields {
		if f.Name == "Variant" {
			foundVariant = true
			if len(f.Values) == 0 || f.Values[0] != "Primary" {
				t.Fatalf("expected ButtonVariant enum values, got %v", f.Values)
			}
		}
	}
	if !foundVariant {
		t.Fatal("ButtonProps.Variant not found")
	}
}

func TestBuildExportsSubpathSafeSite(t *testing.T) {
	out := filepath.Join(t.TempDir(), "dist")
	res, err := Build(Options{RootDir: ".", OutDir: out, SiteURL: "https://qinyangwang.github.io/brus"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Demos == 0 || res.WasmSize < 1024*1024 {
		t.Fatalf("unexpected build result: %+v", res)
	}
	for _, p := range []string{
		"index.html", "styles.css", "site.js", "catalog.js", "llms.txt",
		"mygo/index.html", "mygo/wasm_exec.js", filepath.ToSlash(filepath.Join("mygo", res.WasmName)),
		filepath.Join(resOutSlug(), "index.html"), "skills/brus-ui.md",
	} {
		if _, err := os.Stat(filepath.Join(out, p)); err != nil {
			t.Fatalf("missing output file %s: %v", p, err)
		}
	}
	preview, _ := os.ReadFile(filepath.Join(out, "mygo", "index.html"))
	if !strings.Contains(string(preview), res.WasmName) || strings.Contains(string(preview), "src=\"/mygo") || !strings.Contains(string(preview), "DecompressionStream('gzip')") {
		t.Fatalf("preview HTML not relative-safe or missing gzip loader")
	}
	wasmFile, err := os.ReadFile(filepath.Join(out, "mygo", res.WasmName))
	if err != nil || len(wasmFile) < 2 || wasmFile[0] != 0x1f || wasmFile[1] != 0x8b {
		t.Fatalf("wasm file must be gzip precompressed")
	}
	home, _ := os.ReadFile(filepath.Join(out, "index.html"))
	if strings.Contains(string(home), "src=\"/mygo") || !strings.Contains(string(home), "src=\"./mygo/") {
		t.Fatalf("home iframe src should be relative")
	}
}

func resOutSlug() string { return "button" }

package uisite

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html/template"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/QinYangWang/brus/internal/uicatalog"
)

//go:embed static
var contentFS embed.FS

const defaultRepo = "QinYangWang/brus"

type Options struct {
	RootDir  string
	OutDir   string
	SiteURL  string
	DevServe bool
}

type Result struct {
	Demos    int
	WasmName string
	WasmSize int64
	OutDir   string
}

type NavItem struct {
	Slug, Name, Summary string
	Active              bool
}

type NavGroup struct {
	Category string
	Items    []NavItem
	Cards    []NavItem
}

type StructView struct {
	StructDoc
	SourceURL string
}

type pageData struct {
	Title, Description, TopbarLabel string
	RootRel, ReloadPath             string
	PreviewHref                     string
	Demo                            uicatalog.Demo
	Prev, Next                      *uicatalog.Demo
	API                             []StructView
	FirstSlug                       string
	NavGroups                       []NavGroup
	SiteURL                         string
}

func FindRoot(start string) (string, error) {
	abs, err := filepath.Abs(start)
	if err != nil {
		return "", err
	}
	for {
		gm := filepath.Join(abs, "go.mod")
		if b, err := os.ReadFile(gm); err == nil && strings.Contains(string(b), "module github.com/QinYangWang/brus") {
			return abs, nil
		}
		parent := filepath.Dir(abs)
		if parent == abs {
			return "", fmt.Errorf("brus go.mod not found above %s", start)
		}
		abs = parent
	}
}

func Build(opts Options) (Result, error) {
	root, err := FindRoot(opts.RootDir)
	if err != nil {
		return Result{}, err
	}
	outAbs, err := filepath.Abs(opts.OutDir)
	if err != nil {
		return Result{}, err
	}
	siteURL := strings.TrimRight(opts.SiteURL, "/")
	if siteURL == "" {
		siteURL = "https://qinyangwang.github.io/brus"
	}
	parentDir := filepath.Dir(outAbs)
	if err := os.MkdirAll(parentDir, 0755); err != nil {
		return Result{}, err
	}
	staging, err := os.MkdirTemp(parentDir, ".brus-site-*")
	if err != nil {
		return Result{}, err
	}
	defer os.RemoveAll(staging)

	wasmName, wasmSize, err := buildWasm(root, filepath.Join(staging, "mygo"))
	if err != nil {
		return Result{}, err
	}

	demos := uicatalog.All()
	allNames := map[string]bool{}
	for _, d := range demos {
		for _, n := range d.API {
			allNames[n] = true
		}
	}
	var reqNames []string
	for n := range allNames {
		reqNames = append(reqNames, n)
	}
	structs, err := extractAPI(root, reqNames)
	if err != nil {
		return Result{}, err
	}

	tmpl, err := template.ParseFS(contentFS, "static/partials.html", "static/home.html", "static/component.html")
	if err != nil {
		return Result{}, err
	}
	previewTmpl, err := template.ParseFS(contentFS, "static/preview.html")
	if err != nil {
		return Result{}, err
	}

	navGroups := buildNavGroups(demos, "")

	homeData := pageData{
		Title:       "Brus UI Components — Pure-Go MyGo Components",
		Description: "Interactive showcase of Brus MyGo UI components running natively in WebAssembly.",
		TopbarLabel: "Overview", RootRel: "", NavGroups: navGroups, SiteURL: siteURL, FirstSlug: demos[0].Slug,
	}
	if opts.DevServe {
		homeData.ReloadPath = "./__brus_events"
	}
	if err := writeTemplate(filepath.Join(staging, "index.html"), tmpl, "home.html", homeData); err != nil {
		return Result{}, err
	}

	for i := range demos {
		d := demos[i]
		slugDir := filepath.Join(staging, d.Slug)
		if err := os.MkdirAll(slugDir, 0755); err != nil {
			return Result{}, err
		}
		var prev, next *uicatalog.Demo
		if i > 0 {
			prev = &demos[i-1]
		}
		if i+1 < len(demos) {
			next = &demos[i+1]
		}
		var api []StructView
		for _, name := range d.API {
			for _, sd := range structs[name] {
				api = append(api, StructView{StructDoc: sd, SourceURL: githubSourceURL(defaultRepo, sd.SourcePath, sd.Line)})
			}
		}
		pd := pageData{
			Title:       d.Name + " — Brus UI Components",
			Description: d.Summary,
			TopbarLabel: d.Name, RootRel: "../", NavGroups: buildNavGroups(demos, d.Slug),
			Demo: d, Prev: prev, Next: next, API: api,
			PreviewHref: "../mygo/?demo=" + d.Slug,
			SiteURL:     siteURL,
		}
		if opts.DevServe {
			pd.ReloadPath = "../__brus_events"
		}
		if err := writeTemplate(filepath.Join(slugDir, "index.html"), tmpl, "component.html", pd); err != nil {
			return Result{}, err
		}
	}
	if err := writeCatalogJS(filepath.Join(staging, "catalog.js"), tmpl, demos, structs); err != nil {
		return Result{}, err
	}

	reloadURL := ""
	if opts.DevServe {
		reloadURL = "../__brus_events"
	}
	if err := writeTemplate(filepath.Join(staging, "mygo", "index.html"), previewTmpl, "preview.html", struct {
		WasmFile  string
		ReloadURL string
	}{wasmName, reloadURL}); err != nil {
		return Result{}, err
	}

	for _, asset := range []string{"styles.css", "site.js"} {
		b, err := fs.ReadFile(contentFS, "static/"+asset)
		if err != nil {
			return Result{}, err
		}
		if err := os.WriteFile(filepath.Join(staging, asset), b, 0644); err != nil {
			return Result{}, err
		}
	}
	if err := writeLLMFiles(staging, siteURL, demos); err != nil {
		return Result{}, err
	}
	if err := write404(staging); err != nil {
		return Result{}, err
	}

	backup := outAbs + ".prev"
	_ = os.RemoveAll(backup)
	if _, err := os.Stat(outAbs); err == nil {
		if err := os.Rename(outAbs, backup); err != nil {
			return Result{}, err
		}
	}
	if err := os.Rename(staging, outAbs); err != nil {
		if _, statErr := os.Stat(backup); statErr == nil {
			_ = os.Rename(backup, outAbs)
		}
		return Result{}, err
	}
	_ = os.RemoveAll(backup)
	return Result{Demos: len(demos), WasmName: wasmName, WasmSize: wasmSize, OutDir: outAbs}, nil
}

func buildNavGroups(demos []uicatalog.Demo, activeSlug string) []NavGroup {
	byCat := map[string][]uicatalog.Demo{}
	for _, d := range demos {
		byCat[d.Category] = append(byCat[d.Category], d)
	}
	var groups []NavGroup
	for _, cat := range uicatalog.Categories() {
		list := byCat[cat]
		if len(list) == 0 {
			continue
		}
		g := NavGroup{Category: cat}
		for _, d := range list {
			it := NavItem{Slug: d.Slug, Name: d.Name, Summary: d.Summary, Active: d.Slug == activeSlug}
			g.Items = append(g.Items, it)
			g.Cards = append(g.Cards, it)
		}
		groups = append(groups, g)
	}
	return groups
}

func buildWasm(root, outDir string) (string, int64, error) {
	if err := os.MkdirAll(outDir, 0755); err != nil {
		return "", 0, err
	}
	tmp := filepath.Join(outDir, ".catalog-build.wasm")
	cmd := exec.Command("go", "build", "-tags", "mygo_noinspector", "-trimpath", "-ldflags=-s -w", "-o", tmp, "./internal/uicatalog/wasm")
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm", "CGO_ENABLED=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", 0, fmt.Errorf("wasm build failed: %w\n%s", err, out)
	}
	b, err := os.ReadFile(tmp)
	if err != nil {
		return "", 0, err
	}
	if err := os.Remove(tmp); err != nil {
		return "", 0, err
	}
	sum := sha256.Sum256(b)
	name := "catalog." + hex.EncodeToString(sum[:])[:12] + ".wasm"
	var packed bytes.Buffer
	gz, err := gzip.NewWriterLevel(&packed, gzip.DefaultCompression)
	if err != nil {
		return "", 0, err
	}
	if _, err := gz.Write(b); err != nil {
		return "", 0, err
	}
	if err := gz.Close(); err != nil {
		return "", 0, err
	}
	if err := os.WriteFile(filepath.Join(outDir, name), packed.Bytes(), 0644); err != nil {
		return "", 0, err
	}
	gorootCmd := exec.Command("go", "env", "GOROOT")
	gorootCmd.Dir = root
	gb, err := gorootCmd.Output()
	if err != nil {
		return "", 0, err
	}
	wasmExec := filepath.Join(strings.TrimSpace(string(gb)), "lib", "wasm", "wasm_exec.js")
	src, err := os.ReadFile(wasmExec)
	if err != nil {
		return "", 0, fmt.Errorf("read wasm_exec.js: %w", err)
	}
	if err := os.WriteFile(filepath.Join(outDir, "wasm_exec.js"), src, 0644); err != nil {
		return "", 0, err
	}
	return name, int64(packed.Len()), nil
}

func writeTemplate(path string, t *template.Template, name string, data any) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return t.ExecuteTemplate(f, name, data)
}

type catalogEntry struct {
	Slug      string `json:"slug"`
	Name      string `json:"name"`
	Category  string `json:"category"`
	Summary   string `json:"summary"`
	Code      string `json:"code"`
	Height    int    `json:"height"`
	APIHTML   string `json:"apiHTML"`
	PagerHTML string `json:"pagerHTML"`
}

func writeCatalogJS(path string, t *template.Template, demos []uicatalog.Demo, structs map[string][]StructDoc) error {
	entries := map[string]catalogEntry{}
	for i := range demos {
		d := demos[i]
		var prev, next *uicatalog.Demo
		if i > 0 {
			prev = &demos[i-1]
		}
		if i+1 < len(demos) {
			next = &demos[i+1]
		}
		var api []StructView
		for _, name := range d.API {
			for _, sd := range structs[name] {
				api = append(api, StructView{StructDoc: sd, SourceURL: githubSourceURL(defaultRepo, sd.SourcePath, sd.Line)})
			}
		}
		pd := pageData{RootRel: "../", API: api, Prev: prev, Next: next}
		var apiBuf, pagerBuf bytes.Buffer
		if err := t.ExecuteTemplate(&apiBuf, "apiTables", pd); err != nil {
			return err
		}
		if err := t.ExecuteTemplate(&pagerBuf, "pager", pd); err != nil {
			return err
		}
		entries[d.Slug] = catalogEntry{
			Slug: d.Slug, Name: d.Name, Category: d.Category, Summary: d.Summary, Code: d.Code,
			Height: d.Height, APIHTML: apiBuf.String(), PagerHTML: pagerBuf.String(),
		}
	}
	raw, err := json.Marshal(entries)
	if err != nil {
		return err
	}
	return os.WriteFile(path, append([]byte("window.__brusCatalog = "), append(raw, ';', '\n')...), 0644)
}

func write404(staging string) error {
	return os.WriteFile(filepath.Join(staging, "404.html"), []byte(`<!doctype html><meta charset="utf-8"><title>Not found</title><script>location.replace('./')</script><a href="./">Back to Brus UI</a>`), 0644)
}

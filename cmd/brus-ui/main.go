package main

import (
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/QinYangWang/brus/internal/uisite"
)

func main() {
	exportDir := flag.String("export", "", "export static site to this directory and exit")
	addr := flag.String("addr", "127.0.0.1:8765", "local preview server listen address")
	siteURL := flag.String("site-url", "https://qinyangwang.github.io/brus", "public base URL used in generated llms.txt and skills reference")
	flag.Parse()

	root, err := uisite.FindRoot(".")
	if err != nil {
		log.Fatal(err)
	}
	if *exportDir != "" {
		start := time.Now()
		res, err := uisite.Build(uisite.Options{RootDir: root, OutDir: *exportDir, SiteURL: *siteURL})
		if err != nil {
			log.Fatal(err)
		}
		fmt.Printf("Exported %d component pages to %s (wasm %s, %.1f MB, %s)\n",
			res.Demos, res.OutDir, res.WasmName, float64(res.WasmSize)/(1024*1024), time.Since(start).Round(time.Millisecond))
		return
	}

	if err := serve(root, *addr, *siteURL); err != nil {
		log.Fatal(err)
	}
}

func serve(root, addr, siteURL string) error {
	workDir, err := os.MkdirTemp("", "brus-ui-dev-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(workDir)

	var currentDir atomic.Value
	var currentHash atomic.Value
	currentDir.Store("")
	currentHash.Store("init")

	var mu sync.Mutex
	clients := map[chan string]bool{}
	broadcast := func(msg string) {
		mu.Lock()
		defer mu.Unlock()
		for ch := range clients {
			select {
			case ch <- msg:
			default:
			}
		}
	}

	var buildSeq int
	var buildMu sync.Mutex
	rebuild := func() {
		buildMu.Lock()
		defer buildMu.Unlock()
		buildSeq++
		out := filepath.Join(workDir, fmt.Sprintf("v%d", buildSeq))
		start := time.Now()
		res, err := uisite.Build(uisite.Options{RootDir: root, OutDir: out, SiteURL: siteURL, DevServe: true})
		if err != nil {
			log.Printf("rebuild failed: %v", err)
			return
		}
		prev := currentDir.Load().(string)
		currentDir.Store(res.OutDir)
		currentHash.Store(res.WasmName)
		broadcast(fmt.Sprintf(`{"type":"built","id":%q}`, res.WasmName))
		fmt.Printf("Built %d pages (%s) in %s -> http://%s/\n", res.Demos, res.WasmName, time.Since(start).Round(time.Millisecond), addr)
		if prev != "" {
			_ = os.RemoveAll(prev)
		}
	}
	rebuild()
	if currentDir.Load().(string) == "" {
		return fmt.Errorf("initial site build failed")
	}

	lastSig := treeSignature(root)
	go func() {
		ticker := time.NewTicker(700 * time.Millisecond)
		defer ticker.Stop()
		var timer *time.Timer
		for range ticker.C {
			sig := treeSignature(root)
			if sig == lastSig {
				continue
			}
			lastSig = sig
			if timer != nil {
				timer.Stop()
			}
			timer = time.AfterFunc(450*time.Millisecond, rebuild)
		}
	}()

	mux := http.NewServeMux()
	mux.HandleFunc("/__brus_events", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		fl, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "streaming unsupported", http.StatusInternalServerError)
			return
		}
		ch := make(chan string, 8)
		mu.Lock()
		clients[ch] = true
		mu.Unlock()
		defer func() {
			mu.Lock()
			delete(clients, ch)
			mu.Unlock()
		}()
		fmt.Fprintf(w, "data: {\"type\":\"built\",\"id\":%q}\n\n", currentHash.Load().(string))
		fl.Flush()
		for {
			select {
			case msg := <-ch:
				fmt.Fprintf(w, "data: %s\n\n", msg)
				fl.Flush()
			case <-r.Context().Done():
				return
			}
		}
	})
	mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" && !strings.HasPrefix(r.URL.Path, "/mygo/") && strings.HasSuffix(r.URL.Path, "/index.html") {
			http.NotFound(w, r)
			return
		}
		dir := currentDir.Load().(string)
		h := http.FileServer(http.Dir(dir))
		h.ServeHTTP(w, r)
	}))

	return http.ListenAndServe(addr, mux)
}

func treeSignature(root string) string {
	h := sha256.New()
	for _, sub := range []string{"components", filepath.Join("internal", "uicatalog")} {
		base := filepath.Join(root, sub)
		_ = filepath.WalkDir(base, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") {
				return nil
			}
			if info, err := d.Info(); err == nil {
				fmt.Fprintf(h, "%s:%d:%d\n", path, info.ModTime().UnixNano(), info.Size())
			}
			return nil
		})
	}
	return hex.EncodeToString(h.Sum(nil))
}

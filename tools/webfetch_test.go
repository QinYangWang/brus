package tools

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/QinYangWang/brus/agent"
)

func TestWebFetchSchemaAndSafetyPolicy(t *testing.T) {
	wf := WebFetch()
	if wf.Name != "web_fetch" {
		t.Fatalf("unexpected name %q", wf.Name)
	}
	if wf.Replay != agent.Safe {
		t.Fatalf("expected agent.Safe replay policy, got %v", wf.Replay)
	}
	props := wf.Parameters["properties"].(map[string]any)
	if len(props) != 2 {
		t.Fatalf("expected minimal 2-field schema (url, max_chars), got %v", props)
	}
	if _, ok := props["url"]; !ok {
		t.Fatal("missing url property")
	}
	if _, ok := props["max_chars"]; !ok {
		t.Fatal("missing max_chars property")
	}

	// Gate fast-paths allow web_fetch without calling a model judge.
	g := NewBeagleGate(nil, BeagleGateOptions{Enabled: true, BlockDangerous: true})
	if res := g(t.Context(), agent.ToolGateInput{ToolName: "web_fetch", Arguments: `{"url":"https://example.com"}`}); res.Decision != agent.GateAllow {
		t.Fatalf("expected Beagle fast-path allow for web_fetch, got %+v", res)
	}
}

func TestWebFetchSSRFBlocks(t *testing.T) {
	wf := WebFetch()
	blocked := []string{
		`file:///etc/passwd`,
		`ftp://example.com/file`,
		`http://user:pass@example.com/`,
		`http://127.0.0.1:8080/`,
		`http://localhost:3425/v1/models`,
		`http://169.254.169.254/latest/meta-data/`,
		`http://10.0.0.1/`,
		`http://[::1]/`,
		`http://[::ffff:127.0.0.1]/`,
	}
	for _, raw := range blocked {
		res := wf.ExecuteCall(t.Context(), t.TempDir(), `{"url":"`+raw+`"}`, nil)
		if !res.IsError {
			t.Fatalf("expected SSRF/scheme block for %q", raw)
		}
	}

	// Redirect to loopback must also be rejected.
	if err := validateWebFetchURL(mustParseURL(t, "http://127.0.0.1/secret"), false); err == nil {
		t.Fatal("expected loopback redirect target blocked")
	}
}

func mustParseURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestWebFetchExtractsHTMLAndTruncates(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/html":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<!doctype html><html><head><title>Claude &amp; Ship</title><style>.x{color:red}</style><script>alert(1)</script></head><body><nav>Home | Docs</nav><main><h1>Overview</h1><p>First paragraph &lt;ok&gt;.</p><p>` + strings.Repeat("x", 4500) + `</p></main><footer>Copyright</footer></body></html>`))
		case "/md":
			w.Header().Set("Content-Type", "text/markdown")
			_, _ = w.Write([]byte("# Hello\n\nClean markdown body.\n"))
		case "/pdf":
			w.Header().Set("Content-Type", "application/pdf")
			_, _ = w.Write([]byte("%PDF-1.4"))
		case "/missing":
			http.NotFound(w, r)
		case "/redir":
			http.Redirect(w, r, "/md", http.StatusFound)
		}
	}))
	defer srv.Close()

	wf := webFetchTool(srv.Client(), true)

	// 1. HTML extraction + rune truncation (max_chars=1000).
	res, err := wf.Execute(t.Context(), t.TempDir(), `{"url":"`+srv.URL+`/html","max_chars":1000}`, nil)
	if err != nil {
		t.Fatalf("html fetch failed: %v", err)
	}
	got := res.Content
	for _, want := range []string{"Title: Claude & Ship", "Overview", "First paragraph <ok>.", "[truncated "} {
		if !strings.Contains(got, want) {
			t.Fatalf("html output missing %q:\n%s", want, got)
		}
	}
	for _, drop := range []string{"alert(1)", "color:red", "Home | Docs", "Copyright"} {
		if strings.Contains(got, drop) {
			t.Fatalf("html output leaked noise %q:\n%s", drop, got)
		}
	}
	if !utf8.ValidString(got) {
		t.Fatal("truncated output is invalid UTF-8")
	}

	// 2. Markdown pass-through.
	md, err := wf.Execute(t.Context(), t.TempDir(), `{"url":"`+srv.URL+`/md"}`, nil)
	if err != nil || !strings.Contains(md.Content, "# Hello\n\nClean markdown body.") {
		t.Fatalf("markdown fetch unexpected: %q err=%v", md.Content, err)
	}

	// 3. Binary content-type rejected.
	if _, err := wf.Execute(t.Context(), t.TempDir(), `{"url":"`+srv.URL+`/pdf"}`, nil); err == nil || !strings.Contains(err.Error(), "binary") {
		t.Fatalf("expected binary rejection, got %v", err)
	}

	// 4. Non-2xx returns HTTP error.
	if _, err := wf.Execute(t.Context(), t.TempDir(), `{"url":"`+srv.URL+`/missing"}`, nil); err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("expected 404 error, got %v", err)
	}

	// 5. Redirect works when target is permitted.
	rd, err := wf.Execute(t.Context(), t.TempDir(), `{"url":"`+srv.URL+`/redir"}`, nil)
	if err != nil || !strings.Contains(rd.Content, "Clean markdown body.") {
		t.Fatalf("redirect fetch unexpected: %q err=%v", rd.Content, err)
	}
}

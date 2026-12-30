package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/QinYangWang/brus/agent"
)

const (
	defaultWebFetchChars = 12000
	minWebFetchChars     = 1000
	maxWebFetchChars     = 24000
	maxWebFetchBytes     = 2 << 20 // 2 MiB
	maxWebFetchRedirects = 5
)

var (
	reHTMLComment   = regexp.MustCompile(`(?s)<!--.*?-->`)
	reHTMLDropBlock = regexp.MustCompile(`(?is)<(script|style|noscript|svg|nav|footer|iframe)(\s[^>]*)?>.*?</(script|style|noscript|svg|nav|footer|iframe)>`)
	reHTMLTitle     = regexp.MustCompile(`(?is)<title(?:\s[^>]*)?>(.*?)</title>`)
	reHTMLBlockTag  = regexp.MustCompile(`(?is)</?(?:h[1-6]|p|div|li|tr|br|pre|blockquote|section|article|header|main|hr)(?:\s[^>]*)?/?>`)
	reHTMLTag       = regexp.MustCompile(`(?s)<[^>]+>`)
	reMultiSpace    = regexp.MustCompile(`[ \t\f\v]+`)
	reMultiNewline  = regexp.MustCompile(`\n{3,}`)
)

// WebFetch fetches an HTTP/HTTPS URL and returns readable text or markdown
// with strict SSRF protection (blocking private, loopback, link-local, and
// non-HTTP/HTTPS targets including across DNS resolution and redirects).
func WebFetch() agent.Tool {
	return webFetchTool(nil, false)
}

func webFetchTool(customClient *http.Client, allowPrivate bool) agent.Tool {
	type webFetchArgs struct {
		URL      string `json:"url"`
		MaxChars int    `json:"max_chars"`
	}

	client := customClient
	if client == nil {
		dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
		transport := &http.Transport{
			Proxy: http.ProxyFromEnvironment,
			DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				if allowPrivate {
					return dialer.DialContext(ctx, network, addr)
				}
				host, port, err := net.SplitHostPort(addr)
				if err != nil {
					return nil, err
				}
				ips, err := resolveAndCheckPublicIPs(ctx, host)
				if err != nil {
					return nil, err
				}
				var lastErr error
				for _, ip := range ips {
					conn, derr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
					if derr == nil {
						return conn, nil
					}
					lastErr = derr
				}
				if lastErr != nil {
					return nil, lastErr
				}
				return nil, fmt.Errorf("no reachable public IP for %s", host)
			},
			TLSHandshakeTimeout:   10 * time.Second,
			ResponseHeaderTimeout: 15 * time.Second,
			MaxIdleConns:          10,
		}
		client = &http.Client{
			Transport: transport,
			Timeout:   25 * time.Second,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= maxWebFetchRedirects {
					return errors.New("too many redirects")
				}
				if err := validateWebFetchURL(req.URL, allowPrivate); err != nil {
					return err
				}
				return nil
			},
		}
	}
	return agent.Tool{
		Name:        "web_fetch",
		Description: "Fetch an HTTP/HTTPS URL and return readable text or markdown.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"url":       map[string]any{"type": "string", "description": "HTTP or HTTPS URL to fetch"},
				"max_chars": map[string]any{"type": "integer", "description": "Max characters to return (default 12000, range 1000..24000)"},
			},
			"required":             []string{"url"},
			"additionalProperties": false,
		},
		Replay:  agent.Safe,
		Timeout: 30 * time.Second,
		Execute: func(ctx context.Context, _ string, raw string, _ func(string)) (agent.ToolResult, error) {
			var a webFetchArgs
			if err := json.Unmarshal([]byte(raw), &a); err != nil {
				return agent.ToolResult{}, errors.New("invalid web_fetch arguments")
			}
			parsed, err := url.Parse(strings.TrimSpace(a.URL))
			if err != nil {
				return agent.ToolResult{}, fmt.Errorf("invalid url: %w", err)
			}
			if err := validateWebFetchURL(parsed, allowPrivate); err != nil {
				return agent.ToolResult{}, err
			}
			limit := defaultWebFetchChars
			if a.MaxChars > 0 {
				limit = min(max(a.MaxChars, minWebFetchChars), maxWebFetchChars)
			}
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
			if err != nil {
				return agent.ToolResult{}, err
			}
			req.Header.Set("Accept", "text/markdown, text/plain;q=0.9, text/html;q=0.8, application/json;q=0.7")
			req.Header.Set("User-Agent", "Brus/1.0")

			resp, err := client.Do(req)
			if err != nil {
				return agent.ToolResult{}, err
			}
			defer resp.Body.Close()

			if resp.StatusCode < 200 || resp.StatusCode >= 300 {
				return agent.ToolResult{}, fmt.Errorf("HTTP %d fetching %s", resp.StatusCode, resp.Request.URL.String())
			}
			ct := strings.ToLower(strings.TrimSpace(strings.Split(resp.Header.Get("Content-Type"), ";")[0]))
			if isBinaryContentType(ct) {
				return agent.ToolResult{}, fmt.Errorf("unsupported binary content type: %s", ct)
			}
			body, err := io.ReadAll(io.LimitReader(resp.Body, maxWebFetchBytes))
			if err != nil {
				return agent.ToolResult{}, err
			}
			if isBinaryData(body) {
				return agent.ToolResult{}, errors.New("unsupported binary response body")
			}

			text := string(body)
			title := ""
			if ct == "text/html" || ct == "application/xhtml+xml" || (ct == "" && looksLikeHTML(text)) {
				title, text = extractHTMLText(text)
			} else {
				text = strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))
			}

			text = truncateRunes(text, limit)
			var out strings.Builder
			out.WriteString("URL: ")
			out.WriteString(resp.Request.URL.String())
			out.WriteByte('\n')
			if title != "" {
				out.WriteString("Title: ")
				out.WriteString(title)
				out.WriteByte('\n')
			}
			if text != "" {
				out.WriteByte('\n')
				out.WriteString(text)
			}
			return agent.ToolResult{Content: out.String()}, nil
		},
	}
}

func validateWebFetchURL(u *url.URL, allowPrivate bool) error {
	if u == nil {
		return errors.New("missing url")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return fmt.Errorf("unsupported url scheme %q (only http and https allowed)", u.Scheme)
	}
	if u.Host == "" || u.Hostname() == "" {
		return errors.New("missing url host")
	}
	if u.User != nil {
		return errors.New("url credentials are not allowed")
	}
	if allowPrivate {
		return nil
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return errors.New("private or loopback url blocked")
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		if isBlockedIP(addr) {
			return errors.New("private or loopback url blocked")
		}
	}
	return nil
}

func resolveAndCheckPublicIPs(ctx context.Context, host string) ([]netip.Addr, error) {
	cleanHost := strings.TrimSuffix(strings.ToLower(host), ".")
	if cleanHost == "localhost" || strings.HasSuffix(cleanHost, ".localhost") {
		return nil, errors.New("private or loopback url blocked")
	}
	if addr, err := netip.ParseAddr(cleanHost); err == nil {
		if isBlockedIP(addr) {
			return nil, errors.New("private or loopback url blocked")
		}
		return []netip.Addr{addr.Unmap()}, nil
	}
	addrs, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	if len(addrs) == 0 {
		return nil, fmt.Errorf("failed to resolve host %s", host)
	}
	out := make([]netip.Addr, 0, len(addrs))
	for _, a := range addrs {
		if isBlockedIP(a) {
			return nil, errors.New("private or loopback url blocked")
		}
		out = append(out, a.Unmap())
	}
	return out, nil
}

func isBlockedIP(addr netip.Addr) bool {
	a := addr.Unmap()
	return !a.IsValid() ||
		a.IsLoopback() ||
		a.IsPrivate() ||
		a.IsLinkLocalUnicast() ||
		a.IsLinkLocalMulticast() ||
		a.IsMulticast() ||
		a.IsUnspecified()
}

func isBinaryContentType(ct string) bool {
	if strings.HasPrefix(ct, "image/") || strings.HasPrefix(ct, "audio/") || strings.HasPrefix(ct, "video/") {
		return true
	}
	switch ct {
	case "application/pdf", "application/octet-stream", "application/zip", "application/gzip", "application/wasm":
		return true
	}
	return false
}

func looksLikeHTML(s string) bool {
	head := strings.ToLower(s[:min(len(s), 512)])
	return strings.Contains(head, "<!doctype html") || strings.Contains(head, "<html") || strings.Contains(head, "<body")
}

func extractHTMLText(raw string) (title, body string) {
	if m := reHTMLTitle.FindStringSubmatch(raw); len(m) > 1 {
		title = cleanWhitespaceLine(html.UnescapeString(reHTMLTag.ReplaceAllString(m[1], " ")))
	}
	s := reHTMLComment.ReplaceAllString(raw, "")
	s = reHTMLDropBlock.ReplaceAllString(s, "\n")
	s = reHTMLBlockTag.ReplaceAllString(s, "\n")
	s = reHTMLTag.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")

	lines := strings.Split(s, "\n")
	cleaned := make([]string, 0, len(lines))
	for _, line := range lines {
		line = cleanWhitespaceLine(line)
		cleaned = append(cleaned, line)
	}
	s = strings.Join(cleaned, "\n")
	s = reMultiNewline.ReplaceAllString(s, "\n\n")
	return title, strings.TrimSpace(s)
}

func cleanWhitespaceLine(s string) string {
	return strings.TrimSpace(reMultiSpace.ReplaceAllString(s, " "))
}

func truncateRunes(s string, maxChars int) string {
	if utf8.RuneCountInString(s) <= maxChars {
		return s
	}
	r := []rune(s)
	omitted := len(r) - maxChars
	return strings.TrimRight(string(r[:maxChars]), "\n ") + fmt.Sprintf("\n... [truncated %d chars]", omitted)
}

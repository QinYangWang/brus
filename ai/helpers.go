package ai

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func stringValue(v any) string {
	s, _ := v.(string)
	return s
}

func isJWTToken(s string) bool {
	parts := strings.Split(s, ".")
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return false
	}
	_, err := base64.RawURLEncoding.DecodeString(parts[1])
	return err == nil
}

func jwtClaimPayload(token string) map[string]any {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil
	}
	b, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil
	}
	var m map[string]any
	if json.Unmarshal(b, &m) != nil {
		return nil
	}
	return m
}

func thinkingBudgetForEffort(effort string, custom *int) int {
	if custom != nil {
		return *custom
	}
	return thinkingBudgetForEffortWithBudgets(effort, nil)
}

func thinkingBudgetForEffortWithBudgets(effort string, budgets *ThinkingBudgets) int {
	b := DefaultThinkingBudgets
	if budgets != nil {
		if budgets.Minimal != 0 {
			b.Minimal = budgets.Minimal
		}
		if budgets.Low != 0 {
			b.Low = budgets.Low
		}
		if budgets.Medium != 0 {
			b.Medium = budgets.Medium
		}
		if budgets.High != 0 {
			b.High = budgets.High
		}
	}
	switch effort {
	case string(ThinkingMinimal):
		return b.Minimal
	case string(ThinkingLow):
		return b.Low
	case string(ThinkingMedium):
		return b.Medium
	default:
		return b.High
	}
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func trimOAuthPrefix(key string) string {
	return strings.TrimPrefix(key, "oauth:")
}

func endpointURL(base, defaultBase, suffix string, aliases ...string) string {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		base = strings.TrimRight(defaultBase, "/")
	}
	for _, a := range append([]string{suffix}, aliases...) {
		if strings.HasSuffix(strings.Split(base, "?")[0], a) {
			return base
		}
	}
	return base + suffix
}

func mergeURLQuery(raw string, extra url.Values) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	q := u.Query()
	for k, vals := range extra {
		if q.Get(k) == "" {
			for _, v := range vals {
				q.Add(k, v)
			}
		}
	}
	u.RawQuery = q.Encode()
	return u.String()
}

var geminiMajorPattern = regexp.MustCompile(`gemini(?:-live)?-(\d+)`)

func geminiMajorVersion(modelID string) int {
	m := geminiMajorPattern.FindStringSubmatch(strings.ToLower(modelID))
	if len(m) != 2 {
		return 0
	}
	n := 0
	for _, c := range m[1] {
		n = n*10 + int(c-'0')
	}
	return n
}

func geminiUsesThinkingLevel(modelID string) bool {
	id := strings.ToLower(modelID)
	return strings.Contains(id, "gemini-3-") || strings.Contains(id, "gemini-3.") ||
		geminiMajorVersion(id) >= 4 || id == "gemini-flash-latest" || id == "gemini-flash-lite-latest" ||
		strings.Contains(id, "gemma-4") || strings.Contains(id, "gemma4")
}

func sha256Base64URL(s string) string {
	sum := sha256.Sum256([]byte(s))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func defaultHTTPClient() *http.Client {
	return &http.Client{
		Timeout: 5 * time.Minute,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

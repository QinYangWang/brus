package ai

import (
	"errors"
	"os"
	"strings"
)

func supportsMidSystemMessages(model Model) bool {
	v, ok := model.CompatBool("supportsMidConvoSystemMessages")
	return ok && v
}

func preparedTranscriptForModel(tc TranscriptContext, model Model) TranscriptContext {
	resolved := ResolveTranscript(tc, supportsMidSystemMessages(model))
	return TranscriptContext{Messages: TransformMessages(resolved.Messages, model)}
}

func classifyStreamError(raw string) error {
	msg := strings.ToLower(raw)
	if strings.Contains(msg, "429") || strings.Contains(msg, "rate limit") || strings.Contains(msg, "too many requests") || strings.Contains(msg, "usage limit") || strings.Contains(msg, "quota") {
		return errors.New("model HTTP 429: rate limit or quota reached")
	}
	for _, pat := range []string{
		"context_length",
		"context length",
		"maximum context",
		"context window",
		"too many tokens",
		"prompt is too long",
		"prompt too long",
		"prompt exceeds max",
		"exceeded model token limit",
		"token limit exceeded",
		"request_too_large",
		"decoded body exceeds",
		"exceeds the available context size",
		"maximum prompt length",
		"reduce the length of the messages",
		"input is too long",
		"input token count",
		"range of input length should be",
		"model_context_window_exceeded",
	} {
		if strings.Contains(msg, pat) {
			return errors.New("model context length exceeded")
		}
	}
	if strings.Contains(msg, "tool") && (strings.Contains(msg, "required") || strings.Contains(msg, "without") || strings.Contains(msg, "not allowed") || strings.Contains(msg, "unsupported") || strings.Contains(msg, "mismatch") || strings.Contains(msg, "invalid")) {
		return errors.New("model rejected tool history")
	}
	if (strings.Contains(msg, "reasoning_content") || strings.Contains(msg, "thinking")) && (strings.Contains(msg, "missing") || strings.Contains(msg, "required") || strings.Contains(msg, "invalid")) {
		return errors.New("model rejected reasoning history")
	}
	if strings.Contains(msg, "500") || strings.Contains(msg, "502") || strings.Contains(msg, "503") || strings.Contains(msg, "504") || strings.Contains(msg, "overloaded") || strings.Contains(msg, "unavailable") || strings.Contains(msg, "internal_error") || strings.Contains(msg, "server_error") || strings.Contains(msg, "timeout") || strings.Contains(msg, "bad gateway") || strings.Contains(msg, "temporarily") {
		return errors.New("model stream error (transient)")
	}
	return errors.New("invalid model stream")
}

func getHeaderFold(headers map[string]string, key string) (string, bool) {
	if v, ok := headers[key]; ok {
		return v, true
	}
	for k, v := range headers {
		if strings.EqualFold(k, key) {
			return v, true
		}
	}
	return "", false
}

func setHeaderFold(headers map[string]string, key, value string) {
	for k := range headers {
		if strings.EqualFold(k, key) {
			delete(headers, k)
		}
	}
	headers[key] = value
}

func deleteHeaderFold(headers map[string]string, key string) {
	for k := range headers {
		if strings.EqualFold(k, key) {
			delete(headers, k)
		}
	}
}

func appendEndpointPath(raw, suffix string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return raw
	}
	parts := strings.SplitN(raw, "?", 2)
	path := strings.TrimRight(parts[0], "/")
	if !strings.HasSuffix(path, suffix) {
		path += suffix
	}
	out := path
	if len(parts) == 2 && parts[1] != "" {
		out += "?" + parts[1]
	}
	return out
}

func chatCompletionsEndpoint(base string) string {
	base = strings.TrimSpace(base)
	if base == "" {
		base = "https://api.openai.com/v1"
	}
	parts := strings.SplitN(base, "?", 2)
	p := strings.TrimRight(parts[0], "/")
	if strings.HasSuffix(p, "/chat/completions") {
		return base
	}
	if strings.HasSuffix(p, "api.openai.com") || strings.HasSuffix(p, "openai.azure.com") && !strings.Contains(p, "/openai/") {
		p += "/v1"
	}
	p += "/chat/completions"
	if len(parts) == 2 {
		p += "?" + parts[1]
	}
	return p
}

func responsesEndpoint(base string) string {
	base = strings.TrimSpace(base)
	if base == "" {
		base = "https://api.openai.com/v1"
	}
	return appendEndpointPath(base, "/responses")
}

func codexEndpoint(base string) string {
	base = strings.TrimSpace(base)
	if base == "" {
		base = "https://chatgpt.com/backend-api"
	}
	if strings.HasSuffix(strings.Split(base, "?")[0], "/responses") {
		return base
	}
	if strings.HasSuffix(strings.TrimRight(strings.Split(base, "?")[0], "/"), "/codex") {
		return appendEndpointPath(base, "/responses")
	}
	return appendEndpointPath(base, "/codex/responses")
}

func anthropicEndpoint(base string) string {
	base = strings.TrimSpace(base)
	if base == "" {
		base = "https://api.anthropic.com"
	}
	p := strings.Split(base, "?")[0]
	if strings.HasSuffix(strings.TrimRight(p, "/"), "/messages") {
		return base
	}
	if strings.HasSuffix(strings.TrimRight(p, "/"), "/v1") {
		return appendEndpointPath(base, "/messages")
	}
	return appendEndpointPath(base, "/v1/messages")
}

func azureResponsesEndpoint(base string, env map[string]string) string {
	base = strings.TrimSpace(base)
	if base == "" {
		return ""
	}
	if strings.Contains(strings.Split(base, "?")[0], "/responses") {
		return base
	}
	endpoint := appendEndpointPath(base, "/responses")
	version := "v1"
	if v := lookupEnvMap(env, "AZURE_OPENAI_API_VERSION"); v != "" {
		version = v
	}
	return mergeURLQuery(endpoint, mapValues(map[string]string{"api-version": version}))
}

func mapValues(m map[string]string) map[string][]string {
	out := make(map[string][]string, len(m))
	for k, v := range m {
		out[k] = []string{v}
	}
	return out
}

func lookupEnvMap(env map[string]string, key string) string {
	if env != nil {
		if v := env[key]; v != "" {
			return v
		}
	}
	return os.Getenv(key)
}

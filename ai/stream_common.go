package ai

import (
	"encoding/json"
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

func legacyRequestForPi(model Model, tc TranscriptContext, opts StreamOptions, simple bool) (Request, TranscriptContext) {
	prepared := preparedTranscriptForModel(tc, model)
	opts2 := opts
	if simple {
		level := opts.ThinkingLevel
		if level == "" {
			level = ThinkingOff
		}
		opts2.ThinkingLevel = ClampThinkingLevel(model, level)
	}
	q := LegacyRequestFromContext(prepared, model, opts2)
	if opts.ToolChoice != "" {
		q.ToolChoice = opts.ToolChoice
	}
	return q, prepared
}

func bodyBytesToMap(data []byte) map[string]any {
	m := map[string]any{}
	_ = json.Unmarshal(data, &m)
	return m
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

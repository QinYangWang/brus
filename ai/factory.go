package ai

import (
	"fmt"
	"strings"
)

func chatFromFactoryArgs(args []any) (Chat, error) {
	chat := Chat{}
	for _, arg := range args {
		switch v := arg.(type) {
		case nil:
			continue
		case Chat:
			chat = mergeChatConfig(chat, v)
		case *Chat:
			if v != nil {
				chat = mergeChatConfig(chat, *v)
			}
		case string:
			if strings.HasPrefix(v, "http://") || strings.HasPrefix(v, "https://") {
				chat.URL = v
			} else {
				chat.Key = v
			}
		case Model:
			if v.BaseURL != "" {
				chat.URL = v.BaseURL
			}
			chat.Headers = MergeHeaders(chat.Headers, v.Headers)
		case StreamOptions:
			applyStreamOptionsToChat(&chat, v)
		case *StreamOptions:
			if v != nil {
				applyStreamOptionsToChat(&chat, *v)
			}
		case SimpleStreamOptions:
			applyStreamOptionsToChat(&chat, v.ToStreamOptions())
		default:
			return Chat{}, fmt.Errorf("unsupported provider factory argument %T", arg)
		}
	}
	return chat, nil
}

func mergeChatConfig(base, next Chat) Chat {
	if next.URL != "" {
		base.URL = next.URL
	}
	if next.Key != "" {
		base.Key = next.Key
	}
	if next.Rate != (Rate{}) {
		base.Rate = next.Rate
	}
	if next.Client != nil {
		base.Client = next.Client
	}
	if next.Headers != nil {
		base.Headers = MergeHeaders(base.Headers, next.Headers)
	}
	base.authMode = next.authMode
	return base
}

func applyStreamOptionsToChat(chat *Chat, opts StreamOptions) {
	if opts.BaseURL != "" {
		chat.URL = opts.BaseURL
	}
	if opts.APIKey != "" {
		chat.Key = opts.APIKey
	}
	if opts.HTTPClient != nil {
		chat.Client = opts.HTTPClient
	}
	chat.Headers = MergeHeaders(chat.Headers, opts.Headers)
}

func azureFactoryEndpoint(raw string, env map[string]string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	p := strings.Split(raw, "?")[0]
	trimmed := strings.TrimRight(p, "/")
	if strings.HasSuffix(trimmed, "/responses") {
		return raw
	}
	if strings.HasSuffix(trimmed, "/openai") || strings.HasSuffix(trimmed, "/openai/v1") || !strings.Contains(trimmed, "/openai/") && strings.Contains(raw, ".openai.azure.com") {
		return azureResponsesEndpoint(appendEndpointPath(trimmed, "/openai/v1/responses"), env)
	}
	return azureResponsesEndpoint(trimmed, env)
}

func NewProviderForAPI(api API, args ...any) (Provider, error) {
	switch api {
	case APIOpenAICompletions, APIOpenAIResponses, APIAzureOpenAIResponses, APIOpenAICodexResponses,
		APIAnthropicMessages, APIGoogleGenerativeAI, APIGoogleVertex:
	default:
		return nil, NewModelsError(ErrCodeProvider, fmt.Sprintf("No built-in provider for API: %s", api))
	}
	chat, err := chatFromFactoryArgs(args)
	if err != nil {
		return nil, NewModelsError(ErrCodeProvider, err.Error(), err)
	}
	switch api {
	case APIOpenAICompletions:
		chat.URL = chatCompletionsEndpoint(chat.URL)
		return Chat(chat), nil
	case APIOpenAIResponses:
		chat.URL = responsesEndpoint(chat.URL)
		return Responses{Chat: chat}, nil
	case APIAzureOpenAIResponses:
		chat.URL = azureFactoryEndpoint(chat.URL, nil)
		if chat.URL == "" {
			return nil, NewModelsError(ErrCodeProvider, "Azure OpenAI base URL is required")
		}
		return Azure{Chat: chat}, nil
	case APIOpenAICodexResponses:
		chat.URL = codexEndpoint(chat.URL)
		headers := MergeHeaders(chat.Headers, nil)
		if headers["OpenAI-Beta"] == "" {
			headers["OpenAI-Beta"] = "responses=experimental"
		}
		chat.Headers = headers
		return Responses{Chat: chat}, nil
	case APIAnthropicMessages:
		chat.URL = anthropicEndpoint(chat.URL)
		return Anthropic{Chat: chat}, nil
	case APIGoogleGenerativeAI:
		if chat.URL == "" {
			chat.URL = "https://generativelanguage.googleapis.com/v1beta"
		}
		return Gemini{Chat: chat}, nil
	case APIGoogleVertex:
		if chat.URL == "" {
			chat.URL = "https://aiplatform.googleapis.com/v1beta1"
		}
		return Gemini{Chat: chat, Vertex: true}, nil
	default:
		return nil, NewModelsError(ErrCodeProvider, fmt.Sprintf("No built-in provider for API: %s", api))
	}
}

func providerFromLegacyModel(model Model, opts StreamOptions) (Provider, error) {
	chat := Chat{Key: opts.APIKey, Rate: Rate{Input: model.Cost.Input, Output: model.Cost.Output, CacheRead: model.Cost.CacheRead, CacheWrite: model.Cost.CacheWrite}, Client: opts.HTTPClient, Headers: MergeHeaders(model.Headers, opts.Headers)}
	base := firstNonEmpty(opts.BaseURL, model.BaseURL)
	switch model.API {
	case APIOpenAICompletions:
		return NewProviderForAPI(model.API, chat, base)
	case APIOpenAIResponses:
		return NewProviderForAPI(model.API, chat, responsesEndpoint(base))
	case APIAzureOpenAIResponses:
		endpoint := azureResponsesEndpoint(base, opts.Env)
		if endpoint == "" {
			return nil, NewModelsError(ErrCodeProvider, "Azure OpenAI base URL is required")
		}
		return NewProviderForAPI(model.API, chat, endpoint)
	case APIOpenAICodexResponses:
		return NewProviderForAPI(model.API, chat, codexEndpoint(base))
	case APIAnthropicMessages:
		return NewProviderForAPI(model.API, chat, anthropicEndpoint(base))
	case APIGoogleGenerativeAI, APIGoogleVertex:
		return NewProviderForAPI(model.API, chat, base)
	default:
		return nil, NewModelsError(ErrCodeProvider, fmt.Sprintf("Unsupported provider API: %s", model.API))
	}
}

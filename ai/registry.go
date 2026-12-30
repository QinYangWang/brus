package ai

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
)

type APIStreamFunc func(model Model, context TranscriptContext, options StreamOptions) *AssistantEventStream
type APIStreamSimpleFunc func(model Model, context TranscriptContext, options SimpleStreamOptions) *AssistantEventStream

type APIProvider struct {
	API          API
	Stream       APIStreamFunc
	StreamSimple APIStreamSimpleFunc
}

type ApiProvider = APIProvider

type ProviderRegistration struct {
	ID           string
	Name         string
	BaseURL      string
	Headers      map[string]string
	Auth         ProviderAuth
	Models       []Model
	Backend      Provider
	APIs         map[API]APIProvider
	Stream       APIStreamFunc
	StreamSimple APIStreamSimpleFunc
	ChatAPIs     []API
}

type registeredAPIProvider struct {
	provider APIProvider
	sourceID string
	builtin  bool
}

type ModelRegistry struct {
	mu             sync.RWMutex
	models         map[string]map[string]Model
	providers      map[string]ProviderRegistration
	providerSource map[string]string
	apiProviders   map[API]registeredAPIProvider
	credentials    CredentialStore
	authContext    *AuthContext
}

type Models = ModelRegistry

func NewModelRegistry() *ModelRegistry {
	r := &ModelRegistry{
		models:         map[string]map[string]Model{},
		providers:      map[string]ProviderRegistration{},
		providerSource: map[string]string{},
		apiProviders:   map[API]registeredAPIProvider{},
	}
	r.RegisterBuiltInAPIProviders()
	return r
}

func CreateModels() *ModelRegistry { return NewModelRegistry() }

var defaultRegistry = newDefaultModelRegistry()

func DefaultModelRegistry() *ModelRegistry { return defaultRegistry }

func newDefaultModelRegistry() *ModelRegistry {
	r := NewModelRegistry()
	for _, m := range builtinModelCatalog() {
		_ = r.RegisterModel(m)
	}
	return r
}

func cloneModel(m Model) Model {
	out := m
	out.Input = append([]string(nil), m.Input...)
	if m.ThinkingLevelMap != nil {
		out.ThinkingLevelMap = map[ThinkingLevel]*string{}
		for k, v := range m.ThinkingLevelMap {
			if v == nil {
				out.ThinkingLevelMap[k] = nil
			} else {
				s := *v
				out.ThinkingLevelMap[k] = &s
			}
		}
	}
	out.Headers = MergeHeaders(nil, m.Headers)
	if m.Compat != nil {
		out.Compat = cloneJSONMap(m.Compat)
	}
	if m.SamplingParams != nil {
		out.SamplingParams = cloneJSONMap(m.SamplingParams)
	}
	return out
}

func (r *ModelRegistry) RegisterModel(model Model) error {
	if strings.TrimSpace(model.ID) == "" || strings.TrimSpace(model.Provider) == "" {
		return NewModelsError(ErrCodeModelValidation, "Model id and provider are required")
	}
	if model.API == "" {
		return NewModelsError(ErrCodeModelValidation, "Model api is required")
	}
	if model.Name == "" {
		model.Name = model.ID
	}
	if model.Type == "" {
		model.Type = "chat"
	}
	if len(model.Input) == 0 {
		model.Input = []string{"text"}
	}
	model = cloneModel(model)
	r.mu.Lock()
	defer r.mu.Unlock()
	byProvider := r.models[model.Provider]
	if byProvider == nil {
		byProvider = map[string]Model{}
		r.models[model.Provider] = byProvider
	}
	byProvider[model.ID] = model
	return nil
}

func (r *ModelRegistry) RegisterModels(models ...Model) error {
	for _, m := range models {
		if err := r.RegisterModel(m); err != nil {
			return err
		}
	}
	return nil
}

func (r *ModelRegistry) RegisterProvider(p ProviderRegistration, sourceID ...string) error {
	if strings.TrimSpace(p.ID) == "" {
		return NewModelsError(ErrCodeModelValidation, "Provider id is required")
	}
	if p.Name == "" {
		p.Name = p.ID
	}
	sid := ""
	if len(sourceID) > 0 {
		sid = sourceID[0]
	}
	for i := range p.Models {
		m := p.Models[i]
		if m.Provider == "" {
			m.Provider = p.ID
		}
		if m.BaseURL == "" {
			m.BaseURL = p.BaseURL
		}
		if m.API == "" && len(p.APIs) == 1 {
			for api := range p.APIs {
				m.API = api
			}
		}
		if err := r.RegisterModel(m); err != nil {
			return err
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	p.Models = nil
	r.providers[p.ID] = p
	r.providerSource[p.ID] = sid
	return nil
}

func (r *ModelRegistry) UnregisterProviders(sourceID string) {
	if sourceID == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, sid := range r.providerSource {
		if sid == sourceID {
			delete(r.providers, id)
			delete(r.providerSource, id)
			delete(r.models, id)
		}
	}
}

func (r *ModelRegistry) GetModel(provider, id string) *Model {
	r.mu.RLock()
	defer r.mu.RUnlock()
	m, ok := r.models[provider][id]
	if !ok {
		return nil
	}
	cp := cloneModel(m)
	return &cp
}

func (r *ModelRegistry) LookupModel(provider, id string) (Model, bool) {
	m := r.GetModel(provider, id)
	if m == nil {
		return Model{}, false
	}
	return *m, true
}

func (r *ModelRegistry) GetModels(provider ...string) []Model {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []Model
	for p, byID := range r.models {
		if len(provider) > 0 && provider[0] != "" && p != provider[0] {
			continue
		}
		for _, m := range byID {
			out = append(out, cloneModel(m))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Provider != out[j].Provider {
			return out[i].Provider < out[j].Provider
		}
		return out[i].ID < out[j].ID
	})
	if out == nil {
		out = []Model{}
	}
	return out
}

func (r *ModelRegistry) GetProviders() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	seen := map[string]bool{}
	for p := range r.models {
		seen[p] = true
	}
	for id := range r.providers {
		seen[id] = true
	}
	out := make([]string, 0, len(seen))
	for p := range seen {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

func (r *ModelRegistry) GetProvider(id string) (ProviderRegistration, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p, ok := r.providers[id]
	if !ok {
		return ProviderRegistration{}, false
	}
	p.Models = r.modelsLocked(id)
	return p, true
}

func (r *ModelRegistry) modelsLocked(id string) []Model {
	var out []Model
	for _, m := range r.models[id] {
		out = append(out, cloneModel(m))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (r *ModelRegistry) SetCredentialStore(store CredentialStore) {
	r.mu.Lock()
	r.credentials = store
	r.mu.Unlock()
}

func (r *ModelRegistry) SetAuthContext(authCtx AuthContext) {
	r.mu.Lock()
	r.authContext = &authCtx
	r.mu.Unlock()
}

func (r *ModelRegistry) RegisterAPIProvider(provider APIProvider, sourceID ...string) error {
	if provider.API == "" || provider.Stream == nil && provider.StreamSimple == nil {
		return NewModelsError(ErrCodeModelValidation, "API provider requires an api and stream function")
	}
	sid := ""
	if len(sourceID) > 0 {
		sid = sourceID[0]
	}
	r.mu.Lock()
	r.apiProviders[provider.API] = registeredAPIProvider{provider: provider, sourceID: sid}
	r.mu.Unlock()
	return nil
}

func (r *ModelRegistry) GetAPIProvider(api API) (APIProvider, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	entry, ok := r.apiProviders[api]
	return entry.provider, ok
}

func (r *ModelRegistry) GetAPIProviders() []APIProvider {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]APIProvider, 0, len(r.apiProviders))
	for _, entry := range r.apiProviders {
		out = append(out, entry.provider)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].API < out[j].API })
	return out
}

func (r *ModelRegistry) UnregisterAPIProviders(sourceID string) {
	if sourceID == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for api, entry := range r.apiProviders {
		if entry.sourceID == sourceID {
			delete(r.apiProviders, api)
		}
	}
}

func (r *ModelRegistry) RegisterBuiltInAPIProviders() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for api, p := range builtInAPIProviders() {
		if _, exists := r.apiProviders[api]; !exists {
			r.apiProviders[api] = registeredAPIProvider{provider: p, builtin: true}
		}
	}
}

func (r *ModelRegistry) ResetAPIProviders() {
	r.mu.Lock()
	r.apiProviders = map[API]registeredAPIProvider{}
	r.mu.Unlock()
	r.RegisterBuiltInAPIProviders()
}

func builtInAPIProviders() map[API]APIProvider {
	return map[API]APIProvider{
		APIOpenAICompletions: {
			API: APIOpenAICompletions,
			Stream: func(m Model, tc TranscriptContext, o StreamOptions) *AssistantEventStream {
				return streamChatCompletionsPi(m, tc, o, false)
			},
			StreamSimple: func(m Model, tc TranscriptContext, o SimpleStreamOptions) *AssistantEventStream {
				return streamChatCompletionsPi(m, tc, o.ToStreamOptions(), true)
			},
		},
		APIOpenAIResponses: {
			API: APIOpenAIResponses,
			Stream: func(m Model, tc TranscriptContext, o StreamOptions) *AssistantEventStream {
				return streamResponsesPi(m, tc, o, false, false, false)
			},
			StreamSimple: func(m Model, tc TranscriptContext, o SimpleStreamOptions) *AssistantEventStream {
				return streamResponsesPi(m, tc, o.ToStreamOptions(), true, false, false)
			},
		},
		APIAzureOpenAIResponses: {
			API: APIAzureOpenAIResponses,
			Stream: func(m Model, tc TranscriptContext, o StreamOptions) *AssistantEventStream {
				return streamResponsesPi(m, tc, o, false, true, false)
			},
			StreamSimple: func(m Model, tc TranscriptContext, o SimpleStreamOptions) *AssistantEventStream {
				return streamResponsesPi(m, tc, o.ToStreamOptions(), true, true, false)
			},
		},
		APIOpenAICodexResponses: {
			API: APIOpenAICodexResponses,
			Stream: func(m Model, tc TranscriptContext, o StreamOptions) *AssistantEventStream {
				return streamResponsesPi(m, tc, o, false, false, true)
			},
			StreamSimple: func(m Model, tc TranscriptContext, o SimpleStreamOptions) *AssistantEventStream {
				return streamResponsesPi(m, tc, o.ToStreamOptions(), true, false, true)
			},
		},
		APIAnthropicMessages: {
			API: APIAnthropicMessages,
			Stream: func(m Model, tc TranscriptContext, o StreamOptions) *AssistantEventStream {
				return streamAnthropicPi(m, tc, o, false)
			},
			StreamSimple: func(m Model, tc TranscriptContext, o SimpleStreamOptions) *AssistantEventStream {
				return streamAnthropicPi(m, tc, o.ToStreamOptions(), true)
			},
		},
		APIGoogleGenerativeAI: {
			API: APIGoogleGenerativeAI,
			Stream: func(m Model, tc TranscriptContext, o StreamOptions) *AssistantEventStream {
				return streamGeminiPi(m, tc, o, false, false)
			},
			StreamSimple: func(m Model, tc TranscriptContext, o SimpleStreamOptions) *AssistantEventStream {
				return streamGeminiPi(m, tc, o.ToStreamOptions(), false, true)
			},
		},
		APIGoogleVertex: {
			API: APIGoogleVertex,
			Stream: func(m Model, tc TranscriptContext, o StreamOptions) *AssistantEventStream {
				return streamGeminiPi(m, tc, o, true, false)
			},
			StreamSimple: func(m Model, tc TranscriptContext, o SimpleStreamOptions) *AssistantEventStream {
				return streamGeminiPi(m, tc, o.ToStreamOptions(), true, true)
			},
		},
	}
}

func errorEventStream(model Model, err error) *AssistantEventStream {
	b := newAssistantStreamBuilder(model, model.API)
	b.fail(err)
	return b.stream
}

func contextWithOptionalParent(optsCtx context.Context, explicit context.Context) context.Context {
	if explicit != nil {
		return explicit
	}
	if optsCtx != nil {
		return optsCtx
	}
	return context.Background()
}

type parsedStreamCall struct {
	ctx         context.Context
	explicitCtx bool
	model       Model
	hasModel    bool
	tc          TranscriptContext
	streamOpts  StreamOptions
	simpleOpts  SimpleStreamOptions
	simple      bool
}

func parseStreamCall(simple bool, args []any) (parsedStreamCall, error) {
	p := parsedStreamCall{simple: simple}
	for _, arg := range args {
		switch v := arg.(type) {
		case nil:
			continue
		case context.Context:
			p.ctx, p.explicitCtx = v, true
		case Model:
			p.model, p.hasModel = v, true
		case *Model:
			if v != nil {
				p.model, p.hasModel = *v, true
			}
		case Context:
			p.tc = NormalizeContext(v)
		case *Context:
			if v != nil {
				p.tc = NormalizeContext(*v)
			}
		case TranscriptContext:
			p.tc = TranscriptContext{Messages: append([]ChatMessage(nil), v.Messages...)}
		case *TranscriptContext:
			if v != nil {
				p.tc = TranscriptContext{Messages: append([]ChatMessage(nil), v.Messages...)}
			}
		case []ChatMessage:
			p.tc = TranscriptContext{Messages: append([]ChatMessage(nil), v...)}
		case []Message:
			p.tc = NormalizeContext(Context{Messages: FromLegacyMessages(v)})
		case StreamOptions:
			p.streamOpts = v
			if simple {
				p.simpleOpts = SimpleOptionsFromStream(v)
			}
		case *StreamOptions:
			if v != nil {
				p.streamOpts = *v
				if simple {
					p.simpleOpts = SimpleOptionsFromStream(*v)
				}
			}
		case SimpleStreamOptions:
			p.simpleOpts = v
			p.streamOpts = v.ToStreamOptions()
		case *SimpleStreamOptions:
			if v != nil {
				p.simpleOpts = *v
				p.streamOpts = v.ToStreamOptions()
			}
		default:
			return p, fmt.Errorf("unsupported stream argument %T", arg)
		}
	}
	if simple {
		if p.simpleOpts.Reasoning == "" {
			p.simpleOpts.Reasoning = ThinkingOff
		}
		if p.streamOpts.APIKey == "" {
			p.streamOpts.APIKey = p.simpleOpts.APIKey
		}
	}
	p.ctx = contextWithOptionalParent(p.streamOpts.Context, func() context.Context {
		if p.explicitCtx {
			return p.ctx
		}
		return nil
	}())
	p.streamOpts.Context = p.ctx
	p.simpleOpts.Context = p.ctx
	return p, nil
}

func (r *ModelRegistry) Stream(args ...any) *AssistantEventStream {
	return r.runStream(false, args)
}

func (r *ModelRegistry) StreamSimple(args ...any) *AssistantEventStream {
	return r.runStream(true, args)
}

func (r *ModelRegistry) Complete(args ...any) (AssistantMessage, error) {
	p, err := parseStreamCall(false, args)
	if err != nil {
		return AssistantMessage{}, err
	}
	if !p.hasModel {
		return AssistantMessage{}, errors.New("model is required")
	}
	s := r.dispatch(p.model, p.tc, p.streamOpts, nil)
	return s.Result(p.ctx)
}

func (r *ModelRegistry) CompleteSimple(args ...any) (AssistantMessage, error) {
	p, err := parseStreamCall(true, args)
	if err != nil {
		return AssistantMessage{}, err
	}
	if !p.hasModel {
		return AssistantMessage{}, errors.New("model is required")
	}
	so := p.simpleOpts
	s := r.dispatch(p.model, p.tc, p.streamOpts, &so)
	return s.Result(p.ctx)
}

func (r *ModelRegistry) runStream(simple bool, args []any) *AssistantEventStream {
	p, err := parseStreamCall(simple, args)
	if err != nil {
		return errorEventStream(Model{}, err)
	}
	if !p.hasModel {
		return errorEventStream(Model{}, errors.New("model is required"))
	}
	if simple {
		so := p.simpleOpts
		return r.dispatch(p.model, p.tc, p.streamOpts, &so)
	}
	return r.dispatch(p.model, p.tc, p.streamOpts, nil)
}

func (r *ModelRegistry) dispatch(model Model, tc TranscriptContext, opts StreamOptions, simple *SimpleStreamOptions) *AssistantEventStream {
	if model.ModelType() != "chat" {
		return errorEventStream(model, NewModelsError(ErrCodeModelValidation, "Model is not a chat model"))
	}
	ctx := opts.Context
	if ctx == nil {
		ctx = context.Background()
	}
	r.mu.RLock()
	reg, hasReg := r.providers[model.Provider]
	apiEntry, hasAPI := r.apiProviders[model.API]
	creds, authCtx := r.credentials, r.authContext
	r.mu.RUnlock()

	if hasReg {
		if opts.BaseURL == "" {
			opts.BaseURL = reg.BaseURL
		}
		opts.Headers = MergeHeaders(reg.Headers, opts.Headers)
		if simple != nil {
			so := *simple
			so.BaseURL = opts.BaseURL
			so.Headers = opts.Headers
			simple = &so
		}
		if reg.Auth.HasAPIKey() || reg.Auth.HasOAuth() || creds != nil {
			res, err := ResolveProviderAuth(ctx, model.Provider, reg.Auth, creds, authCtx, &AuthResolutionOverrides{
				APIKey: opts.APIKey, HasAPIKey: opts.APIKey != "", Env: opts.Env,
			})
			if err != nil {
				return errorEventStream(model, err)
			}
			if res != nil {
				if opts.APIKey == "" {
					opts.APIKey = res.Auth.APIKey
				}
				if opts.BaseURL == "" {
					opts.BaseURL = res.Auth.BaseURL
				}
				opts.Headers = MergeHeaders(res.Auth.Headers, opts.Headers)
				if len(res.Env) > 0 {
					merged := mergeStringMaps(opts.Env, res.Env)
					opts.Env = merged
				}
			}
		}
	}
	if opts.APIKey == "" {
		if envKey := GetEnvAPIKey(model.Provider, opts.Env); envKey != "" && envKey != "<authenticated>" {
			opts.APIKey = envKey
		}
	}
	if model.Provider == "anthropic" && opts.Headers["Authorization"] == "" {
		if token := lookupEnvValue(opts.Env, "ANTHROPIC_AUTH_TOKEN"); token != "" {
			if opts.Headers == nil {
				opts.Headers = map[string]string{}
			}
			opts.Headers["Authorization"] = "Bearer " + token
		}
	}
	opts.Headers = MergeHeaders(model.Headers, opts.Headers)

	if simple != nil {
		simple.APIKey = opts.APIKey
		simple.BaseURL = opts.BaseURL
		simple.Headers = opts.Headers
		simple.Context = ctx
		simple.Env = opts.Env
		simple.HTTPClient = opts.HTTPClient
	}
	if hasReg {
		if modelAPIProvider, ok := reg.APIs[model.API]; ok {
			return runAPIProvider(modelAPIProvider, model, tc, opts, simple)
		}
		if reg.StreamSimple != nil && simple != nil {
			return reg.StreamSimple(model, tc, *simple)
		}
		if reg.Stream != nil && (len(reg.ChatAPIs) == 0 || apiInList(model.API, reg.ChatAPIs)) {
			if simple != nil {
				return reg.Stream(model, tc, simple.ToStreamOptions())
			}
			return reg.Stream(model, tc, opts)
		}
		if reg.Backend != nil {
			return streamFromLegacyProvider(model, tc, opts, reg.Backend, simple != nil)
		}
	}
	if hasAPI {
		return runAPIProvider(apiEntry.provider, model, tc, opts, simple)
	}
	return errorEventStream(model, NewModelsError(ErrCodeProvider, fmt.Sprintf("No API provider registered for api: %s", model.API)))
}

func runAPIProvider(p APIProvider, model Model, tc TranscriptContext, opts StreamOptions, simple *SimpleStreamOptions) *AssistantEventStream {
	if model.API != p.API {
		return errorEventStream(model, fmt.Errorf("Mismatched api: %s expected %s", model.API, p.API))
	}
	if simple != nil {
		if p.StreamSimple != nil {
			return p.StreamSimple(model, tc, *simple)
		}
		if p.Stream != nil {
			so := simple.ToStreamOptions()
			so.ThinkingLevel = ClampThinkingLevel(model, so.ThinkingLevel)
			return p.Stream(model, tc, so)
		}
		return errorEventStream(model, errors.New("API provider does not implement stream"))
	}
	if p.Stream == nil {
		if p.StreamSimple != nil {
			so := SimpleOptionsFromStream(opts)
			return p.StreamSimple(model, tc, so)
		}
		return errorEventStream(model, errors.New("API provider does not implement stream"))
	}
	return p.Stream(model, tc, opts)
}

func apiInList(api API, list []API) bool {
	for _, a := range list {
		if a == api {
			return true
		}
	}
	return false
}

func lookupEnvValue(env map[string]string, key string) string {
	if env != nil {
		if v := env[key]; v != "" {
			return v
		}
	}
	return os.Getenv(key)
}

func RegisterModel(model Model) error      { return defaultRegistry.RegisterModel(model) }
func RegisterModels(models ...Model) error { return defaultRegistry.RegisterModels(models...) }
func RegisterBuiltInAPIProviders()         { defaultRegistry.RegisterBuiltInAPIProviders() }
func ResetAPIProviders()                   { defaultRegistry.ResetAPIProviders() }

func RegisterAPIProvider(provider APIProvider, sourceID ...string) error {
	return defaultRegistry.RegisterAPIProvider(provider, sourceID...)
}

func RegisterApiProvider(provider APIProvider, sourceID ...string) error {
	return RegisterAPIProvider(provider, sourceID...)
}

func GetAPIProvider(api API) (APIProvider, bool) { return defaultRegistry.GetAPIProvider(api) }
func GetApiProvider(api API) (APIProvider, bool) { return GetAPIProvider(api) }
func GetAPIProviders() []APIProvider             { return defaultRegistry.GetAPIProviders() }
func GetApiProviders() []APIProvider             { return GetAPIProviders() }

func UnregisterAPIProviders(sourceID string) { defaultRegistry.UnregisterAPIProviders(sourceID) }
func UnregisterApiProviders(sourceID string) { UnregisterAPIProviders(sourceID) }

func RegisterProvider(args ...any) error {
	var p ProviderRegistration
	var sourceID string
	for _, arg := range args {
		switch v := arg.(type) {
		case ProviderRegistration:
			p = v
		case *ProviderRegistration:
			if v != nil {
				p = *v
			}
		case string:
			if p.ID == "" {
				p.ID = v
			} else {
				sourceID = v
			}
		case Provider:
			p.Backend = v
		case []Model:
			p.Models = v
		case map[API]APIProvider:
			p.APIs = v
		default:
			return fmt.Errorf("unsupported provider registration argument %T", arg)
		}
	}
	return defaultRegistry.RegisterProvider(p, sourceID)
}

func RegisterCustomProvider(p ProviderRegistration, sourceID ...string) error {
	return defaultRegistry.RegisterProvider(p, sourceID...)
}

func GetModel(provider, id string) *Model           { return defaultRegistry.GetModel(provider, id) }
func LookupModel(provider, id string) (Model, bool) { return defaultRegistry.LookupModel(provider, id) }
func GetModels(provider ...string) []Model          { return defaultRegistry.GetModels(provider...) }
func GetProviders() []string                        { return defaultRegistry.GetProviders() }
func GetBuiltinModel(provider, id string) *Model    { return GetModel(provider, id) }
func GetBuiltinModels(provider ...string) []Model   { return GetModels(provider...) }
func GetBuiltinProviders() []string                 { return GetProviders() }
func SetCredentialStore(store CredentialStore)      { defaultRegistry.SetCredentialStore(store) }

func Stream(args ...any) *AssistantEventStream       { return defaultRegistry.Stream(args...) }
func StreamSimple(args ...any) *AssistantEventStream { return defaultRegistry.StreamSimple(args...) }
func Complete(args ...any) (AssistantMessage, error) { return defaultRegistry.Complete(args...) }
func CompleteSimple(args ...any) (AssistantMessage, error) {
	return defaultRegistry.CompleteSimple(args...)
}

func builtinModelCatalog() []Model {
	openAICost := ModelCost{Input: 1.75, Output: 14, CacheRead: 0.175}
	gpt41Cost := ModelCost{Input: 2, Output: 8, CacheRead: 0.5}
	geminiCost := ModelCost{Input: 1.25, Output: 10, CacheRead: 0.31}
	flashCost := ModelCost{Input: 0.3, Output: 2.5, CacheRead: 0.075}
	claudeSonnet := ModelCost{Input: 3, Output: 15, CacheRead: 0.3, CacheWrite: 3.75}
	claudeHaiku := ModelCost{Input: 1, Output: 5, CacheRead: 0.1, CacheWrite: 1.25}
	mk := func(provider, id, base string, api API, cost ModelCost, reasoning bool, cw, maxTok int) Model {
		return Model{ID: id, Name: id, Provider: provider, BaseURL: base, API: api, Cost: cost, Reasoning: reasoning, Input: []string{"text", "image"}, ContextWindow: cw, MaxTokens: maxTok, Type: "chat"}
	}
	return []Model{
		mk("openai", "gpt-5.2", "https://api.openai.com/v1", APIOpenAIResponses, openAICost, true, 400000, 128000),
		mk("openai", "gpt-5.1", "https://api.openai.com/v1", APIOpenAIResponses, openAICost, true, 400000, 128000),
		mk("openai", "gpt-4.1", "https://api.openai.com/v1", APIOpenAIResponses, gpt41Cost, false, 1047576, 32768),
		mk("openai", "gpt-4o", "https://api.openai.com/v1", APIOpenAIResponses, ModelCost{Input: 2.5, Output: 10, CacheRead: 1.25}, false, 128000, 16384),
		mk("openai-codex", "gpt-5.2-codex", "https://chatgpt.com/backend-api", APIOpenAICodexResponses, ModelCost{}, true, 400000, 128000),
		mk("openai-codex", "gpt-5.1-codex", "https://chatgpt.com/backend-api", APIOpenAICodexResponses, ModelCost{}, true, 400000, 128000),
		mk("anthropic", "claude-sonnet-4-5", "https://api.anthropic.com", APIAnthropicMessages, claudeSonnet, true, 200000, 64000),
		mk("anthropic", "claude-sonnet-4", "https://api.anthropic.com", APIAnthropicMessages, claudeSonnet, true, 200000, 64000),
		mk("anthropic", "claude-opus-4-5", "https://api.anthropic.com", APIAnthropicMessages, ModelCost{Input: 5, Output: 25, CacheRead: 0.5, CacheWrite: 6.25}, true, 200000, 64000),
		mk("anthropic", "claude-haiku-4-5", "https://api.anthropic.com", APIAnthropicMessages, claudeHaiku, true, 200000, 64000),
		mk("google", "gemini-2.5-pro", "https://generativelanguage.googleapis.com/v1beta", APIGoogleGenerativeAI, geminiCost, true, 1048576, 65536),
		mk("google", "gemini-2.5-flash", "https://generativelanguage.googleapis.com/v1beta", APIGoogleGenerativeAI, flashCost, true, 1048576, 65536),
		mk("google", "gemini-3-pro-preview", "https://generativelanguage.googleapis.com/v1beta", APIGoogleGenerativeAI, geminiCost, true, 1048576, 65536),
		mk("google", "gemini-3-flash-preview", "https://generativelanguage.googleapis.com/v1beta", APIGoogleGenerativeAI, flashCost, true, 1048576, 65536),
		mk("google-vertex", "gemini-2.5-pro", "", APIGoogleVertex, geminiCost, true, 1048576, 65536),
		mk("google-vertex", "gemini-2.5-flash", "", APIGoogleVertex, flashCost, true, 1048576, 65536),
		mk("deepseek", "deepseek-chat", "https://api.deepseek.com", APIOpenAICompletions, ModelCost{Input: 0.28, Output: 0.42, CacheRead: 0.028}, false, 128000, 8192),
		mk("deepseek", "deepseek-reasoner", "https://api.deepseek.com", APIOpenAICompletions, ModelCost{Input: 0.28, Output: 0.42, CacheRead: 0.028}, true, 128000, 64000),
		mk("openrouter", "anthropic/claude-sonnet-4.5", "https://openrouter.ai/api/v1", APIOpenAICompletions, claudeSonnet, true, 200000, 64000),
		mk("xai", "grok-4", "https://api.x.ai/v1", APIOpenAICompletions, ModelCost{Input: 3, Output: 15}, true, 256000, 64000),
	}
}

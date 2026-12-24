package components

import (
	_ "embed"
	"strings"

	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/layout"
	"github.com/QinYangWang/brus/components/lucide"
	"github.com/QinYangWang/brus/components/overlay"
	"github.com/QinYangWang/brus/components/theme"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Brand icons are the official SVG assets of @lobehub/icons (sourced from the
// matching @lobehub/icons-static-svg release) and are embedded so the desktop
// renders crisp logos offline without any network requests.
//
// In React / TS consumers these correspond to:
//   import { OpenAI, Claude, Magpie, SiliconCloud, DeepSeek, ... } from '@lobehub/icons';

type brandIconSpec struct {
	file  string
	color bool // true = draw with brand colors via ui.Image; false = tint via ui.Icon
}

var brandIconSpecs = map[string]brandIconSpec{
	"openai":        {"openai.svg", false},
	"chatgpt":       {"openai.svg", false},
	"claude":        {"claude.svg", true},
	"anthropic":     {"anthropic.svg", false},
	"copilot":       {"copilot.svg", false},
	"githubcopilot": {"copilot.svg", false},
	"ms-copilot":    {"copilot-color.svg", true},
	"github":        {"github.svg", false},
	"grok":          {"grok.svg", false},
	"xai":           {"xai.svg", false},
	"kimi":          {"kimi.svg", true},
	"kimi-code":     {"kimi.svg", true},
	"moonshot":      {"moonshot.svg", false},
	"vercel":        {"vercel.svg", false},
	"mimo":          {"mimo.svg", false},
	"deepseek":      {"deepseek.svg", true},
	"openrouter":    {"openrouter.svg", false},
	"gemini":        {"gemini.svg", false},
	"zhipu":         {"zhipu.svg", true},
	"glm":           {"zhipu.svg", true},
	"siliconcloud":  {"siliconcloud.svg", true},
	"siliconflow":   {"siliconcloud.svg", true},
	"ollama":        {"ollama.svg", false},
	"magpie":        {"magpie.svg", false},
	"qwen":          {"qwen.svg", true},
	"minimax":       {"minimax.svg", true},
	"mistral":       {"mistral.svg", true},
	"doubao":        {"doubao.svg", true},
	"hunyuan":       {"hunyuan.svg", true},
	"baichuan":      {"baichuan.svg", true},
	"stepfun":       {"stepfun.svg", true},
	"perplexity":    {"perplexity.svg", true},
	"groq":          {"groq.svg", false},
	"lobehub":       {"lobehub.svg", true},
}

var (
	//go:embed icons/providers/openai.svg
	brandOpenAI []byte
	//go:embed icons/providers/claude.svg
	brandClaude []byte
	//go:embed icons/providers/anthropic.svg
	brandAnthropic []byte
	//go:embed icons/providers/copilot.svg
	brandCopilot []byte
	//go:embed icons/providers/copilot-color.svg
	brandCopilotColor []byte
	//go:embed icons/providers/github.svg
	brandGitHub []byte
	//go:embed icons/providers/grok.svg
	brandGrok []byte
	//go:embed icons/providers/xai.svg
	brandXAI []byte
	//go:embed icons/providers/kimi.svg
	brandKimi []byte
	//go:embed icons/providers/moonshot.svg
	brandMoonshot []byte
	//go:embed icons/providers/vercel.svg
	brandVercel []byte
	//go:embed icons/providers/mimo.svg
	brandMimo []byte
	//go:embed icons/providers/deepseek.svg
	brandDeepSeek []byte
	//go:embed icons/providers/openrouter.svg
	brandOpenRouter []byte
	//go:embed icons/providers/gemini.svg
	brandGemini []byte
	//go:embed icons/providers/zhipu.svg
	brandZhipu []byte
	//go:embed icons/providers/siliconcloud.svg
	brandSiliconCloud []byte
	//go:embed icons/providers/ollama.svg
	brandOllama []byte
	//go:embed icons/providers/magpie.svg
	brandMagpie []byte
	//go:embed icons/providers/qwen.svg
	brandQwen []byte
	//go:embed icons/providers/minimax.svg
	brandMinimax []byte
	//go:embed icons/providers/mistral.svg
	brandMistral []byte
	//go:embed icons/providers/doubao.svg
	brandDoubao []byte
	//go:embed icons/providers/hunyuan.svg
	brandHunyuan []byte
	//go:embed icons/providers/baichuan.svg
	brandBaichuan []byte
	//go:embed icons/providers/stepfun.svg
	brandStepfun []byte
	//go:embed icons/providers/perplexity.svg
	brandPerplexity []byte
	//go:embed icons/providers/groq.svg
	brandGroq []byte
	//go:embed icons/providers/lobehub.svg
	brandLobeHub []byte
)

var parsedBrandIcons map[string]*ui.SVG

func init() {
	raw := map[string][]byte{
		"openai": brandOpenAI, "chatgpt": brandOpenAI,
		"claude": brandClaude, "anthropic": brandAnthropic,
		"copilot": brandCopilot, "githubcopilot": brandCopilot, "ms-copilot": brandCopilotColor,
		"github": brandGitHub, "grok": brandGrok, "xai": brandXAI,
		"kimi": brandKimi, "kimi-code": brandKimi, "moonshot": brandMoonshot,
		"vercel": brandVercel, "mimo": brandMimo, "deepseek": brandDeepSeek,
		"openrouter": brandOpenRouter, "gemini": brandGemini,
		"zhipu": brandZhipu, "glm": brandZhipu,
		"siliconcloud": brandSiliconCloud, "siliconflow": brandSiliconCloud,
		"ollama": brandOllama, "magpie": brandMagpie,
		"qwen": brandQwen, "minimax": brandMinimax, "mistral": brandMistral,
		"doubao": brandDoubao, "hunyuan": brandHunyuan, "baichuan": brandBaichuan,
		"stepfun": brandStepfun, "perplexity": brandPerplexity,
		"groq": brandGroq, "lobehub": brandLobeHub,
	}
	parsedBrandIcons = make(map[string]*ui.SVG, len(raw))
	for key, data := range raw {
		parsedBrandIcons[key] = ui.MustParseSVG(data)
	}
}

// BrandIcon resolves a LobeHub (@lobehub/icons) brand icon for a provider
// subtype, API preset name, base URL, or model ID. The bool return reports
// whether the icon should be drawn with its own colors (true) or tinted with
// TextColor (false).
func BrandIcon(key string) (*ui.SVG, bool) {
	key = strings.ToLower(strings.TrimSpace(key))
	if k, ok := normalizeBrandKey(key); ok {
		spec, exists := brandIconSpecs[k]
		if !exists {
			return nil, false
		}
		return parsedBrandIcons[k], spec.color
	}
	return nil, false
}

func normalizeBrandKey(key string) (string, bool) {
	// Model family hints take precedence over host/provider routing hints when
	// key is a model string (e.g. "openrouter/anthropic/claude-3.7").
	switch {
	case strings.Contains(key, "claude"):
		return "claude", true
	case strings.Contains(key, "deepseek"):
		return "deepseek", true
	case strings.Contains(key, "gpt-") || strings.Contains(key, "chatgpt") || strings.Contains(key, "codex") || strings.Contains(key, "o1-") || strings.Contains(key, "o3-") || strings.Contains(key, "o4-"):
		return "openai", true
	case strings.Contains(key, "gemini"):
		return "gemini", true
	case strings.Contains(key, "qwen"):
		return "qwen", true
	case strings.Contains(key, "minimax"):
		return "minimax", true
	case strings.Contains(key, "mistral"):
		return "mistral", true
	case strings.Contains(key, "doubao"):
		return "doubao", true
	case strings.Contains(key, "hunyuan"):
		return "hunyuan", true
	case strings.Contains(key, "baichuan"):
		return "baichuan", true
	case strings.Contains(key, "step"):
		if strings.Contains(key, "stepfun") || strings.Contains(key, "step-") {
			return "stepfun", true
		}
	case strings.Contains(key, "perplexity"):
		return "perplexity", true
	}

	switch {
	case containsAny(key, "anthropic"):
		return "anthropic", true
	case containsAny(key, "githubcopilot", "github-copilot", "copilot"):
		return "copilot", true
	case containsAny(key, "github"):
		return "github", true
	case containsAny(key, "grok"):
		return "grok", true
	case containsAny(key, "kimi"):
		return "kimi", true
	case containsAny(key, "moonshot"):
		return "moonshot", true
	case containsAny(key, "vercel"):
		return "vercel", true
	case containsAny(key, "mimo"):
		return "mimo", true
	case containsAny(key, "openrouter"):
		return "openrouter", true
	case containsAny(key, "siliconcloud", "siliconflow", "硅基"):
		return "siliconcloud", true
	case containsAny(key, "bigmodel", "智谱", "glm", "zhipu"):
		return "zhipu", true
	case containsAny(key, "ollama"):
		return "ollama", true
	case containsAny(key, "magpie", "3425"):
		return "magpie", true
	case containsAny(key, "lobehub"):
		return "lobehub", true
	case containsAny(key, "groq"):
		return "groq", true
	case containsAny(key, "openai", "api.openai.com"):
		return "openai", true
	case containsAny(key, "xai", "x.ai"):
		return "xai", true
	}
	return "", false
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

// ProviderBrandIcon draws a LobeHub brand logo at the given square size.
// Colored logos keep their brand palette; monochrome logos follow the text color.
func ProviderBrandIcon(key string, size float32, color style.Color) {
	icon, colored := BrandIcon(key)
	if icon == nil {
		ui.Icon(lucide.Key).Style(style.Width(size), style.Height(size), style.NoShrink(true), style.TextColor(color))
		return
	}
	if colored {
		ui.Image(icon).Style(style.Width(size), style.Height(size), style.NoShrink(true), style.TextColor(color))
		return
	}
	ui.Icon(icon).Style(style.Width(size), style.Height(size), style.NoShrink(true), style.TextColor(color))
}

// ProviderBadge renders a framed brand logo badge for provider rows.
func ProviderBadge(key string, size, iconSize float32) {
	ui.Box().Style(
		style.Width(size),
		style.Height(size),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.Radius(theme.RadiusXL),
		style.Background(theme.Colors.ComponentOnContainerStrong),
		theme.ShadowDefault,
	).Children(func() {
		ProviderBrandIcon(key, iconSize, style.Palette.Text)
	})
}

// ProviderPopover renders the searchable add-provider popover menu.
func ProviderPopover(label, search string, open *ui.Signal[bool], query *ui.Signal[string], toggle func(bool), content func()) {
	addBtn := action.Button(label, action.ButtonProps{Variant: action.Primary, Size: action.SizeLG, Icon: lucide.Plus})
	addBtn.OnClick(func() {
		toggle(!open.Peek())
	})
	overlay.Popover(addBtn, open, func(panel ui.Element) {
		panel.Style(style.Width(348), style.Padding(8), style.Gap(6))
		ui.Row().Style(style.Width(style.Fill), style.Height(34), style.Padding(0, 10), style.Gap(8), style.Align(style.Center), style.Radius(theme.RadiusMD), style.Background(theme.Colors.Component)).Children(func() {
			ui.Icon(lucide.Search).Style(style.Width(15), style.Height(15), style.TextColor(style.Palette.TextMuted))
			in := ui.TextInputBase(query).Placeholder(search)
			in.Label(search).Style(style.Grow(1), style.MinWidth(0), style.FontSize(13.5)).AutoFocus()
		})
		layout.Divider()
		content()
	})
}

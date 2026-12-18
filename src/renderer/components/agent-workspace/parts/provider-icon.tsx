import {
  AmazonWebServicesDark,
  AmazonWebServicesLight,
  AnthropicDark,
  AnthropicLight,
  ClaudeAI,
  Cohere,
  DeepSeek,
  Gemini,
  GitHubCopilotDark,
  GitHubCopilotLight,
  Google,
  GrokDark,
  GrokLight,
  Groq,
  HuggingFace,
  Kimi,
  MicrosoftAzure,
  MistralAI,
  OllamaDark,
  OllamaLight,
  OpenAIDark,
  OpenAILight,
  OpenRouterDark,
  OpenRouterLight,
  PerplexityAI,
  QwenDark,
  QwenLight,
  TogetherAIDark,
  TogetherAILight,
  XAIDark,
  XAILight,
} from "@ridemountainpig/svgl-react"

import { SparklesIcon } from "lucide-react"
import { cn } from "@/lib/utils"
import { BrandIcon, type BrandIconSource } from "@/components/ui/brand-icon"

export type ModelProvider = string

const MARKS: Record<string, BrandIconSource> = {
  openai: { light: OpenAILight, dark: OpenAIDark },
  anthropic: { light: AnthropicLight, dark: AnthropicDark },
  claude: ClaudeAI,
  gemini: Gemini,
  google: Google,
  kimi: Kimi,
  deepseek: DeepSeek,
  qwen: { light: QwenLight, dark: QwenDark },
  xai: { light: XAILight, dark: XAIDark },
  grok: { light: GrokLight, dark: GrokDark },
  mistral: MistralAI,
  openrouter: { light: OpenRouterLight, dark: OpenRouterDark },
  ollama: { light: OllamaLight, dark: OllamaDark },
  groq: Groq,
  cohere: Cohere,
  perplexity: PerplexityAI,
  together: { light: TogetherAILight, dark: TogetherAIDark },
  bedrock: { light: AmazonWebServicesLight, dark: AmazonWebServicesDark },
  azure: MicrosoftAzure,
  huggingface: HuggingFace,
  copilot: { light: GitHubCopilotLight, dark: GitHubCopilotDark },
}

const ALIASES: [RegExp, string][] = [
  [/openai|gpt|^o\d|codex/, "openai"],
  [/anthropic/, "anthropic"],
  [/claude|sonnet|opus|haiku/, "claude"],
  [/gemini/, "gemini"],
  [/google|vertex/, "google"],
  [/kimi|moonshot/, "kimi"],
  [/deepseek/, "deepseek"],
  [/qwen|qwq|dashscope|alibaba/, "qwen"],
  [/^xai|x-ai/, "xai"],
  [/grok/, "grok"],
  [/mistral/, "mistral"],
  [/openrouter/, "openrouter"],
  [/ollama/, "ollama"],
  [/groq/, "groq"],
  [/cohere/, "cohere"],
  [/perplexity/, "perplexity"],
  [/together/, "together"],
  [/bedrock|amazon|aws/, "bedrock"],
  [/azure|microsoft/, "azure"],
  [/hugging\s*face|huggingface/, "huggingface"],
  [/copilot|github/, "copilot"],
]

function canonicalProvider(provider: string | undefined) {
  const value = (provider ?? "").trim().toLowerCase()
  if (!value) return "custom"
  if (MARKS[value]) return value
  return ALIASES.find(([pattern]) => pattern.test(value))?.[1] ?? "custom"
}

/** Real provider brand SVG, with a generic glyph only for unknown providers. */
export function ProviderIcon({
  provider,
  model,
  className,
}: {
  provider: string | undefined
  model?: string
  className?: string
}) {
  const modelKey = model ? canonicalProvider(model) : "custom"
  const key = modelKey !== "custom" ? modelKey : canonicalProvider(provider)
  const mark = MARKS[key]
  if (mark) return <BrandIcon icon={mark} color="brand" title={provider} data-brand={key} className={className} />
  return <SparklesIcon data-brand="custom" className={cn("text-muted-foreground", className)} />
}

/** Derives a real provider key from a provider id, model id or display label. */
export function modelProvider(model: string): ModelProvider | undefined {
  const key = canonicalProvider(model)
  return key === "custom" ? undefined : key
}

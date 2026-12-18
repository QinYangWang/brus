import type { ExtensionAPI, InlineExtension } from "@earendil-works/pi-coding-agent"
import { EMPHASIS_CONTEXT_WORDS, EMPHASIS_VOCABULARY } from "../../shared/emphasis.ts"

const pills = (words: readonly string[]) => words.map((word) => `[[${word}]]`).join(", ")

function guidance() {
  return `Brus renders assistant Markdown status labels as Pane UI badges. Use [[Word]] beside the subject it describes. Labels name a state or an ask, never an adjective. Keep labels under 32 characters and keep them out of code, paths, commands and literal output.

Use this shared vocabulary:
- Red, something is wrong: ${pills(EMPHASIS_VOCABULARY.error.slice(0, 4))}.
- Yellow, attention or action: ${pills(EMPHASIS_VOCABULARY.warning.slice(0, 8))}.
- Green, settled: ${pills(EMPHASIS_VOCABULARY.success.slice(0, 7))}.
- Solid red, consequences: ${pills(EMPHASIS_VOCABULARY.danger)}.
- Cyan, kind of work: ${pills(EMPHASIS_VOCABULARY.mode)}.
- Blue, ownership: ${pills(EMPHASIS_VOCABULARY.owner)}.
- Soft blue, context: ${pills(EMPHASIS_CONTEXT_WORDS)}.

Start substantive replies with a work label such as [[Investigate]] or [[Implement]]. Every failure or blocker carries a red label, and every unchecked claim carries [[Unverified]]. Known labels may include short detail, for example [[Passed 12/12]] or [[Failed: 3 tests]].`
}

export function createBrusEmphasisExtension(): InlineExtension {
  return {
    name: "brus-emphasis",
    hidden: true,
    factory(pi: ExtensionAPI) {
      pi.on("before_agent_start", (event) => {
        const sections = (event.systemPromptOptions.sections ??= {})
        sections.brus_emphasis = guidance()
      })
    },
  }
}

package uisite

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/QinYangWang/brus/internal/uicatalog"
)

func writeLLMFiles(staging, siteURL string, demos []uicatalog.Demo) error {
	var b strings.Builder
	b.WriteString("# Brus UI Components\n\n")
	b.WriteString("> Pure-Go UI components for Brus built on MyGo, rendered natively on desktop and in WebAssembly in browsers.\n\n")
	b.WriteString("## Usage\n\n")
	b.WriteString("Import `github.com/QinYangWang/brus/components` for product composites (PromptInput, Conversation, ModelDropdown, SubagentRow, etc.) and subpackages `components/action`, `choice`, `code`, `display`, `feedback`, `field`, `layout`, `nav`, `overlay`, `theme` for primitives.\n\n")
	b.WriteString("Local showcase server: `go run ./cmd/brus-ui`. Native desktop showcase: `go run ./components/catalog`.\n\n")
	for _, cat := range uicatalog.Categories() {
		b.WriteString("## " + cat + "\n\n")
		for _, d := range demos {
			if d.Category != cat {
				continue
			}
			fmt.Fprintf(&b, "- [%s](%s/%s/): %s\n", d.Name, siteURL, d.Slug, d.Summary)
		}
		b.WriteString("\n")
	}
	if err := os.WriteFile(filepath.Join(staging, "llms.txt"), []byte(b.String()), 0644); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(staging, "skills"), 0755); err != nil {
		return err
	}
	var sk strings.Builder
	sk.WriteString("---\nname: brus-ui\ndescription: Brus MyGo UI components and live WebAssembly showcase pages.\n---\n\n")
	sk.WriteString("# Brus UI Reference\n\n")
	sk.WriteString("Use `github.com/QinYangWang/brus/components` (package `components`) for Brus composites and its subpackages (`action`, `choice`, `code`, `display`, `feedback`, `field`, `layout`, `nav`, `overlay`, `theme`) for primitives. Do not import components from `desktop/` — the whole desktop component tree lives under root `components/`.\n\n")
	for _, d := range demos {
		fmt.Fprintf(&sk, "## %s (%s)\n\n%s\n\nDocs: %s/%s/\n\n```go\n%s\n```\n\n", d.Name, d.Slug, d.Summary, siteURL, d.Slug, d.Code)
	}
	return os.WriteFile(filepath.Join(staging, "skills", "brus-ui.md"), []byte(sk.String()), 0644)
}

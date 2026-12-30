package code_test

import (
	"testing"

	"github.com/QinYangWang/brus/components/code"
	"github.com/QinYangWang/brus/components/theme"
	"github.com/egoist/mygo/ui"
)

func TestCodeBlockCopy(t *testing.T) {
	copied := ""
	v := ui.NewTester(func() {
		theme.Apply(theme.Dark)
		code.CodeBlock("package main\nfunc main() {}", code.CodeBlockProps{
			Filename:        "main.go",
			Language:        "go",
			ShowLineNumbers: true,
			HighlightLines:  []int{2},
			MaxHeight:       120,
			OnCopy:          func(s string) { copied = s },
		})
	}, 480, 200)
	v.Frame()
	if err := v.Click("Copy"); err != nil {
		t.Fatal(err)
	}
	if copied != "package main\nfunc main() {}" {
		t.Fatalf("unexpected copied source: %q", copied)
	}
}

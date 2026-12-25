package desktop

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
)

// Pages compose controls and bind state. Keep native widget styling in components.
func TestControlsBelongToComponents(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fs := token.NewFileSet()
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fs, path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			pkg, ok := sel.X.(*ast.Ident)
			if !ok {
				return true
			}
			switch pkg.Name + "." + sel.Sel.Name {
			case "s.Radius", "style.Radius", "ui.Button", "ui.ButtonBase", "ui.PrimaryButton", "ui.TextInputBase", "ui.TextAreaBase", "ui.SelectBase", "ui.SegmentedBase", "ui.Popover", "ui.PopoverBase", "ui.DialogBase", "ui.SliderBase", "ui.Switch", "ui.SwitchBase", "ui.CheckboxBase", "ui.CheckboxStateBase", "ui.RadioBase", "ui.AccordionBase", "ui.TabsBase", "ui.ToastViewportBase", "ui.TooltipBase", "ui.Collapsible", "ui.CollapsibleBase", "ui.Icon", "ui.Text", "ui.Textf", "ui.List", "ui.ScrollView", "editor.View", "editor.DiffView", "markdown.View", "markdown.Stream", "terminal.View":
				t.Errorf("%s: reuse components/* first (use desktop/components only for Brus-specific composites) instead of %s.%s", fs.Position(call.Pos()), pkg.Name, sel.Sel.Name)
			case "s.Hex", "s.RGB", "s.RGBA", "s.LightDark", "style.Hex", "style.RGB", "style.RGBA", "style.LightDark":
				t.Errorf("%s: use theme.Colors or s.Palette tokens instead of hardcoded color %s.%s", fs.Position(call.Pos()), pkg.Name, sel.Sel.Name)
			}
			return true
		})
	}
}

// Brus-domain composites in desktop/components must reuse public components/*
// primitives and theme tokens instead of re-implementing standard controls.
func TestDesktopComponentsReusePublicPrimitives(t *testing.T) {
	replacements := map[string]string{
		"ui.Button":            "components/action.Button",
		"ui.PrimaryButton":     "components/action.Button",
		"ui.TabsBase":          "components/nav.Tabs",
		"ui.SegmentedBase":     "components/action.SegmentedControl",
		"ui.Switch":            "components/choice.Switch",
		"ui.SwitchBase":        "components/choice.Switch",
		"ui.CheckboxBase":      "components/choice.Checkbox",
		"ui.CheckboxStateBase": "components/choice.Checkbox",
		"ui.RadioBase":         "components/choice.RadioGroup",
		"ui.DialogBase":        "components/feedback.Dialog",
		"ui.AccordionBase":     "components/display.Accordion",
		"ui.TooltipBase":       "components/overlay.Tooltip",
		"ui.ToastViewportBase": "components/feedback.ToastViewport",
	}
	rawColorAllowlist := map[string]bool{
		"terminal.go":      true,
		"avatar_studio.go": true,
	}

	files, err := filepath.Glob(filepath.Join("components", "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	fs := token.NewFileSet()
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		base := filepath.Base(path)
		f, err := parser.ParseFile(fs, path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			pkg, ok := sel.X.(*ast.Ident)
			if !ok {
				return true
			}
			name := pkg.Name + "." + sel.Sel.Name
			if repl, banned := replacements[name]; banned {
				t.Errorf("%s: reuse %s instead of %s in desktop/components", fs.Position(call.Pos()), repl, name)
				return true
			}
			switch name {
			case "s.Hex", "s.RGB", "s.RGBA", "s.LightDark", "style.Hex", "style.RGB", "style.RGBA", "style.LightDark":
				if !rawColorAllowlist[base] {
					t.Errorf("%s: use theme.Colors or s.Palette tokens instead of hardcoded color %s (do not clone screenshot colors)", fs.Position(call.Pos()), name)
				}
			}
			return true
		})
	}
}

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
				t.Errorf("%s: move %s.%s into components or desktop/components", fs.Position(call.Pos()), pkg.Name, sel.Sel.Name)
			}
			return true
		})
	}
}

package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestCatalogNavigationAndThemes(t *testing.T) {
	v := ui.NewTester(catalogView, 1080, 760)
	v.Frame()

	for _, sec := range []string{"Foundations", "Typography", "Actions", "Fields", "Choice", "Display", "Feedback", "Navigation", "Overlays", "Layout", "Code"} {
		if err := v.Click(sec); err != nil {
			t.Fatalf("click section %q: %v", sec, err)
		}
		v.Frame()
	}

	if err := v.Click("Dark"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if err := v.Click("Light"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if err := v.Click("System"); err != nil {
		t.Fatal(err)
	}
	v.Frame()

	if err := v.Click("Feedback"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if err := v.Click("Open Dialog"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if err := v.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if err := v.Click("Success Toast"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if !v.HasText("Preferences updated.") {
		t.Fatalf("expected toast text, got %v", v.Texts())
	}
}

package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestCatalogNavigationAndThemes(t *testing.T) {
	v := ui.NewTester(catalogView, 1180, 780)
	v.Frame()

	for _, name := range []string{"Theme & Tokens", "Typography", "Button", "IconButton"} {
		if err := v.Click(name); err != nil {
			t.Fatalf("click demo %q: %v", name, err)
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
}

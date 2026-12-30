package uicatalog

import (
	"strings"
	"testing"
)

func TestRegistryIntegrity(t *testing.T) {
	demos := All()
	if len(demos) < 45 {
		t.Fatalf("expected at least 45 demos, got %d", len(demos))
	}
	seen := map[string]bool{}
	cats := map[string]bool{}
	for _, c := range Categories() {
		cats[c] = true
	}
	for _, d := range demos {
		if seen[d.Slug] {
			t.Fatalf("duplicate slug %q", d.Slug)
		}
		seen[d.Slug] = true
		if !cats[d.Category] {
			t.Errorf("demo %q has unknown category %q", d.Slug, d.Category)
		}
		if d.Render == nil || strings.TrimSpace(d.Summary) == "" || strings.TrimSpace(d.Code) == "" {
			t.Errorf("demo %q missing render, summary or code", d.Slug)
		}
		if _, ok := BySlug(d.Slug); !ok {
			t.Errorf("BySlug(%q) not found", d.Slug)
		}
	}
	if demos[0].Category != "General" {
		t.Fatalf("expected first category General, got %s", demos[0].Category)
	}
}

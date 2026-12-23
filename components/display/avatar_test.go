package display_test

import (
	"slices"
	"testing"

	"github.com/QinYangWang/brus/components/display"
	"github.com/egoist/mygo/ui"
)

func TestAvatarUsesDitherFallbackInsteadOfInitials(t *testing.T) {
	v := ui.NewTester(func() {
		display.Avatar("Ada Lovelace", nil)
	}, 80, 80)
	v.Frame()
	if texts := v.Texts(); slices.Contains(texts, "AL") || slices.Contains(texts, "A") {
		t.Fatalf("fallback avatar should render dither pixels, not initials text: %v", texts)
	}
	if display.DitherAvatar("Ada Lovelace") == display.DitherAvatar("Grace Hopper") {
		t.Fatal("different names should produce distinct cached dither avatars")
	}
}

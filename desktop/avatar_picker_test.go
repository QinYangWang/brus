package desktop

import (
	"testing"

	"github.com/QinYangWang/brus/desktop/dogart"
	"github.com/egoist/mygo/ui"
)

func TestWelcomeAndBotAvatarPickerPreviews(t *testing.T) {
	// 1. Animated welcome screen (Light & Dark)
	for _, tc := range []struct {
		name string
		dark bool
	}{
		{"welcome-dog-light", false},
		{"welcome-dog-dark", true},
	} {
		tc := tc
		saveDesktopPreview(t, tc.name, func() *ui.Tester {
			a := &app{}
			seedRedesignShell(a)
			a.chosen = true
			a.avatar = dogart.Presets[0].Config
			return newDesktopTester(a, tc.dark)
		})
	}

	// 2. Capy-style Bot Avatar Studio — Breeds tab (Light & Dark)
	for _, tc := range []struct {
		name string
		dark bool
	}{
		{"avatar-studio-breeds-light", false},
		{"avatar-studio-breeds-dark", true},
	} {
		tc := tc
		saveDesktopPreview(t, tc.name, func() *ui.Tester {
			a := &app{}
			seedRedesignShell(a)
			a.chosen = true
			a.avatar = dogart.Presets[0].Config
			a.avatarOpen = true
			a.avatarTab = 0
			return newDesktopTester(a, tc.dark)
		})
	}

	// 3. Capy-style Bot Avatar Studio — Accessories tab (Light & Dark)
	for _, tc := range []struct {
		name string
		dark bool
	}{
		{"avatar-studio-accessories-light", false},
		{"avatar-studio-accessories-dark", true},
	} {
		tc := tc
		saveDesktopPreview(t, tc.name, func() *ui.Tester {
			a := &app{}
			seedRedesignShell(a)
			a.chosen = true
			a.avatar = dogart.Presets[1].Config
			a.avatarOpen = true
			a.avatarTab = 1
			return newDesktopTester(a, tc.dark)
		})
	}
}

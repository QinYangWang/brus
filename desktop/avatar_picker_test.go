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

	// 2. Bot Avatar Studio — Breeds tab (Light & Dark)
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

	// 3. Bot Avatar Studio — Accessories tab (Light & Dark)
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

	// 4. Localized Squad Dialog & inline avatar picker popover
	saveDesktopPreview(t, "squad-dialog-zh", func() *ui.Tester {
		a := &app{}
		seedRedesignShell(a)
		a.lang = 2
		a.chosen = true
		a.squadDialogOpen = true
		a.squadDraft = SquadMember{Workspace: "brus", Server: "Local", Model: a.info.Models[0], Effort: "high", Avatar: dogart.DefaultAvatar()}
		pv := ui.NewTester(a.view, 1280, 820)
		pv.SetLocale("zh-Hans")
		pv.SetScale(2)
		for range 3 {
			pv.Frame()
		}
		return pv
	})
	saveDesktopPreview(t, "squad-dialog-popover-zh", func() *ui.Tester {
		a := &app{}
		seedRedesignShell(a)
		a.lang = 2
		a.chosen = true
		a.squadDialogOpen = true
		a.squadPickerOpen = true
		a.squadDraft = SquadMember{Workspace: "brus", Server: "Local", Model: a.info.Models[0], Effort: "high", Avatar: dogart.Presets[0].Config}
		pv := ui.NewTester(a.view, 1280, 820)
		pv.SetLocale("zh-Hans")
		pv.SetScale(2)
		for range 4 {
			pv.Frame()
		}
		return pv
	})
}

func TestBotAvatarI18nAndSquadInlinePicker(t *testing.T) {
	// Chinese Bot Avatar Studio
	azh := &app{host: "Local", lang: 2, avatarOpen: true}
	seedRedesignShell(azh)
	azh.lang = 2
	vzh := ui.NewTester(azh.view, 1000, 760)
	vzh.SetLocale("zh-Hans")
	vzh.Frame()
	for _, want := range []string{"狗狗头像", "品种", "配饰", "预设", "柴犬", "重置", "完成"} {
		if !vzh.HasText(want) {
			t.Fatalf("zh-Hans Bot Avatar Studio missing %q: %v", want, vzh.Texts())
		}
	}
	for _, gone := range []string{"Bot Avatar", "Breeds", "Accessories", "Reset", "Done"} {
		if vzh.HasText(gone) {
			t.Fatalf("zh-Hans Bot Avatar Studio leaked English %q: %v", gone, vzh.Texts())
		}
	}

	// English Bot Avatar Studio
	aen := &app{host: "Local", lang: 1, avatarOpen: true}
	seedRedesignShell(aen)
	ven := ui.NewTester(aen.view, 1000, 760)
	ven.SetLocale("en")
	ven.Frame()
	for _, want := range []string{"Bot Avatar", "Breeds", "Accessories", "Presets", "Shiba", "Reset", "Done"} {
		if !ven.HasText(want) {
			t.Fatalf("en Bot Avatar Studio missing %q: %v", want, ven.Texts())
		}
	}

	// Inline avatar picker popover inside SquadDialog
	asq := &app{host: "Local", lang: 2}
	seedRedesignShell(asq)
	asq.lang = 2
	asq.squadDialogOpen = true
	asq.squadDraft = SquadMember{Workspace: "brus", Server: "Local", Model: asq.info.Models[0], Effort: "high", Avatar: dogart.DefaultAvatar()}
	vsq := ui.NewTester(asq.view, 1000, 760)
	vsq.SetLocale("zh-Hans")
	vsq.Frame()
	if err := vsq.Click("自定义头像"); err != nil {
		t.Fatal(err, vsq.Texts())
	}
	vsq.Frame()
	for _, want := range []string{"品种", "配饰", "预设"} {
		if !vsq.HasText(want) {
			t.Fatalf("inline avatar picker missing %q: %v", want, vsq.Texts())
		}
	}
	if err := vsq.Click("柯基"); err != nil {
		t.Fatal(err, vsq.Texts())
	}
	vsq.Frame()
	if asq.squadDraft.Avatar.Breed != "corgi" {
		t.Fatalf("selecting breed in inline picker failed: got %q", asq.squadDraft.Avatar.Breed)
	}
}

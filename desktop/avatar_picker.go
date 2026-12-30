package desktop

import (
	"github.com/QinYangWang/brus/components"
	"github.com/QinYangWang/brus/components/dogart"
	"github.com/egoist/mygo/ui"
)

type botAvatarState struct {
	avatar        dogart.AvatarConfig
	avatarOpen    bool
	avatarTab     int // 0: Breeds, 1: Accessories, 2: Presets
	avatarOpenSig *ui.Signal[bool]
}

func (a *app) initAvatar() {
	cfg := a.avatar.Normalize()
	cfg.Swatch = "neutral"
	a.avatar = cfg
	if a.avatarOpenSig == nil {
		a.avatarOpenSig = ui.NewSignal(a.avatarOpen)
	}
}

func (a *app) closeAvatarPicker() {
	a.avatarOpen = false
	a.avatarForSquad = false
	a.avatarSquadID = ""
	setSig(a.avatarOpenSig, false)
	a.savePreferences()
	a.bump()
}

func (a *app) setBotAvatar(cfg dogart.AvatarConfig) {
	cfg = cfg.Normalize()
	cfg.Swatch = "neutral"
	a.avatar = cfg
	a.savePreferences()
	a.bump()
}

func brusLogoMark(size float32) ui.Element {
	return components.BrusLogoMark(size)
}

func (a *app) avatarText() *components.AvatarText {
	return &components.AvatarText{
		Title:          a.tr("avatarTitle"),
		Randomize:      a.tr("avatarRandomize"),
		TabBreeds:      a.tr("avatarTabBreeds"),
		TabAccessories: a.tr("avatarTabAccessories"),
		TabPresets:     a.tr("avatarTabPresets"),
		Hat:            a.tr("avatarHat"),
		Glasses:        a.tr("avatarGlasses"),
		Audio:          a.tr("avatarAudio"),
		Headphones:     a.tr("avatarHeadphones"),
		Trinket:        a.tr("avatarTrinket"),
		Reset:          a.tr("avatarReset"),
		Done:           a.tr("avatarDone"),
		BreedLabel:     func(id string) string { return a.tr("avatarBreed_" + id) },
		HatLabel:       func(id string) string { return a.tr("avatarHat_" + id) },
		EyewearLabel:   func(id string) string { return a.tr("avatarEye_" + id) },
		TrinketLabel:   func(id string) string { return a.tr("avatarTrinket_" + id) },
		SwatchLabel:    func(id string) string { return a.tr("avatarSwatch_" + id) },
		PresetLabel:    func(name string) string { return a.tr("avatarPreset_" + name) },
	}
}

func (a *app) botAvatarDialog() {
	a.initAvatar()
	components.BotAvatarDialog(components.BotAvatarDialogProps{
		Open:        a.avatarOpenSig,
		Rev:         a.rev,
		Text:        a.avatarText(),
		Current:     a.currentEditingAvatar,
		Tab:         func() int { return a.avatarTab },
		OnTab:       func(i int) { a.avatarTab = i; a.bump() },
		OnChange:    a.setEditingAvatar,
		OnRandomize: func() { a.setEditingAvatar(randomAvatarConfig()) },
		OnReset:     func() { a.setEditingAvatar(dogart.DefaultAvatar()) },
		OnDone:      a.closeAvatarPicker,
	})
}

package desktop

import (
	"math/rand/v2"

	dcomp "github.com/QinYangWang/brus/desktop/components"
	"github.com/QinYangWang/brus/desktop/dogart"
	"github.com/egoist/mygo/ui"
)

type botAvatarState struct {
	avatar           dogart.AvatarConfig
	avatarOpen       bool
	avatarTab        int // 0: Breeds, 1: Accessories, 2: Presets
	avatarOpenSig    *ui.Signal[bool]
	welcomePlayer    *ui.VideoPlayer
	welcomePlayerDrk bool
	welcomePlayerSet bool
}

func (a *app) initAvatar() {
	if a.avatar.Breed == "" {
		a.avatar = dogart.DefaultAvatar()
	} else {
		a.avatar = a.avatar.Normalize()
	}
	if a.avatarOpenSig == nil {
		a.avatarOpenSig = ui.NewSignal(a.avatarOpen)
	}
}

func (a *app) openAvatarPicker() {
	a.init()
	a.avatarOpen = true
	setSig(a.avatarOpenSig, true)
	a.bump()
}

func (a *app) closeAvatarPicker() {
	a.avatarOpen = false
	setSig(a.avatarOpenSig, false)
	a.savePreferences()
	a.bump()
}

func (a *app) setBotAvatar(cfg dogart.AvatarConfig) {
	a.avatar = cfg.Normalize()
	a.savePreferences()
	a.bump()
}

func (a *app) randomizeBotAvatar() {
	cfg := dogart.AvatarConfig{
		Breed:      dogart.Breeds[rand.IntN(len(dogart.Breeds))].ID,
		Hat:        dogart.Hats[rand.IntN(len(dogart.Hats))].ID,
		Eyewear:    dogart.Eyewears[rand.IntN(len(dogart.Eyewears))].ID,
		Headphones: rand.IntN(3) == 0,
		Trinket:    dogart.Trinkets[rand.IntN(len(dogart.Trinkets))].ID,
		Swatch:     dogart.Swatches[rand.IntN(len(dogart.Swatches))].ID,
	}
	a.setBotAvatar(cfg)
}

func (a *app) currentWelcomePlayer(dark bool) *ui.VideoPlayer {
	if a.welcomePlayerSet && a.welcomePlayerDrk == dark {
		return a.welcomePlayer
	}
	if a.welcomePlayer != nil {
		a.welcomePlayer.Close()
		a.welcomePlayer = nil
	}
	p, err := dogart.WelcomePlayer(dark)
	if err == nil {
		a.welcomePlayer = p
	}
	a.welcomePlayerDrk = dark
	a.welcomePlayerSet = true
	return a.welcomePlayer
}

func brusLogoMark(size float32) ui.Element {
	return dcomp.BrusLogoMark(size)
}

func (a *app) botAvatarButton(size float32, tooltip string) ui.Element {
	a.initAvatar()
	return dcomp.BotAvatarButton(a.avatar, size, tooltip, a.openAvatarPicker)
}

func (a *app) welcomeHero() {
	a.initAvatar()
	dark := dogart.IsDark()
	dcomp.WelcomeHero(a.currentWelcomePlayer(dark), a.avatar, a.openAvatarPicker)
}

func (a *app) botAvatarDialog() {
	a.initAvatar()
	dcomp.BotAvatarDialog(dcomp.BotAvatarDialogProps{
		Open:        a.avatarOpenSig,
		Rev:         a.rev,
		Current:     func() dogart.AvatarConfig { return a.avatar },
		Tab:         func() int { return a.avatarTab },
		OnTab:       func(i int) { a.avatarTab = i; a.bump() },
		OnChange:    a.setBotAvatar,
		OnRandomize: a.randomizeBotAvatar,
		OnReset:     func() { a.setBotAvatar(dogart.DefaultAvatar()) },
		OnDone:      a.closeAvatarPicker,
	})
}

package desktop

import (
	"slices"
	"strings"

	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/display"
	"github.com/QinYangWang/brus/components/field"
	"github.com/QinYangWang/brus/components/layout"
	"github.com/QinYangWang/brus/components/lucide"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var trashIcon = lucide.Trash

type shortcutAction struct {
	id, label, initial string
	run                func(*app)
}

var navigationActions = []shortcutAction{
	{"search", "actSearch", "K", func(a *app) { a.show("search") }},
	{"find", "actFind", "F", func(a *app) { a.openFindBar() }},
	{"new", "actNew", "N", (*app).newChat},
	{"back", "actBack", "[", (*app).goBack},
	{"forward", "actForward", "]", (*app).goForward},
	{"sidebar", "actSidebar", "", func(a *app) {
		a.hidden = !a.hidden
		setSig(a.hiddenSig, a.hidden)
		a.bump()
	}},
	{"settings", "actSettings", ",", func(a *app) { a.settings("general") }},
}

// Store the portable part only. The platform supplies Command or Control.
var bindingKeys = func() map[string]ui.Key {
	keys := map[string]ui.Key{"[": ui.KeyBracketLeft, "]": ui.KeyBracketRight, ",": ui.KeyComma}
	for k := ui.KeyA; k <= ui.KeyZ; k++ {
		keys[string('A'+rune(k-ui.KeyA))] = k
	}
	for k := ui.Key0; k <= ui.Key9; k++ {
		keys[string('0'+rune(k-ui.Key0))] = k
	}
	return keys
}()

func bindingLabel(key string) string {
	base, shift := strings.CutPrefix(key, "Shift+")
	mod := strings.TrimSuffix(modifier, "+")
	if shift {
		mod = "Shift + " + mod
	}
	return mod + " + " + base
}

func bindingParts(key string) (ui.Modifiers, ui.Key) {
	base, shift := strings.CutPrefix(key, "Shift+")
	mods := ui.Cmd
	if shift {
		mods |= ui.Shift
	}
	return mods, bindingKeys[base]
}

func defaultShortcuts() map[string][]string {
	m := map[string][]string{}
	for _, act := range navigationActions {
		m[act.id] = []string{}
		if act.initial != "" {
			m[act.id] = []string{act.initial}
		}
	}
	return m
}

func validatedShortcuts(saved map[string][]string) map[string][]string {
	if len(saved) == 0 {
		return nil
	}
	out := defaultShortcuts()
	seen := map[string]bool{}
	for _, act := range navigationActions {
		keys, ok := saved[act.id]
		if !ok {
			keys = out[act.id]
		}
		for _, key := range keys {
			if _, k := bindingParts(key); k == ui.KeyUnknown || seen[key] || reservedBinding(key) {
				return nil
			}
			seen[key] = true
		}
		out[act.id] = keys
	}
	return out
}

func reservedBinding(key string) bool {
	return slices.Contains([]string{"A", "C", "V", "X", "Z", "Y", "Shift+Z", "Shift+V", "Q", "H", "M"}, key)
}

func (a *app) shortcutHint(id string) string {
	if keys := a.shortcuts[id]; len(keys) > 0 {
		base, shift := strings.CutPrefix(keys[0], "Shift+")
		if shift {
			return "Shift+" + modifier + base
		}
		return modifier + base
	}
	return ""
}

func (a *app) handleShortcuts() {
	if a.shortcuts == nil {
		a.shortcuts = defaultShortcuts()
	}
	ui.Dynamic(func() {
		a.rev.Get()
		if canonicalPage(a.page) != "shortcuts" {
			a.recording, a.shortcutError = "", ""
		}
		if a.recording != "" {
			ui.Shortcut(0, ui.KeyEscape, func() {
				a.recording, a.shortcutError = "", ""
				a.bump()
			})
			for base, k := range bindingKeys {
				for _, prefix := range []string{"", "Shift+"} {
					key := prefix + base
					mods, _ := bindingParts(key)
					ui.Shortcut(mods, k, func() {
						if reservedBinding(key) {
							a.shortcutError = a.tr("shortcutReserved")
							a.bump()
							return
						}
						for _, act := range navigationActions {
							if slices.Contains(a.shortcuts[act.id], key) {
								a.shortcutError = a.trf("shortcutConflict", a.tr(act.label))
								a.bump()
								return
							}
						}
						a.shortcuts[a.recording] = append(a.shortcuts[a.recording], key)
						a.recording, a.shortcutError = "", ""
						a.savePreferences()
						a.bump()
					})
				}
			}
			return
		}
		for _, act := range navigationActions {
			act := act
			for _, key := range a.shortcuts[act.id] {
				mods, k := bindingParts(key)
				ui.Shortcut(mods, k, func() { act.run(a) })
			}
		}
	})
}

func (a *app) shortcutPage() {
	layout.SettingsIntro(a.tr("shortcutsDesc"))
	ui.Box().Style(s.Width(s.Fill), s.Margin(14, 0, 0, 0)).Children(func() {
		field.SearchInput(a.shortcutFilterSig, a.tr("searchShortcutsLbl"), field.InputProps{Placeholder: a.tr("searchShortcutsLbl") + "…"}).ReadOnly(func() bool { a.rev.Get(); return a.recording != "" })
	})
	ui.Dynamic(func() {
		a.rev.Get()
		filter := a.shortcutFilterSig.Get()
		if a.shortcuts == nil {
			a.shortcuts = defaultShortcuts()
		}
		found := false
		var filtered []shortcutAction
		navTitle := a.tr("secNavigation")
		for _, act := range navigationActions {
			label := a.tr(act.label)
			text := navTitle + " " + label
			for _, key := range a.shortcuts[act.id] {
				text += " " + bindingLabel(key)
			}
			if act.id == a.recording || matches(text, filter) {
				filtered = append(filtered, act)
			}
		}
		if len(filtered) > 0 {
			found = true
			layout.SettingsSection(navTitle, func() {
				for i, act := range filtered {
					act := act
					label := a.tr(act.label)
					desc := ""
					if a.recording == act.id {
						desc = a.trf("recordHint", strings.TrimSuffix(modifier, "+"))
						if a.shortcutError != "" {
							desc = a.shortcutError
						}
					}
					layout.SettingsRow(i == 0, label, desc, func() {
						ui.Column().Key(act.id).Style(s.Gap(6), s.Align(s.End)).Children(func() {
							keys := a.shortcuts[act.id]
							for j, key := range keys {
								j, key := j, key
								ui.Row().Key(key).Style(s.Align(s.Center), s.Gap(4)).Children(func() {
									display.Kbd(bindingLabel(key), display.KbdProps{Fit: true})
									action.IconButton(trashIcon, a.tr("deleteShortcut")+label+" "+bindingLabel(key)).OnClick(func() {
										a.shortcuts[act.id] = slices.Delete(slices.Clone(keys), j, j+1)
										a.savePreferences()
										a.bump()
									})
								})
							}
						})
						if a.recording == act.id {
							action.IconButton(lucide.Close, a.tr("cancelRecord")).OnClick(func() {
								a.recording, a.shortcutError = "", ""
								a.bump()
							})
						} else {
							action.IconButton(lucide.Plus, a.tr("addShortcutPrefix")+label+a.tr("addShortcutSuffix")).OnClick(func() {
								a.recording, a.shortcutError = act.id, ""
								a.bump()
							})
						}
					})
				}
			})
		}
		inputTitle := a.tr("secChatInput")
		var inputRows [][]string
		for _, row := range [][]string{{a.tr("send"), "Enter", bindingLabel("Enter")}, {a.tr("newline"), "Shift + Enter"}} {
			if matches(inputTitle+" "+strings.Join(row, " "), filter) {
				inputRows = append(inputRows, row)
			}
		}
		if len(inputRows) > 0 {
			found = true
			layout.SettingsSection(inputTitle, func() {
				for i, row := range inputRows {
					layout.SettingsRow(i == 0, row[0], "", func() {
						for _, key := range row[1:] {
							display.Kbd(key, display.KbdProps{Fit: true})
						}
					})
				}
			})
		}
		if !found {
			display.Text(a.tr("noMatchingShortcuts")).Style(s.TextColor(s.Palette.TextMuted))
		}
	})
	action.Button(a.tr("resetShortcuts"), action.ButtonProps{Variant: action.Secondary, Size: action.SizeLG}).Style(s.AlignSelf(s.End)).OnClick(func() {
		a.shortcuts = defaultShortcuts()
		a.recording, a.shortcutError = "", ""
		a.savePreferences()
		a.bump()
	})
}

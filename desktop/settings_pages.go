package desktop

import (
	"fmt"

	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/field"
	"github.com/QinYangWang/brus/components/layout"
	"github.com/egoist/mygo/ui"
)

func (a *app) generalPage() {
	layout.SettingsIntro(a.tr("defaultModelHint"))
	layout.SettingsSection(a.tr("language"), func() {
		langOpts := []string{a.tr("langSystem"), "English", "简体中文"}
		cur := langOpts[0]
		if a.lang >= 0 && a.lang < len(langOpts) {
			cur = langOpts[a.lang]
		}
		layout.SettingsRow(true, a.tr("language"), a.tr("langHint"), func() {
			field.Select(a.tr("language"), cur, langOpts, 150, func(i int) {
				a.setLanguage(i)
			})
		})
	})
	layout.SettingsSection(a.tr("newChat"), func() {
		ui.Dynamic(func() {
			a.rev.Get()
			models := a.info.Models
			if len(models) == 0 {
				layout.SettingsRow(true, a.tr("defaultModel"), a.tr("noModels"), func() {
					action.Button(a.tr("configureProviders"), action.ButtonProps{Variant: action.Secondary, Size: action.SizeLG}).OnClick(func() { a.settings("providers") })
				})
				return
			}
			if a.model < 0 || a.model >= len(models) {
				a.model = 0
			}
			summary := a.tr("availableModels") + a.summaryNames(models[:min(3, len(models))])
			if len(models) > 3 || len([]rune(summary)) > 48 {
				summary = fmt.Sprintf(a.tr("availableModels")+"%d", len(models))
			}
			layout.SettingsRow(true, a.tr("defaultModel"), summary, func() {
				field.Select(a.tr("defaultModel"), models[a.model], models, 200, func(i int) { a.model = i; a.bump() })
			})
		})
		layout.SettingsRow(false, a.tr("effortLabel"), a.tr("effortHint"), func() {
			action.SegmentedControl(a.effortSig, []string{a.tr("effortDefault"), a.tr("effortLow"), a.tr("effortMedium"), a.tr("effortHigh")}, nil).Label(a.tr("effortLabel"))
		})
	})
}

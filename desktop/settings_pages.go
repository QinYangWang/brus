package desktop

import (
	"fmt"

	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/display"
	"github.com/QinYangWang/brus/components/field"
	"github.com/QinYangWang/brus/components/layout"
	"github.com/QinYangWang/brus/components/lucide"
	s "github.com/egoist/mygo/style"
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
	layout.SettingsSection(a.tr("modeLabel"), func() {
		layout.SettingsRow(true, a.tr("modeLabel"), a.tr("newChatMode"), func() {
			action.SegmentedControl(a.modeSig, []string{a.tr("modeAsk"), a.tr("modeRead"), a.tr("modeWrite")}, nil).Label(a.tr("modeLabel"))
		})
	})
	display.Text(a.tr("modeHint")).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
}

func (a *app) devicePage() {
	layout.SettingsIntro(a.tr("switchDeviceHint"))
	ui.Dynamic(func() {
		a.rev.Get()
		host := a.hostName(a.host)
		if host == "" {
			host = a.tr("unselected")
		}
		layout.SettingsSection(a.tr("groupDevice"), func() {
			layout.SettingsRow(true, host, "", func() {
				action.Button(a.tr("refresh"), action.ButtonProps{Variant: action.Tertiary, Size: action.SizeLG, Icon: lucide.Refresh}).Disabled(a.busy).OnClick(func() { a.load(a.snap.Session.ID, "", nil) })
			})
			layout.SettingsRow(false, a.tr("connStatus"), "", func() {
				display.Badge(a.connectionLabel(a.connection), display.BadgeProps{Variant: display.BadgeOutline})
			})
			for _, row := range []struct {
				title string
				items []string
			}{{a.tr("workspace"), a.info.Workspaces}, {a.tr("model"), a.info.Models}} {
				layout.SettingsDivider(false)
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12), s.MinHeight(46), s.Padding(10, 12)).Children(func() {
					display.Text(row.title).Style(s.Width(84), s.FontSize(14))
					display.Text(a.summaryNames(row.items)).Selectable().Style(s.Grow(1), s.MinWidth(0), s.TextColor(s.Palette.TextMuted))
				})
			}
			value, detail := a.tr("no"), a.tr("readOnlyNoDetail")
			if a.info.ReadOnly {
				value, detail = a.tr("yes"), a.tr("readOnlyYesDetail")
			}
			layout.SettingsRow(false, a.tr("readOnly"), detail, func() { display.Badge(value, display.BadgeProps{Variant: display.BadgeOutline}) })
		})
		if len(a.targets) > 1 {
			layout.SettingsSection(a.tr("grpDevices"), func() {
				for i, target := range a.targets {
					target := target
					active := target.Name == a.host
					layout.SettingsItem(i == 0, lucide.Device, a.hostName(target.Name), a.tr("confirmOpen"), a.tr("current"), active, a.busy, func() { a.switchTarget(target) })
				}
			})
			display.Text(a.tr("switchDeviceHint")).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
		}
	})
	a.renderProviderSettings()
}

func (a *app) projectsPage() {
	layout.SettingsIntro(a.tr("projectsDesc"))
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10), s.Margin(14, 0, 0, 0)).Children(func() {
		ui.Box().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
			field.SearchInput(a.projectFilterSig, a.tr("findProject"), field.InputProps{Placeholder: a.tr("findProject") + "…"})
		})
		action.Button(a.tr("addProject"), action.ButtonProps{Variant: action.Primary, Size: action.SizeLG}).Disabled(func() bool { a.rev.Get(); return a.busy }).OnClick(a.openCreateProjectDialog)
	})
	ui.Dynamic(func() {
		a.rev.Get()
		filter := a.projectFilterSig.Get()
		names := a.projects()
		host := a.hostName(a.host)
		if host == "" {
			host = a.tr("groupDevice")
		}
		layout.SettingsSection(host, func() {
			first := true
			for _, name := range names {
				name := name
				if matches(name, filter) {
					layout.SettingsItem(first, lucide.Folder, name, a.tr("newChat"), a.tr("current"), false, a.busy, func() { a.choose(name, false) })
					first = false
				}
			}
			if first {
				message := a.tr("noProjectFound")
				if len(names) == 0 {
					message = a.tr("noWorkspacesHint")
				}
				display.Text(message).Style(s.Padding(14, 12), s.TextColor(s.Palette.TextMuted))
			}
		})
	})
}

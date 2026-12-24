package desktop

import (
	"fmt"
	"slices"

	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/display"
	"github.com/QinYangWang/brus/components/field"
	"github.com/QinYangWang/brus/components/layout"
	"github.com/QinYangWang/brus/components/lucide"
	"github.com/QinYangWang/brus/components/theme"
	dcomp "github.com/QinYangWang/brus/desktop/components"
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

func (a *app) connectionStatusColor() s.Color {
	switch a.connectionLabel(a.connection) {
	case a.tr("connConnected"):
		return s.Palette.Success
	case a.tr("connConnecting"), a.tr("connReconnecting"):
		return s.Palette.Warning
	case a.tr("connError"):
		return s.Palette.Danger
	default:
		return s.Palette.TextMuted
	}
}

func (a *app) devicePage() {
	showAllWorkspaces := ui.NewSignal(false)
	showAllModels := ui.NewSignal(false)
	layout.SettingsIntro(a.tr("switchDeviceHint"))
	ui.Dynamic(func() {
		a.rev.Get()
		host := a.hostName(a.host)
		if host == "" {
			host = a.tr("unselected")
		}
		layout.SettingsGroup(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12), s.Padding(14, 16)).Children(func() {
				layout.IconTile(lucide.Device, 40, 20)
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
					display.Text(host).Style(s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text), s.MaxLines(1), s.Ellipsis("…"))
					ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
						display.Text(a.tr("connStatus")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
						layout.StatusDot(a.connectionStatusColor())
						display.Text(a.connectionLabel(a.connection)).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text))
					})
				})
				action.Button(a.tr("refresh"), action.ButtonProps{Variant: action.Transparent, Size: action.SizeLG, Icon: lucide.Refresh}).Style(s.Background(theme.Colors.ComponentOnContainerStrong), theme.ShadowDefault).Disabled(a.busy).OnClick(func() { a.load(a.snap.Session.ID, "", nil) })
			})
			layout.SettingsDivider(false)

			chipBlock := func(title string, items []string, icon *ui.SVG, maxChips int, expanded *ui.Signal[bool]) {
				ui.Column().Style(s.Width(s.Fill), s.Gap(8), s.Padding(12, 16)).Children(func() {
					display.Text(title).Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(s.Palette.TextMuted))
					if len(items) == 0 {
						display.Text(a.tr("none")).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
						return
					}
					limit := maxChips
					if expanded != nil && expanded.Get() {
						limit = len(items)
					}
					ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(6)).Children(func() {
						for i, item := range items {
							if i >= limit {
								break
							}
							if icon == nil {
								dcomp.ModelChip(item, item, a.info.ModelProviders[item])
							} else {
								layout.Chip(item, icon)
							}
						}
						if len(items) > limit {
							layout.ChipButton(fmt.Sprintf("+%d", len(items)-limit), func() { expanded.Set(true); a.bump() })
						} else if expanded != nil && expanded.Get() && len(items) > maxChips {
							layout.ChipButton(a.tr("showLess"), func() { expanded.Set(false); a.bump() })
						}
					})
				})
			}
			chipBlock(a.tr("workspace"), a.info.Workspaces, lucide.Folder, 12, showAllWorkspaces)
			layout.SettingsDivider(false)
			chipBlock(a.tr("model"), a.info.Models, nil, 4, showAllModels)

			value, detail := a.tr("no"), a.tr("readOnlyNoDetail")
			if a.info.ReadOnly {
				value, detail = a.tr("yes"), a.tr("readOnlyYesDetail")
			}
			layout.SettingsRow(false, a.tr("readOnly"), detail, func() {
				display.Badge(value, display.BadgeProps{Variant: display.BadgeDefault, Shape: display.BadgePill})
			})
		})

		if len(a.targets) > 1 {
			layout.SettingsSection(a.tr("switchDeviceSection"), func() {
				for i, target := range a.targets {
					target := target
					if i > 0 {
						layout.SettingsDivider(false)
					}
					active := target.Name == a.host
					b := action.ButtonSlot(a.hostName(target.Name), action.ButtonProps{Variant: action.Transparent, Size: action.SizeLG}).Style(
						s.Width(s.Fill), s.Height(56), s.Justify(s.Start), s.Align(s.Center), s.Padding(0, 14), s.Gap(10),
					).Key("device-target:" + target.Name).Disabled(a.busy)
					b.Children(func() {
						layout.IconTile(lucide.Device, 32, 16)
						display.Text(a.hostName(target.Name)).Style(s.FontSize(13.5), s.FontWeight(s.Medium), s.Grow(1), s.MinWidth(0), s.MaxLines(1), s.Ellipsis("…"))
						if active {
							display.Badge(a.tr("current"), display.BadgeProps{Variant: display.BadgeDefault})
						} else {
							display.Icon(lucide.ChevronRight, 13).Style(s.TextColor(s.Palette.TextMuted))
						}
					})
					b.OnClick(func() { a.switchTarget(target) })
				}
			})
		}
	})
	a.renderProviderSettings()
}

func (a *app) projectsPage() {
	layout.SettingsIntro(a.tr("projectsDesc"))
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10), s.Margin(12, 0, 2, 0)).Children(func() {
		ui.Box().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
			field.SearchInput(a.projectFilterSig, a.tr("findProject"), field.InputProps{Placeholder: a.tr("findProject") + "…", Icon: lucide.Search})
		})
		action.Button(a.tr("addProject"), action.ButtonProps{Variant: action.Primary, Size: action.SizeLG, Icon: lucide.Plus}).Style(s.Height(34)).Disabled(func() bool { a.rev.Get(); return a.busy }).OnClick(a.openCreateProjectDialog)
	})
	ui.Dynamic(func() {
		a.rev.Get()
		filter := a.projectFilterSig.Get()
		names := a.projects()
		var shown []string
		for _, name := range names {
			if matches(name, filter) {
				shown = append(shown, name)
			}
		}
		host := a.hostName(a.host)
		if host == "" {
			host = a.tr("groupDevice")
		}
		ui.Column().Style(s.Width(s.Fill), s.Gap(8), s.Margin(14, 0, 0, 0)).Children(func() {
			display.Text(host).Style(s.FontWeight(s.Semibold), s.FontSize(13.5), s.TextColor(s.Palette.Text))
			layout.SettingsGroup(func() {
				if len(shown) == 0 {
					message := a.tr("noProjectFound")
					if len(names) == 0 {
						message = a.tr("noWorkspacesHint")
					}
					ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12), s.Padding(28, 16)).Children(func() {
						display.Icon(lucide.Folder, 24).Style(s.TextColor(s.Palette.TextMuted))
						display.Text(message).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
						if len(names) == 0 {
							action.Button(a.tr("addProject"), action.ButtonProps{Variant: action.Primary, Size: action.SizeLG, Icon: lucide.Plus}).OnClick(a.openCreateProjectDialog)
						}
					})
					return
				}
				for i, name := range shown {
					name := name
					if i > 0 {
						layout.SettingsDivider(false)
					}
					chats := 0
					for _, sess := range a.sessions {
						if sess.Workspace == name && !a.isArchived(sess.ID) {
							chats++
						}
					}
					wi := slices.Index(a.info.Workspaces, name)
					current := wi >= 0 && wi == a.workspace
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(0, 8, 0, 0), s.Gap(4)).Children(func() {
						b := action.ButtonSlot(name, action.ButtonProps{Variant: action.Transparent, Size: action.SizeLG}).Style(
							s.Grow(1), s.MinWidth(0), s.Height(58), s.Justify(s.Start), s.Align(s.Center), s.Padding(0, 14), s.Gap(12),
						).Key("settings-project:" + name).Disabled(a.busy).Tooltip(name)
						b.Children(func() {
							layout.IconTile(lucide.Folder, 34, 17)
							ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
								display.Text(name).Style(s.FontSize(14), s.FontWeight(s.Medium), s.MaxLines(1), s.Ellipsis("…"))
								countLabel := a.trf("projectChatCountFmt", chats)
								if chats == 1 {
									countLabel = a.tr("projectChatCountOne")
								}
								display.Text(countLabel).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
							})
							if current {
								display.Badge(a.tr("current"), display.BadgeProps{Variant: display.BadgeDefault})
							} else {
								display.Icon(lucide.ChevronRight, 14).Style(s.TextColor(s.Palette.TextMuted))
							}
						})
						b.OnClick(func() { a.choose(name, false) })
						action.IconButton(lucide.Trash, a.tr("removeProject")+" "+name, action.ButtonProps{
							Variant: action.Transparent,
							Size:    action.SizeIconSM,
							Tooltip: a.tr("removeProject"),
						}).Disabled(a.c == nil || a.busy).OnClick(func() { a.openRemoveProjectDialog(name) })
					})
				}
			})
		})
	})
}

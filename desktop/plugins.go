package desktop

import (
	"strings"

	"github.com/QinYangWang/brus/client"
	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/display"
	"github.com/QinYangWang/brus/components/field"
	"github.com/QinYangWang/brus/components/layout"
	"github.com/QinYangWang/brus/components/lucide"
	"github.com/QinYangWang/brus/components/nav"
	"github.com/QinYangWang/brus/durable"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type pluginsState struct {
	tabSig     *ui.Signal[int] // 0: skills, 1: mcp
	querySig   *ui.Signal[string]
	manageOpen bool
}

func (p *pluginsState) init() {
	if p.tabSig != nil {
		return
	}
	p.tabSig = ui.NewSignal(0)
	p.querySig = ui.NewSignal("")
}

type pluginRowItem struct {
	key         string
	title       string
	description string
	badge       string
	tooltip     string
	icon        *ui.SVG
}

func pluginIcon(name string, isMCP bool) *ui.SVG {
	if isMCP {
		return lucide.Globe
	}
	lower := strings.ToLower(name)
	switch {
	case strings.Contains(lower, "design") || strings.Contains(lower, "ui") || strings.Contains(lower, "elyx"):
		return lucide.Sparkles
	case strings.Contains(lower, "code") || strings.Contains(lower, "dev") || strings.Contains(lower, "go") || strings.Contains(lower, "git"):
		return lucide.Code
	case strings.Contains(lower, "doc") || strings.Contains(lower, "write") || strings.Contains(lower, "note"):
		return lucide.FileText
	case strings.Contains(lower, "term") || strings.Contains(lower, "cli") || strings.Contains(lower, "rex") || strings.Contains(lower, "bash"):
		return lucide.Terminal
	default:
		return lucide.Puzzle
	}
}

func skillCardTitle(name string) string {
	parts := strings.FieldsFunc(name, func(r rune) bool { return r == '-' || r == '_' })
	if len(parts) == 0 {
		return name
	}
	for i, p := range parts {
		if len(p) > 0 {
			parts[i] = strings.ToUpper(p[:1]) + p[1:]
		}
	}
	return strings.Join(parts, " ")
}

func (a *app) pluginsPage() {
	a.plugins.init()
	a.rt.init()
	if _, ok := a.c.(client.SettingsClient); !ok {
		layout.SettingsIntro(a.tr("secUnsupported"))
		return
	}
	if !a.rt.loaded && !a.rt.loading {
		a.loadRuntimeSettings(false)
	}

	ui.Watch(a.plugins.tabSig.Get, func(_, prev int) {
		if prev >= 0 {
			a.plugins.querySig.Set("")
		}
	})

	savePluginSettings := func() {
		cfg, err := a.rt.collect()
		if err != nil {
			a.rt.errMsg = err.Error()
			a.rt.notice = ""
			a.bump()
			return
		}
		a.saveRuntimeSettings(cfg)
	}

	// Standard Brus toolbar row: nav.Tabs + field.SearchInput + Refresh + Manage.
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10), s.Margin(10, 0, 2, 0)).Children(func() {
		nav.Tabs(a.plugins.tabSig, []string{a.tr("tabSkills"), a.tr("tabMCP")}, nav.TabsProps{Size: nav.TabsMD})
		ui.Box().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
			ui.Dynamic(func() {
				a.rev.Get()
				hint := a.tr("searchSkills")
				if a.plugins.tabSig.Get() == 1 {
					hint = a.tr("searchMCP")
				}
				field.SearchInput(a.plugins.querySig, hint, field.InputProps{
					Placeholder: hint + "…",
					Icon:        lucide.Search,
				})
			})
		})
		action.IconButton(lucide.Refresh, a.tr("refresh"), action.ButtonProps{
			Variant: action.Transparent,
			Size:    action.SizeMD,
			Tooltip: a.tr("refresh"),
		}).Disabled(func() bool { a.rev.Get(); return a.rt.loading || a.rt.saving }).OnClick(func() {
			a.loadRuntimeSettings(true)
		})
		ui.Show(func() bool { return a.plugins.tabSig.Get() == 0 }, func() {
			action.Button(a.tr("pluginManage"), action.ButtonProps{
				Variant: action.Secondary,
				Size:    action.SizeMD,
				Icon:    lucide.Sliders,
			}).OnClick(func() {
				a.plugins.manageOpen = !a.plugins.manageOpen
				a.bump()
			})
		})
	})

	ui.Dynamic(func() {
		a.rev.Get()
		if a.rt.errMsg != "" {
			display.Text(a.rt.errMsg).Style(s.FontSize(12.5), s.TextColor(s.Palette.Danger), s.Margin(4, 0))
		} else if a.rt.notice != "" {
			display.Text(a.rt.notice).Style(s.FontSize(12.5), s.TextColor(s.Palette.Success), s.Margin(4, 0))
		}
	})

	ui.Dynamic(func() {
		a.rev.Get()
		tab := a.plugins.tabSig.Get()
		query := strings.TrimSpace(a.plugins.querySig.Get())
		if tab == 0 {
			if a.plugins.manageOpen {
				layout.SettingsSection(a.tr("skillsDirs"), func() {
					layout.SettingsRow(true, a.tr("skillsDirs"), "", func() {
						ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
							ui.Box().Style(s.Width(280)).Children(func() {
								field.Input(a.rt.skillsDirsSig, a.tr("skillsDirs"), field.InputProps{
									Size:        field.InputMD,
									Placeholder: "~/.brus/skills, ~/.agents/skills",
								})
							})
							action.Button(a.tr("pluginSave"), action.ButtonProps{
								Variant: action.Primary,
								Size:    action.SizeMD,
							}).Disabled(a.rt.saving).OnClick(savePluginSettings)
						})
					})
				})
			}

			builtinItems, globalItems, projectItems := buildSkillRows(a.rt.view.Skills, query)
			if len(builtinItems) > 0 || a.rt.view.Settings.UseBuiltinSkills() {
				layout.SettingsSection(a.tr("skillsBuiltin"), func() {
					a.pluginRows(builtinItems, a.tr("skillsEmptyBuiltin"))
				})
			}
			layout.SettingsSection(a.tr("skillsGlobal"), func() {
				a.pluginRows(globalItems, a.tr("skillsEmptyGlobal"))
			})
			layout.SettingsSection(a.tr("skillsProject"), func() {
				a.pluginRows(projectItems, a.tr("skillsEmptyProject"))
			})
			return
		}

		// MCP tab
		layout.SettingsSection(a.tr("mcpEndpoint"), func() {
			layout.SettingsRow(true, a.tr("mcpEndpoint"), "", func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Box().Style(s.Width(260)).Children(func() {
						field.Input(a.rt.mcpEndpointSig, a.tr("mcpEndpoint"), field.InputProps{
							Size:        field.InputMD,
							Placeholder: "http://127.0.0.1:8080/mcp",
						})
					})
					action.Button(a.tr("pluginClear"), action.ButtonProps{
						Variant: action.Secondary,
						Size:    action.SizeMD,
					}).Disabled(a.rt.saving).OnClick(func() {
						a.rt.mcpEndpointSig.Set("")
						savePluginSettings()
					})
					action.Button(a.tr("pluginSave"), action.ButtonProps{
						Variant: action.Primary,
						Size:    action.SizeMD,
					}).Disabled(a.rt.saving).OnClick(savePluginSettings)
				})
			})
		})

		mcpItems := buildMCPRows(a.rt.view.MCPTools, query)
		layout.SettingsSection(a.tr("mcpToolsSection"), func() {
			a.pluginRows(mcpItems, a.tr("mcpEmpty"))
		})
	})
}

func (a *app) pluginRows(items []pluginRowItem, emptyText string) {
	if len(items) == 0 {
		ui.Row().Style(s.Width(s.Fill), s.Padding(16, 14)).Children(func() {
			display.TextMuted(emptyText).Style(s.FontSize(13))
		})
		return
	}
	for i, item := range items {
		layout.SettingsDivider(i == 0)
		row := ui.Row().Style(
			s.Width(s.Fill),
			s.Align(s.Center),
			s.Gap(12),
			s.MinHeight(56),
			s.Padding(10, 14),
		).Key(item.key)
		if item.tooltip != "" {
			row.Tooltip(item.tooltip)
		}
		row.Children(func() {
			layout.IconTile(item.icon, 36, 17)
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.MinWidth(0), s.Align(s.Center), s.Gap(6)).Children(func() {
					display.Text(item.title).Style(
						s.FontSize(13.5),
						s.FontWeight(s.Medium),
						s.TextColor(s.Palette.Text),
						s.MaxLines(1),
						s.Ellipsis("…"),
					)
					if item.badge != "" {
						display.Badge(item.badge, display.BadgeProps{
							Variant: display.BadgeDefault,
							Size:    display.BadgeSM,
						})
					}
				})
				if item.description != "" {
					display.Text(item.description).Style(
						s.FontSize(12),
						s.TextColor(s.Palette.TextMuted),
						s.MaxLines(1),
						s.Ellipsis("…"),
					)
				}
			})
			display.IconMuted(lucide.Check, 14)
		})
	}
}

func buildSkillRows(skills []durable.DiscoveredSkill, query string) (builtinItems, globalItems, projectItems []pluginRowItem) {
	for _, sk := range skills {
		if query != "" && !matches(sk.Name+" "+sk.Description+" "+sk.Workspace, query) {
			continue
		}
		tip := sk.SourceDir
		if tip == "" {
			tip = sk.Path
		}
		item := pluginRowItem{
			key:         "skill:" + sk.Scope + ":" + sk.Workspace + ":" + sk.Name,
			title:       skillCardTitle(sk.Name),
			description: sk.Description,
			tooltip:     tip,
			icon:        pluginIcon(sk.Name, false),
		}
		switch sk.Scope {
		case "project":
			item.badge = sk.Workspace
			projectItems = append(projectItems, item)
		case "builtin":
			builtinItems = append(builtinItems, item)
		default:
			globalItems = append(globalItems, item)
		}
	}
	return builtinItems, globalItems, projectItems
}

func buildMCPRows(tools []durable.DiscoveredMCPTool, query string) []pluginRowItem {
	var items []pluginRowItem
	for _, tool := range tools {
		if query != "" && !matches(tool.Name+" "+tool.Description, query) {
			continue
		}
		title := strings.TrimPrefix(tool.Name, "mcp_")
		items = append(items, pluginRowItem{
			key:         "mcp:" + tool.Name,
			title:       skillCardTitle(title),
			description: tool.Description,
			tooltip:     tool.Name,
			icon:        pluginIcon(title, true),
		})
	}
	return items
}

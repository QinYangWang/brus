package components

import (
	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/display"
	"github.com/QinYangWang/brus/components/feedback"
	"github.com/QinYangWang/brus/components/field"
	"github.com/QinYangWang/brus/components/layout"
	"github.com/QinYangWang/brus/components/lucide"
	kitTheme "github.com/QinYangWang/brus/components/theme"
	"github.com/QinYangWang/brus/desktop/dogart"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// SidebarSectionHeader renders a compact sidebar section header with trailing
// action buttons (e.g. "+" and "...").
func SidebarSectionHeader(title string, trailing func()) ui.Element {
	row := ui.Row().Style(
		s.Width(s.Fill),
		s.Height(26),
		s.Padding(0, 4, 0, 8),
		s.Align(s.Center),
		s.Gap(4),
	)
	row.Children(func() {
		display.Text(title).Style(
			s.FontSize(12.5),
			s.FontWeight(s.Medium),
			s.TextColor(s.Palette.TextMuted),
			s.MaxLines(1),
			s.Ellipsis("…"),
		)
		ui.Spacer()
		if trailing != nil {
			ui.Row().Style(s.Align(s.Center), s.Gap(2), s.NoShrink(true)).Children(trailing)
		}
	})
	return row
}

// ProjectsSectionHeader renders the Projects sidebar section header with a
// hover-revealed collapse/expand-all chevron beside the label and trailing actions.
func ProjectsSectionHeader(title string, collapsedAll bool, onToggleAll func(), trailing func()) ui.Element {
	hovered := ui.NewSignal(false)
	row := ui.Row().Style(
		s.Width(s.Fill),
		s.Height(26),
		s.Padding(0, 4, 0, 8),
		s.Align(s.Center),
		s.Gap(4),
	)
	row.OnHover(func(in bool) { hovered.Set(in) })
	row.Children(func() {
		btn := ui.ButtonBase().Role(ui.RoleButton).Label(title).Style(
			s.Height(24),
			s.MinWidth(0),
			s.Padding(0, 2, 0, 0),
			s.Gap(4),
			s.Align(s.Center),
			s.Justify(s.Start),
			s.Background(s.Transparent),
			kitTheme.FocusRing,
		)
		btn.Children(func() {
			display.Text(title).Style(
				s.FontSize(12.5),
				s.FontWeight(s.Medium),
				s.MaxLines(1),
				s.Ellipsis("…"),
				s.Dynamic(func() s.Attr {
					if hovered.Get() {
						return s.TextColor(s.Palette.Text)
					}
					return s.TextColor(s.Palette.TextMuted)
				}),
			)
			ui.Show(hovered.Get, func() {
				ic := lucide.ChevronDown
				if collapsedAll {
					ic = lucide.ChevronRight
				}
				ui.Icon(ic).Style(s.Width(12), s.Height(12), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
			})
		})
		if onToggleAll != nil {
			btn.OnClick(onToggleAll)
		}
		ui.Spacer()
		if trailing != nil {
			ui.Row().Style(s.Align(s.Center), s.Gap(2), s.NoShrink(true)).Children(trailing)
		}
	})
	return row
}

// SquadRowProps configures a Paw Squad row in the sidebar.
type SquadRowProps struct {
	Avatar        dogart.AvatarConfig
	Title         string
	Subtitle      string
	Selected      bool
	Disabled      bool
	OnClick       func()
	HoverTrailing func()
}

// SquadRow renders a compact sidebar row featuring a 32x32 rounded bot avatar,
// medium title, and muted subtitle with optional hover trailing actions.
func SquadRow(p SquadRowProps) ui.Element {
	hovered := ui.NewSignal(false)
	c := ui.Current()
	showTrailing := func() bool { return hovered.Get() || (c != nil && c.PopoverMenuOpen()) }
	bg := s.Transparent
	if p.Selected {
		bg = kitTheme.Colors.Component
	}
	row := ui.Row().Style(
		s.Width(s.Fill),
		s.MinHeight(44),
		s.Align(s.Center),
		s.Radius(kitTheme.RadiusLG),
		s.Padding(5, 6, 5, 8),
		s.Gap(6),
		s.Background(bg),
		s.Hover(s.Background(kitTheme.Colors.Component)),
	)
	row.OnHover(func(in bool) { hovered.Set(in) })
	row.Children(func() {
		btn := ui.ButtonBase().Role(ui.RoleButton).Label(p.Title).Disabled(p.Disabled).Style(
			s.Grow(1),
			s.MinWidth(0),
			s.Justify(s.Start),
			s.Align(s.Center),
			s.Padding(0),
			s.Gap(9),
			s.Background(s.Transparent),
			kitTheme.FocusRing,
		)
		btn.Children(func() {
			ui.Box().Style(
				s.Width(32),
				s.Height(32),
				s.Radius(kitTheme.RadiusLG),
				s.Overflow(s.Clip),
				s.NoShrink(true),
			).Children(func() {
				ui.Image(func() ui.ImageSource {
					return dogart.AvatarBitmap(p.Avatar, dogart.IsDark())
				}).Style(s.Width(32), s.Height(32))
			})
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1), s.Align(s.Start)).Children(func() {
				display.Text(p.Title).Style(
					s.FontSize(13),
					s.FontWeight(s.Medium),
					s.TextColor(s.Palette.Text),
					s.MaxLines(1),
					s.Ellipsis("…"),
				)
				if p.Subtitle != "" {
					display.Text(p.Subtitle).Style(
						s.FontSize(11.5),
						s.TextColor(s.Palette.TextMuted),
						s.MaxLines(1),
						s.Ellipsis("…"),
					)
				}
			})
		})
		if p.OnClick != nil {
			btn.OnClick(p.OnClick)
		}
		if p.HoverTrailing != nil {
			ui.Show(showTrailing, func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(2), s.NoShrink(true)).Children(p.HoverTrailing)
			})
		}
	})
	return row
}

// SquadDialogProps configures the Paw Squad New/Edit member modal with an
// inline avatar picker popover and borderless property rows.
type SquadDialogProps struct {
	Open              *ui.Signal[bool]
	Rev               *ui.Signal[int]
	PickerOpen        *ui.Signal[bool]
	Text              *AvatarText
	Title             string
	NameSig           *ui.Signal[string]
	NamePlaceholder   string
	SubmitLabel       string
	CancelLabel       string
	AvatarLabel       string
	ProjectLabel      string
	ServerLabel       string
	ModelLabel        string
	EffortLabel       string
	NoneLabel         string
	Avatar            func() dogart.AvatarConfig
	OnAvatarChange    func(dogart.AvatarConfig)
	OnRandomizeAvatar func()
	ProjectValue      func() string
	ProjectOptions    func() []string
	OnProject         func(int)
	ServerValue       func() string
	ServerOptions     func() []string
	OnServer          func(int)
	ModelRaw          func() string
	ModelValue        func() string
	ModelOptions      func() []string
	OnModel           func(int)
	EffortValue       func() string
	EffortOptions     func() []string
	OnEffort          func(int)
	OnCancel          func()
	OnSubmit          func()
	CanSubmit         func() bool
}

// SquadDialog renders the New/Edit Squad Member modal with a centered avatar
// opening an inline customization popover, borderless centered name input,
// and sleek divided property rows with right-aligned inline selectors.
func SquadDialog(p SquadDialogProps) {
	pickerOpen := p.PickerOpen
	if pickerOpen == nil {
		pickerOpen = ui.NewSignal(false)
	}
	pickerTab := ui.NewSignal(0)
	ui.Watch(p.Open.Get, func(open, _ bool) {
		if !open && pickerOpen.Peek() {
			pickerOpen.Set(false)
		}
	})

	feedback.Dialog(p.Open, feedback.DialogProps{
		Title:          p.Title,
		TitleSize:      feedback.DialogTitleBase,
		BorderedFooter: false,
		Width:          460,
	}, func() {
		ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10), s.Padding(6, 0, 12, 0)).Children(func() {
			avatarBtn := ui.ButtonBase().Role(ui.RoleButton).Label(p.AvatarLabel).Tooltip(p.AvatarLabel).Style(
				s.Width(84),
				s.Height(84),
				s.Radius(kitTheme.Radius2XL),
				s.Overflow(s.Clip),
				s.BorderWidth(1),
				s.BorderColor(kitTheme.Colors.BorderSubtle),
				s.Hover(s.Opacity(0.9)),
				kitTheme.FocusRing,
			)
			avatarBtn.Children(func() {
				ui.Image(func() ui.ImageSource {
					if p.Rev != nil {
						p.Rev.Get()
					}
					return dogart.AvatarBitmap(p.Avatar(), dogart.IsDark())
				}).Style(s.Width(84), s.Height(84))
			})
			avatarBtn.OnClick(func() {
				pickerOpen.Set(!pickerOpen.Peek())
			})

			ui.PopoverBase(avatarBtn, pickerOpen, func(panel ui.Element) {
				panel.Style(
					s.Width(372),
					s.Padding(12),
					s.Gap(10),
					s.Radius(kitTheme.Radius2XL),
					s.Background(kitTheme.Colors.Modal),
					s.BorderWidth(1),
					s.BorderColor(kitTheme.Colors.BorderDefault),
					kitTheme.ShadowLarge,
				)
				ui.Dynamic(func() {
					if p.Rev != nil {
						p.Rev.Get()
					}
					t := p.Text.defaults()
					dark := dogart.IsDark()
					cfg := p.Avatar().Normalize()
					tab := pickerTab.Get()

					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(4)).Children(func() {
						tabs := []string{t.TabBreeds, t.TabAccessories, t.TabPresets}
						for i, label := range tabs {
							i, label := i, label
							active := tab == i
							bg := s.Transparent
							fg := s.Palette.TextMuted
							weight := s.Regular
							if active {
								bg = kitTheme.Colors.Component
								fg = s.Palette.Text
								weight = s.Medium
							}
							tb := ui.ButtonBase().Role(ui.RoleTab).Label(label).Checked(active).Style(
								s.Height(28),
								s.Padding(0, 10),
								s.Radius(kitTheme.RadiusLG),
								s.Background(bg),
								s.Hover(s.Background(kitTheme.Colors.Component)),
								kitTheme.FocusRing,
							)
							tb.Children(func() {
								display.Text(label).Style(s.FontSize(12.5), s.FontWeight(weight), s.TextColor(fg))
							})
							tb.OnClick(func() { pickerTab.Set(i) })
						}
						ui.Spacer()
						action.IconButton(lucide.Refresh, t.Randomize, action.ButtonProps{
							Variant: action.Transparent,
							Size:    action.SizeIconSM,
							Tooltip: t.Randomize,
						}).OnClick(p.OnRandomizeAvatar)
					})

					switch tab {
					case 0:
						const columns = 5
						for start := 0; start < len(dogart.Breeds); start += columns {
							end := min(start+columns, len(dogart.Breeds))
							ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Gap(6)).Children(func() {
								for _, b := range dogart.Breeds[start:end] {
									b := b
									selected := cfg.Breed == b.ID
									borderCol := kitTheme.Colors.BorderSubtle
									borderW := float32(1)
									if selected {
										borderCol = s.Palette.Focus
										borderW = 2
									}
									label := t.breed(b.ID, b.Label)
									tile := ui.ButtonBase().Role(ui.RoleButton).Label(label).Tooltip(label).Style(
										s.Width(58),
										s.Height(58),
										s.Radius(kitTheme.RadiusXL),
										s.Overflow(s.Clip),
										s.BorderWidth(borderW),
										s.BorderColor(borderCol),
										s.Hover(s.Opacity(0.88)),
										kitTheme.FocusRing,
									)
									tile.Children(func() {
										previewCfg := cfg
										previewCfg.Breed = b.ID
										ui.Image(dogart.AvatarBitmap(previewCfg, dark)).Style(s.Width(58), s.Height(58))
									})
									tile.OnClick(func() {
										if p.OnAvatarChange != nil {
											next := cfg
											next.Breed = b.ID
											p.OnAvatarChange(next)
										}
									})
								}
							})
						}
					case 1:
						ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
							avatarOptionRow(t.Hat, dogart.Hats, t.hat, cfg.Hat, func(id string) {
								if p.OnAvatarChange != nil {
									next := cfg
									next.Hat = id
									p.OnAvatarChange(next)
								}
							})
							avatarOptionRow(t.Glasses, dogart.Eyewears, t.eyewear, cfg.Eyewear, func(id string) {
								if p.OnAvatarChange != nil {
									next := cfg
									next.Eyewear = id
									p.OnAvatarChange(next)
								}
							})
							ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
								display.Text(t.Audio).Style(s.Width(52), s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
								avatarChip(t.Headphones, cfg.Headphones, func() {
									if p.OnAvatarChange != nil {
										next := cfg
										next.Headphones = !cfg.Headphones
										p.OnAvatarChange(next)
									}
								})
							})
							avatarOptionRow(t.Trinket, dogart.Trinkets, t.trinket, cfg.Trinket, func(id string) {
								if p.OnAvatarChange != nil {
									next := cfg
									next.Trinket = id
									p.OnAvatarChange(next)
								}
							})
						})
					case 2:
						ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Justify(s.SpaceBetween), s.Gap(6)).Children(func() {
							for _, preset := range dogart.Presets {
								preset := preset
								selected := cfg == preset.Config
								borderCol := kitTheme.Colors.BorderSubtle
								borderW := float32(1)
								if selected {
									borderCol = s.Palette.Focus
									borderW = 2
								}
								label := t.preset(preset.Label)
								tile := ui.ButtonBase().Role(ui.RoleButton).Label(label).Tooltip(label).Style(
									s.Padding(3),
									s.Radius(kitTheme.RadiusXL),
									s.Align(s.Center),
									s.Hover(s.Background(kitTheme.Colors.Component)),
									kitTheme.FocusRing,
								)
								tile.Children(func() {
									ui.Column().Style(s.Align(s.Center), s.Gap(3)).Children(func() {
										ui.Box().Style(
											s.Width(46),
											s.Height(46),
											s.Radius(kitTheme.RadiusLG),
											s.Overflow(s.Clip),
											s.BorderWidth(borderW),
											s.BorderColor(borderCol),
										).Children(func() {
											ui.Image(dogart.AvatarBitmap(preset.Config, dark)).Style(s.Width(46), s.Height(46))
										})
										display.Text(label).Style(s.FontSize(10.5), s.TextColor(s.Palette.TextMuted))
									})
								})
								tile.OnClick(func() {
									if p.OnAvatarChange != nil {
										p.OnAvatarChange(preset.Config)
									}
								})
							}
						})
					}

					layout.Divider()
					avatarSwatchRow(cfg, dark, t, 24, kitTheme.RadiusMD, p.OnAvatarChange)
				})
			}, ui.Placement{Side: ui.SideBottom, Align: s.Center, Offset: 8})

			ui.Box().Style(s.Width(260)).Children(func() {
				ui.TextInputBase(p.NameSig).Label(p.NamePlaceholder).Placeholder(p.NamePlaceholder).Style(
					s.Width(s.Fill),
					s.Height(34),
					s.Padding(0, 8),
					s.TextAlign(s.Center),
					s.FontSize(17),
					s.FontWeight(s.Medium),
					s.Background(s.Transparent),
					s.BorderWidth(0),
				)
			})
		})

		ui.Column().Style(s.Width(s.Fill), s.Gap(0)).Children(func() {
			ui.Dynamic(func() {
				if p.Rev != nil {
					p.Rev.Get()
				}
				squadInlineRow(true, p.ProjectLabel, p.NoneLabel, lucide.Folder, "", p.ProjectValue(), p.ProjectOptions(), p.OnProject)
				squadInlineRow(false, p.ServerLabel, p.NoneLabel, lucide.Device, "", p.ServerValue(), p.ServerOptions(), p.OnServer)
				rawModel := ""
				if p.ModelRaw != nil {
					rawModel = p.ModelRaw()
				}
				squadInlineRow(false, p.ModelLabel, p.NoneLabel, lucide.Code, rawModel, p.ModelValue(), p.ModelOptions(), p.OnModel)
				squadInlineRow(false, p.EffortLabel, p.NoneLabel, lucide.Sliders, "", p.EffortValue(), p.EffortOptions(), p.OnEffort)
			})
		})
	}, func() {
		action.Button(p.CancelLabel, action.ButtonProps{Variant: action.Tertiary, Size: action.SizeLG}).OnClick(p.OnCancel)
		submit := action.Button(p.SubmitLabel, action.ButtonProps{Variant: action.Primary, Size: action.SizeLG}).OnClick(p.OnSubmit)
		if p.CanSubmit != nil {
			submit.Disabled(func() bool { return !p.CanSubmit() })
		}
	})
}

func squadInlineRow(first bool, label, noneLabel string, icon *ui.SVG, brandModel, value string, options []string, onChange func(int)) {
	if !first {
		layout.Divider()
	}
	ui.Row().Style(s.Width(s.Fill), s.Height(48), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(12)).Children(func() {
		display.Text(label).Style(s.FontSize(13.5), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text), s.NoShrink(true))
		if len(options) == 0 {
			display.Text(noneLabel).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
			return
		}
		curIdx := 0
		for i, opt := range options {
			if opt == value {
				curIdx = i
				break
			}
		}
		idxSig := ui.NewSignal(curIdx)
		sel := ui.SelectBase(idxSig)
		trigger := sel.Trigger.Label(label).Value(value).Style(
			s.Height(30),
			s.MaxWidth(280),
			s.Padding(0, 8),
			s.Gap(6),
			s.Align(s.Center),
			s.Justify(s.End),
			s.Radius(kitTheme.RadiusLG),
			s.Background(s.Transparent),
			s.Hover(s.Background(kitTheme.Colors.Component)),
			kitTheme.FocusRing,
		)
		trigger.Children(func() {
			if brandModel != "" {
				if bi, _ := BrandIcon(brandModel); bi != nil {
					ProviderBrandIcon(brandModel, 15, s.Palette.Text)
				} else if icon != nil {
					display.IconMuted(icon, 14)
				}
			} else if icon != nil {
				display.IconMuted(icon, 14)
			}
			display.Text(value).Style(s.FontSize(13), s.TextColor(s.Palette.Text), s.MaxLines(1), s.Ellipsis("…"), s.MinWidth(0), s.Shrink(1))
			ui.Icon(lucide.ChevronDown).Style(s.Width(11), s.Height(11), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
		})
		sel.Popup(func(panel ui.Element) {
			panel.Style(field.SelectPanelStyle(), s.MinWidth(220), s.MaxWidth(320), s.Overflow(s.Clip))
			field.ScrollArrows(ui.NewScrollState(), 238, "", "", func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(field.SelectOptionGap)).Children(func() {
					for i, name := range options {
						i, name := i, name
						sel.Item(i).Label(name).Style(field.SelectRowStyle()).Children(func() {
							ui.Text(name).Style(field.SelectLabelStyle())
							ui.Box().Style(s.Width(15), s.Height(15), s.NoShrink(true)).Children(func() {
								ui.Show(func() bool { return idxSig.Get() == i }, field.SelectCheck)
							})
						})
					}
				})
			})
		}, ui.Placement{Side: ui.SideBottom, Align: s.End, Offset: 4})
		trigger.OnChange(func() {
			if onChange != nil {
				onChange(idxSig.Peek())
			}
		})
	})
}

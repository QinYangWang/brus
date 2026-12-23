package components

import (
	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/display"
	"github.com/QinYangWang/brus/components/feedback"
	"github.com/QinYangWang/brus/components/phosphor"
	kitTheme "github.com/QinYangWang/brus/components/theme"
	"github.com/QinYangWang/brus/desktop/dogart"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// BrusLogoMark renders the Brus black-and-white line-art dog project logo,
// automatically inverted for Dark mode.
func BrusLogoMark(size float32) ui.Element {
	dark := dogart.IsDark()
	return ui.Image(dogart.LogoBitmap(dark)).Style(
		s.Width(size),
		s.Height(size),
		s.NoShrink(true),
	)
}

// BotAvatarButton renders the customized Capy-style line-art dog avatar as a
// clickable squircle that opens the Bot Avatar Studio.
func BotAvatarButton(cfg dogart.AvatarConfig, size float32, tooltip string, onClick func()) ui.Element {
	dark := dogart.IsDark()
	rad := float32(kitTheme.RadiusLG)
	if size >= 44 {
		rad = kitTheme.Radius2XL
	} else if size <= 24 {
		rad = kitTheme.RadiusMD
	}
	btn := ui.ButtonBase().Role(ui.RoleButton).Label(tooltip).Tooltip(tooltip).Style(
		s.Width(size),
		s.Height(size),
		s.NoShrink(true),
		s.Radius(rad),
		s.Overflow(s.Clip),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Hover(s.Opacity(0.88)),
		kitTheme.FocusRing,
	)
	btn.Children(func() {
		ui.Image(dogart.AvatarBitmap(cfg, dark)).Style(s.Width(size), s.Height(size))
	})
	if onClick != nil {
		btn.OnClick(onClick)
	}
	return btn
}

// WelcomeHero renders the animated MyGo plugins/render black-and-white line-art
// dog stage alongside the customizable bot avatar pill.
func WelcomeHero(player *ui.VideoPlayer, cfg dogart.AvatarConfig, onCustomize func()) {
	dark := dogart.IsDark()
	ui.Row().Style(
		s.Width(s.Fill),
		s.Align(s.Center),
		s.Justify(s.SpaceBetween),
		s.Gap(16),
		s.Margin(0, 0, 12, 0),
	).Children(func() {
		ui.Box().Style(
			s.Width(176),
			s.Height(124),
			s.Radius(kitTheme.Radius2XL),
			s.Overflow(s.Clip),
			s.Align(s.Center),
			s.Justify(s.Center),
		).Children(func() {
			if player != nil {
				ui.Video(player).Style(s.Width(176), s.Height(124))
			} else {
				ui.Image(dogart.WelcomeFrameBitmap(0, dark)).Style(s.Width(164), s.Height(123))
			}
		})

		btn := ui.ButtonBase().Role(ui.RoleButton).Label("Customize bot avatar").Style(
			s.Padding(6, 12, 6, 6),
			s.Radius(kitTheme.Radius2XL),
			s.Background(kitTheme.Colors.Card),
			s.BorderWidth(1),
			s.BorderColor(kitTheme.Colors.BorderSubtle),
			s.Hover(s.Background(kitTheme.Colors.Component)),
			kitTheme.FocusRing,
		)
		btn.Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(10)).Children(func() {
				ui.Box().Style(
					s.Width(36),
					s.Height(36),
					s.Radius(kitTheme.RadiusXL),
					s.Overflow(s.Clip),
					s.NoShrink(true),
				).Children(func() {
					ui.Image(dogart.AvatarBitmap(cfg, dark)).Style(s.Width(36), s.Height(36))
				})
				ui.Column().Style(s.Gap(1), s.Align(s.Start)).Children(func() {
					display.Text(dogart.FindBreed(cfg.Breed).Label).Style(
						s.FontSize(12.5),
						s.FontWeight(s.Semibold),
						s.TextColor(s.Palette.Text),
					)
					display.Text("Customize avatar").Style(
						s.FontSize(11.5),
						s.TextColor(s.Palette.TextMuted),
					)
				})
			})
		})
		if onCustomize != nil {
			btn.OnClick(onCustomize)
		}
	})
}

// BotAvatarDialogProps wires state and callbacks into the Capy-style Bot Avatar Studio.
type BotAvatarDialogProps struct {
	Open        *ui.Signal[bool]
	Rev         *ui.Signal[int]
	Current     func() dogart.AvatarConfig
	Tab         func() int
	OnTab       func(int)
	OnChange    func(dogart.AvatarConfig)
	OnRandomize func()
	OnReset     func()
	OnDone      func()
}

// BotAvatarDialog renders the Capy-style Custom Bot Avatar Generator modal.
func BotAvatarDialog(p BotAvatarDialogProps) {
	feedback.Dialog(p.Open, feedback.DialogProps{
		Title:          "Bot Avatar",
		TitleSize:      feedback.DialogTitleBase,
		BorderedFooter: true,
		Width:          516,
	}, func() {
		ui.Dynamic(func() {
			if p.Rev != nil {
				p.Rev.Get()
			}
			dark := dogart.IsDark()
			cfg := p.Current().Normalize()
			tab := p.Tab()

			ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10), s.Padding(2, 0, 4, 0)).Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(12)).Children(func() {
					ui.Box().Style(s.Width(32), s.Height(32))
					ui.Box().Style(
						s.Width(96),
						s.Height(96),
						s.Radius(kitTheme.Radius4XL),
						s.Overflow(s.Clip),
						s.BorderWidth(1),
						s.BorderColor(kitTheme.Colors.BorderDefault),
					).Children(func() {
						ui.Image(dogart.AvatarBitmap(cfg, dark)).Style(s.Width(96), s.Height(96))
					})
					action.IconButton(phosphor.Refresh, "Randomize avatar", action.ButtonProps{
						Variant: action.Secondary,
						Size:    action.SizeMD,
						Tooltip: "Randomize",
					}).Style(s.Width(32), s.Height(32), s.Padding(0)).OnClick(p.OnRandomize)
				})

				action.SegmentedControlControlled(
					[]string{"Breeds", "Accessories", "Presets"},
					nil,
					tab,
					p.OnTab,
				)
			})

			ui.Column().Style(
				s.Width(s.Fill),
				s.Padding(12),
				s.Gap(10),
				s.Radius(kitTheme.RadiusXL),
				s.Background(kitTheme.Colors.Card),
				s.BorderWidth(1),
				s.BorderColor(kitTheme.Colors.BorderSubtle),
			).Children(func() {
				switch tab {
				case 0:
					ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Gap(6)).Children(func() {
						for _, b := range dogart.Breeds {
							b := b
							selected := cfg.Breed == b.ID
							borderCol := kitTheme.Colors.BorderSubtle
							borderW := float32(1)
							if selected {
								borderCol = s.Palette.Focus
								borderW = 2
							}
							tile := ui.ButtonBase().Role(ui.RoleButton).Label(b.Label).Style(
								s.Padding(4),
								s.Radius(kitTheme.RadiusXL),
								s.Align(s.Center),
								s.Hover(s.Background(kitTheme.Colors.Component)),
								kitTheme.FocusRing,
							)
							tile.Children(func() {
								ui.Column().Style(s.Align(s.Center), s.Gap(4)).Children(func() {
									ui.Box().Style(
										s.Width(54),
										s.Height(54),
										s.Radius(kitTheme.RadiusLG),
										s.Overflow(s.Clip),
										s.BorderWidth(borderW),
										s.BorderColor(borderCol),
									).Children(func() {
										previewCfg := cfg
										previewCfg.Breed = b.ID
										ui.Image(dogart.AvatarBitmap(previewCfg, dark)).Style(s.Width(54), s.Height(54))
									})
									txtCol := s.Palette.TextMuted
									txtWeight := s.Regular
									if selected {
										txtCol = s.Palette.Text
										txtWeight = s.Semibold
									}
									display.Text(b.Label).Style(s.FontSize(11), s.FontWeight(txtWeight), s.TextColor(txtCol))
								})
							})
							tile.OnClick(func() {
								next := cfg
								next.Breed = b.ID
								p.OnChange(next)
							})
						}
					})

				case 1:
					avatarOptionRow("Hat", dogart.Hats, cfg.Hat, func(id string) {
						next := cfg
						next.Hat = id
						p.OnChange(next)
					})
					avatarOptionRow("Glasses", dogart.Eyewears, cfg.Eyewear, func(id string) {
						next := cfg
						next.Eyewear = id
						p.OnChange(next)
					})
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
						display.Text("Audio").Style(s.Width(56), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
						avatarChip("Headphones", cfg.Headphones, func() {
							next := cfg
							next.Headphones = !cfg.Headphones
							p.OnChange(next)
						})
					})
					avatarOptionRow("Trinket", dogart.Trinkets, cfg.Trinket, func(id string) {
						next := cfg
						next.Trinket = id
						p.OnChange(next)
					})

				case 2:
					ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Gap(6)).Children(func() {
						for _, preset := range dogart.Presets {
							preset := preset
							selected := cfg == preset.Config
							borderCol := kitTheme.Colors.BorderSubtle
							borderW := float32(1)
							if selected {
								borderCol = s.Palette.Focus
								borderW = 2
							}
							tile := ui.ButtonBase().Role(ui.RoleButton).Label(preset.Label).Style(
								s.Padding(4),
								s.Radius(kitTheme.RadiusXL),
								s.Align(s.Center),
								s.Hover(s.Background(kitTheme.Colors.Component)),
								kitTheme.FocusRing,
							)
							tile.Children(func() {
								ui.Column().Style(s.Align(s.Center), s.Gap(4)).Children(func() {
									ui.Box().Style(
										s.Width(54),
										s.Height(54),
										s.Radius(kitTheme.RadiusLG),
										s.Overflow(s.Clip),
										s.BorderWidth(borderW),
										s.BorderColor(borderCol),
									).Children(func() {
										ui.Image(dogart.AvatarBitmap(preset.Config, dark)).Style(s.Width(54), s.Height(54))
									})
									display.Text(preset.Label).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
								})
							})
							tile.OnClick(func() {
								p.OnChange(preset.Config)
							})
						}
					})
				}

				ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(kitTheme.Colors.BorderSubtle))
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Padding(2, 2, 0, 2)).Children(func() {
					for _, sw := range dogart.Swatches {
						sw := sw
						col := sw.Light
						if dark {
							col = sw.Dark
						}
						selected := cfg.Swatch == sw.ID
						ringCol := kitTheme.Colors.BorderDefault
						ringW := float32(1)
						if selected {
							ringCol = s.Palette.Focus
							ringW = 2
						}
						dot := ui.ButtonBase().Role(ui.RoleButton).Label(sw.Label).Tooltip(sw.Label).Style(
							s.Width(28),
							s.Height(28),
							s.Radius(kitTheme.RadiusMD),
							s.Background(s.RGB(col.R, col.G, col.B)),
							s.BorderWidth(ringW),
							s.BorderColor(ringCol),
							s.Hover(s.Opacity(0.86)),
							kitTheme.FocusRing,
						)
						dot.OnClick(func() {
							next := cfg
							next.Swatch = sw.ID
							p.OnChange(next)
						})
					}
				})
			})
		})
	}, func() {
		action.Button("Reset", action.ButtonProps{Variant: action.Tertiary, Size: action.SizeMD}).OnClick(p.OnReset)
		ui.Spacer()
		action.Button("Done", action.ButtonProps{Variant: action.Primary, Size: action.SizeMD}).OnClick(p.OnDone)
	})
}

func avatarOptionRow(label string, opts []dogart.Option, active string, onSelect func(string)) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
		display.Text(label).Style(s.Width(56), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		ui.Row().Style(s.Grow(1), s.Wrap(true), s.Gap(6)).Children(func() {
			for _, o := range opts {
				o := o
				avatarChip(o.Label, active == o.ID, func() { onSelect(o.ID) })
			}
		})
	})
}

func avatarChip(label string, selected bool, onClick func()) {
	bg := kitTheme.Colors.Component
	fg := s.Palette.Text
	if selected {
		bg = s.Palette.Accent
		fg = s.Palette.AccentText
	}
	btn := ui.ButtonBase().Role(ui.RoleButton).Label(label).Style(
		s.Padding(4, 9),
		s.Radius(kitTheme.RadiusMD),
		s.Background(bg),
		s.Hover(s.Opacity(0.88)),
		kitTheme.FocusRing,
	)
	btn.Children(func() {
		display.Text(label).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(fg))
	})
	btn.OnClick(onClick)
}

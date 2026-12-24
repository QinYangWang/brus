package components

import (
	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/display"
	"github.com/QinYangWang/brus/components/feedback"
	"github.com/QinYangWang/brus/components/lucide"
	kitTheme "github.com/QinYangWang/brus/components/theme"
	"github.com/QinYangWang/brus/desktop/dogart"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// BrusLogoMark renders the Brus black-and-white line-art dog project logo,
// automatically inverted for Dark mode.
func BrusLogoMark(size float32) ui.Element {
	return ui.Image(func() ui.ImageSource {
		return dogart.LogoBitmap(dogart.IsDark())
	}).Style(
		s.Width(size),
		s.Height(size),
		s.NoShrink(true),
	)
}

// BotAvatarButton renders the customized line-art dog avatar as a
// clickable squircle that opens the Bot Avatar Studio.
func BotAvatarButton(cfg dogart.AvatarConfig, size float32, tooltip string, onClick func()) ui.Element {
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
		ui.Image(func() ui.ImageSource {
			return dogart.AvatarBitmap(cfg, dogart.IsDark())
		}).Style(s.Width(size), s.Height(size))
	})
	if onClick != nil {
		btn.OnClick(onClick)
	}
	return btn
}

// WelcomeHero renders the animated MyGo plugins/render black-and-white line-art
// dog stage alongside the customizable bot avatar pill.
func WelcomeHero(player *ui.VideoPlayer, cfg dogart.AvatarConfig, onCustomize func()) {
	ui.Row().Style(
		s.Width(s.Fill),
		s.Align(s.Center),
		s.Justify(s.SpaceBetween),
		s.Gap(16),
		s.Margin(0, 0, 12, 0),
	).Children(func() {
		ui.Box().Style(
			s.Width(168),
			s.Height(126),
			s.Radius(kitTheme.Radius2XL),
			s.Overflow(s.Clip),
			s.Align(s.Center),
			s.Justify(s.Center),
		).Children(func() {
			if player != nil {
				ui.Video(player).Style(s.Width(168), s.Height(126))
			} else {
				ui.Image(func() ui.ImageSource {
					return dogart.WelcomeFrameBitmap(21, dogart.IsDark())
				}).Style(s.Width(168), s.Height(126))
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
					ui.Image(func() ui.ImageSource {
						return dogart.AvatarBitmap(cfg, dogart.IsDark())
					}).Style(s.Width(36), s.Height(36))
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

// AvatarText supplies localized labels for BotAvatarDialog and the inline
// avatar picker popover inside SquadDialog.
type AvatarText struct {
	Title          string
	Randomize      string
	TabBreeds      string
	TabAccessories string
	TabPresets     string
	Hat            string
	Glasses        string
	Audio          string
	Headphones     string
	Trinket        string
	Reset          string
	Done           string
	BreedLabel     func(id string) string
	HatLabel       func(id string) string
	EyewearLabel   func(id string) string
	TrinketLabel   func(id string) string
	SwatchLabel    func(id string) string
	PresetLabel    func(name string) string
}

func (t *AvatarText) defaults() AvatarText {
	out := AvatarText{
		Title:          "Bot Avatar",
		Randomize:      "Randomize",
		TabBreeds:      "Breeds",
		TabAccessories: "Accessories",
		TabPresets:     "Presets",
		Hat:            "Hat",
		Glasses:        "Glasses",
		Audio:          "Audio",
		Headphones:     "Headphones",
		Trinket:        "Trinket",
		Reset:          "Reset",
		Done:           "Done",
	}
	if t == nil {
		return out
	}
	if t.Title != "" {
		out.Title = t.Title
	}
	if t.Randomize != "" {
		out.Randomize = t.Randomize
	}
	if t.TabBreeds != "" {
		out.TabBreeds = t.TabBreeds
	}
	if t.TabAccessories != "" {
		out.TabAccessories = t.TabAccessories
	}
	if t.TabPresets != "" {
		out.TabPresets = t.TabPresets
	}
	if t.Hat != "" {
		out.Hat = t.Hat
	}
	if t.Glasses != "" {
		out.Glasses = t.Glasses
	}
	if t.Audio != "" {
		out.Audio = t.Audio
	}
	if t.Headphones != "" {
		out.Headphones = t.Headphones
	}
	if t.Trinket != "" {
		out.Trinket = t.Trinket
	}
	if t.Reset != "" {
		out.Reset = t.Reset
	}
	if t.Done != "" {
		out.Done = t.Done
	}
	out.BreedLabel = t.BreedLabel
	out.HatLabel = t.HatLabel
	out.EyewearLabel = t.EyewearLabel
	out.TrinketLabel = t.TrinketLabel
	out.SwatchLabel = t.SwatchLabel
	out.PresetLabel = t.PresetLabel
	return out
}

func (t AvatarText) breed(id, fallback string) string {
	if t.BreedLabel != nil {
		if v := t.BreedLabel(id); v != "" {
			return v
		}
	}
	return fallback
}

func (t AvatarText) hat(id, fallback string) string {
	if t.HatLabel != nil {
		if v := t.HatLabel(id); v != "" {
			return v
		}
	}
	return fallback
}

func (t AvatarText) eyewear(id, fallback string) string {
	if t.EyewearLabel != nil {
		if v := t.EyewearLabel(id); v != "" {
			return v
		}
	}
	return fallback
}

func (t AvatarText) trinket(id, fallback string) string {
	if t.TrinketLabel != nil {
		if v := t.TrinketLabel(id); v != "" {
			return v
		}
	}
	return fallback
}

func (t AvatarText) swatch(id, fallback string) string {
	if t.SwatchLabel != nil {
		if v := t.SwatchLabel(id); v != "" {
			return v
		}
	}
	return fallback
}

func (t AvatarText) preset(name string) string {
	if t.PresetLabel != nil {
		if v := t.PresetLabel(name); v != "" {
			return v
		}
	}
	return name
}

// BotAvatarDialogProps wires state and callbacks into the Bot Avatar Studio.
type BotAvatarDialogProps struct {
	Open        *ui.Signal[bool]
	Rev         *ui.Signal[int]
	Text        *AvatarText
	Current     func() dogart.AvatarConfig
	Tab         func() int
	OnTab       func(int)
	OnChange    func(dogart.AvatarConfig)
	OnRandomize func()
	OnReset     func()
	OnDone      func()
}

// BotAvatarDialog renders the Custom Bot Avatar Generator modal.
func BotAvatarDialog(p BotAvatarDialogProps) {
	txt := p.Text.defaults()
	feedback.Dialog(p.Open, feedback.DialogProps{
		Title:          txt.Title,
		TitleSize:      feedback.DialogTitleBase,
		BorderedFooter: true,
		Width:          516,
	}, func() {
		ui.Dynamic(func() {
			if p.Rev != nil {
				p.Rev.Get()
			}
			t := p.Text.defaults()
			dark := dogart.IsDark()
			cfg := p.Current().Normalize()
			tab := p.Tab()

			ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10), s.Padding(2, 0, 4, 0)).Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(12)).Children(func() {
					ui.Box().Style(s.Width(32), s.Height(32))
					ui.Box().Style(
						s.Width(136),
						s.Height(136),
						s.Radius(kitTheme.Radius4XL),
						s.Overflow(s.Clip),
						s.BorderWidth(1),
						s.BorderColor(kitTheme.Colors.BorderDefault),
					).Children(func() {
						ui.Image(dogart.AvatarBitmap(cfg, dark)).Style(s.Width(136), s.Height(136))
					})
					action.IconButton(lucide.Refresh, t.Randomize, action.ButtonProps{
						Variant: action.Secondary,
						Size:    action.SizeMD,
						Tooltip: t.Randomize,
					}).Style(s.Width(32), s.Height(32), s.Padding(0)).OnClick(p.OnRandomize)
				})

				action.SegmentedControlControlled(
					[]string{t.TabBreeds, t.TabAccessories, t.TabPresets},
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
								tile := ui.ButtonBase().Role(ui.RoleButton).Label(label).Style(
									s.Padding(4),
									s.Radius(kitTheme.RadiusXL),
									s.Align(s.Center),
									s.Hover(s.Background(kitTheme.Colors.Component)),
									kitTheme.FocusRing,
								)
								tile.Children(func() {
									ui.Column().Style(s.Align(s.Center), s.Gap(4)).Children(func() {
										ui.Box().Style(
											s.Width(62),
											s.Height(62),
											s.Radius(kitTheme.RadiusLG),
											s.Overflow(s.Clip),
											s.BorderWidth(borderW),
											s.BorderColor(borderCol),
										).Children(func() {
											previewCfg := cfg
											previewCfg.Breed = b.ID
											ui.Image(dogart.AvatarBitmap(previewCfg, dark)).Style(s.Width(62), s.Height(62))
										})
										txtCol := s.Palette.TextMuted
										txtWeight := s.Regular
										if selected {
											txtCol = s.Palette.Text
											txtWeight = s.Semibold
										}
										display.Text(label).Style(s.FontSize(11), s.FontWeight(txtWeight), s.TextColor(txtCol))
									})
								})
								tile.OnClick(func() {
									next := cfg
									next.Breed = b.ID
									p.OnChange(next)
								})
							}
						})
					}

				case 1:
					avatarOptionRow(t.Hat, dogart.Hats, t.hat, cfg.Hat, func(id string) {
						next := cfg
						next.Hat = id
						p.OnChange(next)
					})
					avatarOptionRow(t.Glasses, dogart.Eyewears, t.eyewear, cfg.Eyewear, func(id string) {
						next := cfg
						next.Eyewear = id
						p.OnChange(next)
					})
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
						display.Text(t.Audio).Style(s.Width(56), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
						avatarChip(t.Headphones, cfg.Headphones, func() {
							next := cfg
							next.Headphones = !cfg.Headphones
							p.OnChange(next)
						})
					})
					avatarOptionRow(t.Trinket, dogart.Trinkets, t.trinket, cfg.Trinket, func(id string) {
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
							label := t.preset(preset.Label)
							tile := ui.ButtonBase().Role(ui.RoleButton).Label(label).Style(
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
									display.Text(label).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
								})
							})
							tile.OnClick(func() {
								p.OnChange(preset.Config)
							})
						}
					})
				}

				ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(kitTheme.Colors.BorderSubtle))
				avatarSwatchRow(cfg, dark, t, 26, kitTheme.RadiusMD, p.OnChange)
			})
		})
	}, func() {
		action.Button(txt.Reset, action.ButtonProps{Variant: action.Tertiary, Size: action.SizeMD}).OnClick(p.OnReset)
		ui.Spacer()
		action.Button(txt.Done, action.ButtonProps{Variant: action.Primary, Size: action.SizeMD}).OnClick(p.OnDone)
	})
}

func avatarSwatchRow(cfg dogart.AvatarConfig, dark bool, t AvatarText, size, radius float32, onChange func(dogart.AvatarConfig)) {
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
			label := t.swatch(sw.ID, sw.Label)
			dot := ui.ButtonBase().Role(ui.RoleButton).Label(label).Tooltip(label).Style(
				s.Width(size),
				s.Height(size),
				s.Radius(radius),
				s.Background(s.RGB(col.R, col.G, col.B)),
				s.BorderWidth(ringW),
				s.BorderColor(ringCol),
				s.Hover(s.Opacity(0.86)),
				kitTheme.FocusRing,
			)
			dot.OnClick(func() {
				next := cfg
				next.Swatch = sw.ID
				if onChange != nil {
					onChange(next)
				}
			})
		}
	})
}

func avatarOptionRow(label string, opts []dogart.Option, resolve func(id, fallback string) string, active string, onSelect func(string)) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
		display.Text(label).Style(s.Width(52), s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		ui.Row().Style(s.Grow(1), s.Wrap(true), s.Gap(6)).Children(func() {
			for _, o := range opts {
				o := o
				avatarChip(resolve(o.ID, o.Label), active == o.ID, func() { onSelect(o.ID) })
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

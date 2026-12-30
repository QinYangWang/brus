package uicatalog

import (
	"strconv"

	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/choice"
	"github.com/QinYangWang/brus/components/code"
	"github.com/QinYangWang/brus/components/display"
	"github.com/QinYangWang/brus/components/feedback"
	"github.com/QinYangWang/brus/components/field"
	"github.com/QinYangWang/brus/components/layout"
	"github.com/QinYangWang/brus/components/lucide"
	"github.com/QinYangWang/brus/components/nav"
	"github.com/QinYangWang/brus/components/overlay"
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func init() {
	register(Demo{
		Slug: "theme", Name: "Theme & Tokens", Category: "General",
		Summary: "Semantic color tokens and radius scale shared by every Brus component, with automatic Light and Dark palettes.",
		Height:  380, API: []string{"BodyTextProps"},
		Code: "theme.Apply(theme.Light)\n\nui.Box().Style(\n    s.Width(96), s.Height(56),\n    s.Radius(theme.RadiusLG),\n    s.Background(theme.Colors.BrandSolid),\n)",
		Render: func() {
			card("Semantic Colors", func() {
				swatches := []struct {
					name string
					col  s.Color
				}{
					{"Shell", theme.Colors.Shell}, {"Container", theme.Colors.Container},
					{"Component", theme.Colors.Component}, {"Brand", theme.Colors.BrandSolid},
					{"Positive", theme.Colors.PositiveSolid}, {"Warning", theme.Colors.WarningSolid},
					{"Danger", theme.Colors.DangerSolid}, {"Enterprise", theme.Colors.EnterpriseSolid},
				}
				ui.Row().Style(s.Wrap(true), s.Gap(12)).Children(func() {
					for _, sw := range swatches {
						ui.Column().Style(s.Gap(5)).Children(func() {
							ui.Box().Style(s.Width(64), s.Height(38), s.Radius(theme.RadiusMD), s.Background(sw.col), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
							display.TextMuted(sw.name)
						})
					}
				})
			})
			card("Radius Scale", func() {
				radii := []struct {
					name string
					r    float32
				}{
					{"XS", theme.RadiusXS}, {"SM", theme.RadiusSM}, {"MD", theme.RadiusMD},
					{"LG", theme.RadiusLG}, {"XL", theme.RadiusXL}, {"Full", theme.RadiusFull},
				}
				ui.Row().Style(s.Wrap(true), s.Gap(12)).Children(func() {
					for _, rd := range radii {
						ui.Column().Style(s.Gap(5)).Children(func() {
							ui.Box().Style(s.Width(52), s.Height(34), s.Radius(rd.r), s.Background(theme.Colors.Component), s.BorderWidth(1), s.BorderColor(theme.Colors.BorderStrong))
							display.TextMuted(rd.name)
						})
					}
				})
			})
		},
	})

	register(Demo{
		Slug: "typography", Name: "Typography", Category: "General",
		Summary: "Headings, body copy, captions, inline code and form labels with consistent scale and muted tones.",
		Height:  360, API: []string{"HeadingProps", "BodyTextProps", "CaptionProps", "InlineCodeProps", "LabelProps"},
		Code: "display.Heading(\"Brus Components\", display.HeadingProps{Size: display.Heading3})\ndisplay.BodyText(\"Pure-Go, GPU-rendered interface toolkit.\")\ndisplay.InlineCode(\"components/theme\")",
		Render: func() {
			card("Headings & Body", func() {
				display.Heading("Build agents with Brus", display.HeadingProps{Size: display.Heading3})
				display.Heading("Composable primitives for MyGo", display.HeadingProps{Size: display.Heading5})
				display.BodyText("Large body text keeps transcripts readable during long coding sessions.", display.BodyTextProps{Size: display.TextLG})
				display.BodyText("Default body text uses Inter Variable with muted secondary tones for supporting detail.")
				display.BodyText("Small metadata text for timestamps, counters and footnotes.", display.BodyTextProps{Size: display.TextSM})
				ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
					display.Caption("Section Label", display.CaptionProps{Compact: true, Uppercase: true})
					display.InlineCode("go run ./cmd/brus-desktop")
					display.InlineCode("brand", display.InlineCodeProps{Color: display.CodeBrand})
					display.InlineCode("danger", display.InlineCodeProps{Color: display.CodeDanger})
				})
				display.Label("API Endpoint", display.LabelProps{Required: true, Hint: "HTTPS URL of your provider"})
			})
		},
	})

	register(Demo{
		Slug: "button", Name: "Button", Category: "General",
		Summary: "Push buttons in ten semantic variants and five text sizes, plus pill, icon and pending states.",
		Height:  360, API: []string{"ButtonProps"},
		Code: "action.Button(\"Run task\", action.ButtonProps{\n    Variant: action.Primary,\n    Size: action.SizeMD,\n    Icon: lucide.ChevronRight,\n}).OnClick(func() { run() })",
		Render: func() {
			clicks := ui.NewSignal(0)
			card("Variants", func() {
				ui.Row().Style(s.Wrap(true), s.Gap(8)).Children(func() {
					action.Button("Primary", action.ButtonProps{Variant: action.Primary}).OnClick(func() { clicks.Set(clicks.Peek() + 1); EmitEvent("button.primary") })
					action.Button("Secondary", action.ButtonProps{Variant: action.Secondary})
					action.Button("Tertiary", action.ButtonProps{Variant: action.Tertiary})
					action.Button("Brand", action.ButtonProps{Variant: action.Brand})
					action.Button("Danger", action.ButtonProps{Variant: action.Danger})
					action.Button("Danger Subtle", action.ButtonProps{Variant: action.DangerSubtle})
					action.Button("Warning", action.ButtonProps{Variant: action.Warning})
					action.Button("Transparent", action.ButtonProps{Variant: action.Transparent})
					action.Button("Link", action.ButtonProps{Variant: action.Link})
					action.Button("Link Primary", action.ButtonProps{Variant: action.LinkPrimary})
				})
			})
			card("Sizes & States", func() {
				ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
					action.Button("XS", action.ButtonProps{Variant: action.Secondary, Size: action.SizeXS})
					action.Button("SM", action.ButtonProps{Variant: action.Secondary, Size: action.SizeSM})
					action.Button("MD", action.ButtonProps{Variant: action.Secondary, Size: action.SizeMD})
					action.Button("LG", action.ButtonProps{Variant: action.Secondary, Size: action.SizeLG})
					action.Button("XL", action.ButtonProps{Variant: action.Secondary, Size: action.SizeXL})
					action.Button("New Agent", action.ButtonProps{Variant: action.Primary, Pill: true, Icon: lucide.Plus})
					action.Button("Deploying", action.ButtonProps{Variant: action.Brand, Pending: true})
					action.Button("Disabled", action.ButtonProps{Variant: action.Secondary}).Disabled(true)
				})
				ui.Text(func() string { return "Primary clicks: " + strconv.Itoa(clicks.Get()) }).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			})
		},
	})

	register(Demo{
		Slug: "icon-button", Name: "IconButton", Category: "General",
		Summary: "Square icon-only buttons in square sizes for compact toolbars, headers and composer controls.",
		Height:  240, API: []string{"ButtonProps"},
		Code: "action.IconButton(lucide.Gear, \"Settings\", action.ButtonProps{\n    Variant: action.Secondary,\n    Size: action.SizeIcon,\n}).OnClick(openSettings)",
		Render: func() {
			card("Icon Buttons", func() {
				ui.Row().Style(s.Wrap(true), s.Gap(10), s.Align(s.Center)).Children(func() {
					action.IconButton(lucide.Plus, "Add", action.ButtonProps{Variant: action.Primary, Size: action.SizeIcon})
					action.IconButton(lucide.Search, "Search", action.ButtonProps{Variant: action.Secondary, Size: action.SizeIcon})
					action.IconButton(lucide.Gear, "Settings", action.ButtonProps{Variant: action.Secondary, Size: action.SizeIcon})
					action.IconButton(lucide.Sun, "Theme", action.ButtonProps{Variant: action.Tertiary, Size: action.SizeIcon})
					action.IconButton(lucide.Trash, "Delete", action.ButtonProps{Variant: action.DangerSubtle, Size: action.SizeIcon})
					action.IconButton(lucide.Star, "Star", action.ButtonProps{Variant: action.Transparent, Size: action.SizeIcon})
					action.IconButton(lucide.Plus, "Small", action.ButtonProps{Variant: action.Secondary, Size: action.SizeIconSM})
					action.IconButton(lucide.Sparkles, "Pending", action.ButtonProps{Variant: action.Brand, Size: action.SizeIcon, Pending: true})
				})
			})
		},
	})

	register(Demo{
		Slug: "copy-button", Name: "CopyButton", Category: "General",
		Summary: "One-click clipboard button that switches to a confirmation check after copying.",
		Height:  210, API: []string{"CopyButtonProps"},
		Code: "action.CopyButton(\"go run ./cmd/brus-desktop\", action.CopyButtonProps{\n    Size: action.SizeMD,\n})",
		Render: func() {
			card("Copy Snippets", func() {
				ui.Row().Style(s.Wrap(true), s.Gap(12), s.Align(s.Center)).Children(func() {
					action.CopyButton("go run ./cmd/brus-desktop")
					action.CopyButton("go run ./cmd/brus-ui")
					action.CopyButton("Kimi K3.2 Flash", action.CopyButtonProps{Size: action.SizeSM})
				})
			})
		},
	})

	register(Demo{
		Slug: "segmented", Name: "Segmented", Category: "General",
		Summary: "Segmented selector for switching mutually exclusive modes with labels and optional icons.",
		Height:  250, API: []string{},
		Code: "mode := ui.NewSignal(0)\naction.SegmentedControl(mode, []string{\"Day\", \"Week\", \"Month\"},\n    []*ui.SVG{lucide.Sun, lucide.Layers, lucide.List})",
		Render: func() {
			seg := ui.NewSignal(0)
			segIcon := ui.NewSignal(0)
			card("Modes", func() {
				action.SegmentedControl(seg, []string{"Day", "Week", "Month"}, nil)
				action.SegmentedControl(segIcon, []string{"Write", "Preview", "Split"}, []*ui.SVG{lucide.Pencil, lucide.Eye, lucide.Side})
			})
		},
	})

	register(Demo{
		Slug: "input", Name: "Input", Category: "Data Entry",
		Summary: "Text inputs with labels, placeholders, leading icons, affixes, password masking and invalid states.",
		Height:  460, API: []string{"InputProps"},
		Code: "value := ui.NewSignal(\"\")\nfield.Input(value, \"Workspace\", field.InputProps{\n    Placeholder: \"Acme Inc.\",\n})\nfield.SearchInput(value, \"Search\", field.InputProps{Placeholder: \"Filter…\"})",
		Render: func() {
			v1 := ui.NewSignal("")
			v2 := ui.NewSignal("sk-live-7f3a9c")
			v3 := ui.NewSignal("bad host")
			card("Fields", func() {
				field.Input(v1, "Workspace", field.InputProps{Placeholder: "Acme Inc."})
				field.PasswordInput(v2, "API Key", field.InputProps{Placeholder: "sk-..."})
				field.Input(v3, "Endpoint", field.InputProps{Invalid: true})
				field.AffixInput(v1, "Subdomain", func() { display.TextMuted("https://") }, func() { display.TextMuted(".brus.dev") }, field.InputProps{Placeholder: "my-team"})
				field.Input(v1, "Compact MD", field.InputProps{Size: field.InputMD, Placeholder: "28px height"})
				field.Input(v1, "Ghost", field.InputProps{Variant: field.InputGhost, Placeholder: "Borderless until focused"})
			})
		},
	})

	register(Demo{
		Slug: "textarea", Name: "Textarea", Category: "Data Entry",
		Summary: "Multi-line text field with bounded line growth for longer instructions and notes.",
		Height:  260, API: []string{"TextareaProps"},
		Code: "notes := ui.NewSignal(\"\")\nfield.Textarea(notes, \"Instructions\", field.TextareaProps{\n    Placeholder: \"Write a system instruction…\",\n    MinLines: 3, MaxLines: 8,\n})",
		Render: func() {
			notes := ui.NewSignal("Summarize changes before committing and run the race detector on touched packages.")
			card("Multi-line Input", func() {
				field.Textarea(notes, "System instruction", field.TextareaProps{Placeholder: "Write a system instruction…", MinLines: 3, MaxLines: 8})
			})
		},
	})

	register(Demo{
		Slug: "select", Name: "Select", Category: "Data Entry",
		Summary: "Dropdown selection in simple indexed or grouped rich variants with descriptions and danger rows.",
		Height:  360, API: []string{"SelectProps"},
		Code: "idx := ui.NewSignal(0)\nfield.SelectIndex(\"Region\", idx, []string{\"us-east-1\", \"eu-west-1\", \"ap-northeast-1\"}, 220)",
		Render: func() {
			idx := ui.NewSignal(0)
			plan := ui.NewSignal("pro")
			card("Pickers", func() {
				field.SelectIndex("Region", idx, []string{"us-east-1", "eu-west-1", "ap-northeast-1", "ap-southeast-1"}, 240)
				field.SelectRich("Plan", plan, []field.SelectOption{
					{Value: "starter", Label: "Starter", Group: "Personal", Description: "For individual projects"},
					{Value: "pro", Label: "Pro", Group: "Team", Description: "Shared workspaces and higher limits"},
					{Value: "enterprise", Label: "Enterprise", Group: "Team", Description: "SSO, audit log and SLA"},
					{Value: "archive", Label: "Archive plan", Danger: true},
				}, field.SelectProps{Width: 260})
			})
		},
	})

	register(Demo{
		Slug: "input-otp", Name: "InputOTP", Category: "Data Entry",
		Summary: "Segmented one-time verification code field with fixed cell length and validation states.",
		Height:  240, API: []string{"InputOTPProps"},
		Code: "code := ui.NewSignal(\"\")\nfield.InputOTP(code, field.InputOTPProps{Length: 6})",
		Render: func() {
			otp := ui.NewSignal("48")
			card("Verification Code", func() {
				field.InputOTP(otp, field.InputOTPProps{Length: 6})
				ui.Text(func() string { return "Entered: " + otp.Get() }).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			})
		},
	})

	register(Demo{
		Slug: "checkbox", Name: "Checkbox", Category: "Data Entry",
		Summary: "Binary and tri-state checkboxes supporting indeterminate selection over grouped items.",
		Height:  240, API: []string{"CheckboxProps"},
		Code: "checked := ui.NewSignal(true)\nchoice.Checkbox(checked, \"Enable notifications\")",
		Render: func() {
			cb1 := ui.NewSignal(true)
			cb2 := ui.NewSignal(false)
			tri := ui.NewSignal(ui.CheckMixed)
			card("Checkboxes", func() {
				choice.Checkbox(cb1, "Enable sound notifications")
				choice.Checkbox(cb2, "Auto-approve read-only tools")
				choice.CheckboxState(tri, "Select all workspace files")
				dis := ui.NewSignal(true)
				choice.Checkbox(dis, "Locked by policy", choice.CheckboxProps{Disabled: true})
			})
		},
	})

	register(Demo{
		Slug: "radio", Name: "Radio", Category: "Data Entry",
		Summary: "Radio group in inline, full-width row, elevated card and compact tile layouts.",
		Height:  420, API: []string{"RadioProps"},
		Code: "plan := ui.NewSignal(\"pro\")\nchoice.RadioGroup(func() {\n    choice.RadioItem(plan, \"pro\", \"Pro plan\", \"Most popular\", choice.RadioProps{Variant: choice.RadioCard})\n})",
		Render: func() {
			r := ui.NewSignal("card")
			card("Plans", func() {
				choice.RadioGroup(func() {
					choice.RadioItem(r, "inline", "Inline radio", "", choice.RadioProps{Variant: choice.RadioDefault})
					choice.RadioItem(r, "row", "Full-width row", "Comfortable touch target", choice.RadioProps{Variant: choice.RadioRow})
					choice.RadioItem(r, "card", "Pro plan", "Recommended for small teams", choice.RadioProps{Variant: choice.RadioCard})
					choice.RadioItem(r, "tile", "Tile choice", "Compact layout", choice.RadioProps{Variant: choice.RadioTile})
				})
			})
		},
	})

	register(Demo{
		Slug: "switch", Name: "Switch", Category: "Data Entry",
		Summary: "Toggle switch for immediate binary preferences with inline label support.",
		Height:  220, API: []string{"SwitchProps"},
		Code: "on := ui.NewSignal(true)\nchoice.SwitchLabeled(on, \"Auto-save drafts\")",
		Render: func() {
			s1 := ui.NewSignal(true)
			s2 := ui.NewSignal(false)
			card("Toggles", func() {
				choice.SwitchLabeled(s1, "Auto-save session drafts")
				choice.SwitchLabeled(s2, "Enable telemetry")
				choice.Switch(s1, "Plain switch")
			})
		},
	})

	register(Demo{
		Slug: "slider", Name: "Slider", Category: "Data Entry",
		Summary: "Continuous or stepped range slider with labels, value display and stop marks.",
		Height:  260, API: []string{"SliderProps"},
		Code: "v := ui.NewSignal(40.0)\nchoice.Slider(v, choice.SliderProps{Min: 0, Max: 100, Step: 10, Label: \"Budget\"})",
		Render: func() {
			v := ui.NewSignal(40.0)
			card("Temperature & Budget", func() {
				choice.Slider(v, choice.SliderProps{Min: 0, Max: 100, Step: 5, Label: "Token budget (k)", ShowStops: true})
				ui.Text(func() string { return "Value: " + formatOneDecimal(v.Get()) }).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			})
		},
	})

	register(Demo{
		Slug: "badge", Name: "Badge", Category: "Data Display",
		Summary: "Compact status labels in semantic color variants, pill shapes, ringed styles and inline status dots.",
		Height:  270, API: []string{"BadgeProps"},
		Code: "display.Badge(\"Beta\", display.BadgeProps{\n    Variant: display.BadgeBrand,\n    Shape: display.BadgePill,\n})",
		Render: func() {
			card("Variants & Status", func() {
				ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
					display.Badge("Default")
					display.Badge("Brand", display.BadgeProps{Variant: display.BadgeBrand})
					display.Badge("Success", display.BadgeProps{Variant: display.BadgeSuccess})
					display.Badge("Warning", display.BadgeProps{Variant: display.BadgeWarning})
					display.Badge("Danger", display.BadgeProps{Variant: display.BadgeDanger})
					display.Badge("Enterprise", display.BadgeProps{Variant: display.BadgeEnterprise})
					display.Badge("Outline", display.BadgeProps{Variant: display.BadgeOutline})
					display.Badge("Pill Brand", display.BadgeProps{Variant: display.BadgeBrand, Shape: display.BadgePill, Ringed: true})
					display.Badge("Small", display.BadgeProps{Variant: display.BadgeSuccess, Size: display.BadgeSM})
					display.StatusBadge("Running", s.Palette.Success)
					display.StatusBadge("Queued", s.Palette.Warning)
				})
			})
		},
	})

	register(Demo{
		Slug: "avatar", Name: "Avatar", Category: "Data Display",
		Summary: "Deterministic dithered avatars seeded by name with stacked groups, square shapes and outline rings.",
		Height:  230, API: []string{"AvatarProps"},
		Code: "display.AvatarGroup(func() {\n    display.Avatar(\"Ada Lovelace\", nil, display.AvatarProps{Size: display.AvatarLG, Outline: true})\n})",
		Render: func() {
			card("Avatars", func() {
				ui.Row().Style(s.Wrap(true), s.Gap(14), s.Align(s.Center)).Children(func() {
					display.Avatar("Ada Lovelace", nil, display.AvatarProps{Size: display.AvatarXS})
					display.Avatar("Grace Hopper", nil, display.AvatarProps{Size: display.AvatarSM})
					display.Avatar("Alan Turing", nil, display.AvatarProps{Size: display.AvatarMD})
					display.Avatar("Edsger Dijkstra", nil, display.AvatarProps{Size: display.AvatarLG})
					display.Avatar("Barbara Liskov", nil, display.AvatarProps{Size: display.AvatarXL})
					display.Avatar("Donald Knuth", nil, display.AvatarProps{Size: display.Avatar2XL, Shape: display.AvatarSquare, Outline: true})
				})
				display.AvatarGroup(func() {
					display.Avatar("Ada Lovelace", nil, display.AvatarProps{Size: display.AvatarLG, Outline: true})
					display.Avatar("Grace Hopper", nil, display.AvatarProps{Size: display.AvatarLG, Outline: true})
					display.Avatar("Alan Turing", nil, display.AvatarProps{Size: display.AvatarLG, Outline: true})
					display.Avatar("Ken Thompson", nil, display.AvatarProps{Size: display.AvatarLG, Outline: true})
				})
			})
		},
	})

	register(Demo{
		Slug: "kbd", Name: "Kbd & Icons", Category: "Data Display",
		Summary: "Keyboard shortcut keycaps and crisp vector lucide icons for shortcuts, hints and empty states.",
		Height:  220, API: []string{"KbdProps"},
		Code: "display.KbdGroup(\"⌘\", \"K\")\ndisplay.Icon(lucide.Sparkles, 20)",
		Render: func() {
			card("Shortcuts & Icons", func() {
				ui.Row().Style(s.Wrap(true), s.Gap(12), s.Align(s.Center)).Children(func() {
					display.KbdGroup("⌘", "K")
					display.KbdGroup("Ctrl", "Shift", "P")
					display.Kbd("Esc", display.KbdProps{Size: display.KbdSM})
					display.InlineCode("ui.KeyEscape")
				})
				ui.Row().Style(s.Wrap(true), s.Gap(14)).Children(func() {
					for _, ic := range []*ui.SVG{lucide.Home, lucide.Search, lucide.Gear, lucide.Terminal, lucide.Sparkles, lucide.Folder, lucide.Git, lucide.ChevronRight, lucide.CheckCircle, lucide.Users} {
						if ic != nil {
							display.Icon(ic, 20)
						}
					}
				})
			})
		},
	})

	register(Demo{
		Slug: "table", Name: "Table", Category: "Data Display",
		Summary: "Structured data table with header alignment, body rows and inline badges.",
		Height:  300, API: []string{},
		Code: "display.Table(func() {\n    display.TableHeader(func() { display.TableRow(func() { display.TableHead(\"Model\") }) })\n})",
		Render: func() {
			card("Model Usage", func() {
				display.Table(func() {
					display.TableHeader(func() {
						display.TableRow(func() {
							display.TableHead("Model")
							display.TableHead("Provider")
							display.TableHead("Status", s.End)
						})
					})
					display.TableBody(func() {
						rows := []struct{ m, p, st string }{
							{"kimi-k3.2-flash", "Moonshot", "Ready"},
							{"claude-sonnet-4-6", "Anthropic", "Ready"},
							{"gemini-3.1-pro", "Google", "Queued"},
						}
						for _, r := range rows {
							r := r
							display.TableRow(func() {
								display.TableCell(func() { display.InlineCode(r.m) })
								display.TableCell(func() { display.TextMuted(r.p) })
								display.TableCell(func() { display.Badge(r.st, display.BadgeProps{Variant: display.BadgeSuccess, Size: display.BadgeSM}) }, s.End)
							})
						}
					})
				})
			})
		},
	})

	register(Demo{
		Slug: "accordion", Name: "Accordion", Category: "Data Display",
		Summary: "Vertically stacked disclosure sections that open and close smoothly under their headers.",
		Height:  310, API: []string{"AccordionProps"},
		Code: "a1 := ui.NewSignal(true)\ndisplay.Accordion(func(acc *display.AccordionHandle) {\n    display.AccordionItem(acc, \"How do tools run?\", a1, content)\n})",
		Render: func() {
			a1 := ui.NewSignal(true)
			a2 := ui.NewSignal(false)
			a3 := ui.NewSignal(false)
			card("FAQ", func() {
				display.Accordion(func(acc *display.AccordionHandle) {
					display.AccordionItem(acc, "How are tools executed?", a1, func() {
						display.BodyText("Brus runs tool calls through a gated pipeline with policy checks, sandboxing and durable recovery.")
					})
					display.AccordionItem(acc, "Can subagents run in parallel?", a2, func() {
						display.BodyText("Yes. Each child task gets its own session, model profile and tool policy.")
					})
					display.AccordionItem(acc, "Is session history persisted?", a3, func() {
						display.BodyText("Sessions are persisted in SQLite with automatic compaction and branch recovery.")
					})
				})
			})
		},
	})

	register(Demo{
		Slug: "collapsible", Name: "Collapsible", Category: "Data Display",
		Summary: "Single disclosure trigger for optional detail panels such as tool output or extra context.",
		Height:  240, API: []string{"CollapsibleProps"},
		Code: "open := ui.NewSignal(false)\ndisplay.Collapsible(open, \"Show environment variables\", func() { body() })",
		Render: func() {
			open := ui.NewSignal(true)
			card("Disclosure", func() {
				display.Collapsible(open, "Environment details", func() {
					display.BodyText("GOOS=darwin · GOARCH=arm64 · go1.27.5", display.BodyTextProps{Size: display.TextSM})
					display.TextMuted("Click the header above to collapse and expand this panel.")
				})
			})
		},
	})

	register(Demo{
		Slug: "skeleton", Name: "Skeleton", Category: "Data Display",
		Summary: "Loading placeholders for avatars, lines and cards while model or network data is pending.",
		Height:  210, API: []string{"SkeletonProps"},
		Code: "display.Skeleton(32, 32, display.SkeletonProps{Shape: display.SkeletonCircle})\ndisplay.Skeleton(200, 14, display.SkeletonProps{Shape: display.SkeletonText})",
		Render: func() {
			card("Loading Rows", func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
					ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
						display.Skeleton(32, 32, display.SkeletonProps{Shape: display.SkeletonCircle})
						ui.Column().Style(s.Gap(6)).Children(func() {
							display.Skeleton(180, 12)
							display.Skeleton(110, 10)
						})
					})
					display.Skeleton(520, 12, display.SkeletonProps{Shape: display.SkeletonText})
					display.Skeleton(420, 12, display.SkeletonProps{Shape: display.SkeletonText})
				})
			})
		},
	})

	register(Demo{
		Slug: "code-block", Name: "CodeBlock", Category: "Data Display",
		Summary: "Syntax-highlighted code block with filename header, line numbers, highlighted lines and copy button.",
		Height:  360, API: []string{"CodeBlockProps"},
		Code: "code.CodeBlock(src, code.CodeBlockProps{\n    Filename: \"main.go\", Language: \"go\",\n    ShowLineNumbers: true, HighlightLines: []int{4},\n})",
		Render: func() {
			src := "package main\n\nimport \"github.com/QinYangWang/brus/ai\"\n\nfunc model() ai.Model {\n\treturn ai.Model{ID: \"kimi-k3.2-flash\"}\n}\n"
			card("Source Preview", func() {
				code.CodeBlock(src, code.CodeBlockProps{
					Filename: "model.go", Language: "go",
					ShowLineNumbers: true, HighlightLines: []int{5, 6},
				})
			})
		},
	})

	register(Demo{
		Slug: "card", Name: "Card & Divider", Category: "Layout",
		Summary: "Surface containers with subtle elevation, section dividers and inline labels.",
		Height:  280, API: []string{"CardProps", "DividerProps"},
		Code: "layout.Card(layout.CardProps{Surface: layout.CardSubtle}).Children(func() {\n    display.BodyText(\"Grouped content\")\n})",
		Render: func() {
			card("Surfaces", func() {
				layout.Card(layout.CardProps{Surface: layout.CardSubtle, Flat: true}).Style(s.Padding(14), s.Gap(6)).Children(func() {
					display.BodyText("Subtle flat card")
					display.TextMuted("Used for nested tool outputs and secondary groups.")
				})
				layout.Divider(layout.DividerProps{Padding: layout.DividerPadSM})
				layout.Card().Style(s.Padding(14), s.Gap(6)).Children(func() {
					display.BodyText("Elevated default card")
					display.TextMuted("Use for primary interactive panels.")
				})
			})
		},
	})

	register(Demo{
		Slug: "empty-state", Name: "EmptyState", Category: "Layout",
		Summary: "Centered placeholder for empty panels with icon, title, description and a primary action button.",
		Height:  280, API: []string{},
		Code: "layout.EmptyState(lucide.FolderPlus, 36, \"No projects yet\",\n    \"Open a repository to start coding.\",\n    layout.Item{Label: \"Open folder\", Icon: lucide.Plus}, onOpen)",
		Render: func() {
			card("Empty Workspace", func() {
				layout.EmptyState(lucide.FolderPlus, 36, "No projects yet", "Open a folder or clone a repository to begin.", layout.Item{Label: "Open project", Icon: lucide.Plus}, func() {
					feedback.ShowToast(feedback.ToastSuccess, "Action clicked", "Open project handler fired.")
				})
			})
			feedback.ToastViewport()
		},
	})

	register(Demo{
		Slug: "settings-row", Name: "Settings Groups", Category: "Layout",
		Summary: "Structured settings pages with titled sections, description rows and embedded controls.",
		Height:  360, API: []string{},
		Code: "layout.SettingsSection(\"Agent Runtime\", func() {\n    layout.SettingsRow(true, \"Auto-approve reads\", \"Skip permission prompt for file reads\", control)\n})",
		Render: func() {
			sw := ui.NewSignal(true)
			mode := ui.NewSignal(1)
			card("Runtime Preferences", func() {
				layout.SettingsSection("Agent Runtime", func() {
					layout.SettingsGroup(func() {
						layout.SettingsRow(true, "Auto-approve read tools", "Skip confirmation for read-only workspace tools.", func() { choice.Switch(sw, "Auto-approve") })
						layout.SettingsRow(false, "Approval mode", "Choose when Brus asks before running tools.", func() { action.SegmentedControl(mode, []string{"Manual", "Smart"}, nil) })
					})
				})
			})
		},
	})

	register(Demo{
		Slug: "alert", Name: "Alert", Category: "Feedback",
		Summary: "Neutral surface banner in the uiarc style: colored tone icon, medium-weight title, secondary description, role-based live region and dismiss button.",
		Height:  640, API: []string{"AlertProps"},
		Code: "feedback.Alert(feedback.AlertProps{\n    Tone: feedback.AlertWarning,\n    Title: \"Card expires soon\",\n    Description: \"Update your payment method before March 1 to avoid interruption.\",\n    OnDismiss: func() { dismissNotice() },\n})",
		Render: func() {
			card("Tones", func() {
				feedback.Alert(feedback.AlertProps{Tone: feedback.AlertInfo, Title: "New version available", Description: "Brus v7 adds typed providers and durable tool replay."})
				feedback.Alert(feedback.AlertProps{Tone: feedback.AlertSuccess, Title: "Changes saved", Description: "All 42 packages passed go test -race."})
				feedback.Alert(feedback.AlertProps{Tone: feedback.AlertWarning, Title: "Card expires soon", Description: "Update your payment method before March 1 to avoid interruption.", OnDismiss: func() {}})
				feedback.Alert(feedback.AlertProps{Tone: feedback.AlertDanger, Title: "Connection lost", Description: "Provider endpoint timed out. Retrying with backoff.", OnDismiss: func() {}})
			})
			card("Tone Morph + Dismiss", func() {
				state := ui.NewSignal(0)
				morphOpen := ui.NewSignal(true)
				ui.Dynamic(func() {
					switch state.Get() % 3 {
					case 0:
						feedback.Alert(feedback.AlertProps{Tone: feedback.AlertWarning, Title: "Sync paused", Description: "3 changes saved locally.", Open: morphOpen.Get})
					case 1:
						feedback.Alert(feedback.AlertProps{Tone: feedback.AlertSuccess, Title: "Sync restored", Description: "Everything is up to date with the remote.", Open: morphOpen.Get})
					default:
						feedback.Alert(feedback.AlertProps{Tone: feedback.AlertDanger, Title: "Sync failed", Description: "Could not reach the server after 3 attempts.", Open: morphOpen.Get})
					}
				})
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					action.Button("Cycle Tone", action.ButtonProps{Variant: action.Brand, Size: action.SizeSM}).OnClick(func() {
						morphOpen.Set(true)
						state.Set(state.Peek() + 1)
						EmitEvent("alert.cycled")
					})
					action.Button("Restore", action.ButtonProps{Variant: action.Secondary, Size: action.SizeSM}).OnClick(func() { morphOpen.Set(true) })
				})
			})
		},
	})

	register(Demo{
		Slug: "progress", Name: "Progress & Spinner", Category: "Feedback",
		Summary: "Determinate progress bars in brand and semantic variants alongside indeterminate loading spinners.",
		Height:  250, API: []string{"ProgressProps", "SpinnerProps"},
		Code: "feedback.Progress(64, feedback.ProgressProps{\n    Variant: feedback.ProgressBrand, Label: \"Indexing\", ShowValue: true,\n})",
		Render: func() {
			card("Progress", func() {
				feedback.Progress(35, feedback.ProgressProps{Variant: feedback.ProgressBrand, Label: "Scanning repository", ShowValue: true})
				feedback.Progress(72, feedback.ProgressProps{Variant: feedback.ProgressSuccess, Size: feedback.ProgressLG, Label: "Running tests", ShowValue: true})
				ui.Row().Style(s.Gap(16), s.Align(s.Center)).Children(func() {
					feedback.Spinner(feedback.SpinnerProps{Size: 14})
					feedback.Spinner(feedback.SpinnerProps{Size: 20})
					feedback.Spinner(feedback.SpinnerProps{Size: 28})
					display.TextMuted("Thinking…")
				})
			})
		},
	})

	register(Demo{
		Slug: "dialog", Name: "Dialog", Category: "Feedback",
		Summary: "Modal dialog with header, description, custom body and footer buttons drawn inside the app window.",
		Height:  260, API: []string{"DialogProps"},
		Code: "open := ui.NewSignal(false)\nfeedback.Dialog(open, feedback.DialogProps{\n    Title: \"Delete workspace?\", Danger: true,\n}, body, footer)",
		Render: func() {
			open := ui.NewSignal(false)
			card("Modal Dialog", func() {
				action.Button("Delete Workspace", action.ButtonProps{Variant: action.Danger, Icon: lucide.Trash}).OnClick(func() { open.Set(true) })
			})
			feedback.Dialog(open, feedback.DialogProps{
				Title: "Delete workspace?", Description: "This removes local settings for this workspace.", BorderedHeader: true, BorderedFooter: true, Danger: true,
			}, func() {
				display.BodyText("Conversation history remains in the local database unless deleted separately.")
			}, func() {
				action.Button("Cancel", action.ButtonProps{Variant: action.Secondary}).OnClick(func() { open.Set(false) })
				action.Button("Delete", action.ButtonProps{Variant: action.Danger}).OnClick(func() { open.Set(false) })
			})
		},
	})

	register(Demo{
		Slug: "drawer", Name: "Drawer", Category: "Feedback",
		Summary: "Slide-over panel anchored to any edge of the window with header, description and close affordance.",
		Height:  250, API: []string{"DrawerProps"},
		Code: "open := ui.NewSignal(false)\nfeedback.Drawer(open, feedback.DrawerProps{\n    Side: feedback.DrawerRight, Title: \"Inspector\",\n}, body)",
		Render: func() {
			left := ui.NewSignal(false)
			right := ui.NewSignal(false)
			card("Slide-over Panels", func() {
				ui.Row().Style(s.Gap(10)).Children(func() {
					action.Button("Open Left Drawer", action.ButtonProps{Variant: action.Secondary}).OnClick(func() { left.Set(true) })
					action.Button("Open Right Drawer", action.ButtonProps{Variant: action.Primary}).OnClick(func() { right.Set(true) })
				})
			})
			feedback.Drawer(left, feedback.DrawerProps{Side: feedback.DrawerLeft, Title: "Navigation", Description: "Drawer from the left edge.", ShowClose: true, Size: 280}, func() {
				display.BodyText("Place navigation or inspector trees here.")
			})
			feedback.Drawer(right, feedback.DrawerProps{Side: feedback.DrawerRight, Title: "Task Inspector", Description: "Live run metadata and tool events.", ShowClose: true, Size: 320}, func() {
				display.BodyText("Inspect child runs, checkpoints and context usage.")
			})
		},
	})

	register(Demo{
		Slug: "toast", Name: "Toast", Category: "Feedback",
		Summary: "Stacked non-blocking notifications for success, info and error events with optional actions.",
		Height:  240, API: []string{},
		Code: "feedback.ShowToast(feedback.ToastSuccess, \"Saved\", \"Settings applied.\")\nfeedback.ToastViewport()",
		Render: func() {
			card("Trigger Notifications", func() {
				ui.Row().Style(s.Wrap(true), s.Gap(8)).Children(func() {
					action.Button("Success", action.ButtonProps{Variant: action.Secondary}).OnClick(func() { feedback.ShowToast(feedback.ToastSuccess, "Saved", "Your changes were saved.") })
					action.Button("Info", action.ButtonProps{Variant: action.Secondary}).OnClick(func() { feedback.ShowToast(feedback.ToastInfo, "Tip", "Press ⌘K to open the command menu.") })
					action.Button("Error", action.ButtonProps{Variant: action.DangerSubtle}).OnClick(func() { feedback.ShowToast(feedback.ToastError, "Request failed", "Check your network connection.") })
				})
			})
			feedback.ToastViewport()
		},
	})

	register(Demo{
		Slug: "tabs", Name: "Tabs", Category: "Navigation",
		Summary: "Tab bar with default and underline variants plus closable editor-style workspace tabs.",
		Height:  270, API: []string{"TabsProps"},
		Code: "idx := ui.NewSignal(0)\nnav.Tabs(idx, []string{\"Overview\", \"Diffs\", \"Logs\"}, nav.TabsProps{Variant: nav.TabsUnderline})",
		Render: func() {
			idx := ui.NewSignal(0)
			card("Navigation Tabs", func() {
				nav.Tabs(idx, []string{"Overview", "Tool Calls", "Terminal"}, nav.TabsProps{Variant: nav.TabsDefault})
				nav.Tabs(idx, []string{"Overview", "Tool Calls", "Terminal"}, nav.TabsProps{Variant: nav.TabsUnderline, Size: nav.TabsLG})
				nav.WorkspaceTab("main.go", "Close main.go", "Close tab", true, func() {}, func() {})
			})
		},
	})

	register(Demo{
		Slug: "breadcrumb", Name: "Breadcrumb", Category: "Navigation",
		Summary: "Hierarchy trail with clickable ancestors, ellipsis collapse and current-page label.",
		Height:  180, API: []string{},
		Code: "nav.Breadcrumb([]nav.BreadcrumbItem{\n    {Label: \"Workspace\", OnClick: goRoot},\n    {Label: \"components\", Current: true},\n})",
		Render: func() {
			card("Location", func() {
				nav.Breadcrumb([]nav.BreadcrumbItem{
					{Label: "brus", OnClick: func() {}},
					{Ellipsis: true},
					{Label: "internal", OnClick: func() {}},
					{Label: "uicatalog", Current: true},
				})
			})
		},
	})

	register(Demo{
		Slug: "command", Name: "Command", Category: "Navigation",
		Summary: "Inline searchable command list and modal command palette with icons, shortcuts and keyboard selection.",
		Height:  430, API: []string{"CommandProps"},
		Code: "query := ui.NewSignal(\"\")\noverlay.Command(query, overlay.CommandProps{\n    Placeholder: \"Type a command…\",\n    Rows: options,\n})",
		Render: func() {
			inlineQ := ui.NewSignal("")
			dlgOpen := ui.NewSignal(false)
			dlgQ := ui.NewSignal("")
			rows := []overlay.CommandOption{
				{Title: "New session", Hint: "⌘N", Icon: lucide.Plus},
				{Title: "Search files", Hint: "⌘P", Icon: lucide.Search},
				{Title: "Open terminal", Hint: "⌘J", Icon: lucide.Terminal},
				{Title: "Toggle theme", Hint: "⌘T", Icon: lucide.Sun},
			}
			card("Inline Palette", func() {
				overlay.Command(inlineQ, overlay.CommandProps{
					Placeholder: "Filter actions…", Group: "Quick Actions", Empty: "No matching command",
					Rows: rows, MaxListHeight: 170,
				})
			})
			card("Modal Palette", func() {
				action.Button("Open Command Palette (⌘K)", action.ButtonProps{Variant: action.Secondary, Icon: lucide.Sliders}).OnClick(func() { dlgOpen.Set(true) })
			})
			overlay.CommandDialog(dlgOpen, dlgQ, overlay.CommandProps{
				Title: "Commands", Group: "Quick Actions", Placeholder: "Search commands…", Empty: "Nothing found", Rows: rows,
			})
		},
	})

	register(Demo{
		Slug: "menu", Name: "Menu", Category: "Navigation",
		Summary: "Styled dropdown menu button with items, keyboard hints, dividers and danger actions.",
		Height:  240, API: []string{},
		Code: "overlay.MenuButton(\"Actions\", func(m *ui.Menu) {\n    m.Item(\"Duplicate\")\n    m.Item(\"Delete\").Danger()\n})",
		Render: func() {
			card("Context & Dropdown Menus", func() {
				ui.Row().Style(s.Wrap(true), s.Gap(10)).Children(func() {
					overlay.MenuButton("File Actions", func(m *ui.Menu) {
						m.Item("New file")
						m.Item("Rename")
						m.Separator()
						m.Item("Delete").Danger()
					})
					action.IconButton(lucide.MoreHorizontal, "More options").Menu(func(m *ui.Menu) {
						m.Item("Copy link")
						m.Item("Archive")
					})
				})
			})
		},
	})

	register(Demo{
		Slug: "popover", Name: "Popover & Tooltip", Category: "Navigation",
		Summary: "Anchored floating surface for custom content and hover tooltips with keyboard shortcut badges.",
		Height:  270, API: []string{},
		Code: "open := ui.NewSignal(false)\nanchor := action.Button(\"Open Popover\")\nanchor.OnClick(func() { open.Set(!open.Peek()) })\noverlay.Popover(anchor, open, content)",
		Render: func() {
			open := ui.NewSignal(false)
			card("Floating Surfaces", func() {
				ui.Row().Style(s.Wrap(true), s.Gap(14), s.Align(s.Center)).Children(func() {
					anchor := action.Button("Open Popover", action.ButtonProps{Variant: action.Secondary})
					anchor.OnClick(func() { open.Set(!open.Peek()) })
					overlay.Popover(anchor, open, func(panel ui.Element) {
						panel.Style(s.Width(240))
						ui.Column().Style(s.Gap(8)).Children(func() {
							display.BodyText("Popover content", display.BodyTextProps{Size: display.TextSM})
							display.TextMuted("Click outside or press Escape to dismiss.")
							action.Button("Got it", action.ButtonProps{Variant: action.Primary, Size: action.SizeSM}).OnClick(func() { open.Set(false) })
						})
					})
					overlay.Tooltip(action.IconButton(lucide.HelpCircle, "Shortcut help"), "Open command menu", "⌘", "K")
				})
			})
		},
	})
}

func formatOneDecimal(v float64) string {
	return strconv.FormatFloat(v, 'f', 1, 64)
}

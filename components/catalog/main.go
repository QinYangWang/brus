// Command catalog launches an interactive native showcase for every component
// in github.com/QinYangWang/brus/components.
package main

import (
	"log"
	"strings"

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
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type catalogSection struct {
	id    string
	label string
	icon  *ui.SVG
}

var sections = []catalogSection{
	{"overview", "Overview", lucide.Home},
	{"foundations", "Foundations", lucide.Layers},
	{"typography", "Typography", lucide.FileText},
	{"actions", "Actions", lucide.Sparkles},
	{"fields", "Fields", lucide.Keys},
	{"choice", "Choice", lucide.Sliders},
	{"display", "Display", lucide.User},
	{"feedback", "Feedback", lucide.Bell},
	{"navigation", "Navigation", lucide.Globe},
	{"overlays", "Overlays", lucide.ExternalLink},
	{"layout", "Layout", lucide.Side},
	{"code", "Code", lucide.Code},
}

func catalogView() {
	active := ui.NewSignal("overview")
	search := ui.NewSignal("")
	mode := ui.NewSignal(theme.System)
	showSidebar := ui.NewSignal(true)

	// Interactive demo states shared across sections.
	dlgOpen := ui.NewSignal(false)
	drwOpen := ui.NewSignal(false)
	cmdOpen := ui.NewSignal(false)
	cmdQuery := ui.NewSignal("")
	inlineCmdQuery := ui.NewSignal("")
	popOpen := ui.NewSignal(false)

	ui.Watch(mode.Get, func(m, _ int) {
		theme.Apply(m)
	})

	size := ui.Current().Size()
	sidebarW := func() float32 { return min(float32(236), max(float32(180), size.Get().Width*0.22)) }

	layout.SidebarShell(
		sidebarW,
		showSidebar.Get,
		func() {
			display.Icon(lucide.Layers, 16)
			ui.Text("UI Kit").Style(s.FontSize(13.5), s.FontWeight(s.Semibold), s.Grow(1))
			action.IconButton(lucide.Side, "Collapse sidebar").OnClick(func() { showSidebar.Set(false) })
		},
		func() {
			ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Padding(8, 8, 8, 8), s.Gap(8)).Children(func() {
				field.SearchInput(search, "Search components", field.InputProps{Size: field.InputMD, Placeholder: "Filter sections…"})
				layout.ScrollArea().Children(func() {
					ui.Dynamic(func() {
						q := strings.ToLower(strings.TrimSpace(search.Get()))
						cur := active.Get()
						ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
							for _, sec := range sections {
								sec := sec
								if q != "" && !strings.Contains(strings.ToLower(sec.label), q) {
									continue
								}
								layout.NavItem(layout.Item{
									Icon:     sec.icon,
									Label:    sec.label,
									Selected: cur == sec.id,
								}, func() {
									active.Set(sec.id)
								}).Key(sec.id)
							}
						})
					})
				})
				layout.Divider()
				action.SegmentedControl(mode, []string{"System", "Light", "Dark"}, []*ui.SVG{lucide.Monitor, lucide.Sun, lucide.Moon})
			})
		},
		func() {
			ui.Show(func() bool { return !showSidebar.Get() }, func() {
				action.IconButton(lucide.Side, "Expand sidebar").OnClick(func() { showSidebar.Set(true) })
			})
			ui.Text(func() string {
				cur := active.Get()
				for _, sec := range sections {
					if sec.id == cur {
						return sec.label
					}
				}
				return "Overview"
			}).Style(s.FontSize(13), s.FontWeight(s.Semibold))
			ui.Spacer()
			action.Button("⌘K", action.ButtonProps{Variant: action.Secondary, Size: action.SizeSM, Icon: lucide.Search}).OnClick(func() {
				cmdOpen.Set(true)
			})
		},
		func() {
			layout.ContentPanel().Children(func() {
				ui.DynamicOn(active.Get, func(sec string) {
					layout.ScrollArea().Children(func() {
						ui.Column().Style(s.Width(s.Fill), s.MaxWidth(820), s.Margin(0, s.AutoMargin, 0, s.AutoMargin), s.Padding(24, 28, 48, 28), s.Gap(20)).Children(func() {
							switch sec {
							case "foundations":
								renderFoundations()
							case "typography":
								renderTypography()
							case "actions":
								renderActions()
							case "fields":
								renderFields()
							case "choice":
								renderChoice()
							case "display":
								renderDisplay()
							case "feedback":
								renderFeedback(dlgOpen, drwOpen)
							case "navigation":
								renderNavigation()
							case "overlays":
								renderOverlays(cmdOpen, inlineCmdQuery, popOpen)
							case "layout":
								renderLayout()
							case "code":
								renderCode()
							default:
								renderOverview(active)
							}
						})
					})
				})
			})
		},
		nil,
	)

	feedback.Dialog(dlgOpen, feedback.DialogProps{
		Title:          "Delete workspace",
		Description:    "This action permanently removes all local workspace settings.",
		BorderedHeader: true,
		BorderedFooter: true,
		Danger:         true,
	}, func() {
		display.BodyText("Confirm that you want to proceed.", display.BodyTextProps{Size: display.TextSM})
	}, func() {
		action.Button("Cancel", action.ButtonProps{Variant: action.Secondary}).OnClick(func() { dlgOpen.Set(false) })
		action.Button("Delete", action.ButtonProps{Variant: action.Danger}).OnClick(func() {
			dlgOpen.Set(false)
			feedback.ShowToast(feedback.ToastError, "Deleted", "Workspace was removed.")
		})
	})

	feedback.Drawer(drwOpen, feedback.DrawerProps{
		Side:        feedback.DrawerRight,
		Title:       "Inspector",
		Description: "Slide-over drawer anchored to the right edge.",
		ShowClose:   true,
	}, func() {
		display.BodyText("Drawer body content stays decoupled from the underlying page.", display.BodyTextProps{Size: display.TextSM})
	})

	overlay.CommandDialog(cmdOpen, cmdQuery, overlay.CommandProps{
		Title:       "Jump to",
		Group:       "Sections",
		Placeholder: "Search components…",
		Empty:       "No matching section",
		Confirm:     "Open",
		Dismiss:     "Close",
		RowsFunc: func() []overlay.CommandOption {
			q := strings.ToLower(strings.TrimSpace(cmdQuery.Get()))
			var rows []overlay.CommandOption
			for _, sec := range sections {
				sec := sec
				if q != "" && !strings.Contains(strings.ToLower(sec.label), q) {
					continue
				}
				rows = append(rows, overlay.CommandOption{
					Title: sec.label,
					Icon:  sec.icon,
					Run:   func() { active.Set(sec.id) },
				})
			}
			return rows
		},
	})

	feedback.ToastViewport()
}

func demoCard(title string, body func()) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		display.Caption(title, display.CaptionProps{Compact: true, Uppercase: true, Weight: s.Semibold})
		layout.Card().Style(s.Padding(16), s.Gap(12)).Children(body)
	})
}

func renderOverview(active *ui.Signal[string]) {
	display.Heading("MyGo UI Component Kit", display.HeadingProps{Size: display.Heading4})
	display.BodyText("Pure-Go, GPU-rendered native UI components built on github.com/egoist/mygo. Zero external runtime dependencies and zero CGO required.")
	ui.Row().Style(s.Wrap(true), s.Gap(10)).Children(func() {
		for _, sec := range sections[1:] {
			sec := sec
			b := action.ButtonSlot(sec.label, action.ButtonProps{Variant: action.Secondary, Size: action.SizeXL}).Style(
				s.Width(176),
				s.Height(76),
				s.Justify(s.Start),
				s.Padding(14),
			)
			b.Children(func() {
				ui.Column().Style(s.Gap(6), s.Align(s.Start)).Children(func() {
					display.IconMuted(sec.icon, 18)
					ui.Text(sec.label).Style(s.FontSize(13.5), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text))
				})
			})
			b.OnClick(func() { active.Set(sec.id) })
		}
	})
}

func renderFoundations() {
	display.Heading("Foundations", display.HeadingProps{Size: display.Heading5})
	demoCard("Semantic Colors", func() {
		swatches := []struct {
			name string
			col  s.Color
		}{
			{"Shell", theme.Colors.Shell},
			{"Container", theme.Colors.Container},
			{"Component", theme.Colors.Component},
			{"Brand", theme.Colors.BrandSolid},
			{"Positive", theme.Colors.PositiveSolid},
			{"Warning", theme.Colors.WarningSolid},
			{"Danger", theme.Colors.DangerSolid},
			{"Enterprise", theme.Colors.EnterpriseSolid},
		}
		ui.Row().Style(s.Wrap(true), s.Gap(10)).Children(func() {
			for _, sw := range swatches {
				ui.Column().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
					ui.Box().Style(s.Width(64), s.Height(40), s.Radius(theme.RadiusMD), s.Background(sw.col), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
					display.TextMuted(sw.name)
				})
			}
		})
	})
	demoCard("Radius Scale", func() {
		radii := []struct {
			name string
			r    float32
		}{
			{"XS (2)", theme.RadiusXS}, {"SM (4)", theme.RadiusSM}, {"MD (6)", theme.RadiusMD},
			{"LG (8)", theme.RadiusLG}, {"XL (10)", theme.RadiusXL}, {"2XL (12)", theme.Radius2XL},
			{"3XL (16)", theme.Radius3XL}, {"Full", theme.RadiusFull},
		}
		ui.Row().Style(s.Wrap(true), s.Gap(10)).Children(func() {
			for _, rd := range radii {
				ui.Column().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
					ui.Box().Style(s.Width(52), s.Height(36), s.Radius(rd.r), s.Background(theme.Colors.Component), s.BorderWidth(1), s.BorderColor(theme.Colors.BorderStrong))
					display.TextMuted(rd.name)
				})
			}
		})
	})
}

func renderTypography() {
	display.Heading("Typography", display.HeadingProps{Size: display.Heading5})
	demoCard("Headings", func() {
		display.Heading("Heading 3", display.HeadingProps{Size: display.Heading3})
		display.Heading("Heading 4", display.HeadingProps{Size: display.Heading4})
		display.Heading("Heading 5", display.HeadingProps{Size: display.Heading5})
		display.Heading("Heading 6", display.HeadingProps{Size: display.Heading6})
	})
	demoCard("Body, Caption, Code & Label", func() {
		display.BodyText("Large body copy (18px)", display.BodyTextProps{Size: display.TextLG})
		display.BodyText("Base body copy (15px)")
		display.BodyText("Small body copy (13px)", display.BodyTextProps{Size: display.TextSM})
		display.Caption("Uppercase caption", display.CaptionProps{Compact: true, Uppercase: true})
		ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
			display.InlineCode("secondary")
			display.InlineCode("brand", display.InlineCodeProps{Color: display.CodeBrand})
			display.InlineCode("danger", display.InlineCodeProps{Color: display.CodeDanger})
		})
		display.Label("Workspace URL", display.LabelProps{Required: true, Hint: "Must be unique"})
	})
}

func renderActions() {
	display.Heading("Actions", display.HeadingProps{Size: display.Heading5})
	seg := ui.NewSignal(0)
	demoCard("Button Variants", func() {
		ui.Row().Style(s.Wrap(true), s.Gap(8)).Children(func() {
			action.Button("Primary", action.ButtonProps{Variant: action.Primary})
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
	demoCard("Sizes, Pending, Icons & Segmented", func() {
		ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
			action.Button("XS", action.ButtonProps{Variant: action.Secondary, Size: action.SizeXS})
			action.Button("SM", action.ButtonProps{Variant: action.Secondary, Size: action.SizeSM})
			action.Button("MD", action.ButtonProps{Variant: action.Secondary, Size: action.SizeMD})
			action.Button("LG", action.ButtonProps{Variant: action.Secondary, Size: action.SizeLG})
			action.Button("XL", action.ButtonProps{Variant: action.Secondary, Size: action.SizeXL})
			action.Button("Pill", action.ButtonProps{Variant: action.Primary, Pill: true, Icon: lucide.Plus})
			action.Button("Saving", action.ButtonProps{Variant: action.Primary, Pending: true})
			action.IconButton(lucide.Star, "Favorite")
			action.CopyButton("go run ./components/catalog")
		})
		action.SegmentedControl(seg, []string{"Day", "Week", "Month"}, nil)
	})
}

func renderFields() {
	display.Heading("Fields", display.HeadingProps{Size: display.Heading5})
	text := ui.NewSignal("")
	otp := ui.NewSignal("42")
	plan := ui.NewSignal("pro")
	demoCard("Inputs & Textarea", func() {
		field.Input(text, "Workspace", field.InputProps{Placeholder: "Acme Inc."})
		field.PasswordInput(text, "API Key", field.InputProps{Placeholder: "sk-..."})
		field.Input(text, "Invalid field", field.InputProps{Placeholder: "Required value", Invalid: true})
		field.AffixInput(text, "Subdomain", func() { display.TextMuted("https://") }, func() { display.TextMuted(".app") }, field.InputProps{Placeholder: "my-team"})
		field.Input(text, "Ghost input", field.InputProps{Variant: field.InputGhost, Placeholder: "Borderless until focused"})
		field.Textarea(text, "Description", field.TextareaProps{Placeholder: "Write a short summary…", MinLines: 2, MaxLines: 5})
	})
	demoCard("OTP & Select", func() {
		field.InputOTP(otp, field.InputOTPProps{Length: 6})
		field.SelectRich("Plan", plan, []field.SelectOption{
			{Value: "free", Label: "Starter", Group: "Billing", Description: "For personal projects"},
			{Value: "pro", Label: "Pro", Group: "Billing", Description: "Shared workspaces and SSO"},
			{Value: "del", Label: "Archive", Danger: true},
		}, field.SelectProps{Width: 220})
	})
}

func renderChoice() {
	display.Heading("Choice", display.HeadingProps{Size: display.Heading5})
	cb := ui.NewSignal(true)
	tri := ui.NewSignal(ui.CheckMixed)
	sw := ui.NewSignal(true)
	radio := ui.NewSignal("card")
	sl := ui.NewSignal(60.0)
	liked := ui.NewSignal(true)
	demoCard("Checkboxes, Switch & Slider", func() {
		choice.Checkbox(cb, "Enable notifications")
		choice.CheckboxState(tri, "Select all rows")
		choice.SwitchLabeled(sw, "Automatic updates")
		choice.Slider(sl, choice.SliderProps{Min: 0, Max: 100, Step: 25, Label: "Intensity", ShowStops: true})
	})
	demoCard("Radio Variants & Reactions", func() {
		choice.RadioGroup(func() {
			choice.RadioItem(radio, "def", "Default radio", "Inline label", choice.RadioProps{Variant: choice.RadioDefault})
			choice.RadioItem(radio, "row", "Row choice", "Full width", choice.RadioProps{Variant: choice.RadioRow})
			choice.RadioItem(radio, "card", "Card choice", "Elevated card with details", choice.RadioProps{Variant: choice.RadioCard})
			choice.RadioItem(radio, "tile", "Tile", "Compact", choice.RadioProps{Variant: choice.RadioTile})
		})
		choice.ReactionGroup(func() {
			ui.Dynamic(func() {
				sel := liked.Get()
				cnt := 4
				if sel {
					cnt = 5
				}
				choice.Reaction("👍", cnt, sel, func() { liked.Set(!liked.Peek()) })
			})
			choice.Reaction("🚀", 2, false, nil)
		}, func() {
			feedback.ShowToast(feedback.ToastInfo, "Reaction picker", "Connect your emoji picker here.")
		})
	})
}

func renderDisplay() {
	display.Heading("Display", display.HeadingProps{Size: display.Heading5})
	a1 := ui.NewSignal(true)
	a2 := ui.NewSignal(false)
	co := ui.NewSignal(false)
	demoCard("Avatars, Badges & Kbd", func() {
		display.AvatarGroup(func() {
			display.Avatar("Ada Lovelace", nil, display.AvatarProps{Size: display.AvatarLG, Outline: true})
			display.Avatar("Grace Hopper", nil, display.AvatarProps{Size: display.AvatarLG, Outline: true})
			display.Avatar("Alan Turing", nil, display.AvatarProps{Size: display.AvatarLG, Shape: display.AvatarSquare, Outline: true})
		})
		ui.Row().Style(s.Wrap(true), s.Gap(6)).Children(func() {
			display.Badge("Default")
			display.Badge("Brand", display.BadgeProps{Variant: display.BadgeBrand, Ringed: true})
			display.Badge("Success", display.BadgeProps{Variant: display.BadgeSuccess, Shape: display.BadgePill})
			display.Badge("Warning", display.BadgeProps{Variant: display.BadgeWarning})
			display.Badge("Danger", display.BadgeProps{Variant: display.BadgeDanger})
			display.Badge("Enterprise", display.BadgeProps{Variant: display.BadgeEnterprise})
			display.Badge("Outline", display.BadgeProps{Variant: display.BadgeOutline})
			display.Badge("Inverted", display.BadgeProps{Variant: display.BadgeInverted})
			display.StatusBadge("Online", s.Palette.Success)
		})
		display.KbdGroup("⌘", "Shift", "P")
	})
	demoCard("Accordion, Collapsible, Table & Skeleton", func() {
		display.Accordion(func(acc *display.AccordionHandle) {
			display.AccordionItem(acc, "What is MyGo?", a1, func() {
				display.TextMuted("A pure-Go, GPU-accelerated native desktop UI framework.")
			})
			display.AccordionItem(acc, "Does it require CGO?", a2, func() {
				display.TextMuted("No. Binaries cross-compile cleanly with CGO_ENABLED=0.")
			})
		})
		display.Collapsible(co, "More details", func() {
			display.TextMuted("Collapsible content expands cleanly below the trigger.")
		})
		display.Table(func() {
			display.TableHeader(func() {
				display.TableRow(func() {
					display.TableHead("Package")
					display.TableHead("Status", s.End)
				})
			})
			display.TableBody(func() {
				display.TableRow(func() {
					display.TableCell(func() { display.InlineCode("components/theme") })
					display.TableCell(func() {
						display.Badge("Ready", display.BadgeProps{Variant: display.BadgeSuccess, Size: display.BadgeSM})
					}, s.End)
				})
				display.TableRow(func() {
					display.TableCell(func() { display.InlineCode("components/action") })
					display.TableCell(func() {
						display.Badge("Ready", display.BadgeProps{Variant: display.BadgeSuccess, Size: display.BadgeSM})
					}, s.End)
				})
			})
		})
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			display.Skeleton(28, 28, display.SkeletonProps{Shape: display.SkeletonCircle})
			display.Skeleton(180, 14, display.SkeletonProps{Shape: display.SkeletonText})
		})
	})
}

func renderFeedback(dlgOpen, drwOpen *ui.Signal[bool]) {
	display.Heading("Feedback", display.HeadingProps{Size: display.Heading5})
	demoCard("Alerts", func() {
		feedback.Alert(feedback.AlertProps{Variant: feedback.AlertInfo, Title: "Info", Description: "A new version is available."})
		feedback.Alert(feedback.AlertProps{Variant: feedback.AlertSuccess, Title: "Success", Description: "All tests passed."})
		feedback.Alert(feedback.AlertProps{Variant: feedback.AlertWarning, Title: "Warning", Description: "Disk space is running low."})
		feedback.Alert(feedback.AlertProps{Variant: feedback.AlertDanger, Title: "Error", Description: "Failed to reach remote endpoint."})
	})
	demoCard("Progress & Spinner", func() {
		feedback.Progress(45, feedback.ProgressProps{Variant: feedback.ProgressBrand, Label: "Build progress", ShowValue: true})
		feedback.Progress(88, feedback.ProgressProps{Variant: feedback.ProgressSuccess, Size: feedback.ProgressLG})
		ui.Row().Style(s.Gap(12), s.Align(s.Center)).Children(func() {
			feedback.Spinner(feedback.SpinnerProps{Size: 16})
			feedback.Spinner(feedback.SpinnerProps{Size: 24})
		})
	})
	demoCard("Dialog, Drawer & Toasts", func() {
		ui.Row().Style(s.Wrap(true), s.Gap(8)).Children(func() {
			action.Button("Open Dialog", action.ButtonProps{Variant: action.Secondary}).OnClick(func() { dlgOpen.Set(true) })
			action.Button("Open Drawer", action.ButtonProps{Variant: action.Secondary}).OnClick(func() { drwOpen.Set(true) })
			action.Button("Success Toast", action.ButtonProps{Variant: action.Brand}).OnClick(func() {
				feedback.ShowToast(feedback.ToastSuccess, "Saved", "Preferences updated.")
			})
			action.Button("Error Toast", action.ButtonProps{Variant: action.DangerSubtle}).OnClick(func() {
				feedback.ShowToast(feedback.ToastError, "Error", "Connection timed out.")
			})
		})
	})
}

func renderNavigation() {
	display.Heading("Navigation", display.HeadingProps{Size: display.Heading5})
	tabIdx := ui.NewSignal(0)
	demoCard("Breadcrumbs & Tabs", func() {
		nav.Breadcrumb([]nav.BreadcrumbItem{
			{Label: "Home", OnClick: func() {}},
			{Ellipsis: true},
			{Label: "Components", OnClick: func() {}},
			{Label: "Navigation", Current: true},
		})
		nav.Tabs(tabIdx, []string{"Overview", "API", "Tokens"}, nav.TabsProps{Variant: nav.TabsDefault})
		nav.Tabs(tabIdx, []string{"Overview", "API", "Tokens"}, nav.TabsProps{Variant: nav.TabsUnderline, Size: nav.TabsLG})
		nav.WorkspaceTab("editor.go", "Close editor.go", "Close tab", true, func() {}, func() {})
	})
}

func renderOverlays(cmdOpen *ui.Signal[bool], inlineQuery *ui.Signal[string], popOpen *ui.Signal[bool]) {
	display.Heading("Overlays", display.HeadingProps{Size: display.Heading5})
	demoCard("Inline Command", func() {
		overlay.Command(inlineQuery, overlay.CommandProps{
			Placeholder: "Type to filter…",
			Group:       "Quick Actions",
			Rows: []overlay.CommandOption{
				{Title: "New file", Hint: "⌘N", Icon: lucide.Plus},
				{Title: "Open terminal", Hint: "⌘`", Icon: lucide.Terminal},
			},
		})
	})
	demoCard("Command Dialog, Popover, Menu & Tooltip", func() {
		ui.Row().Style(s.Wrap(true), s.Gap(8)).Children(func() {
			action.Button("Open Command Dialog", action.ButtonProps{Variant: action.Secondary}).OnClick(func() { cmdOpen.Set(true) })
			anchor := action.Button("Open Popover", action.ButtonProps{Variant: action.Secondary})
			anchor.OnClick(func() { popOpen.Set(!popOpen.Peek()) })
			overlay.Popover(anchor, popOpen, func(panel ui.Element) {
				panel.Style(s.Width(200))
				overlay.MenuItem("Profile", "m1")
				overlay.MenuItem("Preferences", "m2")
			})
			overlay.MenuButton("Dropdown Menu", func(m *ui.Menu) {
				m.Item("Duplicate")
				m.Separator()
				m.Item("Delete").Danger()
			})
			overlay.Tooltip(action.IconButton(lucide.HelpCircle, "Hover tooltip"), "Keyboard shortcut", "⌘", "K")
		})
	})
}

func renderLayout() {
	display.Heading("Layout", display.HeadingProps{Size: display.Heading5})
	demoCard("Cards & Dividers", func() {
		layout.Card(layout.CardProps{Surface: layout.CardSubtle}).Children(func() {
			layout.CardSection(true, func() { display.Text("Subtle card — section 1") })
			layout.CardSection(false, func() { display.Text("Subtle card — section 2") })
		})
		layout.Divider(layout.DividerProps{Size: layout.DividerB, Tone: layout.DividerStrong, Padding: layout.DividerPadXS})
		layout.EmptyState(lucide.Folder, 40, "No projects yet", "Add a folder to get started.", layout.Item{Label: "Add project", Icon: lucide.Plus}, nil)
	})
}

func renderCode() {
	display.Heading("Code", display.HeadingProps{Size: display.Heading5})
	code.CodeBlock(
		"package main\n\nimport \"github.com/QinYangWang/brus/components/action\"\n\nfunc view() {\n\taction.Button(\"Hello\")\n}",
		code.CodeBlockProps{
			Filename:        "main.go",
			Language:        "go",
			ShowLineNumbers: true,
			HighlightLines:  []int{6},
			OnCopy: func(string) {
				feedback.ShowToast(feedback.ToastSuccess, "Copied", "Snippet copied.")
			},
		},
	)
}

func main() {
	mygo.App.WhenReady(func() {
		mygo.NewWindow(mygo.WindowOptions{
			Title:     "MyGo UI Catalog",
			Width:     1080,
			Height:    760,
			MinWidth:  780,
			MinHeight: 560,
			Content:   ui.View(catalogView),
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

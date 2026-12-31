package uicatalog

import (
	"strings"

	components "github.com/QinYangWang/brus/components"
	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/display"
	"github.com/QinYangWang/brus/components/dogart"
	"github.com/QinYangWang/brus/components/lucide"
	"github.com/QinYangWang/brus/components/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var sampleModels = []components.PromptModel{
	{Value: "kimi-k3.2-flash", Label: "Kimi K3.2 Flash", Provider: "moonshot"},
	{Value: "claude-sonnet-4-6", Label: "Claude Sonnet 4.6", Provider: "anthropic"},
	{Value: "gpt-5.2", Label: "GPT-5.2", Provider: "openai"},
	{Value: "gemini-3.1-pro", Label: "Gemini 3.1 Pro", Provider: "gemini"},
}

var slashActions = []components.ComposerAction{
	{ID: "compact", Label: "/compact", Description: "Compact conversation context", Group: "Built-in commands", Icon: lucide.Terminal},
	{ID: "model", Label: "/model", Description: "Switch active model", Group: "Built-in commands", Icon: lucide.Terminal},
	{ID: "clear", Label: "/clear", Description: "Clear session history", Group: "Built-in commands", Icon: lucide.Terminal},
	{ID: "sk:review", Label: "/skill:review", Description: "Run code review skill", Group: "Skills", Icon: lucide.Sparkles},
	{ID: "mcp:docs", Label: "/mcp:docs", Description: "Query docs MCP server", Group: "MCP", Icon: lucide.Plug},
}

var samplePromptFiles = []string{"README.md", "go.mod", "internal/uicatalog/composites.go", "components/prompt.go", "desktop/prompt.go"}

func init() {
	register(Demo{
		Slug: "prompt-input", Name: "PromptInput", Category: "Composer",
		Summary: "Brus agent composer panel with a top status tab, 56px attachment tiles with landing rings, model and effort pickers, slash commands and an expandable context limits card.",
		Height:  430, Wide: true,
		API: []string{"PromptOptions", "PromptModel", "PromptAttachment", "ContextMeterProps"},
		Code: `draft := ui.NewSignal("")
components.PromptInput(draft, components.PromptOptions{
    Placeholder: "Ask Brus to build, fix or explain…",
    Branch: "main", Project: "brus",
    Models: models, ModelFunc: func() string { return model.Get() },
    OnModel: func(m string) { model.Set(m) },
    Submit: func(text string) { send(text) },
})`,
		Render: func() {
			draft := ui.NewSignal("")
			model := ui.NewSignal("kimi-k3.2-flash")
			effort := ui.NewSignal("high")
			files := ui.NewSignal("components/model_picker.go\nREADME.md")
			lastSent := ui.NewSignal("Ready — type a message and press Enter or click Send.")
			busy := ui.NewSignal(false)
			listFiles := func() []string {
				raw := strings.TrimSpace(files.Get())
				if raw == "" {
					return nil
				}
				return strings.Split(raw, "\n")
			}
			components.PromptInput(draft, components.PromptOptions{
				Placeholder: "Ask Brus to build, fix or explain…",
				Branch:      "release/2.0",
				Project:     "brus",
				Models:      sampleModels,
				ModelFunc:   func() string { return model.Get() },
				OnModel:     func(m string) { model.Set(m); EmitEvent("prompt.model:" + m) },
				EffortFunc:  func() string { return effort.Get() },
				OnEffort:    func(e string) { effort.Set(e) },
				FilesFunc:   listFiles,
				Attach:      func() { files.Set("go.mod\nMakefile\ndocs/architecture.md") },
				Remove: func(i int) {
					cur := listFiles()
					if i >= 0 && i < len(cur) {
						files.Set(strings.Join(append(cur[:i:i], cur[i+1:]...), "\n"))
					}
				},
				FileItems:    samplePromptFiles,
				RecentModels: []string{"kimi-k3.2-flash", "claude-sonnet-4-6"},
				Context: &components.ContextMeterProps{
					Data:      components.ContextBreakdown{Window: 200000, System: 2400, Tools: 6800, User: 420, Notes: 900, Assistant: 3100, ToolResults: 5200, Buffer: 30000},
					OnCompact: func() { EmitEvent("prompt.compact") },
				},
				Actions: slashActions,
				OnAction: func(id string) {
					EmitEvent("prompt.action:" + id)
					draft.Set("")
					lastSent.Set("Slash command: /" + id)
				},
				BusyFunc: func() bool { return busy.Get() },
				Submit: func(text string) {
					if text == "" {
						text = draft.Peek()
					}
					draft.Set("")
					EmitEvent("prompt.submit:" + text)
					lastSent.Set("Submitted: " + text)
				},
				Stop: func() { busy.Set(false) },
			})
			ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
				action.Button("Attach Files", action.ButtonProps{Variant: action.Secondary, Size: action.SizeSM, Icon: lucide.Plus}).OnClick(func() {
					files.Set("go.mod\nMakefile\nscripts/build.py\npresentation.key")
				})
				action.Button("Toggle Busy", action.ButtonProps{Variant: action.Secondary, Size: action.SizeSM}).OnClick(func() { busy.Set(!busy.Peek()) })
				display.TextMuted(func() string { return lastSent.Get() })
			})
		},
	})

	register(Demo{
		Slug: "prompt-slash-commands", Name: "Slash Commands", Category: "Composer",
		Summary: "Slash commands absorbed inside the composer: type / to filter built-in commands, Skills and MCP tools, or @ to attach workspace files.",
		Height:  360, Wide: true,
		API: []string{"ComposerAction", "PromptOptions"},
		Code: `components.PromptInput(draft, components.PromptOptions{
    Actions: []components.ComposerAction{
        {ID: "compact", Label: "/compact", Description: "Compact context"},
    },
    OnAction: func(id string) { runSlash(id) },
})`,
		Render: func() {
			draft := ui.NewSignal("")
			picked := ui.NewSignal("Type / to browse built-in commands, Skills and MCP tools, or @ to reference files.")
			components.PromptInput(draft, components.PromptOptions{
				Placeholder: "Type / for slash commands…",
				Actions:     slashActions,
				OnAction: func(id string) {
					EmitEvent("slash.selected:" + id)
					picked.Set("Selected /" + id + " — ready to insert or execute.")
				},
			})
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				action.Button("Insert /compact", action.ButtonProps{Variant: action.Secondary, Size: action.SizeSM}).OnClick(func() { draft.Set("/compact") })
				display.TextMuted(func() string { return picked.Get() })
			})
		},
	})

	register(Demo{
		Slug: "model-dropdown", Name: "ModelDropdown", Category: "Composer",
		Summary: "Searchable model selector with provider brand icons, effort routing and multi-provider fallback badges.",
		Height:  330,
		API:     []string{"ModelDropdownState", "ModelDropdownText"},
		Code: `components.ModelDropdown("Models", options, selected,
    &components.ModelDropdownState{}, true, false, onChange)`,
		Render: func() {
			st := &components.ModelDropdownState{}
			options := []string{"kimi-k3.2-flash", "claude-sonnet-4-6", "gpt-5.2", "gemini-3.1-pro", "deepseek-v4"}
			sel := ui.NewSignal("kimi-k3.2-flash")
			ui.Dynamic(func() {
				current := sel.Get()
				var curSlice []string
				if current != "" {
					curSlice = []string{current}
				}
				components.ModelDropdown("Model", options, curSlice, st, true, false, func(next []string) {
					if len(next) > 0 {
						sel.Set(next[0])
						EmitEvent("model.selected:" + next[0])
					} else {
						sel.Set("")
					}
				})
			})
			components.ProviderBadge("moonshot", 28, 16)
			ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
				components.ModelChip("Kimi K3.2 Flash", "kimi-k3.2-flash", "moonshot")
				components.ModelChip("Claude Sonnet", "claude-sonnet-4-6", "anthropic")
			})
		},
	})

	register(Demo{
		Slug: "model-chips", Name: "ModelChips", Category: "Composer",
		Summary: "Compact removable model chips used when pinning multiple models or comparison targets.",
		Height:  200, API: []string{},
		Code: `components.ModelChips(models, "", func(i int) {
    models = append(models[:i], models[i+1:]...)
})`,
		Render: func() {
			list := ui.NewSignal("moonshot/kimi-k3.2-flash\nanthropic/claude-sonnet-4-6\nopenai/gpt-5.2")
			ui.Dynamic(func() {
				cur := strings.Split(list.Get(), "\n")
				components.ModelChips(cur, "moonshot/", func(i int) {
					if i >= 0 && i < len(cur) {
						next := append([]string(nil), cur[:i]...)
						next = append(next, cur[i+1:]...)
						list.Set(strings.Join(next, "\n"))
					}
				})
			})
		},
	})

	register(Demo{
		Slug: "find-bar", Name: "FindBar", Category: "Composer",
		Summary: "Inline transcript search bar with match counter, previous/next navigation and close action.",
		Height:  210, API: []string{"FindBarProps"},
		Code: `components.FindBar(components.FindBarProps{
    Query: query, Label: "Find in transcript",
    CountText: func() string { return "2 of 4" },
})`,
		Render: func() {
			q := ui.NewSignal("migration")
			components.FindBar(components.FindBarProps{
				Query: q, Label: "Find in transcript", Placeholder: "Find in conversation…",
				CountText: func() string {
					if q.Get() == "" {
						return ""
					}
					return "2 of 7"
				},
				HasMatches: func() bool { return q.Get() != "" },
				OnNext:     func() { EmitEvent("find.next") },
				OnPrev:     func() { EmitEvent("find.prev") },
				OnClose:    func() { q.Set(""); EmitEvent("find.close") },
			})
		},
	})

	register(Demo{
		Slug: "markdown", Name: "Markdown", Category: "Conversation",
		Summary: "Agent-oriented Markdown rendering with headings, lists, inline code, code blocks and links.",
		Height:  360, Wide: true,
		API:  []string{},
		Code: `components.Markdown("### Plan\n1. Merge components\n2. Ship docs site", 13)`,
		Render: func() {
			card("Assistant Response", func() {
				components.Markdown("### One component kit\n\nEvery primitive and Brus composite lives in **`components`** and renders identically on desktop and in WebAssembly:\n\n- `go test -race ./...`\n- `GOOS=js GOARCH=wasm go build`\n\n```go\nimport components \"github.com/QinYangWang/brus/components\"\n```\n\nOpen the [live site](https://qinyangwang.github.io/brus/) to try components.", 13)
			})
		},
	})

	register(Demo{
		Slug: "reasoning-row", Name: "ReasoningRow", Category: "Conversation",
		Summary: "Collapsible model reasoning block showing inline preview when closed and muted Markdown when expanded.",
		Height:  280, Wide: true,
		API: []string{"ReasoningRowProps"},
		Code: `open := ui.NewSignal(true)
components.ReasoningRow(components.ReasoningRowProps{
    Key: "step-1", Title: "Thinking", Content: "Inspect database schema first.",
    Open: open, FontSize: 12.5,
})`,
		Render: func() {
			o1 := ui.NewSignal(true)
			o2 := ui.NewSignal(false)
			components.ReasoningRow(components.ReasoningRowProps{
				Key: "reason-open", Title: "Thought for 4.2s",
				Content: "We should migrate v6 rows transactionally and verify prefix hashes before updating user_version.",
				Open:    o1, FontSize: 12.5,
			})
			components.ReasoningRow(components.ReasoningRowProps{
				Key: "reason-closed", Title: "Thinking through rollback", Streaming: true, StreamingFunc: func() bool { return false },
				Content: "Check foreign key constraints on entry.parent_id before committing.",
				Open:    o2, FontSize: 12.5,
			})
		},
	})

	register(Demo{
		Slug: "trace-row", Name: "TraceRow & Tool Output", Category: "Conversation",
		Summary: "Compact tool invocation rows with verbs, file paths, diff counts, run state and expandable output.",
		Height:  340, Wide: true,
		API: []string{"TraceRowProps"},
		Code: `open := ui.NewSignal(true)
components.TraceRow(components.TraceRowProps{
    Key: "t1", Icon: lucide.Terminal, Verb: "Run", Detail: "go test ./components/...",
    Add: 12, Del: 3, HasAdd: true, Output: "ok ... 1.204s", Open: open,
})`,
		Render: func() {
			t1 := ui.NewSignal(true)
			t2 := ui.NewSignal(false)
			components.TraceRow(components.TraceRowProps{
				Key: "trace-bash", Icon: lucide.Terminal, Verb: "Run", ExpandLabel: "Run tests", CollapseLabel: "Hide output",
				Detail: "go test -race ./components/...", Output: "ok  github.com/QinYangWang/brus/components  1.204s\nok  github.com/QinYangWang/brus/desktop  3.812s",
				Add: 128, Del: 14, HasAdd: true, Open: t1,
			})
			components.TraceRow(components.TraceRowProps{
				Key: "trace-edit", Icon: lucide.Pencil, Verb: "Edit", Detail: "durable/migrate.go",
				Add: 94, Del: 0, HasAdd: true, Open: t2,
			})
			components.TraceNote("Context checkpoint saved before compaction.")
		},
	})

	register(Demo{
		Slug: "conversation-flow", Name: "Conversation View", Category: "Conversation",
		Summary: "Full agent conversation composition: day divider, user bubble, collapsible tool trace, reasoning, Markdown reply and floating PromptInput.",
		Height:  580, Wide: true,
		API: []string{"PromptOptions"},
		Code: `components.Conversation(func(clearance *ui.Signal[float32]) {
    ui.Column().Style(s.Width(s.Fill)).Children(func() {
        components.UserMessage("Ship a single component kit.", 13)
        components.Markdown("Done — one component package now.", 13)
    })
}, func() { components.PromptInput(draft, opts) })`,
		Render: func() {
			draft := ui.NewSignal("")
			sent := ui.NewSignal("Ship a single component kit.")
			openTrace := ui.NewSignal(false)
			openReason := ui.NewSignal(true)
			ui.Column().Style(
				s.Width(s.Fill), s.Height(520), s.MinHeight(0),
				s.Radius(theme.RadiusXL), s.BorderWidth(1), s.BorderColor(theme.Colors.BorderDefault),
				s.Background(s.Palette.Surface), s.Overflow(s.Clip),
			).Children(func() {
				components.Conversation(func(clearance *ui.Signal[float32]) {
					ui.Column().Style(s.Width(s.Fill), s.MaxWidth(760), s.AlignSelf(s.Center), s.Padding(20, 16), s.Gap(14)).Children(func() {
						components.DayDivider("Today")
						ui.Dynamic(func() {
							components.UserMessage(sent.Get(), 13)
						})
						components.CollapsibleTrace(openTrace, "2 steps · inspected 3 files", lucide.Layers, func() {
							components.ReasoningRow(components.ReasoningRowProps{
								Key: "conv-r", Title: "Planning", Content: "Keep generic controls in subpackages and product composites in root components.",
								Open: openReason, FontSize: 12.5,
							})
							components.TraceRow(components.TraceRowProps{
								Key: "conv-t", Icon: lucide.Terminal, Verb: "Ran", Detail: "go test ./components/...", Add: 4, Del: 1, HasAdd: true,
							})
						})
						components.Markdown("All components now live under `components/`, rendered natively on desktop and in WebAssembly on this page.", 13)
						ui.Box().Style(s.Height(clearance.Get() + 8))
					})
				}, func() {
					components.PromptInput(draft, components.PromptOptions{
						Placeholder: "Reply to Brus…",
						Models:      sampleModels, Model: "kimi-k3.2-flash",
						Submit: func(text string) {
							if text == "" {
								text = draft.Peek()
							}
							if text != "" {
								sent.Set(text)
								draft.Set("")
								EmitEvent("conversation.reply")
							}
						},
					})
				})
			})
		},
	})

	register(Demo{
		Slug: "starter-row", Name: "StarterRow", Category: "Conversation",
		Summary: "Clickable suggestion rows shown in an empty conversation to help start common agent workflows.",
		Height:  230, Wide: true,
		API:  []string{},
		Code: `components.StarterRow(lucide.Search, "Audit error handling", "audit", false, onPick)`,
		Render: func() {
			chosen := ui.NewSignal("Pick a starter prompt")
			components.StarterRow(lucide.Search, "Audit durable migrations for edge cases", "starter-1", false, func() {
				chosen.Set("Picked: Audit durable migrations")
				EmitEvent("starter.1")
			})
			components.StarterRow(lucide.Code, "Explain how Slash Commands are parsed", "starter-2", false, func() {
				chosen.Set("Picked: Explain Slash Commands")
				EmitEvent("starter.2")
			})
			display.TextMuted(func() string { return chosen.Get() })
		},
	})

	register(Demo{
		Slug: "subagent-row", Name: "SubagentRow", Category: "Agent",
		Summary: "Individual child agent row with running indicator, status label, elapsed metadata and expandable summary.",
		Height:  340, Wide: true,
		API: []string{"SubagentRowProps"},
		Code: `open := ui.NewSignal(true)
components.SubagentRow(components.SubagentRowProps{
    Title: "Verify migrations", StatusLabel: "Running",
    Meta: "12s · Kimi K3.2 Flash", Open: open, Output: "Checked 12 sessions…",
})`,
		Render: func() {
			o1 := ui.NewSignal(true)
			o2 := ui.NewSignal(false)
			components.SubagentRow(components.SubagentRowProps{
				Title: "Kimi Code — Verify migrations", StatusLabel: "Running", Meta: "12s · k3.2-flash",
				Dot: true, StatusColor: s.Palette.Success, CanOpen: true, Open: o1,
				Output:      "Migrated 2,180 rows and verified 12 session snapshots with zero decode errors.",
				ExpandLabel: "Expand", CollapseLabel: "Collapse",
			})
			components.SubagentRow(components.SubagentRowProps{
				Title: "Kimi Code — Audit API parity", StatusLabel: "Completed", Meta: "38s · k3.2-flash",
				Dot: true, StatusColor: s.Palette.Success, CanOpen: true, Open: o2,
				Output: "All exported functions match pi-ai streaming contracts.",
			})
			components.SubagentRow(components.SubagentRowProps{
				Title: "Kimi Code — Deploy staging", StatusLabel: "Failed", Meta: "exit 1",
				Dot: true, StatusColor: s.Palette.Danger, CanOpen: false,
			})
		},
	})

	register(Demo{
		Slug: "subagent-bars", Name: "Subagent Bars", Category: "Agent",
		Summary: "Running subagent summary bar and the bottom child-agent status strip with elapsed time, model and back action.",
		Height:  250, Wide: true,
		API: []string{"SubagentRunningBarProps", "SubagentStatusBarProps"},
		Code: `components.SubagentStatusBar(components.SubagentStatusBarProps{
    StatusLabel: "Verifying in subagent", Elapsed: "14s",
    Model: "Kimi K3.2 Flash", Running: true, OnBack: back,
})`,
		Render: func() {
			barOpen := ui.NewSignal(false)
			components.SubagentRunningBar(components.SubagentRunningBarProps{
				Label: func() string { return "2 subagents running in parallel" }, Hint: "View active subagents", Open: barOpen,
				Items: func() []components.SubagentRunningBarItem {
					return []components.SubagentRunningBarItem{
						{ChildID: "c1", Title: "Verify migration tests", Meta: "running · 12s"},
						{ChildID: "c2", Title: "Audit UI components", Meta: "running · 9s"},
					}
				},
				OnSelect: func(id string) { EmitEvent("subagent.select:" + id) },
			})
			components.SubagentStatusBar(components.SubagentStatusBarProps{
				StatusLabel: "Subagent verifying tests", Elapsed: "14s", Model: "Kimi K3.2 Flash",
				Running: true, BackLabel: "Back to parent", EscLabel: "ESC", ShowEsc: true,
				OnBack: func() { EmitEvent("subagent.back") },
			})
		},
	})

	register(Demo{
		Slug: "ledger", Name: "Ledger & Context Usage", Category: "Agent",
		Summary: "Context window token budget header, progress rails and metric ledger rows for run inspection.",
		Height:  360, Wide: true,
		API: []string{"ContextUsageHeaderProps", "LedgerRowProps", "LedgerHeaderProps"},
		Code: `components.LedgerRow(components.LedgerRowProps{
    Icon: lucide.FileText, Label: "Context window",
    Value: "42.6k / 128k", ShowBar: true, BarRatio: 0.33,
})`,
		Render: func() {
			open := ui.NewSignal(true)
			components.ContextUsageHeader(components.ContextUsageHeaderProps{
				TotalText: "42.6k", UnitText: "of 128k tokens", CostText: "$0.14",
				StatusText: "Compact at 96k", InputLegend: "Input", OutputLegend: "Output",
				InputRatio: 0.26, ExportLabel: "Export transcript", MoreLabel: "More",
				OnExport: func() { EmitEvent("ledger.export") },
			})
			components.LedgerCard(func() {
				components.LedgerHeader(components.LedgerHeaderProps{Title: "Token breakdown", Hint: "Last run", Open: open})
				components.LedgerRow(components.LedgerRowProps{Icon: lucide.FileText, Label: "Prompt tokens", Value: "28.4k", Hint: "System + tools"})
				components.LedgerRow(components.LedgerRowProps{Icon: lucide.MessageSquare, Label: "Completion tokens", Value: "14.2k", ShowBar: true, BarRatio: 0.55, Divider: true})
				components.LedgerRow(components.LedgerRowProps{Icon: lucide.Sparkles, Label: "Cached input", Value: "64%", Divider: true})
			})
		},
	})

	register(Demo{
		Slug: "squad", Name: "Squad & Sidebar Rows", Category: "Agent",
		Summary: "Squad roster rows with customizable dog avatars, section headers and summary navigation items.",
		Height:  340, Wide: true,
		API: []string{"SquadRowProps"},
		Code: `components.SquadRow(components.SquadRowProps{
    Avatar: cfg, Title: "Reviewer", Subtitle: "k3.2-flash · high effort",
})`,
		Render: func() {
			a1 := dogart.DefaultAvatar()
			a2 := a1
			a2.Hat = "detective"
			a2.Swatch = "amber"
			a3 := a1
			a3.Breed = "corgi"
			components.SidebarSectionHeader("Active Squad", func() {
				action.IconButton(lucide.Plus, "Add agent", action.ButtonProps{Size: action.SizeIconSM})
			})
			components.SquadRow(components.SquadRowProps{Avatar: a1, Title: "Lead Builder", Subtitle: "k3.2-flash · orchestrating", Selected: true, OnClick: func() { EmitEvent("squad.lead") }})
			components.SquadRow(components.SquadRowProps{Avatar: a2, Title: "Reviewer", Subtitle: "k3.2-flash · inspecting diff", OnClick: func() { EmitEvent("squad.reviewer") }})
			components.SquadRow(components.SquadRowProps{Avatar: a3, Title: "Docs Runner", Subtitle: "idle · ready", OnClick: func() { EmitEvent("squad.docs") }})
			secOpen := ui.NewSignal(true)
			components.SummarySectionToggle("Changes", 4, secOpen)
			components.SummaryNavRow(lucide.FileDiff, "3 files modified", "3 files modified", func() { components.CountPill(3) }, nil)
		},
	})

	register(Demo{
		Slug: "file-tree", Name: "FileTree Rows", Category: "Agent",
		Summary: "Git-aware directory and file rows with indent guides, change badges and added/deleted line counters.",
		Height:  270, Wide: true,
		API: []string{"FileTreeDirRowProps", "FileTreeRowProps"},
		Code: `components.FileTreeRow(components.FileTreeRowProps{
    Label: "migrate.go", Status: "M", Added: 94, Deleted: 12,
})`,
		Render: func() {
			selected := ui.NewSignal(0)
			dirCollapsed := ui.NewSignal(false)
			ui.Dynamic(func() {
				components.FileTreeDirRow(components.FileTreeDirRowProps{
					Label: "durable", Indent: 0, Collapsed: dirCollapsed.Get(), OnToggle: func() { dirCollapsed.Set(!dirCollapsed.Peek()) },
				})
			})
			ui.Dynamic(func() {
				components.FileTreeRow(components.FileTreeRowProps{Label: "migrate.go", Status: "M", Added: 94, Deleted: 12, Indent: 1, Selected: selected.Get() == 0, OnClick: func() { selected.Set(0) }})
				components.FileTreeRow(components.FileTreeRowProps{Label: "migrate_test.go", Status: "A", Added: 210, Indent: 1, Selected: selected.Get() == 1, OnClick: func() { selected.Set(1) }})
				components.FileTreeRow(components.FileTreeRowProps{Label: "store.go", Status: "M", Added: 8, Deleted: 3, Indent: 1, Selected: selected.Get() == 2, OnClick: func() { selected.Set(2) }})
			})
		},
	})

	register(Demo{
		Slug: "terminal-pane", Name: "TerminalPane", Category: "Agent",
		Summary: "Terminal surface wrapper with session title, exited banner and unavailable-session fallback state (mocked here without spawning a shell).",
		Height:  290, Wide: true,
		API: []string{"TerminalPaneProps"},
		Code: `sess := components.NewMockTerminalSession("zsh · ~/brus", "~/brus", "", onClose)
components.TerminalPane(components.TerminalPaneProps{Session: sess, ExitedLabel: "Session exited"})`,
		Render: func() {
			sess := components.NewMockTerminalSession("zsh · ~/projects/brus", "~/projects/brus", "Mock terminal preview — PTY processes run in the desktop app.", func() {})
			ui.Column().Style(s.Width(s.Fill), s.Height(200), s.Radius(theme.RadiusLG), s.BorderWidth(1), s.BorderColor(theme.Colors.BorderDefault), s.Overflow(s.Clip)).Children(func() {
				components.TerminalPane(components.TerminalPaneProps{
					Session: sess, ExitedLabel: "Terminal session exited", RestartLabel: "Restart", FallbackTitle: "Terminal",
				})
			})
		},
	})

	register(Demo{
		Slug: "provider-icons", Name: "Provider Icons", Category: "Brand",
		Summary: "Embedded provider brand SVGs for OpenAI, Anthropic, Gemini, Kimi, DeepSeek, xAI, Groq, Qwen and more.",
		Height:  250, API: []string{},
		Code: `components.ProviderBadge("kimi", 32, 18)
components.ProviderBrandIcon("anthropic", 20, s.Palette.Text)`,
		Render: func() {
			keys := []string{"kimi", "moonshot", "openai", "anthropic", "claude", "gemini", "deepseek", "openrouter", "qwen", "zhipu", "groq", "xai", "ollama", "mistral", "minimax", "doubao"}
			ui.Row().Style(s.Wrap(true), s.Gap(14), s.Align(s.Center)).Children(func() {
				for _, k := range keys {
					ui.Column().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
						components.ProviderBadge(k, 34, 20)
						display.TextMuted(k)
					})
				}
			})
		},
	})

	register(Demo{
		Slug: "avatars", Name: "Logo & Bot Avatars", Category: "Brand",
		Summary: "Brus logo mark, dog breed portraits, avatar customizer dialog and customizable accessories.",
		Height:  360, API: []string{"BotAvatarDialogProps"},
		Code: `components.BrusLogoMark(28)
dlgOpen := ui.NewSignal(false)
components.BotAvatarDialog(components.BotAvatarDialogProps{Open: dlgOpen, Current: current, OnChange: save})`,
		Render: func() {
			cfg := dogart.DefaultAvatar()
			rev := ui.NewSignal(0)
			tab := ui.NewSignal(0)
			open := ui.NewSignal(false)
			ui.Row().Style(s.Wrap(true), s.Gap(18), s.Align(s.Center)).Children(func() {
				components.BrusLogoMark(36)
				for _, breed := range []string{"shiba", "corgi", "capybara", "poodle"} {
					bc := cfg
					bc.Breed = breed
					ui.Image(dogart.AvatarBitmap(bc, dogart.IsDark())).Style(s.Width(54), s.Height(54), s.Radius(theme.RadiusLG))
				}
				action.Button("Customize Bot Avatar", action.ButtonProps{Variant: action.Primary, Icon: lucide.Pencil}).OnClick(func() { open.Set(true) })
			})
			components.BotAvatarDialog(components.BotAvatarDialogProps{
				Open: open, Rev: rev,
				Current:     func() dogart.AvatarConfig { return cfg },
				Tab:         func() int { return tab.Get() },
				OnTab:       func(t int) { tab.Set(t) },
				OnChange:    func(c dogart.AvatarConfig) { cfg = c; rev.Set(rev.Peek() + 1); EmitEvent("avatar.change") },
				OnRandomize: func() { cfg.Breed = "shiba"; rev.Set(rev.Peek() + 1) },
				OnDone:      func() { open.Set(false) },
			})
		},
	})
}

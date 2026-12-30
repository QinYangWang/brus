package desktop

import (
	"github.com/QinYangWang/brus/components/display"
	"github.com/QinYangWang/brus/components/layout"
	"github.com/QinYangWang/brus/components/lucide"
	"github.com/QinYangWang/brus/components/overlay"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *app) settingsNav() {
	ui.Dynamic(func() {
		a.rev.Get()
		layout.NavItem(layout.Item{Icon: lucide.Left, Label: a.tr("backToChat")}, func() {
			a.settings("")
		})
	})
	layout.ScrollArea().Children(func() {
		ui.Dynamic(func() {
			a.rev.Get()
			cur := canonicalPage(a.page)
			ui.Column().Style(style.Width(style.Fill), style.Gap(2)).Children(func() {
				for _, item := range []struct {
					group, id string
					icon      *ui.SVG
				}{
					{"groupPersonal", "general", lucide.Sliders},
					{"", "appearance", lucide.Gear},
					{"", "shortcuts", lucide.Keys},
					{"groupConfig", "providers", providerGlobeIcon},
					{"", "plugins", lucide.Puzzle},
					{"", "security", lucide.ShieldCheck},
				} {
					item := item
					if item.group != "" {
						display.Caption(a.tr(item.group))
					}
					layout.NavItem(layout.Item{Icon: item.icon, Label: a.pageLabel(item.id), Selected: cur == item.id}, func() {
						a.page = item.id
						a.bump()
					}).Key(item.id)
				}
			})
		})
	})
}

func (a *app) preferences() {
	a.init()
	a.bindSignals()
	pageSig := ui.NewMemo(func() string {
		a.rev.Get()
		return canonicalPage(a.page) + ":" + a.locale()
	})
	ui.DynamicOn(pageSig.Get, func(string) {
		page := canonicalPage(a.page)
		layout.SettingsPage(a.pageLabel(page), func() {
			switch page {
			case "plugins":
				a.pluginsPage()
			case "security":
				a.securityPage()
			case "providers":
				a.renderProviderSettings()
			case "appearance":
				a.appearancePage()
			case "shortcuts":
				a.shortcutPage()
			default:
				a.generalPage()
			}
		})
	})
}

func (a *app) options() (string, string, []overlay.CommandOption) {
	var rows []overlay.CommandOption
	query := a.query
	if a.querySig != nil {
		query = a.querySig.Peek()
	}
	switch canonicalDialog(a.dialog) {
	case "shell", "private-shell", "templates", "fork", "tree", "compact", "queue":
		return a.actionOptions(a.dialog, query)
	case "model":
		for i, name := range a.info.Models {
			i := i
			if matches(name, query) {
				hint := ""
				if i == a.model {
					hint = a.tr("current")
				}
				rows = append(rows, overlay.CommandOption{Title: name, Hint: hint, Run: func() {
					a.model = i
					a.bump()
				}})
			}
		}
		return a.tr("grpModels"), a.tr("phModels"), rows
	case "search":
		for _, s := range a.sessions {
			s := s
			if matches(s.Title+" "+s.Workspace, query) {
				rows = append(rows, overlay.CommandOption{Title: s.Title, Hint: s.Workspace, Icon: lucide.Search, Run: func() {
					a.page = ""
					a.clearDraft()
					a.openSession(s.ID)
					if a.c != nil && !a.busy {
						a.load(s.ID, "", nil)
					}
				}})
			}
		}
		return a.tr("grpSessions"), a.tr("phSessions"), rows
	case "add-project":
		for _, target := range a.targets {
			target := target
			if matches(a.hostName(target.Name), query) {
				rows = append(rows, overlay.CommandOption{Title: a.hostName(target.Name), Icon: lucide.Device, Run: func() {
					a.switchTarget(target)
					a.show("new-project")
				}})
			}
		}
		return a.tr("grpDevices"), a.tr("phDevices"), rows
	default:
		for _, name := range a.info.Workspaces {
			name := name
			if matches(name, query) {
				rows = append(rows, overlay.CommandOption{Title: name, Icon: lucide.Folder, Run: func() {
					a.choose(name, canonicalDialog(a.dialog) == "choose-project")
				}})
			}
		}
		return a.tr("grpWorkspaces"), a.tr("phWorkspaces"), rows
	}
}

func (a *app) palette() {
	a.init()
	overlay.CommandDialog(a.openSig, a.querySig, overlay.CommandProps{
		TitleFunc: func() string {
			a.rev.Get()
			switch a.dialog {
			case "shell", "private-shell", "templates", "fork", "tree", "queue", "compact":
				for _, x := range a.composerActions() {
					if x.ID == a.dialog {
						return x.Description
					}
				}
			}
			return a.dialogLabel(a.dialog)
		},
		GroupFunc: func() string {
			a.rev.Get()
			g, _, _ := a.options()
			return g
		},
		PlaceholderFunc: func() string {
			a.rev.Get()
			_, p, _ := a.options()
			return p
		},
		EmptyFunc: func() string {
			a.rev.Get()
			q := a.querySig.Get()
			if a.busy {
				return a.tr("loading")
			}
			if a.notice != "" {
				return a.notice
			}
			if q == "" && a.dialog != "shell" && a.dialog != "private-shell" && a.dialog != "templates" && a.dialog != "queue" && a.dialog != "tree" && a.dialog != "fork" && canonicalDialog(a.dialog) != "model" && canonicalDialog(a.dialog) != "search" && canonicalDialog(a.dialog) != "add-project" {
				return a.tr("noWorkspacesHint")
			}
			return a.tr("noMatches")
		},
		ConfirmFunc: func() string {
			a.rev.Get()
			return a.tr("confirmOpen")
		},
		DismissFunc: func() string {
			a.rev.Get()
			return a.tr("dismissClose")
		},
		DisabledFunc: func() bool {
			a.rev.Get()
			return a.busy
		},
		RowsFunc: func() []overlay.CommandOption {
			a.rev.Get()
			a.querySig.Get()
			_, _, rows := a.options()
			for i := range rows {
				run := rows[i].Run
				rows[i].Run = func() {
					a.open = false
					if run != nil {
						run()
					}
					a.syncState()
				}
			}
			return rows
		},
	})
}

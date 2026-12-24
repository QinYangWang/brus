package desktop

import (
	"crypto/rand"
	mrand "math/rand/v2"
	"slices"
	"strings"

	"github.com/QinYangWang/brus/components/overlay"
	dcomp "github.com/QinYangWang/brus/desktop/components"
	"github.com/QinYangWang/brus/desktop/dogart"
	"github.com/egoist/mygo/ui"
)

// SquadMember is a customizable Paw Squad bot persona bound to a project,
// server, model, effort level, and line-art dog avatar.
type SquadMember struct {
	ID        string              `json:"id"`
	Name      string              `json:"name"`
	Workspace string              `json:"workspace,omitempty"`
	Server    string              `json:"server,omitempty"`
	Model     string              `json:"model,omitempty"`
	Effort    string              `json:"effort,omitempty"`
	Avatar    dogart.AvatarConfig `json:"avatar"`
}

type squadState struct {
	squad              []SquadMember
	activeSquadID      string
	squadDialogOpen    bool
	squadPickerOpen    bool
	squadEditID        string
	squadDraft         SquadMember
	avatarForSquad     bool
	avatarSquadID      string
	squadDialogOpenSig *ui.Signal[bool]
	squadPickerOpenSig *ui.Signal[bool]
	squadNameSig       *ui.Signal[string]
}

func (a *app) initSquad() {
	if a.squadDialogOpenSig == nil {
		a.squadDialogOpenSig = ui.NewSignal(a.squadDialogOpen)
	}
	if a.squadPickerOpenSig == nil {
		a.squadPickerOpenSig = ui.NewSignal(a.squadPickerOpen)
	}
	if a.squadNameSig == nil {
		a.squadNameSig = ui.NewSignal(a.squadDraft.Name)
	}
}

func (a *app) syncSquad() {
	a.initSquad()
	setSig(a.squadDialogOpenSig, a.squadDialogOpen)
	setSig(a.squadPickerOpenSig, a.squadPickerOpen)
	setSig(a.squadNameSig, a.squadDraft.Name)
}

func (a *app) bindSquad() {
	a.initSquad()
	ui.Watch(a.squadDialogOpenSig.Get, func(v, _ bool) { a.squadDialogOpen = v })
	ui.Watch(a.squadPickerOpenSig.Get, func(v, _ bool) { a.squadPickerOpen = v })
	ui.Watch(a.squadNameSig.Get, func(v, _ string) { a.squadDraft.Name = v })
}

func randomAvatarConfig() dogart.AvatarConfig {
	return dogart.AvatarConfig{
		Breed:      dogart.Breeds[mrand.IntN(len(dogart.Breeds))].ID,
		Hat:        dogart.Hats[mrand.IntN(len(dogart.Hats))].ID,
		Eyewear:    dogart.Eyewears[mrand.IntN(len(dogart.Eyewears))].ID,
		Headphones: mrand.IntN(3) == 0,
		Trinket:    dogart.Trinkets[mrand.IntN(len(dogart.Trinkets))].ID,
		Swatch:     "neutral",
	}
}

func (a *app) openNewSquadDialog() {
	a.init()
	a.initAvatar()
	ws := ""
	if a.workspace >= 0 && a.workspace < len(a.info.Workspaces) {
		ws = a.info.Workspaces[a.workspace]
	}
	model := ""
	if a.model >= 0 && a.model < len(a.info.Models) {
		model = a.info.Models[a.model]
	}
	server := a.host
	if server == "" {
		server = "Local"
	}
	a.squadEditID = ""
	a.squadDraft = SquadMember{
		Name:      "",
		Workspace: ws,
		Server:    server,
		Model:     model,
		Effort:    preferenceValue(a.effort, preferenceEfforts[:]),
		Avatar:    dogart.DefaultAvatar(),
	}
	a.squadDialogOpen = true
	a.syncState()
}

func (a *app) openEditSquadDialog(m SquadMember) {
	a.init()
	m.Avatar = m.Avatar.Normalize()
	a.squadEditID = m.ID
	a.squadDraft = m
	a.squadDialogOpen = true
	a.syncState()
}

func (a *app) saveSquadDraft() {
	name := strings.TrimSpace(a.squadDraft.Name)
	if a.squadNameSig != nil {
		name = strings.TrimSpace(a.squadNameSig.Peek())
	}
	if name == "" {
		breed := dogart.FindBreed(a.squadDraft.Avatar.Breed)
		name = a.tr("avatarBreed_" + breed.ID)
		if name == "avatarBreed_"+breed.ID {
			name = breed.Label
		}
	}
	draft := a.squadDraft
	draft.Name = name
	draft.Avatar = draft.Avatar.Normalize()
	if draft.Effort == "default" {
		draft.Effort = ""
	}
	if a.squadEditID == "" {
		draft.ID = rand.Text()
		a.squad = append(a.squad, draft)
		a.activeSquadID = draft.ID
	} else {
		draft.ID = a.squadEditID
		for i := range a.squad {
			if a.squad[i].ID == a.squadEditID {
				a.squad[i] = draft
				break
			}
		}
	}
	a.squadDialogOpen = false
	a.squadEditID = ""
	a.savePreferences()
	a.syncState()
}

func (a *app) deleteSquadMember(id string) {
	a.squad = slices.DeleteFunc(a.squad, func(m SquadMember) bool { return m.ID == id })
	if a.activeSquadID == id {
		a.activeSquadID = ""
	}
	a.savePreferences()
	a.syncState()
}

func (a *app) activateSquadMember(m SquadMember) {
	a.activeSquadID = m.ID
	if m.Server != "" && m.Server != a.host {
		for _, t := range a.targets {
			if t.Name == m.Server {
				a.switchTarget(t)
				break
			}
		}
	}
	if m.Workspace != "" {
		if i := slices.Index(a.info.Workspaces, m.Workspace); i >= 0 {
			a.workspace = i
		}
	}
	if m.Model != "" {
		if i := slices.Index(a.info.Models, m.Model); i >= 0 {
			a.model = i
		}
	}
	a.effort = effortIndexFromName(m.Effort)
	setSig(a.effortSig, a.effort)
	a.newChat()
}

func (a *app) squadMemberSubtitle(m SquadMember) string {
	var parts []string
	if m.Workspace != "" {
		parts = append(parts, m.Workspace)
	}
	if m.Model != "" {
		parts = append(parts, m.Model)
	}
	if len(parts) == 0 {
		return a.tr("newSquadMemberSub")
	}
	return strings.Join(parts, " · ")
}

func (a *app) openSquadAvatarStudio(target *SquadMember) {
	a.init()
	a.avatarForSquad = true
	if target != nil {
		a.avatarSquadID = target.ID
	} else {
		a.avatarSquadID = ""
	}
	a.avatarOpen = true
	setSig(a.avatarOpenSig, true)
	a.bump()
}

func (a *app) currentEditingAvatar() dogart.AvatarConfig {
	if a.avatarForSquad {
		if a.avatarSquadID != "" {
			for _, m := range a.squad {
				if m.ID == a.avatarSquadID {
					return m.Avatar.Normalize()
				}
			}
		}
		return a.squadDraft.Avatar.Normalize()
	}
	return a.avatar.Normalize()
}

func (a *app) setEditingAvatar(cfg dogart.AvatarConfig) {
	cfg = cfg.Normalize()
	if a.avatarForSquad {
		if a.avatarSquadID != "" {
			for i := range a.squad {
				if a.squad[i].ID == a.avatarSquadID {
					a.squad[i].Avatar = cfg
					break
				}
			}
			a.savePreferences()
		} else {
			a.squadDraft.Avatar = cfg
		}
		a.bump()
		return
	}
	a.setBotAvatar(cfg)
}

func (a *app) buildSquadMenu(m *ui.Menu, member SquadMember) {
	overlay.StyleMenu(m)
	m.Item(a.tr("edit")).OnClick(func() { a.openEditSquadDialog(member) })
	m.Item(a.tr("customizeAvatar")).OnClick(func() {
		cp := member
		a.openSquadAvatarStudio(&cp)
	})
	m.Separator()
	m.Item(a.tr("delete")).Danger().OnClick(func() { a.deleteSquadMember(member.ID) })
}

func (a *app) squadDialog() {
	a.init()
	effortLabels := func() []string {
		return []string{a.tr("effortDefault"), a.tr("effortLow"), a.tr("effortMedium"), a.tr("effortHigh")}
	}
	title := a.tr("newSquadMember")
	submit := a.tr("createSquadMember")
	if a.squadEditID != "" {
		title = a.tr("editSquadMember")
		submit = a.tr("save")
	}
	dcomp.SquadDialog(dcomp.SquadDialogProps{
		Open:            a.squadDialogOpenSig,
		Rev:             a.rev,
		PickerOpen:      a.squadPickerOpenSig,
		Text:            a.avatarText(),
		Title:           title,
		NameSig:         a.squadNameSig,
		NamePlaceholder: a.tr("squadNamePh"),
		SubmitLabel:     submit,
		CancelLabel:     a.tr("cancel"),
		AvatarLabel:     a.tr("customizeAvatar"),
		ProjectLabel:    a.tr("projects"),
		ServerLabel:     a.tr("server"),
		ModelLabel:      a.tr("model"),
		EffortLabel:     a.tr("effortLabel"),
		NoneLabel:       a.tr("none"),
		Avatar:          func() dogart.AvatarConfig { return a.squadDraft.Avatar.Normalize() },
		OnAvatarChange: func(cfg dogart.AvatarConfig) {
			a.squadDraft.Avatar = cfg.Normalize()
			a.bump()
		},
		OnRandomizeAvatar: func() {
			a.squadDraft.Avatar = randomAvatarConfig()
			a.bump()
		},
		ProjectValue: func() string {
			if a.squadDraft.Workspace != "" {
				return a.squadDraft.Workspace
			}
			if len(a.info.Workspaces) > 0 {
				return a.info.Workspaces[0]
			}
			return ""
		},
		ProjectOptions: func() []string { return a.projects() },
		OnProject: func(i int) {
			ps := a.projects()
			if i >= 0 && i < len(ps) {
				a.squadDraft.Workspace = ps[i]
				a.bump()
			}
		},
		ServerValue: func() string {
			if a.squadDraft.Server != "" {
				return a.hostName(a.squadDraft.Server)
			}
			ts := a.targetList()
			if len(ts) > 0 {
				return a.hostName(ts[0].Name)
			}
			return a.hostName("Local")
		},
		ServerOptions: func() []string {
			ts := a.targetList()
			out := make([]string, len(ts))
			for i, t := range ts {
				out[i] = a.hostName(t.Name)
			}
			return out
		},
		OnServer: func(i int) {
			ts := a.targetList()
			if i >= 0 && i < len(ts) {
				a.squadDraft.Server = ts[i].Name
				a.bump()
			}
		},
		ModelRaw: func() string {
			if a.squadDraft.Model != "" {
				return a.squadDraft.Model
			}
			if len(a.info.Models) > 0 {
				return a.info.Models[0]
			}
			return ""
		},
		ModelValue: func() string {
			if a.squadDraft.Model != "" {
				return shortModelName(a.squadDraft.Model)
			}
			if len(a.info.Models) > 0 {
				return shortModelName(a.info.Models[0])
			}
			return ""
		},
		ModelOptions: func() []string {
			out := make([]string, len(a.info.Models))
			for i, m := range a.info.Models {
				out[i] = shortModelName(m)
			}
			return out
		},
		OnModel: func(i int) {
			if i >= 0 && i < len(a.info.Models) {
				a.squadDraft.Model = a.info.Models[i]
				a.bump()
			}
		},
		EffortValue: func() string {
			labels := effortLabels()
			return labels[effortIndexFromName(a.squadDraft.Effort)]
		},
		EffortOptions: effortLabels,
		OnEffort: func(i int) {
			if i >= 0 && i < len(preferenceEfforts) {
				a.squadDraft.Effort = preferenceEfforts[i]
				a.bump()
			}
		},
		OnCancel: func() {
			a.squadPickerOpen = false
			a.squadDialogOpen = false
			a.squadEditID = ""
			a.syncState()
		},
		OnSubmit: a.saveSquadDraft,
		CanSubmit: func() bool {
			return true
		},
	})
}

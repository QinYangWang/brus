package desktop

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/QinYangWang/brus/client"
	"github.com/QinYangWang/brus/components"
	"github.com/QinYangWang/brus/components/lucide"
	"github.com/QinYangWang/brus/durable"
	"github.com/egoist/mygo/ui"
)

func shortModelName(model string) string {
	if i := strings.LastIndex(model, "/"); i >= 0 {
		return model[i+1:]
	}
	return model
}

func effortIndexFromName(e string) int {
	switch e {
	case "low":
		return 1
	case "medium":
		return 2
	case "high":
		return 3
	default:
		return 0
	}
}

const (
	modeTrust = iota
	modeAsk
	modeRead
	modeWrite
)

var sessionModes = [...]string{"trust", "ask", "read", "write"}

func modeIndexFromName(m string) int {
	switch m {
	case "trust":
		return modeTrust
	case "read":
		return modeRead
	case "write":
		return modeWrite
	default:
		return modeAsk
	}
}

func (a *app) submissionProfile() durable.SubmissionProfile {
	model := a.info.Models[a.model]
	effort := components.EffortLevels[a.effort]
	if slices.Contains(a.info.ModelsWithoutEffort, model) {
		effort = ""
	}
	mode := sessionModes[modeTrust]
	if a.mode >= 0 && a.mode < len(sessionModes) {
		mode = sessionModes[a.mode]
	}
	return durable.SubmissionProfile{Model: model, Effort: effort, Mode: mode}
}

func (a *app) isActiveSession() bool {
	s := a.snap.Session
	return s.Status == "children" || s.Status == "running" || a.snap.Approval != ""
}

func (a *app) prompt() {
	a.init()
	a.watchWorkspaceGit(false)
	opts := a.promptOptions()
	components.PromptInput(a.inputSig, opts)
	ui.Shortcut(ui.Cmd, ui.KeyEnter, func() {
		opts.Submit(a.inputSig.Peek())
	})
}

func (a *app) promptOptions() components.PromptOptions {
	ready := func() bool {
		a.rev.Get()
		return len(a.info.Models) > 0 && len(a.info.Workspaces) > 0
	}
	send := func(text string, followUp bool) {
		trimmedLeft := strings.TrimLeftFunc(text, unicode.IsSpace)
		if strings.HasPrefix(trimmedLeft, "!") {
			include := false
			command := ""
			if strings.HasPrefix(trimmedLeft, "!!") {
				command = strings.TrimSpace(trimmedLeft[2:])
			} else {
				include = true
				command = strings.TrimSpace(trimmedLeft[1:])
			}
			if command == "" {
				a.notice = a.localText("Type a shell command after ! or !!.", "请在 ! 或 !! 后输入终端命令。")
				a.bump()
				return
			}
			if a.runShellCommand(command, include) {
				a.clearDraft()
			}
			return
		}
		if a.busy || a.picking || !ui.Untrack(ready) || (strings.TrimSpace(text) == "" && len(a.files) == 0 && len(a.images) == 0) {
			return
		}
		skill, body := extractSkill(text)
		prompt, err := promptText(body, a.files)
		if skill != "" {
			prompt = "@skill:" + skill + " " + prompt
		}
		if err != nil {
			a.notice = err.Error()
			a.bump()
			return
		}
		if strings.TrimSpace(prompt) == "" && len(a.images) > 0 {
			prompt = a.tr("imageOnlyPrompt")
		}
		a.loadRequest(a.snap.Session.ID, prompt, nil, a.isActiveSession() && !followUp)
	}

	submit := func(text string) { send(text, false) }
	followUp := func() { send(a.inputSig.Peek(), true) }
	focus := a.promptFocus
	a.promptFocus = false
	opts := components.PromptOptions{
		ActionsFunc: func() []components.ComposerAction {
			a.rev.Get()
			return a.composerSlashActions()
		},
		ActionLabels: components.PromptPickerLabels{
			Trigger:           a.localText("Slash commands", "斜杠命令"),
			SearchLabel:       a.localText("Search slash commands", "搜索斜杠命令"),
			SearchPlaceholder: a.localText("Search slash commands…", "搜索斜杠命令…"),
			Empty:             a.tr("noMatches"),
		},
		OnAction: func(id string) {
			if a.applySlashComposerAction(id) {
				return
			}
			if id == "followup" {
				followUp()
				return
			}
			a.invokeAction(id)
		},
		OnInlineInsert: func(id string) (string, bool) {
			current := a.input
			if a.inputSig != nil {
				current = a.inputSig.Peek()
			}
			return a.slashComposerInsertText(id, current)
		},
		OnFollowUp: followUp,
		OnTakeBack: func() { a.queueAction("take", "", false) },
		Label:      a.tr("msgLabel"), Placeholder: a.tr("msgPlaceholder"),
		SendLabel: a.tr("send"), StopLabel: a.tr("stop"), AttachLabel: a.tr("attach"),
		RemovePrefix: a.tr("removePrefix"),
		PickerText: &components.ModelPickerText{
			OtherGroup:            a.tr("pickerOtherGroup"),
			DefaultEffort:         a.tr("effortDefault"),
			ModelFallback:         a.tr("pickerModelFallback"),
			TriggerLabel:          a.tr("pickerTriggerLabel"),
			SearchPlaceholder:     a.tr("pickerSearchPh"),
			SearchLabel:           a.tr("pickerSearchLabel"),
			ListLabel:             a.tr("pickerListLabel"),
			EmptyText:             a.tr("pickerEmpty"),
			EffortTitle:           a.tr("pickerEffortTitle"),
			RecentGroup:           a.tr("pickerRecent"),
			SwitchProviderLabel:   a.tr("pickerSwitchProvider"),
			EffortMenuDescription: a.tr("pickerEffortHint"),
		},
		RecentModelsFunc: func() []string {
			a.rev.Get()
			return slices.Clone(a.recentModels)
		},
		Context: a.contextMeterProps(),
		BusyFunc: func() bool {
			a.rev.Get()
			return a.busy || a.picking
		},
		DisabledFunc: func() bool { return !ready() },
		Attach:       a.attach,
		OnImagePaste: func(pngData []byte) bool {
			if a.busy || a.picking {
				return false
			}
			if err := a.addPastedImage(pngData); err != nil {
				a.notice = err.Error()
			} else {
				a.notice = ""
			}
			a.bump()
			return true
		},
		Focus:  focus,
		Submit: submit,
		Remove: func(i int) {
			if i >= 0 && i < len(a.files) {
				a.files = append(a.files[:i], a.files[i+1:]...)
				a.bump()
			} else if j := i - len(a.files); j >= 0 && j < len(a.images) {
				a.images = append(a.images[:j], a.images[j+1:]...)
				a.bump()
			}
		},
		FilesFunc: func() []string {
			a.rev.Get()
			names := make([]string, 0, len(a.files)+len(a.images))
			for _, f := range a.files {
				names = append(names, f.name)
			}
			for _, im := range a.images {
				names = append(names, im.name)
			}
			return names
		},
		ModelsFunc: func() []components.PromptModel {
			a.rev.Get()
			out := make([]components.PromptModel, len(a.info.Models))
			for i, m := range a.info.Models {
				out[i] = components.PromptModel{Value: m, Label: shortModelName(m), Provider: a.info.ModelProviders[m], NoEffort: slices.Contains(a.info.ModelsWithoutEffort, m)}
			}
			return out
		},
		ModelFunc: func() string {
			a.rev.Get()
			if len(a.info.Models) == 0 {
				return ""
			}
			idx := a.model
			if idx < 0 || idx >= len(a.info.Models) {
				idx = 0
			}
			return a.info.Models[idx]
		},
		OnModel: func(v string) {
			if mi := slices.Index(a.info.Models, v); mi >= 0 {
				a.model = mi
				a.rememberRecentModel(v)
				a.bump()
			}
		},
		EffortFunc: func() string {
			a.rev.Get()
			idx := a.effort
			if idx < 0 || idx >= len(components.EffortLevels) {
				idx = 0
			}
			return components.EffortLevels[idx]
		},
		OnEffort: func(e string) {
			a.effort = effortIndexFromName(e)
			setSig(a.effortSig, a.effort)
			a.bump()
		},
		LockProfileFunc: func() bool {
			a.rev.Get()
			return a.snap.Session.ID != "" && a.isActiveSession()
		},
		HasStopFunc: func() bool {
			a.rev.Get()
			st := a.snap.Session.Status
			return st == "running" || st == "children"
		},
		Stop:        a.stopAndRecall,
		State:       &a.promptState,
		FocusSignal: a.composerFocusSig,
		RichText: components.PromptRichText{
			Toggle:  a.tr("richToggle"),
			Toolbar: a.tr("richToolbar"),
			Bold:    a.tr("fmtBold"),
			Italic:  a.tr("fmtItalic"),
			Code:    a.tr("fmtCode"),
			Link:    a.tr("fmtLink"),
			List:    a.tr("fmtList"),
		},
		Mention: components.PromptPickerLabels{
			Trigger:           a.tr("fileRefTrigger"),
			SearchPlaceholder: a.tr("fileRefSearchPh"),
			SearchLabel:       a.tr("fileRefSearchLbl"),
			Empty:             a.tr("fileRefEmpty"),
		},
		FileItemsFunc: func() []string {
			a.rev.Get()
			return a.workspaceFileCandidates()
		},
		OnFileOpen: func() {
			a.workspaceFileCandidates()
		},
		OnFileRef: func(rel string) {
			roots := a.workspaceRoots()
			if len(roots) == 0 {
				return
			}
			root := filepath.Clean(roots[0])
			full := filepath.Join(root, filepath.FromSlash(rel))
			checkRel, err := filepath.Rel(root, full)
			if err != nil || checkRel == ".." || strings.HasPrefix(checkRel, ".."+string(filepath.Separator)) {
				return
			}
			used := 0
			for _, f := range a.files {
				if f.name == rel {
					a.notice = ""
					a.bump()
					return
				}
				used += len(f.body) + len(f.name) + 1
			}
			budget := maxPromptBytes - used
			if budget <= 0 {
				a.notice = a.tr("attTooLarge")
				a.bump()
				return
			}
			files, err := readAttachmentsBudget([]string{full}, budget)
			if err != nil {
				a.notice = err.Error()
				a.bump()
				return
			}
			for _, f := range files {
				f.name = rel
				a.files = append(a.files, f)
			}
			a.notice = ""
			a.bump()
		},
	}

	wsLabel := func() string {
		a.rev.Get()
		if len(a.info.Workspaces) > 0 {
			idx := a.workspace
			if idx < 0 || idx >= len(a.info.Workspaces) {
				idx = 0
			}
			if name := a.info.Workspaces[idx]; name != "" {
				return name
			}
		}
		if a.sessionProject != "" {
			return a.sessionProject
		}
		return a.tr("chooseProject")
	}
	hostLabel := func() string {
		a.rev.Get()
		if name := a.hostName(a.host); name != "" {
			return name
		}
		return a.tr("hostLocal")
	}
	menuDisabled := func() bool {
		a.rev.Get()
		return a.busy || a.picking
	}

	opts.FooterVisible = func() bool {
		a.rev.Get()
		return a.snap.Session.ID == ""
	}
	opts.Footer = func() {
		components.MenuPicker(components.MenuPickerProps{
			LabelFunc: hostLabel,
			Icon:      lucide.Device,
			ItemIcon:  lucide.Device,
			Tooltip:   a.tr("switchDeviceSection"),
			Disabled:  menuDisabled,
			State:     &a.machineMenu,
			OnOpen: func() {
				a.projectMenu.Close()
				st := &a.promptState
				if st.Open != nil {
					st.Open.Set(false)
				}
			},
			ItemsFunc: func() []components.MenuPickerItem {
				a.rev.Get()
				ts := a.targetList()
				out := make([]components.MenuPickerItem, 0, len(ts))
				cur := a.host
				if cur == "" && len(ts) > 0 {
					cur = ts[0].Name
				}
				for _, t := range ts {
					name := a.hostName(t.Name)
					if name == "" {
						name = t.Name
					}
					out = append(out, components.MenuPickerItem{Value: t.Name, Label: name, Checked: t.Name == cur})
				}
				return out
			},
			OnPick: func(value string) {
				for _, t := range a.targetList() {
					if t.Name == value {
						a.switchTarget(t)
						return
					}
				}
			},
			Text: components.MenuPickerText{
				SearchPlaceholder: a.tr("phDevices"),
				SearchLabel:       a.tr("phDevices"),
				Empty:             a.tr("noMatches"),
			},
			Width:           264,
			TriggerMaxWidth: 200,
		})

		components.MenuPicker(components.MenuPickerProps{
			LabelFunc: wsLabel,
			Icon:      lucide.Folder,
			ItemIcon:  lucide.Folder,
			Tooltip:   a.tr("chooseProjectTip") + wsLabel(),
			Disabled:  menuDisabled,
			State:     &a.projectMenu,
			OnOpen: func() {
				a.machineMenu.Close()
				st := &a.promptState
				if st.Open != nil {
					st.Open.Set(false)
				}
			},
			ItemsFunc: func() []components.MenuPickerItem {
				a.rev.Get()
				cur := wsLabel()
				out := make([]components.MenuPickerItem, 0, len(a.info.Workspaces))
				for _, ws := range a.info.Workspaces {
					out = append(out, components.MenuPickerItem{Value: ws, Label: ws, Checked: ws == cur})
				}
				return out
			},
			OnPick: func(value string) {
				a.choose(value, true)
				a.navigate(navLocation{fresh: true, workspace: value}, false)
			},
			ActionsFunc: func() []components.MenuPickerAction {
				return []components.MenuPickerAction{
					{
						Label: a.tr("createProject"),
						Icon:  lucide.FolderPlus,
						Run: func() {
							a.openCreateProjectDialog()
						},
					},
					{
						Label: a.tr("chooseLocalFolder"),
						Icon:  lucide.Folder,
						Run: func() {
							a.pickLocalProjectFolder()
						},
					},
				}
			},
			Text: components.MenuPickerText{
				SearchPlaceholder: a.tr("phWorkspaces"),
				SearchLabel:       a.tr("phWorkspaces"),
				Empty:             a.tr("noProjectFound"),
			},
			Width:           280,
			TriggerMaxWidth: 200,
		})
	}

	opts.BranchFunc = func() string {
		a.rev.Get()
		if a.sideGit != nil {
			return a.sideGit.Branch
		}
		return ""
	}
	opts.ProjectFunc = func() string { return wsLabel() }
	opts.AttachmentsFunc = func() []components.PromptAttachment {
		a.rev.Get()
		out := make([]components.PromptAttachment, 0, len(a.files)+len(a.images))
		for _, f := range a.files {
			out = append(out, components.PromptAttachment{Name: f.name})
		}
		for _, im := range a.images {
			out = append(out, components.PromptAttachment{Name: im.name, Kind: components.AttachmentImage, Data: im.data})
		}
		return out
	}

	return opts
}

func (a *app) workspaceRoots() []string {
	if a.rev != nil {
		a.rev.Get()
	}
	wsID := a.currentWorkspaceName()
	if rootsSrc, ok := a.c.(interface{ WorkspaceRoots() map[string]string }); ok && wsID != "" {
		if root := strings.TrimSpace(rootsSrc.WorkspaceRoots()[wsID]); root != "" {
			return []string{root}
		}
	}
	if wsID != "" {
		if st, err := os.Stat(wsID); err == nil && st.IsDir() {
			return []string{wsID}
		}
	}
	if len(a.info.Workspaces) > 0 || wsID != "" {
		_, isRemote := a.c.(client.Remote)
		_, isRemotePtr := a.c.(*client.Remote)
		if !isRemote && !isRemotePtr {
			if dir := a.terminalDir(); dir != "" {
				return []string{dir}
			}
		}
	}
	return nil
}

func (a *app) workspaceFileCandidates() []string {
	roots := a.workspaceRoots()
	if len(roots) == 0 {
		return nil
	}
	root := roots[0]
	if a.fileRefCache != nil && a.fileRefRoot == root && time.Since(a.fileRefAt) < 5*time.Second {
		return a.fileRefCache
	}
	skipDirs := map[string]bool{
		".git": true, ".hg": true, ".svn": true, "node_modules": true,
		".build": true, "vendor": true, "dist": true, ".cache": true,
	}
	var out []string
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || len(out) >= 2000 {
			if len(out) >= 2000 {
				return filepath.SkipAll
			}
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			if path != root && (strings.HasPrefix(name, ".") || skipDirs[name]) {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return nil
		}
		out = append(out, filepath.ToSlash(rel))
		return nil
	})
	a.fileRefCache = out
	a.fileRefRoot = root
	a.fileRefAt = time.Now()
	return out
}

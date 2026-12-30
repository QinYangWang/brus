package desktop

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/QinYangWang/brus/agent"

	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/display"
	"github.com/QinYangWang/brus/components/lucide"
	dcomp "github.com/QinYangWang/brus/desktop/components"
	"github.com/QinYangWang/brus/durable"
	"github.com/egoist/mygo/style"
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
	effort := dcomp.EffortLevels[a.effort]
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

// prompt renders the exact same composer for new and existing sessions. It
// stays mounted outside coarse ui.Dynamic blocks so typing never loses focus.
func (a *app) prompt() {
	a.init()
	opts := a.promptOptions()
	dcomp.PromptInput(a.inputSig, opts)
	ui.Shortcut(ui.Cmd, ui.KeyEnter, func() {
		opts.Submit(a.inputSig.Peek())
	})
}

func (a *app) promptOptions() dcomp.PromptOptions {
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
	opts := dcomp.PromptOptions{
		ActionsFunc: func() []dcomp.ComposerAction {
			a.rev.Get()
			return a.composerSlashActions()
		},
		ActionLabels: dcomp.PromptPickerLabels{
			Trigger:           a.localText("Actions", "快捷操作"),
			SearchLabel:       a.localText("Search actions", "搜索操作"),
			SearchPlaceholder: a.localText("Search actions…", "搜索操作…"),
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
		PickerText: &dcomp.ModelPickerText{
			OtherGroup:        a.tr("pickerOtherGroup"),
			DefaultEffort:     a.tr("effortDefault"),
			ModelFallback:     a.tr("pickerModelFallback"),
			TriggerLabel:      a.tr("pickerTriggerLabel"),
			SearchPlaceholder: a.tr("pickerSearchPh"),
			SearchLabel:       a.tr("pickerSearchLabel"),
			ListLabel:         a.tr("pickerListLabel"),
			EmptyText:         a.tr("pickerEmpty"),
			EffortTitle:       a.tr("pickerEffortTitle"),
			EffortSliderLabel: a.tr("pickerEffortSlider"),
		},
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
		ModelsFunc: func() []dcomp.PromptModel {
			a.rev.Get()
			out := make([]dcomp.PromptModel, len(a.info.Models))
			for i, m := range a.info.Models {
				out[i] = dcomp.PromptModel{Value: m, Label: shortModelName(m), Provider: a.info.ModelProviders[m], NoEffort: slices.Contains(a.info.ModelsWithoutEffort, m)}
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
				a.bump()
			}
		},
		EffortFunc: func() string {
			a.rev.Get()
			idx := a.effort
			if idx < 0 || idx >= len(dcomp.EffortLevels) {
				idx = 0
			}
			return dcomp.EffortLevels[idx]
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
		RichText: dcomp.PromptRichText{
			Toggle:  a.tr("richToggle"),
			Toolbar: a.tr("richToolbar"),
			Bold:    a.tr("fmtBold"),
			Italic:  a.tr("fmtItalic"),
			Code:    a.tr("fmtCode"),
			Link:    a.tr("fmtLink"),
			List:    a.tr("fmtList"),
		},
		Mention: dcomp.PromptPickerLabels{
			Trigger:           a.tr("mentionTrigger"),
			SearchPlaceholder: a.tr("mentionSearchPh"),
			SearchLabel:       a.tr("mentionSearchLbl"),
			Empty:             a.tr("mentionEmpty"),
		},
		FileRef: dcomp.PromptPickerLabels{
			Trigger:           a.tr("fileRefTrigger"),
			SearchPlaceholder: a.tr("fileRefSearchPh"),
			SearchLabel:       a.tr("fileRefSearchLbl"),
			Empty:             a.tr("fileRefEmpty"),
		},
		OnMentionOpen: func() {
			a.loadRuntimeSettings(false)
			a.workspaceFileCandidates()
		},
		MentionItemsFunc: func() []dcomp.PromptMention {
			a.rev.Get()
			var out []dcomp.PromptMention
			seen := map[string]bool{}
			add := func(name, desc, kind string) {
				if name == "" || seen[kind+":"+name] {
					return
				}
				seen[kind+":"+name] = true
				it := dcomp.PromptMention{Name: name, Description: desc, Kind: kind}
				if kind == "skill" {
					it.Insert = "@skill:" + name + " "
				}
				out = append(out, it)
			}
			for _, sk := range a.rt.view.Skills {
				if sk.Workspace != "" && sk.Workspace != a.currentWorkspaceName() {
					continue
				}
				add(sk.Name, sk.Description, "skill")
			}
			for _, mcp := range a.rt.view.MCPTools {
				add(mcp.Name, mcp.Description, "plugin")
			}
			for _, rel := range a.workspaceFileCandidates() {
				if rel == "" || seen["file:"+rel] {
					continue
				}
				seen["file:"+rel] = true
				out = append(out, dcomp.PromptMention{Name: rel, Kind: "file"})
			}
			// Fallback to local discovery so offline/local sessions have skills
			// immediately before (or without) an async Settings round-trip.
			if len(a.rt.view.Skills) == 0 {
				for _, root := range a.workspaceRoots() {
					for _, sk := range agent.DiscoverSkills(
						filepath.Join(root, ".brus", "skills"),
						filepath.Join(root, ".agents", "skills"),
					) {
						add(sk.Name, sk.Description, "skill")
					}
				}
			}
			return out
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

	opts.HeaderVisible = func() bool {
		a.rev.Get()
		return a.snap.Session.ID == ""
	}
	opts.Header = func() {
		ui.Dynamic(func() {
			a.rev.Get()
			hostLabel := a.hostName(a.host)
			if hostLabel == "" {
				hostLabel = a.tr("hostLocal")
			}
			if len(a.targets) > 1 {
				action.Button(hostLabel, action.ButtonProps{Variant: action.Transparent, Size: action.SizeSM, Icon: lucide.Device}).Style(style.Height(24), style.Padding(0, 6), style.FontSize(12.5), style.TextColor(style.Palette.Text)).Disabled(a.busy || a.picking).OnClick(func() { a.show("add-project") })
			} else {
				ui.Row().Style(style.Height(24), style.Align(style.Center), style.Gap(5), style.Padding(0, 4)).Children(func() {
					display.IconMuted(lucide.Device, 14)
					display.Text(hostLabel).Style(style.FontSize(12.5), style.TextColor(style.Palette.Text))
				})
			}

			wsName := ""
			if len(a.info.Workspaces) > 0 {
				idx := a.workspace
				if idx < 0 || idx >= len(a.info.Workspaces) {
					idx = 0
				}
				wsName = a.info.Workspaces[idx]
			}
			projLabel := wsName
			if projLabel == "" {
				projLabel = a.tr("chooseProject")
			}
			action.Button(projLabel, action.ButtonProps{Variant: action.Transparent, Size: action.SizeSM, Icon: lucide.Folder}).Style(style.Height(24), style.Padding(0, 6), style.MaxWidth(180), style.Shrink(1), style.MinWidth(44), style.FontSize(12.5), style.TextColor(style.Palette.TextMuted)).Tooltip(a.tr("chooseProjectTip") + wsName).Disabled(a.busy || a.picking).OnClick(func() { a.show("choose-project") })

		})
	}

	return opts
}

func (a *app) workspaceRoots() []string {
	a.rev.Get()
	if len(a.info.Workspaces) == 0 {
		return nil
	}
	idx := a.workspace
	if idx < 0 || idx >= len(a.info.Workspaces) {
		idx = 0
	}
	wsID := a.info.Workspaces[idx]
	if rootsSrc, ok := a.c.(interface{ WorkspaceRoots() map[string]string }); ok {
		if root := strings.TrimSpace(rootsSrc.WorkspaceRoots()[wsID]); root != "" {
			return []string{root}
		}
	}
	if st, err := os.Stat(wsID); err == nil && st.IsDir() {
		return []string{wsID}
	}
	return []string{a.terminalDir()}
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

package desktop

import (
	"strings"

	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/lucide"
	"github.com/QinYangWang/brus/components/overlay"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *app) showThinkingBlocks() bool { return !a.HideThinking }

func (a *app) toggleThinking() {
	a.HideThinking = !a.HideThinking
	a.savePreferences()
	a.bump()
}

func (a *app) setToolsExpanded(expanded bool) {
	a.init()
	cs := ensureTraceMaps(a)
	if expanded {
		cs.toolExpandMode = 1
	} else {
		cs.toolExpandMode = 2
	}
	for key, sig := range cs.expanded {
		if strings.HasSuffix(key, ":drawer") || strings.HasSuffix(key, ":subout") || strings.Contains(key, ":entry:") {
			sig.Set(expanded)
			cs.traceUserToggled[key] = true
			cs.traceAutoState[key] = expanded
		}
	}
	if expanded {
		for _, turn := range a.currentTurns() {
			openKey := "trace:" + turn.RunID
			stateBool(a, openKey, true).Set(true)
			cs.traceUserToggled[openKey] = true
			cs.traceAutoState[openKey] = true
		}
	}
	a.bump()
}

func (a *app) conversationToolbarControls() {
	a.init()
	action.IconButton(lucide.Search, a.tr("findInConversation"), action.ButtonProps{Variant: action.Transparent, Size: action.SizeMD, Tooltip: a.tr("findInConversation") + " " + a.shortcutHint("find")}).Style(style.Width(28), style.Height(28), style.Padding(0)).OnClick(a.openFindBar)
	thinkingLabel := a.tr("hideThinking")
	if a.HideThinking {
		thinkingLabel = a.tr("showThinking")
	}
	action.IconButton(lucide.Sparkles, thinkingLabel, action.ButtonProps{Variant: action.Transparent, Size: action.SizeMD, Tooltip: thinkingLabel}).Style(style.Width(28), style.Height(28), style.Padding(0)).OnClick(a.toggleThinking)
	action.IconButton(lucide.MoreHorizontal, a.tr("conversationViewOptions"), action.ButtonProps{Variant: action.Transparent, Size: action.SizeMD, Tooltip: a.tr("conversationViewOptions")}).Style(style.Width(28), style.Height(28), style.Padding(0)).Menu(func(m *ui.Menu) {
		overlay.StyleMenu(m)
		m.Item(a.tr("findInConversation")).OnClick(a.openFindBar)
		m.Item(thinkingLabel).OnClick(a.toggleThinking)
		m.Item(a.tr("expandAllTools")).OnClick(func() { a.setToolsExpanded(true) })
		m.Item(a.tr("collapseAllTools")).OnClick(func() { a.setToolsExpanded(false) })
	})
}

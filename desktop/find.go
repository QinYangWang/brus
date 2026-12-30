package desktop

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/QinYangWang/brus/components/theme"
	dcomp "github.com/QinYangWang/brus/desktop/components"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type conversationMatch struct {
	TurnIndex int
	RunID     string
	PartID    string
	Kind      string
}

func findConversationMatches(turns []turnTrace, query string) []conversationMatch {
	q := strings.ToLower(query)
	if strings.TrimSpace(q) == "" {
		return nil
	}
	contains := func(s string) bool { return strings.Contains(strings.ToLower(s), q) }
	var out []conversationMatch
	for i, t := range turns {
		if t.User != nil && contains(cleanUserPrompt(t.User.Message.Content)) {
			out = append(out, conversationMatch{TurnIndex: i, RunID: t.RunID, PartID: "user", Kind: "user"})
		}
		for _, p := range t.Parts {
			switch p.Kind {
			case partReasoning:
				if contains(p.Text) {
					out = append(out, conversationMatch{TurnIndex: i, RunID: t.RunID, PartID: p.ID, Kind: "reasoning"})
				}
			case partNote:
				if contains(p.Text) {
					out = append(out, conversationMatch{TurnIndex: i, RunID: t.RunID, PartID: p.ID, Kind: "note"})
				}
			case partTool:
				hay := p.Call.Function.Name + " " + p.Call.Function.Arguments
				if outEntry, ok := t.Outputs[p.Call.ID]; ok {
					hay += " " + outEntry.Message.Content
				}
				if liveOut, ok := t.LiveOutputs[p.Call.ID]; ok {
					hay += " " + liveOut
				}
				if contains(hay) {
					out = append(out, conversationMatch{TurnIndex: i, RunID: t.RunID, PartID: p.ID, Kind: "tool"})
				}
			case partExtraOutput:
				if contains(p.Extra.Message.Content) {
					out = append(out, conversationMatch{TurnIndex: i, RunID: t.RunID, PartID: p.ID, Kind: "output"})
				}
			}
		}
		if t.Answer != nil && contains(t.Answer.Message.Content) {
			out = append(out, conversationMatch{TurnIndex: i, RunID: t.RunID, PartID: "answer", Kind: "answer"})
		} else if t.Partial != "" && contains(t.Partial) {
			out = append(out, conversationMatch{TurnIndex: i, RunID: t.RunID, PartID: "answer", Kind: "answer"})
		}
	}
	return out
}

func findMatchMapKey(runID, partID string) string { return runID + "\x1f" + partID }

func (a *app) computeFindMatches() []conversationMatch {
	turns := a.currentTurns()
	copied := append([]turnTrace(nil), turns...)
	if partial := a.partialSig.Peek(); partial != "" && len(copied) > 0 {
		idx := 0
		for i, t := range copied {
			if t.RunID == a.snap.Session.Run {
				idx = i
				break
			}
		}
		copied[idx].Partial = partial
	}
	a.attachLiveOutputs(copied)
	thinking := strings.TrimSpace(a.thinkingSig.Peek())
	if thinking == "" {
		thinking = strings.TrimSpace(a.snap.PartialThinking)
	}
	if thinking != "" {
		target := -1
		for i, t := range copied {
			if t.RunID == a.snap.Session.Run {
				target = i
				break
			}
		}
		if target < 0 && len(copied) > 0 {
			target = len(copied) - 1
		}
		if target >= 0 {
			nReason := 0
			for _, p := range copied[target].Parts {
				if p.Kind == partReasoning {
					nReason++
				}
			}
			copied[target].Parts = append(copied[target].Parts, turnPart{
				Kind: partReasoning,
				ID:   "reason-slot:" + strconv.Itoa(nReason),
				Text: thinking,
			})
		}
	}
	return findConversationMatches(copied, a.findQuerySig.Peek())
}

func (a *app) cachedFindMatches() []conversationMatch {
	a.init()
	rev := a.rev.Get()
	query := a.findQuerySig.Get()
	partial := a.partialSig.Get()
	liveStamp := a.findLiveStamp()
	if a.findCacheValid && a.findCacheRev == rev && a.findCacheQuery == query && a.findCachePartial == partial && a.findCacheLive == liveStamp {
		return a.findCache
	}
	matches := a.computeFindMatches()
	byKey := make(map[string]int, len(matches))
	for i, m := range matches {
		k := findMatchMapKey(m.RunID, m.PartID)
		if _, ok := byKey[k]; !ok {
			byKey[k] = i
		}
	}
	a.findCache = matches
	a.findCacheByKey = byKey
	a.findCacheRev = rev
	a.findCacheQuery = query
	a.findCachePartial = partial
	a.findCacheLive = liveStamp
	a.findCacheValid = true
	return matches
}

func (a *app) findLiveStamp() string {
	var b strings.Builder
	b.WriteString(a.thinkingSig.Peek())
	for _, task := range a.snap.Tasks {
		b.WriteByte(0)
		b.WriteString(task.ID)
		b.WriteByte(0)
		b.WriteString(task.Output)
	}
	for taskID, out := range a.liveToolOut {
		b.WriteByte(0)
		b.WriteString(taskID)
		b.WriteByte(0)
		b.WriteString(out)
	}
	for callID, sig := range a.liveToolSigs {
		if sig != nil {
			b.WriteByte(0)
			b.WriteString(callID)
			b.WriteByte(0)
			b.WriteString(sig.Peek())
		}
	}
	return b.String()
}

func (a *app) openFindBar() {
	a.init()
	if a.page != "" {
		a.settings("")
	}
	a.findOpen = true
	setSig(a.findOpenSig, true)
	a.bump()
}

func (a *app) closeFindBar() {
	a.init()
	a.findOpen = false
	a.findQuery = ""
	a.findIndex = 0
	setSig(a.findOpenSig, false)
	setSig(a.findQuerySig, "")
	setSig(a.findIndexSig, 0)
	a.findCacheValid = false
	a.bump()
	a.requestComposerFocus()
}

func (a *app) requestComposerFocus() {
	a.init()
	a.promptFocus = true
	a.composerFocusSig.Set(a.composerFocusSig.Peek() + 1)
}

func (a *app) findCounterText() string {
	n := len(a.cachedFindMatches())
	if n == 0 {
		return "0/0"
	}
	i := a.findIndexSig.Get()
	if i < 0 || i >= n {
		i = 0
	}
	return fmt.Sprintf("%d/%d", i+1, n)
}

func (a *app) findHasMatches() bool {
	return len(a.cachedFindMatches()) > 0
}

func (a *app) findMatches() []conversationMatch { return a.cachedFindMatches() }

func (a *app) stepFind(delta int) {
	matches := a.cachedFindMatches()
	n := len(matches)
	if n == 0 {
		a.findIndex = 0
		setSig(a.findIndexSig, 0)
		a.bump()
		return
	}
	cur := a.findIndex
	if cur < 0 || cur >= n {
		cur = 0
	}
	next := ((cur+delta)%n + n) % n
	a.selectFindMatch(next)
}

func (a *app) selectFindMatch(index int) {
	matches := a.cachedFindMatches()
	n := len(matches)
	if n == 0 {
		a.findIndex = 0
		setSig(a.findIndexSig, 0)
		a.bump()
		return
	}
	index = ((index % n) + n) % n
	a.findIndex = index
	setSig(a.findIndexSig, index)
	a.revealFindMatch(matches[index])
	a.bump()
}

func (a *app) onFindQueryChanged() {
	a.findCacheValid = false
	a.bump()
	if a.findOpen && strings.TrimSpace(a.findQuery) != "" {
		if matches := a.cachedFindMatches(); len(matches) > 0 {
			a.revealFindMatch(matches[0])
		}
	}
}

func (a *app) revealFindMatch(m conversationMatch) {
	cs := ensureTraceMaps(a)
	openKey := "trace:" + m.RunID
	stateBool(a, openKey, true).Set(true)
	cs.traceUserToggled[openKey] = true
	cs.traceAutoState[openKey] = true
	switch m.Kind {
	case "reasoning":
		if a.HideThinking {
			a.HideThinking = false
			a.savePreferences()
		}
		stateBool(a, openKey+":"+m.PartID+":think", true).Set(true)
	case "output":
		itemKey := openKey + ":" + m.PartID
		stateBool(a, itemKey, true).Set(true)
		cs.traceUserToggled[itemKey] = true
		cs.traceAutoState[itemKey] = true
		drawerKey := itemKey + ":drawer"
		stateBool(a, drawerKey, true).Set(true)
	case "tool":
		drawerKey := openKey + ":" + m.PartID + ":drawer"
		stateBool(a, drawerKey, true).Set(true)
		cs.traceUserToggled[drawerKey] = true
		cs.traceAutoState[drawerKey] = true
	}
	if a.jumpToTurn != nil {
		a.jumpToTurn(m.TurnIndex)
	}
}

func (a *app) findBlockHighlight(runID, partID string) style.Attr {
	if !a.findOpenSig.Get() {
		return style.Background(style.Transparent)
	}
	idxSig := a.findIndexSig.Get()
	a.cachedFindMatches()
	idx, ok := a.findCacheByKey[findMatchMapKey(runID, partID)]
	if !ok {
		return style.Background(style.Transparent)
	}
	col := theme.Colors.BrandSolid
	if idx == idxSig {
		col = theme.Colors.WarningSolid
	}
	return style.Of(style.BorderWidth(0, 0, 0, 2), style.BorderColor(col))
}

func (a *app) findBarView() {
	a.init()
	ui.Show(func() bool { return a.findOpenSig.Get() }, func() {
		dcomp.FindBar(dcomp.FindBarProps{
			Query:       a.findQuerySig,
			Label:       a.tr("findInputLabel"),
			Placeholder: a.tr("findInConversation"),
			PrevLabel:   a.tr("findPrevious"),
			NextLabel:   a.tr("findNext"),
			CloseLabel:  a.tr("findClose"),
			CountText:   a.findCounterText,
			HasMatches:  a.findHasMatches,
			OnNext:      func() { a.stepFind(1) },
			OnPrev:      func() { a.stepFind(-1) },
			OnClose:     a.closeFindBar,
		})
	})
}

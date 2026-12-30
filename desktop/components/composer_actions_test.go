package components_test

import (
	"slices"
	"testing"

	"github.com/QinYangWang/brus/desktop/components"
	"github.com/egoist/mygo/ui"
)

func testComposerActions() []components.ComposerAction {
	return []components.ComposerAction{
		{ID: "compact", Label: "Compact", Description: "Compact conversation context"},
		{ID: "review", Label: "Review", Description: "Review current changes"},
		{ID: "ship", Label: "Ship", Description: "Ship the current branch"},
	}
}

func settleFrames(v *ui.Tester) {
	v.Frame()
	v.Frame()
}

func TestComposerActionButtonSearchMouseKeyboardAndEsc(t *testing.T) {
	draft := ui.NewSignal("Keep my draft")
	st := &components.PromptState{}
	actSt := &components.ComposerActionsState{}
	var picked []string
	var sent []string
	opts := components.PromptOptions{
		Label: "Message", Placeholder: "Write…", SendLabel: "Send",
		State: st, ActionsState: actSt,
		Actions:  testComposerActions(),
		OnAction: func(id string) { picked = append(picked, id) },
		Submit:   func(s string) { sent = append(sent, s) },
	}
	v := ui.NewTester(func() { components.PromptInput(draft, opts) }, 680, 480)
	v.Frame()

	if err := v.Click("Commands"); err != nil {
		t.Fatal(err)
	}
	settleFrames(v)
	if !actSt.Open.Peek() || !v.HasText("Compact") || !v.HasText("Ship") {
		t.Fatalf("button did not open action menu: open=%v texts=%v", actSt.Open.Peek(), v.Texts())
	}
	if draft.Peek() != "Keep my draft" {
		t.Fatalf("opening menu changed draft: %q", draft.Peek())
	}

	if err := v.Click("Review"); err != nil {
		t.Fatal(err)
	}
	settleFrames(v)
	if !slices.Equal(picked, []string{"review"}) || actSt.Open.Peek() {
		t.Fatalf("mouse pick got %v, open=%v", picked, actSt.Open.Peek())
	}
	if draft.Peek() != "Keep my draft" {
		t.Fatalf("mouse pick changed draft: %q", draft.Peek())
	}

	// Search input filters by description too, Enter picks the match.
	if err := v.Click("Commands"); err != nil {
		t.Fatal(err)
	}
	settleFrames(v)
	v.Type("branch")
	settleFrames(v)
	if v.HasText("Compact") || !v.HasText("Ship") {
		t.Fatalf("search filter wrong: %v", v.Texts())
	}
	v.Key(0, ui.KeyEnter)
	settleFrames(v)
	if !slices.Equal(picked, []string{"review", "ship"}) || actSt.Open.Peek() {
		t.Fatalf("search Enter pick got %v, open=%v", picked, actSt.Open.Peek())
	}

	// Keyboard stepping with ArrowDown + Enter selects the second item.
	if err := v.Click("Commands"); err != nil {
		t.Fatal(err)
	}
	settleFrames(v)
	v.Key(0, ui.KeyDown)
	v.Key(0, ui.KeyEnter)
	settleFrames(v)
	if !slices.Equal(picked, []string{"review", "ship", "review"}) {
		t.Fatalf("keyboard nav pick got %v", picked)
	}

	// Escape closes without firing an action or touching the draft.
	if err := v.Click("Commands"); err != nil {
		t.Fatal(err)
	}
	settleFrames(v)
	v.Key(0, ui.KeyEscape)
	settleFrames(v)
	if actSt.Open.Peek() || len(picked) != 3 || draft.Peek() != "Keep my draft" || len(sent) != 0 {
		t.Fatalf("Esc state: open=%v picked=%v draft=%q sent=%v", actSt.Open.Peek(), picked, draft.Peek(), sent)
	}
}

func TestComposerActionSlashInlineSearchNotSentAndDraftCleared(t *testing.T) {
	draft := ui.NewSignal("")
	st := &components.PromptState{}
	actSt := &components.ComposerActionsState{}
	var picked []string
	var sent []string
	opts := components.PromptOptions{
		Label: "Message", Placeholder: "Write…", SendLabel: "Send",
		State: st, ActionsState: actSt,
		Actions:  testComposerActions(),
		OnAction: func(id string) { picked = append(picked, id) },
		Submit:   func(s string) { sent = append(sent, s) },
	}
	v := ui.NewTester(func() { components.PromptInput(draft, opts) }, 680, 480)
	v.Frame()

	if err := v.Click("Message"); err != nil {
		t.Fatal(err)
	}
	v.Type("/")
	settleFrames(v)
	if !actSt.Open.Peek() || !actSt.Inline.Peek() || st.FileRef.Open.Peek() {
		t.Fatalf("typed / should open inline action menu, not file picker: %+v", actSt.Open.Peek())
	}
	v.Type("rev")
	settleFrames(v)
	if actSt.Query.Peek() != "rev" || !v.HasText("Review") || v.HasText("Ship") {
		t.Fatalf("inline query filter: q=%q texts=%v", actSt.Query.Peek(), v.Texts())
	}
	v.Key(0, ui.KeyEnter)
	settleFrames(v)
	if !slices.Equal(picked, []string{"review"}) {
		t.Fatalf("inline Enter did not run action: %v", picked)
	}
	if len(sent) != 0 {
		t.Fatalf("slash search text was sent to model: %v", sent)
	}
	if draft.Peek() != "" || actSt.Open.Peek() {
		t.Fatalf("inline trigger token left in draft: %q open=%v", draft.Peek(), actSt.Open.Peek())
	}

	// Inline keyboard selection with ArrowDown wraps to the second action.
	v.Type("/")
	settleFrames(v)
	v.Key(0, ui.KeyDown)
	v.Key(0, ui.KeyEnter)
	settleFrames(v)
	if !slices.Equal(picked, []string{"review", "review"}) || len(sent) != 0 || draft.Peek() != "" {
		t.Fatalf("inline ArrowDown+Enter: picked=%v sent=%v draft=%q", picked, sent, draft.Peek())
	}

	// Esc discards the search token.
	v.Type("/")
	settleFrames(v)
	v.Type("sh")
	settleFrames(v)
	if !actSt.Open.Peek() {
		t.Fatal("typing / after previous selection did not reopen menu")
	}
	v.Key(0, ui.KeyEscape)
	settleFrames(v)
	if actSt.Open.Peek() || len(picked) != 2 || draft.Peek() != "" {
		t.Fatalf("inline Esc: open=%v picked=%v draft=%q", actSt.Open.Peek(), picked, draft.Peek())
	}
	v.Type("/rev")
	settleFrames(v)
	v.Key(0, ui.KeyEnter)
	settleFrames(v)
	if len(sent) > 0 || len(picked) != 3 || picked[2] != "review" || draft.Peek() != "" {
		t.Fatalf("multi-character slash search: picks=%v sent=%v draft=%q", picked, sent, draft.Peek())
	}
}

func TestComposerActionAllowsAbsolutePathsAndUnmatchedSlashText(t *testing.T) {
	draft := ui.NewSignal("")
	actSt := &components.ComposerActionsState{}
	var picked []string
	var sent []string
	opts := components.PromptOptions{
		Label: "Message", SendLabel: "Send",
		ActionsState: actSt,
		Actions:      testComposerActions(),
		OnAction:     func(id string) { picked = append(picked, id) },
		Submit:       func(s string) { sent = append(sent, s) },
	}
	v := ui.NewTester(func() { components.PromptInput(draft, opts) }, 680, 480)
	v.Frame()
	if err := v.Click("Message"); err != nil {
		t.Fatal(err)
	}

	// Absolute path typed after "/": menu closes on the second separator and
	// Enter submits the path normally.
	v.Type("/")
	settleFrames(v)
	v.Type("Users/fes/project")
	settleFrames(v)
	if actSt.Open.Peek() {
		t.Fatal("menu should close when query contains a path separator")
	}
	v.Key(0, ui.KeyEnter)
	settleFrames(v)
	if !slices.Equal(sent, []string{"/Users/fes/project"}) || len(picked) != 0 || draft.Peek() != "/Users/fes/project" {
		t.Fatalf("absolute path submit: sent=%v picked=%v draft=%q", sent, picked, draft.Peek())
	}
	draft.Set("")
	settleFrames(v)
	if err := v.Click("Message"); err != nil {
		t.Fatal(err)
	}

	// Single-segment text matching no action is not swallowed by the menu.
	v.Type("/")
	settleFrames(v)
	v.Type("tmp")
	settleFrames(v)
	v.Key(0, ui.KeyEnter)
	settleFrames(v)
	if !slices.Contains(sent, "/tmp") || len(picked) != 0 {
		t.Fatalf("unmatched slash text should pass through on Enter: sent=%v picked=%v", sent, picked)
	}
	draft.Set("")
	settleFrames(v)
	if err := v.Click("Message"); err != nil {
		t.Fatal(err)
	}
	v.Type("/zzzz")
	settleFrames(v)
	if !actSt.Open.Peek() {
		t.Fatal("expected zero-match menu open before Enter")
	}
	v.Key(0, ui.KeyEnter)
	settleFrames(v)
	if !slices.Contains(sent, "/zzzz") || actSt.Open.Peek() || len(picked) != 0 {
		t.Fatalf("zero-match /zzzz Enter should close menu and pass through: sent=%v open=%v picked=%v", sent, actSt.Open.Peek(), picked)
	}
}

func TestComposerInlineEnterModifiersAndEscRules(t *testing.T) {
	for _, tc := range []struct {
		name string
		mods ui.Modifiers
		want string
	}{
		{name: "alt enter follows up", mods: ui.Alt},
		{name: "shift enter inserts newline", mods: ui.Shift},
		{name: "cmd enter submits", mods: ui.Cmd, want: "/rev"},
		{name: "ctrl enter submits", mods: ui.Ctrl, want: "/rev"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			draft := ui.NewSignal("")
			actSt := &components.ComposerActionsState{}
			var picked []string
			var sent []string
			followUps := 0
			opts := components.PromptOptions{
				Label: "Message", SendLabel: "Send", ActionsState: actSt,
				Actions:    testComposerActions(),
				OnAction:   func(id string) { picked = append(picked, id) },
				OnFollowUp: func() { followUps++ },
				Submit:     func(s string) { sent = append(sent, s) },
			}
			v := ui.NewTester(func() { components.PromptInput(draft, opts) }, 680, 480)
			v.Frame()
			if err := v.Click("Message"); err != nil {
				t.Fatal(err)
			}
			v.Type("/rev")
			settleFrames(v)
			v.Key(tc.mods, ui.KeyEnter)
			settleFrames(v)
			if len(picked) != 0 {
				t.Fatalf("modified Enter picked inline action: %v", picked)
			}
			switch {
			case tc.mods == ui.Alt:
				if followUps != 1 || len(sent) != 0 {
					t.Fatalf("Alt+Enter followUps=%d sent=%v", followUps, sent)
				}
			case tc.mods == ui.Shift:
				if followUps != 0 || len(sent) != 0 || draft.Peek() != "/rev\n" {
					t.Fatalf("Shift+Enter draft=%q followUps=%d sent=%v", draft.Peek(), followUps, sent)
				}
			default:
				if !slices.Equal(sent, []string{tc.want}) {
					t.Fatalf("Cmd/Ctrl+Enter sent=%v, want %q", sent, tc.want)
				}
			}
		})
	}
}

func TestComposerFollowUpAndTakeBackShortcuts(t *testing.T) {
	draft := ui.NewSignal("draft body")
	followUps, takeBacks := 0, 0
	var sent []string
	opts := components.PromptOptions{
		Label: "Message", SendLabel: "Send",
		OnFollowUp: func() { followUps++ },
		OnTakeBack: func() { takeBacks++ },
		Submit:     func(s string) { sent = append(sent, s) },
	}
	v := ui.NewTester(func() { components.PromptInput(draft, opts) }, 680, 480)
	v.Frame()
	if err := v.Click("Message"); err != nil {
		t.Fatal(err)
	}
	v.Key(ui.Alt, ui.KeyEnter)
	v.Key(ui.Alt, ui.KeyUp)
	if followUps != 1 || takeBacks != 1 {
		t.Fatalf("followUp=%d takeBack=%d, want 1 each", followUps, takeBacks)
	}
	if len(sent) != 0 || draft.Peek() != "draft body" {
		t.Fatalf("shortcuts must not submit or alter draft: sent=%v draft=%q", sent, draft.Peek())
	}
}

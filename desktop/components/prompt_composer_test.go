package components_test

import (
	"strings"
	"testing"

	"github.com/QinYangWang/brus/desktop/components"
	"github.com/egoist/mygo/ui"
)

func TestPromptComposerRichModeToolbarAndSend(t *testing.T) {
	draft := ui.NewSignal("")
	st := &components.PromptState{}
	var sent []string
	opts := components.PromptOptions{
		Label: "Message", Placeholder: "Write a message…", SendLabel: "Send",
		Submit: func(s string) { sent = append(sent, s) },
		State:  st,
	}
	v := ui.NewTester(func() { components.PromptInput(draft, opts) }, 680, 480)
	v.Frame()

	if err := v.Click("Message"); err != nil {
		t.Fatal(err)
	}
	v.Type("First line")
	v.Key(0, ui.KeyEnter)
	if len(sent) != 1 || sent[0] != "First line" {
		t.Fatalf("normal Enter should send once, got %v", sent)
	}

	draft.Set("")
	v.Frame()
	if err := v.Click("Aa"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if !st.Rich.Peek() {
		t.Fatal("Aa click did not enable rich mode")
	}
	if err := v.Click("Message"); err != nil {
		t.Fatal(err)
	}
	v.Type("Second line")
	v.Key(0, ui.KeyEnter)
	v.Frame()
	if len(sent) != 1 {
		t.Fatalf("rich-mode Enter must not send, sent=%v", sent)
	}
	if !strings.Contains(draft.Peek(), "\n") {
		t.Fatalf("rich-mode Enter should insert newline, draft=%q", draft.Peek())
	}

	if err := v.Click("Bold"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if !strings.Contains(draft.Peek(), "**text**") {
		t.Fatalf("bold toolbar button should insert markdown wrapper, draft=%q", draft.Peek())
	}

	if err := v.Click("Send"); err != nil {
		t.Fatal(err)
	}
	if len(sent) != 2 || sent[1] != draft.Peek() {
		t.Fatalf("send button click did not submit draft: sent=%v draft=%q", sent, draft.Peek())
	}
}

func TestPromptComposerMentionAndFilePickers(t *testing.T) {
	draft := ui.NewSignal("")
	st := &components.PromptState{}
	var fileRefs []string
	mentionOpens := 0
	fileOpens := 0
	opts := components.PromptOptions{
		Label: "Message", Placeholder: "Write a message…", SendLabel: "Send",
		State: st,
		MentionItems: []components.PromptMention{
			{Name: "ship", Description: "Shipping workflow", Kind: "skill"},
			{Name: "jira", Description: "Jira tools", Kind: "plugin"},
		},
		FileItems:     []string{"README.md", "go.mod"},
		OnMentionOpen: func() { mentionOpens++ },
		OnFileOpen:    func() { fileOpens++ },
		OnFileRef:     func(rel string) { fileRefs = append(fileRefs, rel) },
	}
	v := ui.NewTester(func() { components.PromptInput(draft, opts) }, 680, 480)
	v.Frame()

	if err := v.Click("Reference skill or plugin"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if !st.Mention.Open.Peek() || !v.HasText("ship") || !v.HasText("jira") {
		t.Fatalf("mention picker did not open with items: %v", v.Texts())
	}
	// Keyboard: ArrowDown selects the second item, Enter inserts its reference.
	v.Key(0, ui.KeyDown)
	v.Key(0, ui.KeyEnter)
	v.Frame()
	if st.Mention.Open.Peek() {
		t.Fatal("mention picker should close after Enter selection")
	}
	if !strings.Contains(draft.Peek(), "@jira ") {
		t.Fatalf("mention selection missing from draft: %q", draft.Peek())
	}

	// Typing "@" at a token boundary opens the picker and removes the trigger char.
	if err := v.Click("Message"); err != nil {
		t.Fatal(err)
	}
	draft.Set("hello ")
	v.Frame()
	if err := v.Click("Message"); err != nil {
		t.Fatal(err)
	}
	// Caret to end of draft.
	v.Key(0, ui.KeyEnd)
	v.Type("@")
	v.Frame()
	v.Frame()
	if !st.Mention.Open.Peek() || mentionOpens == 0 {
		t.Fatal("typed @ at boundary did not open mention picker")
	}
	if strings.HasSuffix(draft.Peek(), "@") {
		t.Fatalf("trigger @ was not removed from draft: %q", draft.Peek())
	}

	st.Mention.Open.Set(false)
	v.Frame()
	if err := v.Click("Reference file"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if !st.FileRef.Open.Peek() || !v.HasText("README.md") {
		t.Fatalf("file picker did not open: %v", v.Texts())
	}
	if err := v.Click("go.mod"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if len(fileRefs) != 1 || fileRefs[0] != "go.mod" {
		t.Fatalf("file reference callback got %v", fileRefs)
	}
	if st.FileRef.Open.Peek() {
		t.Fatal("file picker should close after selection")
	}

	// Typing "/" at the start of an empty draft opens the file picker.
	draft.Set("")
	v.Frame()
	if err := v.Click("Message"); err != nil {
		t.Fatal(err)
	}
	v.Key(0, ui.KeyHome)
	v.Type("/")
	v.Frame()
	v.Frame()
	if !st.FileRef.Open.Peek() || fileOpens == 0 {
		t.Fatal("typed / at start of draft did not open file picker")
	}
	if draft.Peek() != "" {
		t.Fatalf("trigger / was not removed from draft: %q", draft.Peek())
	}
}

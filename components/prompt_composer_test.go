package components_test

import (
	"strings"
	"testing"

	"github.com/QinYangWang/brus/components"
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

func TestPromptComposerFileOnlyMentionAndNoQuickActionsButton(t *testing.T) {
	draft := ui.NewSignal("")
	st := &components.PromptState{}
	actSt := &components.ComposerActionsState{}
	var fileRefs []string
	fileOpens := 0
	opts := components.PromptOptions{
		Label: "Message", Placeholder: "Write a message…", SendLabel: "Send",
		State: st, ActionsState: actSt,
		FileItems:  []string{"README.md", "src/main.go", "go.mod"},
		OnFileOpen: func() { fileOpens++ },
		OnFileRef:  func(rel string) { fileRefs = append(fileRefs, rel) },
		Actions:    testComposerActions(),
		OnAction:   func(string) {},
		ActionLabels: components.PromptPickerLabels{
			Trigger: "Actions",
		},
	}
	v := ui.NewTester(func() { components.PromptInput(draft, opts) }, 680, 480)
	v.Frame()

	if _, ok := v.Find("Actions"); ok {
		t.Fatal("quick actions toolbar button must not be rendered")
	}
	if err := v.Click("Reference file"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if !st.Mention.Open.Peek() || !v.HasText("README.md") || !v.HasText("main.go") || !v.HasText("src") {
		t.Fatalf("file mention picker did not render file rows with directory: %v", v.Texts())
	}
	v.Key(0, ui.KeyDown)
	v.Key(0, ui.KeyEnter)
	v.Frame()
	if st.Mention.Open.Peek() || len(fileRefs) != 1 || fileRefs[0] != "src/main.go" {
		t.Fatalf("file pick result: open=%v refs=%v", st.Mention.Open.Peek(), fileRefs)
	}

	if err := v.Click("Message"); err != nil {
		t.Fatal(err)
	}
	draft.Set("hello ")
	v.Frame()
	if err := v.Click("Message"); err != nil {
		t.Fatal(err)
	}
	v.Key(0, ui.KeyEnd)
	v.Type("@")
	v.Frame()
	v.Frame()
	if !st.Mention.Open.Peek() || fileOpens < 2 {
		t.Fatalf("typed @ did not open file picker: open=%v opens=%d", st.Mention.Open.Peek(), fileOpens)
	}
	if strings.HasSuffix(draft.Peek(), "@") {
		t.Fatalf("trigger @ left in draft: %q", draft.Peek())
	}
	v.Key(0, ui.KeyEscape)
	v.Frame()
	if st.Mention.Open.Peek() {
		t.Fatal("escape should close file picker")
	}

	draft.Set("")
	v.Frame()
	if err := v.Click("Message"); err != nil {
		t.Fatal(err)
	}
	v.Key(0, ui.KeyHome)
	v.Type("/")
	v.Frame()
	v.Frame()
	if !actSt.Open.Peek() || st.Mention.Open.Peek() {
		t.Fatalf("typed / must open slash command menu only: slash=%v files=%v", actSt.Open.Peek(), st.Mention.Open.Peek())
	}
}

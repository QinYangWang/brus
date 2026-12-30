package components_test

import (
	"slices"
	"testing"
	"time"

	"github.com/QinYangWang/brus/components/field"
	"github.com/QinYangWang/brus/components/theme"
	"github.com/QinYangWang/brus/desktop/components"
	"github.com/egoist/mygo/ui"
)

func TestPromptInputModelAndEffortPicker(t *testing.T) {
	draft := ui.NewSignal("")
	model := ui.NewSignal("m1")
	effort := ui.NewSignal("medium")
	files := ui.NewSignalFunc([]string{"one.txt"}, slices.Equal)
	sent := ""
	opts := components.PromptOptions{
		Label: "Message", Placeholder: "Write a message…", SendLabel: "Send", StopLabel: "Stop",
		Models: []components.PromptModel{
			{Value: "m1", Label: "Model One"},
			{Value: "m2", Label: "Model Two"},
		},
		ModelFunc:  model.Get,
		EffortFunc: effort.Get,
		FilesFunc:  files.Get,
		OnModel:    model.Set,
		OnEffort:   effort.Set,
		Remove: func(i int) {
			cur := files.Peek()
			files.Set(append(cur[:i:i], cur[i+1:]...))
		},
		Submit: func(s string) { sent = s },
		State:  &components.PromptState{},
	}

	v := ui.NewTester(func() { components.PromptInput(draft, opts) }, 680, 480)
	v.Frame()

	// Type and send with Enter.
	if err := v.Click("Message"); err != nil {
		t.Fatal(err)
	}
	v.Type("First line")
	v.Key(ui.Shift, ui.KeyEnter)
	v.Type("Second line")
	v.Key(0, ui.KeyEnter)
	if sent != "First line\nSecond line" {
		t.Fatalf("enter send got %q", sent)
	}

	// Model picker opens and lists models with a pinned effort slider.
	if err := v.Click("Select model and reasoning effort"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if !v.HasText("Reasoning effort") || !v.HasText("Model One") || !v.HasText("Medium") {
		t.Fatalf("model menu missing pieces: %v", v.Texts())
	}

	// Keyboard stepping: the slider starts at Medium (index 2); End selects High.
	if err := v.Click("Reasoning effort slider"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	v.Key(0, ui.KeyEnd)
	v.Frame()
	if effort.Peek() != "high" {
		t.Fatalf("effort after End = %q, want high", effort.Peek())
	}
	v.Key(0, ui.KeyLeft)
	v.Frame()
	if effort.Peek() != "medium" {
		t.Fatalf("effort after Left = %q, want medium", effort.Peek())
	}
	// Track click: clicking the right end jumps to High.
	sr, ok := v.Find("Reasoning effort slider")
	if !ok {
		t.Fatal("effort slider rect missing")
	}
	v.ClickAt(ui.Point{X: sr.X + sr.W - 10, Y: sr.Y + sr.H/2})
	v.Frame()
	if effort.Peek() != "high" {
		t.Fatalf("effort after track click = %q, want high", effort.Peek())
	}

	// Drag from High to a fractional position near Low.
	gap := (sr.W - 16) / 3
	startX := sr.X + sr.W - 8
	midX := sr.X + 8 + 1.25*gap
	v.Press(ui.Point{X: startX, Y: sr.Y + sr.H/2}, 0)
	v.Frame()
	v.MoveTo(ui.Point{X: midX, Y: sr.Y + sr.H/2})
	v.Frame()
	v.Release(ui.Point{X: midX, Y: sr.Y + sr.H/2})
	v.Frame()
	if effort.Peek() != "low" {
		t.Fatalf("effort after drag = %q, want low (index 1)", effort.Peek())
	}
	v.Advance(time.Second)
	v.Frame()

	// Switch model.
	if err := v.Click("Model Two"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if model.Peek() != "m2" {
		t.Fatalf("model = %q, want m2", model.Peek())
	}
}

func TestThinkingPickerKeyboard(t *testing.T) {
	draft := ui.NewSignal("Keep draft")
	model := ui.NewSignal("a/shared")
	effort := ui.NewSignal("high")
	locked := ui.NewSignal(false)
	state := &components.PromptState{}
	o := components.PromptOptions{
		Label: "Message", State: state,
		Models: []components.PromptModel{
			{Value: "a/shared", Label: "shared"},
			{Value: "b/shared", Label: "shared", NoEffort: true},
		},
		ModelFunc:       model.Get,
		EffortFunc:      effort.Get,
		LockProfileFunc: locked.Get,
		OnModel:         model.Set,
		OnEffort:        effort.Set,
	}
	v := ui.NewTester(func() { components.PromptInput(draft, o) }, 550, 420)
	v.Frame()
	open := func() {
		t.Helper()
		if err := v.Click("Select model and reasoning effort"); err != nil {
			t.Fatal(err)
		}
		v.Frame()
	}
	open()
	v.Key(0, ui.KeyTab)
	v.Frame()
	if effort.Peek() != "" {
		t.Fatalf("Tab did not wrap: %q", effort.Peek())
	}
	v.Key(ui.Shift, ui.KeyTab)
	v.Frame()
	if effort.Peek() != "high" {
		t.Fatalf("Shift+Tab did not wrap: %q", effort.Peek())
	}
	v.Type("missing")
	v.Frame()
	v.Key(0, ui.KeyEnter)
	v.Frame()
	if !v.HasText("No matching models") || !v.HasText("Reasoning effort") || !state.Open.Peek() {
		t.Fatal(v.Texts(), state)
	}
	v.Key(0, ui.KeyEscape)
	v.Frame()
	if state.Open.Peek() || state.Query.Peek() != "" {
		t.Fatal(state)
	}
	open()
	v.Type("B/")
	v.Frame()
	v.Key(0, ui.KeyEnter)
	v.Frame()
	if model.Peek() != "b/shared" || draft.Peek() != "Keep draft" || state.Open.Peek() {
		t.Fatal(model.Peek(), draft.Peek(), state)
	}
	open()
	if _, ok := v.Find("Reasoning effort slider"); ok || v.HasText("High") {
		t.Fatal(v.Texts())
	}
	locked.Set(true)
	v.Frame()
	if state.Open.Peek() {
		t.Fatal("locked picker remained open")
	}
}

func TestPickerRevealsKeyboardSelection(t *testing.T) {
	draft := ui.NewSignal("")
	state := &components.PromptState{}
	o := components.PromptOptions{State: state, Model: "p", OnEffort: func(string) {}}
	for _, name := range "abcdefghijklmnop" {
		o.Models = append(o.Models, components.PromptModel{Value: string(name)})
	}
	v := ui.NewTester(func() {
		theme.Apply(theme.Dark)
		components.PromptInput(draft, o)
	}, 520, 500)
	v.Frame()
	if err := v.Click("Select model and reasoning effort"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	check := func(label string) {
		t.Helper()
		v.Advance(time.Second)
		v.Frame()
		row, ok := v.Find(label)
		search, top := v.Find("Search models")
		slider, bottom := v.Find("Reasoning effort slider")
		if !ok || !top || !bottom || row.Y < search.Y+search.H || row.Y+row.H > slider.Y {
			t.Fatalf("%s outside results: %v, search %v slider %v", label, row, search, slider)
		}
	}
	v.Key(0, ui.KeyDown)
	check("a")
	v.Key(0, ui.KeyUp)
	v.Key(0, ui.KeyUp)
	check("o")
}

func TestPickerProviderGroups(t *testing.T) {
	draft := ui.NewSignal("")
	model := ui.NewSignal("a3")
	state := &components.PromptState{}
	o := components.PromptOptions{
		State: state, ModelFunc: model.Get, OnModel: model.Set,
		Models: []components.PromptModel{
			{Value: "a1", Provider: "Alpha"},
			{Value: "b1", Provider: "Beta"},
			{Value: "a2", Provider: "Alpha"},
			{Value: "a3", Provider: "Alpha"},
		},
	}
	v := ui.NewTester(func() { components.PromptInput(draft, o) }, 540, 500)
	open := func() {
		t.Helper()
		if err := v.Click("Select model and reasoning effort"); err != nil {
			t.Fatal(err)
		}
		v.Frame()
	}
	v.Frame()
	open()
	first, _ := v.Find("a1")
	second, _ := v.Find("a2")
	beta, _ := v.Find("Beta")
	if !v.HasText("Alpha") || second.Y-first.Y-first.H != field.SelectOptionGap || beta.Y <= second.Y || state.Index.Peek() != 2 {
		t.Fatal(first, second, beta, state.Index.Peek(), v.Texts())
	}
	if err := v.Hover("a1"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if state.Index.Peek() != 0 {
		t.Fatalf("hover a1 index = %d, want 0", state.Index.Peek())
	}
	if err := v.Hover("a3"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if state.Index.Peek() != 2 {
		t.Fatalf("hover a3 index = %d, want 2", state.Index.Peek())
	}
	v.Key(0, ui.KeyDown)
	v.Key(0, ui.KeyEnter)
	v.Frame()
	if model.Peek() != "b1" {
		t.Fatal(model.Peek())
	}
	open()
	v.Type("ALPHA")
	v.Frame()
	if v.HasText("Beta") || !v.HasText("a2") {
		t.Fatal(v.Texts())
	}
	v.Key(0, ui.KeyEnter)
	if model.Peek() != "a1" {
		t.Fatal(model.Peek())
	}
}

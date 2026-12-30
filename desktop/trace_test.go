package desktop

import (
	"fmt"
	"log"
	"strings"
	"testing"
	"time"

	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/durable"
	"github.com/egoist/mygo/ui"
)

func TestGroupTurnsAndTraceRows(t *testing.T) {
	base := time.Date(2026, 12, 18, 17, 28, 0, 0, time.Local).Unix()
	entries := []durable.Entry{
		{ID: 1, RunID: "r1", Status: "completed", Created: base - 15, Finished: base, Message: ai.Message{Role: "user", Content: "Question one"}},
		{ID: 2, RunID: "r1", Status: "completed", Created: base - 15, Finished: base, Message: ai.Message{Role: "assistant", Calls: []ai.Call{{ID: "c1", Function: ai.Function{Name: "edit", Arguments: `{"path":"main.go","old":"a\nb","content":"x\ny\nz"}`}}, {ID: "c2", Function: ai.Function{Name: "shell", Arguments: `{"command":"go test ./..."}`}}}}},
		{ID: 3, RunID: "r1", Status: "completed", Created: base - 10, Finished: base, Message: ai.Message{Role: "tool", CallID: "c1", Content: "ok"}},
		{ID: 4, RunID: "r1", Status: "completed", Created: base - 10, Finished: base, Message: ai.Message{Role: "tool", CallID: "c2", Content: "PASS"}},
		{ID: 5, RunID: "r1", Status: "completed", Created: base - 2, Finished: base, Message: ai.Message{Role: "assistant", Content: "**Answer**"}},
	}
	turns := groupTurns(entries, "", "")
	if len(turns) != 1 || turns[0].Answer == nil || turns[0].Answer.Message.Content != "**Answer**" || turns[0].User == nil {
		t.Fatalf("bad turn grouping: %+v", turns)
	}
	rows := buildTraceRows(turns[0])
	if len(rows) != 2 || rows[0].verb != "Edit" || rows[0].add != 3 || rows[0].del != 2 || rows[1].verb != "Run" || rows[1].detail != "go test ./..." {
		t.Fatalf("bad trace rows: %+v", rows)
	}
	lbl := turnDurationLabel(turns[0], false, time.Unix(base, 0))
	if lbl != fmt.Sprintf(translate(localeZhHans, "elapsedSecFmt"), 15) {
		t.Fatalf("duration should come from real timestamps: %q", lbl)
	}
	if formatTurnTime(base) == "" || formatDayLabel(base) == "" {
		t.Fatal("timestamp formatting failed")
	}
}

func TestConversationScrollbarAndActionsClearOfContent(t *testing.T) {
	base := time.Date(2026, 12, 22, 17, 44, 0, 0, time.Local).Unix()
	a := &app{host: "Local", chosen: true}
	a.snap.Session = durable.Session{ID: "s1", Model: "demo", Status: "completed"}
	a.snap.Entries = []durable.Entry{
		{ID: 1, RunID: "r1", Status: "completed", Created: base - 15, Finished: base, Message: ai.Message{Role: "user", Content: "Who are you"}},
		{ID: 2, RunID: "r1", Status: "completed", Created: base - 15, Finished: base, Message: ai.Message{Role: "assistant", Content: "Body\n\n```sh\nexport BRUS_URL=http://127.0.0.1:7331\n```\n\nMore body"}},
	}
	v := conversationTester(a, 900, 700)
	v.Frame()
	v.Frame()

	boundsByName := map[string]ui.Rect{}
	for _, info := range v.AccessAll() {
		if _, exists := boundsByName[info.Name]; !exists {
			boundsByName[info.Name] = info.Bounds
		}
	}
	edit, okEdit := boundsByName[testTr(a, "editMsgKey")+"0"]
	cp, okCopy := boundsByName[testTr(a, "copyMsgKey")+"0"]
	code, okCode := boundsByName["Code, sh"]
	codeCopy, okCodeCopy := boundsByName["Copy code"]
	prompt, okPrompt := boundsByName[testTr(a, "msgLabel")]
	if !okEdit || !okCopy || !okCode || !okCodeCopy || !okPrompt {
		t.Fatalf("missing bounds: %+v", v.Texts())
	}
	// Only message content is centered. The list extends behind the composer.
	var list ui.Rect
	okList := false
	for _, info := range v.AccessAll() {
		if info.Role == ui.RoleList {
			list, okList = info.Bounds, true
			break
		}
	}
	if !okList {
		t.Fatal("list bounds missing")
	}
	if list.X+list.W != 900 || list.Y+list.H != 700 {
		t.Fatalf("inset viewport: %+v", list)
	}
	trackLeft := list.X + list.W - 14
	for name, r := range map[string]ui.Rect{"edit": edit, "copy": cp, "code": code, "codeCopy": codeCopy} {
		if right := r.X + r.W; right > trackLeft-4 {
			t.Fatalf("%s right edge %.1f overlaps scrollbar track at %.1f (list %+v, prompt %+v)", name, right, trackLeft, list, prompt)
		}
	}
	stamp, okStamp := boundsByName[formatTurnTime(base-15)]
	if !okStamp {
		t.Fatal("timestamp bounds missing")
	}
	if gap := edit.X - (stamp.X + stamp.W); gap > 12 {
		t.Fatalf("gap between timestamp and edit button too wide: %.1f", gap)
	}
	if gap := cp.X - (edit.X + edit.W); gap > 8 {
		t.Fatalf("gap between edit and copy buttons too wide: %.1f", gap)
	}
}

func TestConversationDragToEndWithFloatingPrompt(t *testing.T) {
	a := &app{chosen: true, host: "Local", info: durable.Info{Workspaces: []string{"demo"}, Models: []string{"test"}}}
	a.snap.Session = durable.Session{ID: "s", Model: "test", Status: "completed"}
	for i := range 40 {
		a.snap.Entries = append(a.snap.Entries, durable.Entry{ID: int64(i + 1), RunID: fmt.Sprint(i), Message: ai.Message{Role: "assistant", Content: strings.Repeat("Body\n\n", i%5+1) + fmt.Sprintf("Reply %d", i)}})
	}
	v := ui.NewTester(a.view, 1200, 670)
	settle := func() {
		for range 4 {
			v.Frame()
		}
	}
	checkEnd := func() ui.Rect {
		t.Helper()
		settle()
		if a.listScroll.MaxY() <= 0 || a.listScroll.MaxY()-a.listScroll.Y() > 0.5 {
			t.Fatalf("offset %v of %v", a.listScroll.Y(), a.listScroll.MaxY())
		}
		reply, ok := v.Find("Reply 39")
		action, copyOK := v.Find(testTr(a, "copyReply") + ":39")
		input, inputOK := v.Find(testTr(a, "msgLabel"))
		if !ok || !copyOK || !inputOK || action.Y+action.H > input.Y-16 {
			t.Fatalf("last reply obscured: %v %v %v", reply, action, input)
		}
		// The text editor is inset by the card's 14 DIP horizontal padding and 1 DIP border.
		if reply.X != input.X-15 || reply.W != input.W+30 {
			t.Fatalf("mismatched columns: %v %v", reply, input)
		}
		return input
	}
	input := checkEnd()
	v.Drag(ui.Point{X: 1193, Y: 664}, ui.Point{X: 1193, Y: 40})
	settle()
	if a.listScroll.Y() > 0.5 {
		t.Fatal("could not drag to top", a.listScroll.Y())
	}
	if r, _ := v.Find(testTr(a, "msgLabel")); r != input {
		t.Fatal("composer moved with transcript", r, input)
	}
	v.Press(ui.Point{X: 1193, Y: 45}, 0)
	v.MoveTo(ui.Point{X: 1193, Y: 335})
	v.Frame()
	a.syncState()
	v.Frame()
	bottom := ui.Point{X: 1193, Y: 669}
	v.MoveTo(bottom)
	v.Release(bottom)
	checkEnd()
	a.input = strings.Repeat("Multiline input\n", 5)
	a.files = []attachment{{name: "demo.txt"}}
	a.syncState()
	if expanded := checkEnd(); expanded.Y >= input.Y {
		t.Fatal("expected taller composer", expanded)
	}
	v.Resize(900, 670)
	checkEnd()
	a.snap.Entries = append(a.snap.Entries, durable.Entry{ID: 41, RunID: "next", Message: ai.Message{Role: "assistant", Content: "New reply"}})
	a.syncState()
	settle()
	last, ok := v.Find(testTr(a, "copyReply") + ":40")
	prompt, _ := v.Find(testTr(a, "msgLabel"))
	if !ok || last.Y+last.H > prompt.Y-16 || a.listScroll.MaxY()-a.listScroll.Y() > 0.5 {
		t.Fatal("new response did not follow the end", last, prompt)
	}
}

func TestDuplicateTraceRowKeysAndPersistedFailureReason(t *testing.T) {
	buf := &lockedBuffer{}
	prev := log.Writer()
	log.SetOutput(buf)
	defer log.SetOutput(prev)

	a := &app{host: "Local", chosen: true, Verbose: true}
	a.snap = durable.Snapshot{
		Session: durable.Session{ID: "s1", Model: "demo", Status: "failed", Run: "r1"},
		Error:   "turn limit",
		Entries: []durable.Entry{
			{ID: 1, RunID: "r1", Status: "failed", Message: ai.Message{Role: "user", Content: "check"}},
			{ID: 2, RunID: "r1", Status: "failed", Message: ai.Message{Role: "assistant", Calls: []ai.Call{
				{ID: "c1", Function: ai.Function{Name: "read", Arguments: `{"path":"durable/store.go"}`}},
				{ID: "c2", Function: ai.Function{Name: "read", Arguments: `{"path":"durable/store.go"}`}},
			}}},
			{ID: 3, RunID: "r1", Status: "failed", Message: ai.Message{Role: "tool", CallID: "c1", Content: "part 1"}},
			{ID: 4, RunID: "r1", Status: "failed", Message: ai.Message{Role: "tool", CallID: "c2", Content: "part 2"}},
		},
	}
	v := conversationTester(a, 900, 700)
	v.Frame()
	if strings.Contains(buf.String(), "given twice under one parent") {
		t.Fatalf("duplicate trace-row key warning emitted:\n%s", buf.String())
	}
	if !v.HasText("turn limit") {
		t.Fatalf("expected persisted Snapshot.Error to display when notice is empty: %v", v.Texts())
	}
}

func TestCompactionIsNotAUserPrompt(t *testing.T) {
	entries := []durable.Entry{
		{ID: 1, RunID: "r", Message: ai.Message{Role: "user", Content: "Real question"}},
		{ID: 2, RunID: "r", Kind: "compaction", Message: ai.Message{Role: "user", Content: "<session_state> https://example.org </session_state>"}},
		{ID: 3, RunID: "r", Message: ai.Message{Role: "assistant", Content: "Answer"}},
	}
	turns := groupTurns(entries, "", "")
	if len(turns) != 1 || turns[0].User != &entries[0] || turns[0].Answer != &entries[2] || len(promptSources(entries)) != 0 {
		t.Fatal("internal summary replaced a prompt or became a source")
	}
	a := &app{host: "Local", chosen: true}
	a.snap.Session = durable.Session{ID: "s", Model: "demo", Status: "completed"}
	a.snap.Entries = entries
	v := conversationTester(a, 1600, 900)
	v.Frame()
	v.Frame()
	if !v.HasText("Real question") || strings.Contains(strings.Join(v.Texts(), " "), "<session_state") {
		t.Error("conversation rendered internal history in place of the user prompt")
	}
	if len(groupTurns(entries[1:2], "", "")) != 0 {
		t.Fatal("internal summary created a phantom turn")
	}
}

func TestTraceIncludesBatchReadTargets(t *testing.T) {
	call := ai.Call{Function: ai.Function{Name: "read", Arguments: `{"sections":[{"path":"main.go","symbol":"Run"},{"path":"cfg","offset":3}]}`}}
	if row := buildTraceRowForCall(call, turnTrace{}, "en"); row.detail != "main.go#Run, cfg:3" {
		t.Fatal(row.detail)
	}
}

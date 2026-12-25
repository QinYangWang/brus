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
		{ID: 1, RunID: "r1", Status: "completed", Created: base - 15, Finished: base, Message: ai.Message{Role: "user", Content: "问题一"}},
		{ID: 2, RunID: "r1", Status: "completed", Created: base - 15, Finished: base, Message: ai.Message{Role: "assistant", Calls: []ai.Call{{ID: "c1", Function: ai.Function{Name: "edit", Arguments: `{"path":"main.go","old":"a\nb","content":"x\ny\nz"}`}}, {ID: "c2", Function: ai.Function{Name: "shell", Arguments: `{"command":"go test ./..."}`}}}}},
		{ID: 3, RunID: "r1", Status: "completed", Created: base - 10, Finished: base, Message: ai.Message{Role: "tool", CallID: "c1", Content: "ok"}},
		{ID: 4, RunID: "r1", Status: "completed", Created: base - 10, Finished: base, Message: ai.Message{Role: "tool", CallID: "c2", Content: "PASS"}},
		{ID: 5, RunID: "r1", Status: "completed", Created: base - 2, Finished: base, Message: ai.Message{Role: "assistant", Content: "**答案**"}},
	}
	turns := groupTurns(entries, "", "")
	if len(turns) != 1 || turns[0].Answer == nil || turns[0].Answer.Message.Content != "**答案**" || turns[0].User == nil {
		t.Fatalf("bad turn grouping: %+v", turns)
	}
	rows := buildTraceRows(turns[0])
	if len(rows) != 2 || rows[0].verb != "Edit" || rows[0].add != 3 || rows[0].del != 2 || rows[1].verb != "Run" || rows[1].detail != "go test ./..." {
		t.Fatalf("bad trace rows: %+v", rows)
	}
	lbl := turnDurationLabel(turns[0], false, time.Unix(base, 0))
	if lbl != "耗时 15秒" {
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
		{ID: 1, RunID: "r1", Status: "completed", Created: base - 15, Finished: base, Message: ai.Message{Role: "user", Content: "你是谁"}},
		{ID: 2, RunID: "r1", Status: "completed", Created: base - 15, Finished: base, Message: ai.Message{Role: "assistant", Content: "正文\n\n```sh\nexport BRUS_URL=http://127.0.0.1:7331\n```\n\n继续正文"}},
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
	edit, okEdit := boundsByName["编辑消息:0"]
	cp, okCopy := boundsByName["复制消息:0"]
	code, okCode := boundsByName["Code, sh"]
	codeCopy, okCodeCopy := boundsByName["Copy code"]
	prompt, okPrompt := boundsByName["消息"]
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
		a.snap.Entries = append(a.snap.Entries, durable.Entry{ID: int64(i + 1), RunID: fmt.Sprint(i), Message: ai.Message{Role: "assistant", Content: strings.Repeat("正文\n\n", i%5+1) + fmt.Sprintf("回复 %d", i)}})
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
		reply, ok := v.Find("回复 39")
		action, copyOK := v.Find("复制回复:39")
		input, inputOK := v.Find("消息")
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
	if r, _ := v.Find("消息"); r != input {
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
	a.input = strings.Repeat("多行输入\n", 5)
	a.files = []attachment{{name: "demo.txt"}}
	a.syncState()
	if expanded := checkEnd(); expanded.Y >= input.Y {
		t.Fatal("expected taller composer", expanded)
	}
	v.Resize(900, 670)
	checkEnd()
	a.snap.Entries = append(a.snap.Entries, durable.Entry{ID: 41, RunID: "next", Message: ai.Message{Role: "assistant", Content: "新回复"}})
	a.syncState()
	settle()
	last, ok := v.Find("复制回复:40")
	prompt, _ := v.Find("消息")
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

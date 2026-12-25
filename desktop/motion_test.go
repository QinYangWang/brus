package desktop

import (
	"testing"
	"time"

	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/durable"
)

func TestTraceFoldGrowsProgressively(t *testing.T) {
	now := time.Now().Unix()
	a := &app{host: "Local", chosen: true, lang: 2, Verbose: false}
	a.snap.Session = durable.Session{ID: "s1", Status: "completed", Run: "r1", Model: "m"}
	a.snap.Entries = []durable.Entry{
		{ID: 1, RunID: "r1", Status: "completed", Created: now - 20, Finished: now, Message: ai.Message{Role: "user", Content: "读取多个文件"}},
		{ID: 2, RunID: "r1", Status: "completed", Created: now - 18, Finished: now - 12, Message: ai.Message{Role: "assistant", Calls: []ai.Call{
			{ID: "c1", Function: ai.Function{Name: "read", Arguments: `{"path":"alpha.txt"}`}},
			{ID: "c2", Function: ai.Function{Name: "read", Arguments: `{"path":"beta.txt"}`}},
			{ID: "c3", Function: ai.Function{Name: "read", Arguments: `{"path":"gamma.txt"}`}},
		}}},
		{ID: 3, RunID: "r1", Status: "completed", Created: now - 11, Finished: now - 10, Message: ai.Message{Role: "tool", CallID: "c1", Content: "a"}},
		{ID: 4, RunID: "r1", Status: "completed", Created: now - 10, Finished: now - 9, Message: ai.Message{Role: "tool", CallID: "c2", Content: "b"}},
		{ID: 5, RunID: "r1", Status: "completed", Created: now - 9, Finished: now - 8, Message: ai.Message{Role: "tool", CallID: "c3", Content: "c"}},
		{ID: 6, RunID: "r1", Status: "completed", Created: now - 5, Finished: now - 2, Message: ai.Message{Role: "assistant", Content: "三个文件都已读完"}},
	}
	v := conversationTester(a, 1000, 800)
	v.Frame()
	v.Frame()
	if v.HasText("gamma.txt") {
		t.Fatal("non-verbose completed trace should start collapsed")
	}
	turn := groupTurns(a.snap.Entries, "r1", "")[0]
	traceLabel := turnDurationLabelLocale(a.locale(), turn, false, time.Now())
	if err := v.Click(traceLabel); err != nil {
		t.Fatalf("click trace trigger %q: %v texts=%v", traceLabel, err, v.Texts())
	}
	v.Frame()
	v.Advance(32 * time.Millisecond)
	r1, ok1 := v.Find("gamma.txt")
	if !ok1 {
		t.Fatal("expanded trace content should mount in the frame it opens")
	}
	v.Advance(900 * time.Millisecond)
	r2, ok2 := v.Find("gamma.txt")
	if !ok2 {
		t.Fatal("trace content missing after settle")
	}
	if r1.Y == r2.Y {
		t.Fatalf("fold should grow progressively like OpenCode disclosures (row Y unchanged %v -> %v, instant pop)", r1.Y, r2.Y)
	}

	// Close folds back out cleanly without leftover accessibility text after exit.
	if err := v.Click(traceLabel); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	v.Advance(600 * time.Millisecond)
	if v.HasText("gamma.txt") {
		t.Fatal("closed trace should remove content from accessibility tree after exit")
	}
}

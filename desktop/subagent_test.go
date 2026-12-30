package desktop

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/durable"
)

func TestSubagentTitleHelpers(t *testing.T) {
	if got := subagentPromptTitle("  \n Fix client retry jitter\nIgnore second line", 72); got != "Fix client retry jitter" {
		t.Fatalf("title = %q", got)
	}
	long := strings.Repeat("é", 80)
	got := subagentPromptTitle(long, 30)
	if utf8.RuneCountInString(got) != 31 || !strings.HasSuffix(got, "…") {
		t.Fatalf("expected 30 runes plus ellipsis, got %d runes %q", utf8.RuneCountInString(got), got)
	}
	if got := cleanChildSessionTitle("Child · Check retry logic"); got != "Check retry logic" {
		t.Fatalf("cleanChildSessionTitle = %q", got)
	}
}

func TestConversationTitleStripsChildPrefix(t *testing.T) {
	a := &app{lang: 2}
	a.snap.Session = durable.Session{ID: "sub1", Parent: "p", Title: "Child · Check retries", Workspace: "brus"}
	if got := a.conversationTitle(); got != "Check retries" {
		t.Fatalf("child conversationTitle = %q, want Check retries", got)
	}
	a.snap.Session.Parent = ""
	if got := a.conversationTitle(); got != "Child · Check retries" {
		t.Fatalf("root conversationTitle should keep its own title, got %q", got)
	}
}

func TestSubagentDelegateFailureFallbacks(t *testing.T) {
	a := &app{lang: 2}
	a.snap.Session.ID = "p"
	call := ai.Call{ID: "d1", Function: ai.Function{Name: "delegate", Arguments: `{"prompt":"Audit retries"}`}}

	// 1. Task is marked done by resumeParent even when child failed; child session missing from cache.
	a.snap.Tasks = []durable.Task{{ID: "t1", Kind: "tool", State: "done", CallID: "d1", Child: "ch-missing", Created: 1000, Finished: 1005}}
	turn := turnTrace{Status: "completed", Outputs: map[string]durable.Entry{
		"d1": {Message: ai.Message{Role: "tool", Content: "child failed"}},
	}}
	got := a.delegateSubagentItem(call, turn, time.Unix(1010, 0))
	if got.State != subStateFailed || got.StatusLabel != testTr(a, "statusFailed") {
		t.Fatalf("child failed with done task + missing session should be failed, got %+v", got)
	}

	// 2. Cancelled child output without task/child session -> stopped, not done.
	a.snap.Tasks = nil
	turn = turnTrace{Status: "completed", Outputs: map[string]durable.Entry{
		"d1": {Message: ai.Message{Role: "tool", Content: "child cancelled"}},
	}}
	got = a.delegateSubagentItem(call, turn, time.Unix(1010, 0))
	if got.State != subStateStopped || got.StatusLabel != testTr(a, "subagentStopped") {
		t.Fatalf("child cancelled output should be stopped, got %+v", got)
	}

	// 3. Rejected delegate with no tool output on a failed turn -> failed, never stuck running.
	turn = turnTrace{Status: "failed", Outputs: map[string]durable.Entry{}}
	got = a.delegateSubagentItem(call, turn, time.Unix(1010, 0))
	if got.State != subStateFailed {
		t.Fatalf("rejected delegate on failed turn must be failed, got %+v", got)
	}
}

func TestSubagentElapsedFormat(t *testing.T) {
	now := time.Unix(2000, 0)
	cases := []struct {
		created, finished int64
		want              string
	}{
		{1000, 1012, "12s"},
		{1000, 1065, "1m 05s"},
		{1000, 4675, "1h 01m"},
		{0, 1012, ""},
		{1000, 0, "16m 40s"}, // running from 1000 to now(2000) = 1000s = 16m 40s
	}
	for _, tc := range cases {
		if got := formatSubagentElapsed(tc.created, tc.finished, now); got != tc.want {
			t.Fatalf("formatSubagentElapsed(%d, %d) = %q, want %q", tc.created, tc.finished, got, tc.want)
		}
	}
	if got := formatSubagentElapsed(1050, 1040, now); got != "0s" {
		t.Fatalf("negative duration clamp = %q", got)
	}
}

func TestSubagentParallelCallMatching(t *testing.T) {
	a := &app{lang: 2}
	a.snap.Session.ID = "p"
	a.snap.Tasks = []durable.Task{
		{ID: "t1", Kind: "tool", CallID: "c1", Child: "ch1", State: "done", Created: 1000, Finished: 1012},
		{ID: "t2", Kind: "tool", CallID: "c2", Child: "ch2", State: "children", Created: 1000},
	}
	a.sessions = []durable.Session{
		{ID: "ch1", Parent: "p", Title: "Child · Check cache", Status: "completed"},
		{ID: "ch2", Parent: "p", Title: "Child · Check retries", Status: "running"},
	}
	now := time.Unix(1075, 0)
	mkCall := func(id, prompt string) ai.Call {
		return ai.Call{ID: id, Function: ai.Function{Name: "delegate", Arguments: `{"prompt":"` + prompt + `"}`}}
	}

	first := a.delegateSubagentItem(mkCall("c1", "Check cache"), turnTrace{Outputs: map[string]durable.Entry{}}, now)
	if first.ChildID != "ch1" || first.State != subStateDone || first.Elapsed != "12s" || first.Title != "Check cache" || first.StatusLabel != testTr(a, "statusCompleted") {
		t.Fatalf("first item = %+v", first)
	}

	second := a.delegateSubagentItem(mkCall("c2", "Check retries"), turnTrace{Outputs: map[string]durable.Entry{}}, now)
	if second.ChildID != "ch2" || second.State != subStateRunning || second.Title != "Check retries" || second.Elapsed != "1m 15s" || second.StatusLabel != testTr(a, "statusRunning") {
		t.Fatalf("second item = %+v", second)
	}
	if !first.CanOpen || !second.CanOpen {
		t.Fatal("resolved child items must be openable")
	}
}

func TestSubagentUnloadedChildFallback(t *testing.T) {
	a := &app{lang: 1}
	a.snap.Session.ID = "p"
	call := ai.Call{ID: "cx", Function: ai.Function{Name: "delegate", Arguments: `{"prompt":"audit reconnect"}`}}

	// Task knows the child even though session list has not loaded it yet.
	a.snap.Tasks = []durable.Task{{ID: "t1", Kind: "tool", CallID: "cx", Child: "ch9", State: "running"}}
	item := a.delegateSubagentItem(call, turnTrace{}, time.Unix(2000, 0))
	if item.ChildID != "ch9" || !item.CanOpen || item.Title != "audit reconnect" {
		t.Fatalf("unloaded child item = %+v", item)
	}

	// No task or child at all: infer status from tool output, not openable.
	a.snap.Tasks = nil
	turn := turnTrace{Outputs: map[string]durable.Entry{
		"cx": {Message: ai.Message{Role: "tool", Content: "error: child failed"}},
	}}
	failed := a.delegateSubagentItem(call, turn, time.Unix(2000, 0))
	if failed.CanOpen || failed.ChildID != "" || failed.State != subStateFailed {
		t.Fatalf("error output fallback = %+v", failed)
	}
	okTurn := turnTrace{Outputs: map[string]durable.Entry{
		"cx": {Message: ai.Message{Role: "tool", Content: "all good"}},
	}}
	done := a.delegateSubagentItem(call, okTurn, time.Unix(2000, 0))
	if done.State != subStateDone {
		t.Fatalf("ok output fallback = %+v", done)
	}
}

func TestBuildTraceRowsDelegate(t *testing.T) {
	turn := turnTrace{
		Calls: []ai.Call{
			{ID: "d1", Function: ai.Function{Name: "delegate", Arguments: `{"prompt":"\nAudit network retry logic\nOther details"}`}},
			{ID: "r1", Function: ai.Function{Name: "read", Arguments: `{"path":"main.go"}`}},
		},
	}
	rows := buildTraceRows(turn, localeZhHans)
	if len(rows) != 2 {
		t.Fatalf("rows = %d", len(rows))
	}
	if !rows[0].isDelegate || rows[0].callID != "d1" || rows[0].detail != "Audit network retry logic" || rows[0].subPrompt == "" {
		t.Fatalf("delegate row = %+v", rows[0])
	}
	if rows[1].isDelegate || rows[1].callID != "r1" {
		t.Fatalf("non-delegate row should not be marked delegate: %+v", rows[1])
	}
}

func TestSessionRunElapsed(t *testing.T) {
	snap := durable.Snapshot{
		Session: durable.Session{Run: "r1", Status: "completed"},
		Entries: []durable.Entry{
			{RunID: "r0", Created: 10, Finished: 99},
			{RunID: "r1", Created: 1000, Finished: 1015},
			{RunID: "r1", Created: 1002, Finished: 1065},
		},
	}
	if got := sessionRunElapsed(snap, time.Unix(2000, 0)); got != "1m 05s" {
		t.Fatalf("completed sessionRunElapsed = %q, want 1m 05s", got)
	}
	snap.Session.Status = "running"
	if got := sessionRunElapsed(snap, time.Unix(1120, 0)); got != "2m 00s" {
		t.Fatalf("running sessionRunElapsed = %q, want 2m 00s", got)
	}
}

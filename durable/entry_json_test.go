package durable

import (
	"encoding/json"
	"testing"

	"github.com/QinYangWang/brus/ai"
)

func TestEntryJSONRoundTrip(t *testing.T) {
	msgs := []ai.ChatMessage{
		ai.SystemMessage{Role: "system", Content: "sys"},
		ai.NewUserMessage("hi"),
		ai.AssistantMessage{Role: "assistant", StopReason: ai.StopToolUse, Content: []ai.ContentBlock{
			ai.TextBlock("calling"),
			ai.NewToolCall("c1", "read", map[string]any{"path": "a.txt"}),
		}},
		ai.ToolResultMessage{Role: "toolResult", ToolCallID: "c1", ToolName: "read", Content: textBlocks("body"), IsError: true},
	}
	for _, m := range msgs {
		in := Entry{ID: 7, ParentID: 3, Kind: "message", Message: m, Tokens: 12, Stop: "stop", RunID: "r1", Status: "completed", Created: 10, Finished: 20}
		b, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(b, &fields); err != nil {
			t.Fatal(err)
		}
		if _, ok := fields["Message"]; !ok {
			t.Fatalf("missing Message key in %s", b)
		}
		var out Entry
		if err := json.Unmarshal(b, &out); err != nil {
			t.Fatal(err)
		}
		if out.ID != in.ID || out.ParentID != in.ParentID || out.Kind != in.Kind || out.Tokens != in.Tokens || out.Stop != in.Stop || out.RunID != in.RunID || out.Status != in.Status || out.Created != in.Created || out.Finished != in.Finished {
			t.Fatalf("scalar mismatch: %+v vs %+v", in, out)
		}
		if out.Message.GetRole() != m.GetRole() || ai.MessageText(out.Message) != ai.MessageText(m) {
			t.Fatalf("message mismatch: %+v vs %+v", out.Message, m)
		}
		if tc := assistantToolCalls(out.Message); len(tc) > 0 && tc[0].Name != "read" {
			t.Fatalf("tool call lost: %+v", tc)
		}
	}
	var nilMsg Entry
	b, err := json.Marshal(Entry{ID: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &nilMsg); err != nil || nilMsg.Message != nil {
		t.Fatalf("nil message roundtrip: %+v %v", nilMsg, err)
	}
	var snap Snapshot
	snap.Entries = []Entry{{ID: 1, Message: ai.NewUserMessage("hello")}, {ID: 2}}
	b, err = json.Marshal(snap)
	if err != nil {
		t.Fatal(err)
	}
	var snap2 Snapshot
	if err := json.Unmarshal(b, &snap2); err != nil || len(snap2.Entries) != 2 || ai.MessageText(snap2.Entries[0].Message) != "hello" || snap2.Entries[1].Message != nil {
		t.Fatalf("snapshot roundtrip failed: %+v %v", snap2, err)
	}
}

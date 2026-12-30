package durable

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"github.com/QinYangWang/brus/ai"
	"strings"
	"sync"
	"testing"
	"time"
)

func seedActionEntries(t *testing.T, r *Runtime, sessionID string, messages []ai.ChatMessage, kinds ...string) []int64 {
	t.Helper()
	ids := make([]int64, 0, len(messages))
	err := r.tx(t.Context(), func(tx *sql.Tx) error {
		runID := rand.Text()
		if _, err := tx.Exec(`INSERT INTO run(id,session,key,prompt,status,finished) VALUES(?,?,?,'','completed',?)`,
			runID, sessionID, "seed-"+runID, time.Now().Unix()); err != nil {
			return err
		}
		j := job{Session: sessionID, Run: runID}
		for i, msg := range messages {
			kind := "message"
			if i < len(kinds) && kinds[i] != "" {
				kind = kinds[i]
			}
			id, err := j.entryKind(tx, kind, msg, 0, "stop")
			if err != nil {
				return err
			}
			ids = append(ids, id)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return ids
}

func TestSessionActionTreeForkCloneAndHTML(t *testing.T) {
	c := config(t)
	r := start(t, c)
	defer r.Close()
	ctx := t.Context()
	id, err := r.Create(ctx, Session{Workspace: "w", Model: "test-model", Title: "Source <title>", Mode: "trust"})
	if err != nil {
		t.Fatal(err)
	}
	ids := seedActionEntries(t, r, id, []ai.ChatMessage{ai.NewUserMessage("first question"), ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{ai.TextBlock("first answer")}, StopReason: ai.StopStop}, ai.NewUserMessage("second <script>alert(1)</script>"), ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{ai.TextBlock("</div><script>bad()</script>")}, StopReason: ai.StopStop}})

	tree, err := r.SessionAction(ctx, id, SessionActionRequest{Action: "tree"})
	if err != nil {
		t.Fatal(err)
	}
	if len(tree.Entries) != 4 || tree.Entries[2].ID != ids[2] || tree.Entries[2].ParentID != ids[1] || tree.Entries[2].Text != "second <script>alert(1)</script>" {
		t.Fatalf("unexpected tree: %+v", tree)
	}

	forked, err := r.SessionAction(ctx, id, SessionActionRequest{Action: "fork", EntryID: ids[2], Title: "Forked"})
	if err != nil {
		t.Fatal(err)
	}
	if forked.ID == "" || forked.ID == id || forked.Text != "second <script>alert(1)</script>" {
		t.Fatalf("unexpected fork result: %+v", forked)
	}
	forkSnap, err := r.Snapshot(ctx, forked.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(forkSnap.Entries) != 2 || ai.MessageText(forkSnap.Entries[0].Message) != "first question" || forkSnap.Session.Mode != "ask" || forkSnap.Session.Title != "Forked" {
		t.Fatalf("unexpected fork snapshot: %+v", forkSnap)
	}
	if _, err := r.SessionAction(ctx, id, SessionActionRequest{Action: "fork", EntryID: ids[1]}); err == nil {
		t.Fatal("fork from assistant entry must fail")
	}
	rootFork, err := r.SessionAction(ctx, id, SessionActionRequest{Action: "fork", EntryID: ids[0]})
	if err != nil {
		t.Fatal(err)
	}
	rootSnap, _ := r.Snapshot(ctx, rootFork.ID, 0)
	if len(rootSnap.Entries) != 0 || rootFork.Text != "first question" {
		t.Fatalf("unexpected root fork: %+v %+v", rootFork, rootSnap)
	}

	if err := r.SwitchBranch(ctx, id, ids[1]); err != nil {
		t.Fatal(err)
	}
	cloned, err := r.SessionAction(ctx, id, SessionActionRequest{Action: "clone", Title: "Clone"})
	if err != nil {
		t.Fatal(err)
	}
	cloneSnap, _ := r.Snapshot(ctx, cloned.ID, 0)
	if len(cloneSnap.Entries) != 2 || ai.MessageText(cloneSnap.Entries[1].Message) != "first answer" || cloneSnap.Session.Title != "Clone" {
		t.Fatalf("clone did not copy current leaf: %+v", cloneSnap)
	}

	if err := r.SwitchBranch(ctx, id, ids[3]); err != nil {
		t.Fatal(err)
	}
	page, err := r.SessionAction(ctx, id, SessionActionRequest{Action: "html"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(page.Text, "<script>") || strings.Contains(page.Text, "<img") || !strings.Contains(page.Text, "&lt;script&gt;") || !strings.Contains(page.Text, "&lt;title&gt;") {
		t.Fatalf("HTML export was not escaped: %s", page.Text)
	}
	if _, err := r.SessionAction(ctx, id, SessionActionRequest{Action: "bogus"}); err == nil {
		t.Fatal("unknown action must fail")
	}
}

func TestSessionActionJSONLRoundTripUsesTargetWorkspaceAndRunsNothing(t *testing.T) {
	c := config(t)
	c.Roots["other"] = t.TempDir()
	r := start(t, c)
	defer r.Close()
	ctx := t.Context()
	source := session(t, r)
	target, err := r.Create(ctx, Session{Workspace: "other", Model: "test-model", Title: "Target", Mode: "trust"})
	if err != nil {
		t.Fatal(err)
	}
	seedActionEntries(t, r, source, []ai.ChatMessage{ai.NewUserMessage("build it"), ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{ai.ThinkingContent{Type: "thinking", Thinking: "plan"}, callBlock("call-1", "read", `{"path":"demo"}`)}, StopReason: ai.StopToolUse}, ai.ToolResultMessage{Role: "toolResult", ToolCallID: "call-1", ToolName: "", Content: textBlocks("file contents"), IsError: false}, ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{ai.TextBlock("done")}, StopReason: ai.StopStop}})

	exported, err := r.SessionAction(ctx, source, SessionActionRequest{Action: "export"})
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(exported.Text), "\n")
	if len(lines) != 5 {
		t.Fatalf("expected header + 4 entries, got %d", len(lines))
	}
	var hdr map[string]any
	sourceRoot := r.WorkspaceRoots()["w"]
	if err := json.Unmarshal([]byte(lines[0]), &hdr); err != nil || hdr["type"] != "session" || hdr["cwd"] != sourceRoot {
		t.Fatalf("bad Pi header: %s err=%v", lines[0], err)
	}
	lines[0] = strings.ReplaceAll(lines[0], sourceRoot, "/outside/workspace")
	exported.Text = strings.Join(lines, "\n") + "\n"

	imported, err := r.SessionAction(ctx, target, SessionActionRequest{Action: "import", Title: "Imported", Text: exported.Text})
	if err != nil {
		t.Fatal(err)
	}
	if imported.ID == "" || imported.ID == source || imported.ID == target {
		t.Fatalf("unexpected import id: %+v", imported)
	}
	snap, err := r.Snapshot(ctx, imported.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if snap.Session.Workspace != "other" || snap.Session.Title != "Imported" || snap.Session.Mode != "ask" || snap.Session.Parent != "" || len(snap.Entries) != 4 {
		t.Fatalf("unexpected imported snapshot: %+v", snap)
	}
	if thinkingText(snap.Entries[1].Message) != "plan" || len(assistantToolCalls(snap.Entries[1].Message)) != 1 || assistantToolCalls(snap.Entries[1].Message)[0].RawArguments() != `{"path":"demo"}` || toolCallID(snap.Entries[2].Message) != "call-1" {
		t.Fatalf("Pi content did not round-trip: %+v", snap.Entries)
	}
	var taskCount int
	if err := r.db.QueryRow(`SELECT count(*) FROM task t JOIN run r ON r.id=t.run WHERE r.session=?`, imported.ID).Scan(&taskCount); err != nil || taskCount != 0 {
		t.Fatalf("imported session created tasks: count=%d err=%v", taskCount, err)
	}
	var unfinished int
	_ = r.db.QueryRow("SELECT count(*) FROM run WHERE session=? AND finished IS NULL", imported.ID).Scan(&unfinished)
	if unfinished != 0 {
		t.Fatal("imported session has an unfinished run")
	}

	before, _ := r.List(ctx)
	if _, err := r.SessionAction(ctx, target, SessionActionRequest{Action: "import", Text: "not json\n"}); err == nil {
		t.Fatal("malformed JSONL must fail")
	}
	badLines := append([]string{lines[0]}, lines[1], lines[1])
	if _, err := r.SessionAction(ctx, target, SessionActionRequest{Action: "import", Text: strings.Join(badLines, "\n")}); err == nil {
		t.Fatal("duplicate Pi entry id must fail")
	}
	after, _ := r.List(ctx)
	if len(before) != len(after) {
		t.Fatalf("failed import left partial sessions: %d -> %d", len(before), len(after))
	}
}

func TestSessionActionImportPiEntriesAndCompactionBridge(t *testing.T) {
	r := start(t, config(t))
	defer r.Close()
	ctx := t.Context()
	target := session(t, r)
	piJSONL := strings.Join([]string{
		`{"type":"session","version":3,"id":"pi-id","timestamp":"2026-01-02T03:04:05Z","cwd":"/somewhere/else"}`,
		`{"type":"message","id":"u1","parentId":null,"timestamp":"2026-01-02T03:04:06Z","message":{"role":"user","content":[{"type":"text","text":"hello"},{"type":"image","data":"aGVsbG8=","mimeType":"image/png"}],"timestamp":1}}`,
		`{"type":"model_change","id":"m1","parentId":"u1","timestamp":"2026-01-02T03:04:07Z","provider":"openai","modelId":"gpt-test"}`,
		`{"type":"message","id":"a1","parentId":"m1","timestamp":"2026-01-02T03:04:08Z","message":{"role":"assistant","content":[{"type":"thinking","thinking":"think"},{"type":"text","text":"answer"},{"type":"toolCall","id":"c1","name":"read","arguments":{"path":"a.go"}}],"timestamp":2}}`,
		`{"type":"message","id":"t1","parentId":"a1","timestamp":"2026-01-02T03:04:09Z","message":{"role":"toolResult","toolCallId":"c1","toolName":"read","content":[{"type":"text","text":"body"}],"isError":false,"timestamp":3}}`,
		`{"type":"compaction","id":"cmp1","parentId":"t1","timestamp":"2026-01-02T03:04:10Z","summary":"Earlier work","firstKeptEntryId":"t1","tokensBefore":4321}`,
		`{"type":"message","id":"u2","parentId":"cmp1","timestamp":"2026-01-02T03:04:11Z","message":{"role":"user","content":"after summary","timestamp":4}}`,
		`{"type":"session_info","id":"s1","parentId":"u2","timestamp":"2026-01-02T03:04:12Z","name":"Pi title"}`,
	}, "\n")
	res, err := r.SessionAction(ctx, target, SessionActionRequest{Action: "import", Text: piJSONL})
	if err != nil {
		t.Fatal(err)
	}
	tree, err := r.SessionAction(ctx, res.ID, SessionActionRequest{Action: "tree"})
	if err != nil {
		t.Fatal(err)
	}
	if len(tree.Entries) != 5 || tree.Entries[1].ParentID != tree.Entries[0].ID || tree.Entries[1].Role != "assistant" {
		t.Fatalf("unexpected imported Pi tree: %+v", tree)
	}
	snap, _ := r.Snapshot(ctx, res.ID, 0)
	if snap.Session.Title != "Pi title" || len(snap.Entries) != 5 || snap.LeafID != tree.Entries[4].ID || len(messageImages(snap.Entries[0].Message)) != 1 {
		t.Fatalf("unexpected active imported branch: %+v", snap)
	}
	var firstKept, tokensBefore int64
	if err := r.db.QueryRow("SELECT first_kept_entry_id, tokens_before FROM branch_state WHERE entry_id=?", tree.Entries[3].ID).Scan(&firstKept, &tokensBefore); err != nil {
		t.Fatal(err)
	}
	if firstKept != tree.Entries[2].ID || tokensBefore != 4321 {
		t.Fatalf("compaction metadata not remapped: kept=%d tokens=%d", firstKept, tokensBefore)
	}
	v1JSONL := "{\"type\":\"session\",\"id\":\"old\",\"timestamp\":\"2025-01-01T00:00:00Z\",\"cwd\":\"/elsewhere\"}\n" +
		"{\"type\":\"message\",\"message\":{\"role\":\"user\",\"content\":\"v1 first\"}}\n" +
		"{\"type\":\"message\",\"message\":{\"role\":\"assistant\",\"content\":\"v1 second\"}}\n"
	v1Res, err := r.SessionAction(ctx, target, SessionActionRequest{Action: "import", Text: v1JSONL})
	if err != nil {
		t.Fatal(err)
	}
	v1Tree, _ := r.SessionAction(ctx, v1Res.ID, SessionActionRequest{Action: "tree"})
	if len(v1Tree.Entries) != 2 || v1Tree.Entries[1].ParentID != v1Tree.Entries[0].ID || v1Tree.Entries[1].Text != "v1 second" {
		t.Fatalf("v1 migration failed: %+v", v1Tree)
	}
}

func TestSessionActionManualCompactionInstructions(t *testing.T) {
	c := config(t)
	var mu sync.Mutex
	var prompts []string
	c.Models["test-model"] = modelEndpointFunc(func(ctx context.Context, req ai.TranscriptContext, opts ai.StreamOptions) (ai.AssistantMessage, error) {
		mu.Lock()
		for _, m := range req.Messages {
			prompts = append(prompts, ai.MessageText(m))
		}
		mu.Unlock()
		return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{ai.TextBlock("## Goal\nManual summary goal\n\n## Progress\n### Done\n- [x] Compact work")}, StopReason: ai.StopStop}, nil
	})
	r := start(t, c)
	defer r.Close()
	id := session(t, r)
	seedActionEntries(t, r, id, []ai.ChatMessage{ai.NewUserMessage("Implement database migrations"), ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{ai.TextBlock("Migration files updated")}, StopReason: ai.StopStop}})
	res, err := r.SessionAction(t.Context(), id, SessionActionRequest{Action: "compact", Text: "Focus on migration constraints"})
	if err != nil {
		t.Fatal(err)
	}
	if res.ID != id || !strings.Contains(res.Text, "Manual summary goal") {
		t.Fatalf("unexpected compact result: %+v", res)
	}
	mu.Lock()
	joined := strings.Join(prompts, "\n")
	mu.Unlock()
	if !strings.Contains(joined, "Focus on migration constraints") {
		t.Fatalf("summarizer did not receive instructions: %s", joined)
	}
	var count int
	if err := r.db.QueryRow("SELECT count(*) FROM entry WHERE session=? AND kind='compaction'", id).Scan(&count); err != nil || count != 1 {
		t.Fatalf("compaction entry count=%d err=%v", count, err)
	}

	seedActionEntries(t, r, id, []ai.ChatMessage{ai.NewUserMessage("Keep this post-compaction prompt")})
	exported, err := r.SessionAction(t.Context(), id, SessionActionRequest{Action: "export"})
	if err != nil {
		t.Fatal(err)
	}
	target := session(t, r)
	imported, err := r.SessionAction(t.Context(), target, SessionActionRequest{Action: "import", Text: exported.Text})
	if err != nil {
		t.Fatal(err)
	}
	importedTree, err := r.SessionAction(t.Context(), imported.ID, SessionActionRequest{Action: "tree"})
	if err != nil {
		t.Fatal(err)
	}
	if len(importedTree.Entries) != 4 || importedTree.Entries[2].Role != "compaction" || importedTree.Entries[3].Text != "Keep this post-compaction prompt" {
		t.Fatalf("compacted branch did not round-trip: %+v", importedTree)
	}
	err = r.tx(t.Context(), func(tx *sql.Tx) error {
		modelEntries, _, _, err := branchHistoryWithTail(tx, imported.ID, 0, 600, true, r.compactTailBudget())
		if err != nil {
			return err
		}
		if len(modelEntries) != 2 || modelEntries[0].Kind != "compaction" || ai.MessageText(modelEntries[1].Message) != "Keep this post-compaction prompt" {
			t.Fatalf("unexpected projected model context: %+v", modelEntries)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

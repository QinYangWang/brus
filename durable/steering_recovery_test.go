package durable

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/QinYangWang/brus/ai"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func closeOnceSignal(ch chan struct{}) {
	select {
	case <-ch:
	default:
		close(ch)
	}
}

func hasQueueKey(items []Submission, key string) bool {
	for _, m := range items {
		if m.Key == key {
			return true
		}
	}
	return false
}

func TestSteeringDetachedOnFailureTakeableByKey(t *testing.T) {
	c := config(t)
	entered := make(chan struct{})
	release := make(chan struct{})
	defer closeOnceSignal(release)
	c.Models["test-model"] = modelEndpointFunc(func(ctx context.Context, req ai.TranscriptContext, opts ai.StreamOptions) (ai.AssistantMessage, error) {
		close(entered)
		<-release
		return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{}, StopReason: ai.StopStop}, errors.New("fatal non-retryable failure")
	})
	r := start(t, c)
	defer r.Close()
	id := session(t, r)
	ctx := t.Context()
	failedRun, err := r.Submit(ctx, id, "initial-key", "hello")
	if err != nil {
		t.Fatal(err)
	}
	<-entered
	if _, err = r.Schedule(ctx, id, Submission{Key: "steer-orphan", Prompt: "steer instruction", Steer: true}); err != nil {
		t.Fatal(err)
	}
	close(release)
	s := wait(t, r, id, "failed")
	if s.Session.Run != failedRun {
		t.Fatalf("run mismatch %s != %s", s.Session.Run, failedRun)
	}
	for _, runFilter := range []string{failedRun, "next-run-id", ""} {
		items, err := r.QueuedInput(ctx, id, QueueRequest{Action: "list", Run: runFilter})
		if err != nil || !hasQueueKey(items, "steer-orphan") {
			t.Fatalf("list run=%q missing detached steer: %+v err=%v", runFilter, items, err)
		}
	}
	taken, err := r.QueuedInput(ctx, id, QueueRequest{Action: "take", Key: "steer-orphan", Run: "unrelated-run"})
	if err != nil || len(taken) != 1 || taken[0].Prompt != "steer instruction" {
		t.Fatalf("take detached by key failed: %+v %v", taken, err)
	}
	if items, _ := r.QueuedInput(ctx, id, QueueRequest{Action: "list"}); len(items) != 0 {
		t.Fatalf("taken detached item still listed: %+v", items)
	}
}

func TestSteeringNextRunClaimsDetachedRows(t *testing.T) {
	c := config(t)
	entered := make(chan struct{})
	release := make(chan struct{})
	defer closeOnceSignal(release)
	c.Models["test-model"] = modelEndpointFunc(func(ctx context.Context, req ai.TranscriptContext, opts ai.StreamOptions) (ai.AssistantMessage, error) {
		last := ai.MessageText(req.Messages[len(req.Messages)-1])
		if strings.Contains(last, "stranded user guidance") {
			return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{ai.TextBlock("used guidance")}, StopReason: ai.StopStop}, nil
		}
		if last == "first" {
			close(entered)
			<-release
			return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{}, StopReason: ai.StopStop}, errors.New("fatal non-retryable failure")
		}
		return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{ai.TextBlock("done")}, StopReason: ai.StopStop}, nil
	})
	r := start(t, c)
	defer r.Close()
	id := session(t, r)
	ctx := t.Context()
	failedRun, err := r.Submit(ctx, id, "k1", "first")
	if err != nil {
		t.Fatal(err)
	}
	<-entered
	if _, err := r.Schedule(ctx, id, Submission{Key: "detached-steer", Prompt: "stranded user guidance", Steer: true}); err != nil {
		t.Fatal(err)
	}
	close(release)
	wait(t, r, id, "failed")

	newRun, err := r.Submit(ctx, id, "k2", "fresh prompt")
	if err != nil || newRun == failedRun {
		t.Fatalf("submit new run: %s %v", newRun, err)
	}
	s2 := wait(t, r, id, "completed")
	sawSteer := false
	for _, e := range s2.Entries {
		if e.Message.GetRole() == "user" && ai.MessageText(e.Message) == "stranded user guidance" {
			sawSteer = true
		}
	}
	if !sawSteer {
		t.Fatalf("detached steering not delivered into model context: %+v", s2.Entries)
	}
	var consumed int
	var owner string
	if err := r.db.QueryRow("SELECT consumed, coalesce(run,'') FROM steering WHERE session=? AND key='detached-steer'", id).Scan(&consumed, &owner); err != nil || consumed != 1 || owner != newRun {
		t.Fatalf("steering not claimed by new run: consumed=%d owner=%s err=%v", consumed, owner, err)
	}
	if got, err := r.Submit(ctx, id, "detached-steer", "stranded user guidance"); err != nil || got != newRun {
		t.Fatalf("retry of consumed steer: got=%s want=%s err=%v", got, newRun, err)
	}
}

func TestSteeringDetachedResubmitIdleAndActive(t *testing.T) {
	c := config(t)
	entered := make(chan struct{})
	release := make(chan struct{})
	secondStarted := make(chan struct{}, 1)
	releaseSecond := make(chan struct{})
	defer closeOnceSignal(release)
	defer closeOnceSignal(releaseSecond)
	var calls atomic.Int32
	c.Models["test-model"] = modelEndpointFunc(func(ctx context.Context, req ai.TranscriptContext, opts ai.StreamOptions) (ai.AssistantMessage, error) {
		n := calls.Add(1)
		switch n {
		case 1:
			close(entered)
			<-release
			return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{}, StopReason: ai.StopStop}, errors.New("fatal non-retryable failure")
		case 2:
			time.Sleep(150 * time.Millisecond)
			return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{ai.TextBlock("idle resubmit done")}, StopReason: ai.StopStop}, nil
		default:
			select {
			case secondStarted <- struct{}{}:
			default:
			}
			<-releaseSecond
			return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{ai.TextBlock("active run saw messages")}, StopReason: ai.StopStop}, nil
		}
	})
	r := start(t, c)
	defer r.Close()
	id := session(t, r)
	ctx := t.Context()
	failedRun, err := r.Submit(ctx, id, "p1", "fail first")
	if err != nil {
		t.Fatal(err)
	}
	<-entered
	if _, err := r.Schedule(ctx, id, Submission{Key: "re-key", Prompt: "resubmit me", Steer: true}); err != nil {
		t.Fatal(err)
	}
	close(release)
	wait(t, r, id, "failed")

	liveRun, err := r.Submit(ctx, id, "re-key", "resubmit me")
	if err != nil || liveRun == failedRun || liveRun == "" {
		t.Fatalf("idle resubmit returned %s err=%v (dead=%s)", liveRun, err, failedRun)
	}
	if again, err := r.Submit(ctx, id, "re-key", "resubmit me"); err != nil || again != liveRun {
		t.Fatalf("live retry broke idempotency: %s vs %s (%v)", again, liveRun, err)
	}
	s := wait(t, r, id, "completed")
	if s.Session.Run != liveRun {
		t.Fatalf("completed run %s want %s", s.Session.Run, liveRun)
	}

	// Insert a detached steering row, then start an active run and resubmit the key into it.
	activeRun, err := r.Submit(ctx, id, "p4", "fourth prompt")
	if err != nil {
		t.Fatal(err)
	}
	<-secondStarted
	if err := r.tx(ctx, func(tx *sql.Tx) error {
		_, e := tx.Exec("INSERT INTO steering(session,key,run,prompt) VALUES(?,?,NULL,?)", id, "active-key", "active steer body")
		return e
	}); err != nil {
		t.Fatal(err)
	}
	gotRun, err := r.Schedule(ctx, id, Submission{Key: "active-key", Prompt: "active steer body", Steer: true})
	if err != nil || gotRun != activeRun {
		t.Fatalf("resubmit while active returned %s want %s err=%v", gotRun, activeRun, err)
	}
	var rowRun string
	var rowConsumed int
	if err := r.db.QueryRow("SELECT coalesce(run,''),consumed FROM steering WHERE session=? AND key='active-key'", id).Scan(&rowRun, &rowConsumed); err != nil || rowRun != activeRun || rowConsumed != 0 {
		t.Fatalf("steering not re-attached: rowRun=%s consumed=%d err=%v", rowRun, rowConsumed, err)
	}
	close(releaseSecond)
	wait(t, r, id, "completed")
}

func TestSteeringAbortDetachAndRecall(t *testing.T) {
	c := config(t)
	started := make(chan struct{})
	c.Models["test-model"] = modelEndpointFunc(func(ctx context.Context, req ai.TranscriptContext, opts ai.StreamOptions) (ai.AssistantMessage, error) {
		select {
		case started <- struct{}{}:
		default:
		}
		<-ctx.Done()
		return ai.AssistantMessage{Role: "assistant", Content: []ai.ContentBlock{}, StopReason: ai.StopStop}, ctx.Err()
	})
	r := start(t, c)
	defer r.Close()
	id := session(t, r)
	ctx := t.Context()
	runID, err := r.Submit(ctx, id, "k1", "long task")
	if err != nil {
		t.Fatal(err)
	}
	<-started
	for _, key := range []string{"sa", "sb"} {
		if _, err := r.Schedule(ctx, id, Submission{Key: key, Prompt: "prompt " + key, Steer: true}); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.tx(ctx, func(tx *sql.Tx) error {
		j := job{Run: runID, Session: id}
		if e := notifyParent(tx, j, "child:c1", "internal child"); e != nil {
			return e
		}
		return notifyParent(tx, j, "process:p1", "internal proc")
	}); err != nil {
		t.Fatal(err)
	}
	before, err := r.QueuedInput(ctx, id, QueueRequest{Action: "take", Key: "sa", Run: runID})
	if err != nil || len(before) != 1 || before[0].Prompt != "prompt sa" {
		t.Fatalf("pre-abort take: %+v %v", before, err)
	}
	if err := r.Abort(ctx, runID); err != nil {
		t.Fatal(err)
	}
	wait(t, r, id, "cancelled")
	items, err := r.QueuedInput(ctx, id, QueueRequest{Action: "list", Run: runID})
	if err != nil || len(items) != 1 || items[0].Key != "sb" {
		t.Fatalf("post-abort list: %+v %v", items, err)
	}
	after, err := r.QueuedInput(ctx, id, QueueRequest{Action: "take", Key: "sb", Run: "different-run"})
	if err != nil || len(after) != 1 || after[0].Key != "sb" {
		t.Fatalf("post-abort take by key with new Run: %+v %v", after, err)
	}
	var internalDetached, internalLeft int
	r.db.QueryRow("SELECT count(*) FROM steering WHERE session=? AND run IS NULL", id).Scan(&internalDetached)
	r.db.QueryRow("SELECT count(*) FROM steering WHERE session=? AND consumed=0 AND (key GLOB 'child:*' OR key GLOB 'process:*')", id).Scan(&internalLeft)
	if internalDetached != 0 || internalLeft != 2 {
		t.Fatalf("internal steering touched: detached=%d left=%d", internalDetached, internalLeft)
	}
}

func TestQueuedInputBatchBudgetRecall(t *testing.T) {
	r, err := Open(Config{Path: ":memory:"})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	ctx := t.Context()
	if err := r.tx(ctx, func(tx *sql.Tx) error {
		_, e := tx.Exec(`INSERT INTO workspace(id,root) VALUES('w','root');
 INSERT INTO session(id,workspace,title,model) VALUES('s','w','t','m');
 INSERT INTO run(id,session,key,prompt,status) VALUES('r','s','busy','busy','running')`)
		return e
	}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		if _, err := r.Schedule(ctx, "s", Submission{Key: fmt.Sprintf("img-%d", i), Prompt: fmt.Sprintf("m%d", i), Images: []ai.ImageContent{ai.ImageContent{Type: "image", Data: "AQ==", MimeType: "image/png"}, ai.ImageContent{Type: "image", Data: "AQ==", MimeType: "image/png"}}}); err != nil {
			t.Fatal(err)
		}
	}
	var batches [][]string
	for {
		items, err := r.QueuedInput(ctx, "s", QueueRequest{Action: "take", Run: "r"})
		if err != nil {
			t.Fatalf("batch take returned error: %v", err)
		}
		if len(items) == 0 {
			break
		}
		var keys []string
		for _, m := range items {
			keys = append(keys, m.Key)
		}
		batches = append(batches, keys)
	}
	if len(batches) != 3 || len(batches[0]) != 2 || len(batches[1]) != 2 || len(batches[2]) != 1 ||
		batches[0][0] != "img-0" || batches[2][0] != "img-4" {
		t.Fatalf("unexpected batches: %+v", batches)
	}

	for i := 0; i < 4; i++ {
		if _, err := r.db.Exec("INSERT INTO inbox(id,session,key,prompt,wake) VALUES(?,?,?,?,0)", fmt.Sprintf("t%d", i), "s", fmt.Sprintf("txt-%d", i), strings.Repeat("x", 50<<10)); err != nil {
			t.Fatal(err)
		}
	}
	first, err := r.QueuedInput(ctx, "s", QueueRequest{Action: "take", Run: "r"})
	if err != nil || len(first) != 2 || first[0].Key != "txt-0" || first[1].Key != "txt-1" {
		t.Fatalf("text budget first take: %+v err=%v", first, err)
	}
	second, err := r.QueuedInput(ctx, "s", QueueRequest{Action: "take", Run: "r"})
	if err != nil || len(second) != 2 || second[0].Key != "txt-2" || second[1].Key != "txt-3" {
		t.Fatalf("text budget second take: len=%d err=%v", len(second), err)
	}
	rest, err := r.QueuedInput(ctx, "s", QueueRequest{Action: "take"})
	if err != nil || len(rest) != 0 {
		t.Fatalf("expected empty queue: %+v %v", rest, err)
	}

	if _, err := r.db.Exec("INSERT INTO inbox(id,session,key,prompt,wake) VALUES('big','s','big',?,0)", strings.Repeat("y", 140<<10)); err != nil {
		t.Fatal(err)
	}
	one, err := r.QueuedInput(ctx, "s", QueueRequest{Action: "take", Key: "big"})
	if err != nil || len(one) != 1 || len(one[0].Prompt) != 140<<10 {
		t.Fatalf("oversized single take: len=%d err=%v", len(one), err)
	}
	if err := r.tx(ctx, func(tx *sql.Tx) error {
		_, e := tx.Exec(`INSERT INTO steering(session,key,run,prompt) VALUES('s','dup',NULL,'steer text');
 INSERT INTO inbox(id,session,key,prompt,wake) VALUES('inbox-dup','s','dup','inbox text',0)`)
		return e
	}); err != nil {
		t.Fatal(err)
	}
	dup, err := r.QueuedInput(ctx, "s", QueueRequest{Action: "take", Key: "dup", Run: "r"})
	if err != nil || len(dup) != 1 {
		t.Fatalf("take dup: %+v %v", dup, err)
	}
	var left int
	r.db.QueryRow("SELECT (SELECT count(*) FROM steering WHERE key='dup')+(SELECT count(*) FROM inbox WHERE key='dup')").Scan(&left)
	if left != 1 {
		t.Fatalf("key collision take removed wrong number of rows: left=%d", left)
	}
}

func TestTemplatesReadAllBatches(t *testing.T) {
	c := config(t)
	wsDir := filepath.Join(c.Roots["w"], ".brus", "prompts")
	globalBase := t.TempDir()
	gDir := filepath.Join(globalBase, "prompts")
	for _, d := range []string{wsDir, gDir} {
		if err := os.MkdirAll(d, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 600; i++ {
		name := fmt.Sprintf("p%03d.md", i)
		if err := os.WriteFile(filepath.Join(wsDir, name), []byte("body "+name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(gDir, "p000.md"), []byte("global body"), 0600); err != nil {
		t.Fatal(err)
	}
	c.ConfigPath = filepath.Join(globalBase, "config.json")
	r := start(t, c)
	defer r.Close()
	templates := r.promptTemplates()
	count := 0
	firstP000 := ""
	for _, tpl := range templates {
		if tpl.Name == "p000" && firstP000 == "" {
			firstP000 = tpl.Body
		}
		if strings.HasPrefix(tpl.Name, "p") && tpl.Workspace == "w" {
			count++
		}
	}
	if count != 600 {
		t.Fatalf("got %d workspace templates, want 600", count)
	}
	if firstP000 != "body p000.md" {
		t.Fatalf("workspace precedence broken: %q", firstP000)
	}
}

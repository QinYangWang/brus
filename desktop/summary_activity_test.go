package desktop

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/client"
	"github.com/QinYangWang/brus/components/theme"
	"github.com/QinYangWang/brus/durable"
	"github.com/QinYangWang/brus/tools"
	"github.com/egoist/mygo/ui"
)

func TestSummaryActivityLifecycle(t *testing.T) {
	stream := func(ctx context.Context, _ ai.Model, q ai.TranscriptContext, _ ai.StreamOptions) *ai.AssistantEventStream {
		m := ai.AssistantMessage{Role: "assistant", StopReason: ai.StopStop, Content: []ai.ContentBlock{ai.TextBlock("done")}}
		switch ai.MessageText(q.Messages[len(q.Messages)-1]) {
		case "start":
			m.StopReason = ai.StopToolUse
			m.Content = []ai.ContentBlock{callMsg("agent", "delegate", `{"prompt":"Check retries","background":true}`), callMsg("job", "bash", `{"command":"sleep 60","background":true}`)}
		case "Check retries":
			<-ctx.Done()
			return ai.NewImmediateAssistantStream(m, ctx.Err())
		}
		return ai.NewImmediateAssistantStream(m, nil)
	}
	ts := tools.Builtins(tools.Options{})
	ts["delegate"] = tools.Delegate()
	r, err := durable.Open(durable.Config{Path: ":memory:", Roots: map[string]string{"demo": t.TempDir()}, Tools: ts, Workers: 4, Models: map[string]durable.ModelEndpoint{"test": {Model: ai.Model{ID: "test", API: ai.APIOpenAICompletions}, Stream: stream}}})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	id, err := r.Create(ctx, durable.Session{Workspace: "demo", Model: "test", Mode: "trust"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.Fork(ctx, id, "Ordinary fork"); err != nil {
		t.Fatal(err)
	}
	queue := make(chan func(), 128)
	a := &app{lang: 1, c: r, ctx: ctx, summaryOpen: true, chosen: true, dispatch: func(fn func()) {
		select {
		case queue <- fn:
		case <-ctx.Done():
		}
	}}
	v := ui.NewTester(a.summaryPanel, 336, 960)
	v.Frame()
	a.load(id, "", nil)
	drainQueueUntil(t, v, queue, func() bool { return a.snap.Session.ID == id })
	run, err := r.Submit(ctx, id, "first", "start")
	if err != nil {
		t.Fatal(err)
	}
	drainQueueUntil(t, v, queue, func() bool { return v.HasText("Check retries") && v.HasText("sleep 60") })
	if v.HasText("Ordinary fork") || !v.HasText("Running") || v.HasText("Commit all") {
		t.Fatal(v.Texts())
	}
	if err = v.Click("Stop Check retries"); err != nil {
		t.Fatal(err, v.Texts())
	}
	drainQueueUntil(t, v, queue, func() bool { return v.HasText("Stopped") })
	if a.snap.Session.ID != id || a.snap.Session.Run != run || a.snap.Session.Status != "running" || a.snap.Processes[0].Status != "running" {
		t.Fatal(a.snap.Session, a.snap.Processes)
	}
	if err = v.Click("Stop sleep 60"); err != nil {
		t.Fatal(err, v.Texts())
	}
	drainQueueUntil(t, v, queue, func() bool { return a.snap.Session.Status == "completed" && a.snap.Processes[0].Status == "stopped" })
	for _, label := range []string{"Stop Check retries", "Stop sleep 60"} {
		if _, ok := v.Find(label); ok {
			t.Fatalf("stale stop button %s", label)
		}
	}
	if _, err = r.Submit(ctx, id, "second", "another turn"); err != nil {
		t.Fatal(err)
	}
	drainQueueUntil(t, v, queue, func() bool { return a.snap.Session.Run != run && a.snap.Session.Status == "completed" })
	if !v.HasText("sleep 60") || !v.HasText("Check retries") || v.HasText("Ordinary fork") {
		t.Fatal(v.Texts())
	}
	if err = v.Click("Check retries"); err != nil {
		t.Fatal(err)
	}
	drainQueueUntil(t, v, queue, func() bool { return a.snap.Session.Parent == id })
	if a.snap.Session.Status != "cancelled" || v.HasText("sleep 60") || len(a.snap.Entries) == 0 || ai.MessageText(a.snap.Entries[0].Message) != "Check retries" {
		t.Fatal(a.snap.Session, v.Texts())
	}
}

func TestSummaryCommitWorkingTree(t *testing.T) {
	root := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v %s %v", args, out, err)
		}
		return strings.TrimSpace(string(out))
	}
	write := func(path, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, path), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-b", "main")
	git("config", "user.email", "test@example.com")
	git("config", "user.name", "Test")
	git("config", "commit.gpgSign", "false")
	write("tracked", "old\nkeep\n")
	git("add", ".")
	git("commit", "-m", "initial")
	write("tracked", "new\nkeep\n")
	git("add", "tracked")
	write("tracked", "new\nkeep\nextra\n")
	write("new", "one\ntwo\n")
	r, err := durable.Open(durable.Config{Path: ":memory:", Roots: map[string]string{"demo": root}})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	a := &app{lang: 1, c: r, summaryOpen: true, snap: durable.Snapshot{Session: durable.Session{ID: "conversation", Workspace: "demo"}}}
	v := ui.NewTester(a.summaryPanel, 336, 900)
	v.Frame()
	for _, label := range []string{"main", "+4", "−1", "Commit all"} {
		if !v.HasText(label) {
			t.Fatalf("missing %s in %v", label, v.Texts())
		}
	}
	if err := v.Click("Commit message"); err != nil {
		t.Fatal(err)
	}
	v.Type("summary commit")
	v.Frame()
	if err := v.Click("Commit all"); err != nil {
		t.Fatal(err, v.Texts())
	}
	v.Frame()
	if git("log", "-1", "--format=%s") != "summary commit" || git("status", "--porcelain") != "" || !v.HasText("No uncommitted changes") || !v.HasText("Committed "+git("rev-parse", "HEAD")[:8]) {
		t.Fatal(v.Texts())
	}
	write("new", "one\n")
	if err := v.Click("Refresh files"); err != nil {
		t.Fatal(err, v.Texts())
	}
	v.Frame()
	if !v.HasText("−1") {
		t.Fatal(v.Texts())
	}
}

type summaryPreviewClient struct {
	*gitClientAdapter
	client.ProcessClient
}

func TestSummaryActivityPreview(t *testing.T) {
	saveDesktopPreview(t, "session-summary", func() *ui.Tester {
		a := seedSubagentFlowApp()
		a.summaryOpen = true
		a.sessions[1].Title = "Child · 检查重试策略"
		a.sessions[2].Title = "Child · 核对缓存键"
		a.snap.Session.Status = "running"
		a.snap.Usage = ai.Usage{Input: 12400, Output: 1850, CachedInput: 3400}
		a.snap.Processes = []durable.Process{{ID: "one", Command: "go test -race ./...", Status: "running"}, {ID: "two", Command: "go vet ./...", Status: "completed"}}
		a.c = &summaryPreviewClient{gitClientAdapter: &gitClientAdapter{fakeGitClient: &fakeGitClient{st: durable.GitStatus{IsRepo: true, Branch: "main", Files: []durable.GitFileChange{{Path: "main.go", Added: 109, Deleted: 1}}}}}}
		return ui.NewTester(func() { theme.Apply(theme.Light); a.summaryPanel() }, 336, 860)
	})
}

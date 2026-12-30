package desktop

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/client"
	"github.com/QinYangWang/brus/durable"
	"github.com/egoist/mygo/ui"
)

func runningTestApp() *app {
	a := &app{host: "Local", chosen: true, lang: 1}
	a.info = durable.Info{Workspaces: []string{"brus"}, Models: []string{"m1"}}
	a.sessions = []durable.Session{{
		ID: "s1", Workspace: "brus", Title: "Running task",
		Status: "running", Run: "r2", Model: "m1",
	}}
	a.snap = durable.Snapshot{Session: a.sessions[0]}
	return a
}

func TestProjectTrailingButtonsStayStableWhileStreaming(t *testing.T) {
	a := runningTestApp()
	v := ui.NewTester(a.view, 1240, 820)
	for range 4 {
		v.Frame()
	}
	if err := v.Hover("brus"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	for i := 0; i < 10; i++ {
		before := v.Stats()
		a.syncState()
		v.Frame()
		after := v.Stats()
		if made := after.Made - before.Made; made > 0 {
			t.Fatalf("frame %d: sidebar state sync rebuilt %d elements", i, made)
		}
	}

	if err := v.Hover("New chat brus"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	r0, ok := v.Find("New chat brus")
	if !ok {
		t.Fatal("hover trailing new chat button missing")
	}
	for i := 0; i < 10; i++ {
		a.snap.Partial += "tok "
		setSig(a.partialSig, a.snap.Partial)
		a.syncState()
		v.Frame()
		r, ok := v.Find("New chat brus")
		if !ok || r != r0 {
			t.Fatalf("frame %d: trailing button moved or unmounted: ok=%v r=%+v want %+v", i, ok, r, r0)
		}
	}
}

func TestStreamOutputKeepsFlowingWithSummaryPanelOpen(t *testing.T) {
	for _, tc := range []struct {
		name      string
		withOld   bool
		summaryUp bool
	}{
		{"emptyEntries_summaryClosed", false, false},
		{"emptyEntries_summaryOpen", false, true},
		{"oldRunEntries_summaryClosed", true, false},
		{"oldRunEntries_summaryOpen", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := runningTestApp()
			if tc.withOld {
				a.snap.Entries = []durable.Entry{
					{ID: 1, RunID: "r1", Created: 1700000000, Message: ai.Message{Role: "user", Content: "old q"}},
					{ID: 2, RunID: "r1", Created: 1700000001, Message: ai.Message{Role: "assistant", Content: "old answer"}},
				}
			}
			a.summaryOpen = tc.summaryUp
			v := ui.NewTester(a.view, 1240, 820)
			for range 5 {
				v.Frame()
			}

			// Push deltas through partialSig without calling syncState/bump:
			// live streaming must not depend on coarse rev bumps.
			for i := 0; i < 6; i++ {
				a.snap.Partial += fmt.Sprintf("chunk%d ", i)
				setSig(a.partialSig, a.snap.Partial)
				v.Frame()
				v.Advance(50 * time.Millisecond)
				v.Frame()
			}
			if tc.summaryUp {
				a.toggleSummary()
				a.bump()
				v.Frame()
			} else if !a.summaryOpen {
				a.toggleSummary()
				a.bump()
				v.Frame()
			}
			for i := 6; i < 16; i++ {
				a.snap.Partial += fmt.Sprintf("chunk%d ", i)
				setSig(a.partialSig, a.snap.Partial)
				v.Frame()
				v.Advance(50 * time.Millisecond)
				v.Frame()
			}
			v.Advance(time.Second)
			v.Frame()

			joined := strings.Join(v.Texts(), " ")
			if !strings.Contains(joined, "chunk15") {
				t.Fatalf("latest streamed token chunk15 missing with summary open: %v", v.Texts())
			}
		})
	}
}

type stubRootsClient struct {
	client.Client
	roots map[string]string
}

func (s stubRootsClient) WorkspaceRoots() map[string]string { return s.roots }

func TestFileReferencePickerAddsBoundedAttachments(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "hello.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	big1 := strings.Repeat("a", 100<<10)
	big2 := strings.Repeat("b", 40<<10)
	if err := os.WriteFile(filepath.Join(dir, "big1.txt"), []byte(big1), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "big2.txt"), []byte(big2), 0o644); err != nil {
		t.Fatal(err)
	}

	a := &app{
		host: "Local", chosen: true, lang: 1,
		c:    stubRootsClient{roots: map[string]string{"ws1": dir}},
		info: durable.Info{Workspaces: []string{"ws1"}, Models: []string{"m1"}},
	}
	a.snap = durable.Snapshot{Session: durable.Session{ID: "s1", Workspace: "ws1", Status: "idle"}}
	v := ui.NewTester(a.view, 1240, 820)
	v.Frame()
	v.Frame()

	pick := func(name string) {
		t.Helper()
		if err := v.Click(testTr(a, "fileRefTrigger")); err != nil {
			t.Fatal(err)
		}
		v.Frame()
		if err := v.Click(name); err != nil {
			t.Fatal(err)
		}
		v.Frame()
		v.Frame()
	}

	pick("hello.go")
	if len(a.files) != 1 || a.files[0].name != "hello.go" || a.files[0].body != "package main\n" {
		t.Fatalf("referenced file not added as attachment: %+v", a.files)
	}
	// Re-picking the same file must not duplicate it.
	pick("hello.go")
	if len(a.files) != 1 {
		t.Fatalf("duplicate file reference added twice: %d", len(a.files))
	}

	pick("big1.txt")
	pick("big2.txt")
	used := 0
	for _, f := range a.files {
		used += len(f.body) + len(f.name) + 1
	}
	if used > maxPromptBytes {
		t.Fatalf("referenced attachments exceeded 128 KiB budget: %d", used)
	}
	if _, err := promptText("hi", a.files); err != nil {
		t.Fatalf("promptText with referenced attachments failed: %v", err)
	}
}

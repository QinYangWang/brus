package desktop

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/QinYangWang/brus/client"
	"github.com/QinYangWang/brus/durable"
	"github.com/egoist/mygo/ui"
)

func newDraftTestApp(t *testing.T, prefPath, host string) *app {
	t.Helper()
	a := &app{
		host:             host,
		preferencesState: preferencesState{path: prefPath},
		info:             durable.Info{Workspaces: []string{"demo", "other"}, Models: []string{"m1"}},
		sessions: []durable.Session{
			{ID: "s1", Workspace: "demo", Model: "m1"},
			{ID: "s2", Workspace: "demo", Model: "m1"},
		},
	}
	a.restoreDrafts()
	a.init()
	t.Cleanup(func() { waitDraftsIdle(t, a) })
	return a
}

func readDraftDiskMap(t *testing.T, prefPath string) (map[string]string, string) {
	t.Helper()
	p := filepath.Join(filepath.Dir(prefPath), "drafts.json")
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("read drafts file: %v", err)
	}
	var m map[string]string
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("drafts file is not map[string]string: %v (%s)", err, raw)
	}
	return m, string(raw)
}

func waitDraftsIdle(t *testing.T, a *app) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !a.draftStore.idle() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
}

func TestDraftsPersistAcrossRestart(t *testing.T) {
	prefPath := filepath.Join(t.TempDir(), "brus", "preferences.json")
	a := newDraftTestApp(t, prefPath, "Local")
	a.openSession("s1")
	img := []byte{0xde, 0xad, 0xbe, 0xef, 1, 2, 3}
	a.input = "draft for session one"
	a.files = []attachment{{name: "notes.txt", body: "file body secret"}}
	a.images = []imageAttachment{{name: "pic.png", data: img}}
	a.rememberDraft(a.currentDraftLocation())
	a.draftStore.flushSync()

	p := filepath.Join(filepath.Dir(prefPath), "drafts.json")
	info, err := os.Stat(p)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("drafts.json permissions = %v, err=%v", info, err)
	}
	m, raw := readDraftDiskMap(t, prefPath)
	if m["Local|s1"] != "draft for session one" {
		t.Fatalf("unexpected persisted map: %v", m)
	}
	b64 := base64.StdEncoding.EncodeToString(img)
	if strings.Contains(raw, b64) || strings.Contains(raw, "file body secret") {
		t.Fatalf("drafts.json leaked attachment payloads: %s", raw)
	}

	b := newDraftTestApp(t, prefPath, "Local")
	b.openSession("s1")
	if b.input != "draft for session one" || b.inputSig.Peek() != "draft for session one" {
		t.Fatalf("restart did not restore session draft: input=%q sig=%q", b.input, b.inputSig.Peek())
	}
}

func TestDraftInputWatcherPersistsTyping(t *testing.T) {
	prefPath := filepath.Join(t.TempDir(), "brus", "preferences.json")
	a := newDraftTestApp(t, prefPath, "Local")
	a.openSession("s1")
	v := ui.NewTester(a.view, 1100, 760)
	v.Frame()
	a.inputSig.Set("typed by user")
	v.Frame()
	if a.draftFor(navLocation{session: "s1"}).input != "typed by user" {
		t.Fatalf("input watcher did not store draft: %+v", a.drafts)
	}
	waitDraftsIdle(t, a)
	m, _ := readDraftDiskMap(t, prefPath)
	if m["Local|s1"] != "typed by user" {
		t.Fatalf("typed draft not written to disk: %v", m)
	}
}

func TestDraftsSessionSwitchAndHistoryPreserveDrafts(t *testing.T) {
	prefPath := filepath.Join(t.TempDir(), "brus", "preferences.json")
	a := newDraftTestApp(t, prefPath, "Local")
	a.openSession("s1")
	a.input = "draft one"
	setSig(a.inputSig, a.input)
	a.openSession("s2")
	if a.input != "" || a.inputSig.Peek() != "" {
		t.Fatalf("switch to s2 leaked s1 draft: %q", a.input)
	}
	a.input = "draft two"
	setSig(a.inputSig, a.input)
	a.openSession("s1")
	if a.input != "draft one" {
		t.Fatalf("returning to s1 lost draft: %q", a.input)
	}
	a.openSession("s2")
	if a.input != "draft two" {
		t.Fatalf("switching back to s2 lost draft: %q", a.input)
	}
	a.goBack()
	if a.input != "draft one" {
		t.Fatalf("goBack lost draft: %q", a.input)
	}

	fresh := &app{host: "Local", chosen: true, info: durable.Info{Workspaces: []string{"demo"}}, preferencesState: preferencesState{path: filepath.Join(t.TempDir(), "preferences.json")}}
	fresh.restoreDrafts()
	fresh.init()
	t.Cleanup(func() { waitDraftsIdle(t, fresh) })
	fresh.chosen = true
	fresh.input = "new chat draft"
	fresh.rememberDraft(fresh.location())
	fresh.openSession("s1")
	if fresh.input != "" {
		t.Fatalf("opening session leaked fresh draft: %q", fresh.input)
	}
	fresh.goBack()
	if fresh.input != "new chat draft" {
		t.Fatalf("returning to fresh chat lost draft: %q", fresh.input)
	}
	fresh.newChat()
	if fresh.input != "" {
		t.Fatalf("explicit newChat should start clean: %q", fresh.input)
	}
}

func TestDraftsClearedAfterSend(t *testing.T) {
	prefPath := filepath.Join(t.TempDir(), "brus", "preferences.json")
	a := newDraftTestApp(t, prefPath, "Local")
	a.openSession("s1")
	a.input = "about to send"
	a.rememberDraft(a.currentDraftLocation())
	a.flushDrafts()
	if m, _ := readDraftDiskMap(t, prefPath); m["Local|s1"] == "" {
		t.Fatal("expected draft on disk before send")
	}
	a.clearDraft()
	if a.input != "" || a.inputSig.Peek() != "" || a.draftFor(navLocation{session: "s1"}).input != "" {
		t.Fatalf("clearDraft left draft in memory: %q", a.input)
	}
	if m, _ := readDraftDiskMap(t, prefPath); m["Local|s1"] != "" {
		t.Fatalf("clearDraft left draft on disk: %v", m)
	}
}

func TestDraftsRemoteTargetIsolation(t *testing.T) {
	prefPath := filepath.Join(t.TempDir(), "brus", "preferences.json")
	a := newDraftTestApp(t, prefPath, "Local")
	a.openSession("s1")
	a.input = "local session draft"
	a.rememberDraft(a.currentDraftLocation())

	a.switchTarget(Target{Name: "Remote", Client: nil})
	if a.input != "" {
		t.Fatalf("switchTarget leaked local draft into remote composer: %q", a.input)
	}
	if m, _ := readDraftDiskMap(t, prefPath); m["Local|s1"] != "local session draft" {
		t.Fatalf("switchTarget wiped local draft from disk: %v", m)
	}
	a.openSession("s1")
	a.input = "remote session draft"
	a.rememberDraft(a.currentDraftLocation())

	// Fresh draft on Remote
	a.info.Workspaces = []string{"demo", "other"}
	a.applyLocation(navLocation{fresh: true}, draftState{})
	a.input = "remote fresh draft"
	a.rememberDraft(a.location())

	a.switchTarget(Target{Name: "Local", Client: nil})
	a.openSession("s1")
	if a.input != "local session draft" {
		t.Fatalf("switching back to Local did not restore local draft: %q", a.input)
	}
	m, _ := readDraftDiskMap(t, prefPath)
	if m["Local|s1"] != "local session draft" || m["Remote|s1"] != "remote session draft" {
		t.Fatalf("host-prefixed keys missing or collided: %v", m)
	}
	if m["Remote|new|demo"] != "remote fresh draft" {
		t.Fatalf("remote fresh workspace draft key missing: %v", m)
	}
}

func TestDraftsCorruptFileTolerance(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "brus")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	prefPath := filepath.Join(dir, "preferences.json")
	if err := os.WriteFile(filepath.Join(dir, "drafts.json"), []byte("{broken json"), 0o600); err != nil {
		t.Fatal(err)
	}
	a := newDraftTestApp(t, prefPath, "Local")
	a.openSession("s1")
	if a.input != "" {
		t.Fatalf("corrupt file produced input: %q", a.input)
	}
	a.input = "after corruption"
	a.rememberDraft(a.currentDraftLocation())
	a.flushDrafts()
	if m, _ := readDraftDiskMap(t, prefPath); m["Local|s1"] != "after corruption" {
		t.Fatalf("save after corruption failed: %v", m)
	}
}

func TestDraftsCapsAndPermissions(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "brus")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "drafts.json")
	oversized := map[string]string{}
	for i := 0; i < maxPersistedDrafts+25; i++ {
		oversized[strings.Repeat("k", i+1)] = "v"
	}
	raw, _ := json.Marshal(oversized)
	if err := os.WriteFile(p, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	prefPath := filepath.Join(dir, "preferences.json")
	a := newDraftTestApp(t, prefPath, "Local")
	a.draftStore.mu.Lock()
	count := len(a.draftStore.data)
	a.draftStore.mu.Unlock()
	if count != maxPersistedDrafts {
		t.Fatalf("loaded draft count = %d, want %d", count, maxPersistedDrafts)
	}
	a.openSession("s1")
	longText := strings.Repeat("é", maxDraftTextBytes) // 2 bytes per rune
	a.input = longText
	a.rememberDraft(a.currentDraftLocation())
	a.draftStore.flushSync()
	got := a.draftStore.get("Local|s1")
	if len(got) > maxDraftTextBytes || !utf8.ValidString(got) {
		t.Fatalf("draft text not safely capped: bytes=%d valid=%v", len(got), utf8.ValidString(got))
	}
	info, err := os.Stat(p)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("drafts.json perm = %v err=%v, want 0600", info, err)
	}
}

type draftQueueClient struct {
	client.Client
	messages []durable.Submission
}

func (c *draftQueueClient) QueuedInput(context.Context, string, durable.QueueRequest) ([]durable.Submission, error) {
	return c.messages, nil
}

func (c *draftQueueClient) Abort(context.Context, string) error { return nil }

func TestStopAndRecallPersistsDraft(t *testing.T) {
	prefPath := filepath.Join(t.TempDir(), "brus", "preferences.json")
	backend := &draftQueueClient{messages: []durable.Submission{{Prompt: "recalled instruction"}}}
	a := newDraftTestApp(t, prefPath, "Local")
	a.c = backend
	a.ctx = t.Context()
	a.snap = durable.Snapshot{Session: durable.Session{ID: "s1", Run: "run-1", Status: "running"}}
	a.stopAndRecall()
	if !strings.Contains(a.input, "recalled instruction") {
		t.Fatalf("recall did not restore input: %q", a.input)
	}
	a.draftStore.flushSync()
	b := newDraftTestApp(t, prefPath, "Local")
	b.openSession("s1")
	if !strings.Contains(b.input, "recalled instruction") {
		t.Fatalf("recalled draft not persisted across restart: %q", b.input)
	}
}

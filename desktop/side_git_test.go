package desktop

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/client"
	"github.com/QinYangWang/brus/components/theme"
	"github.com/QinYangWang/brus/durable"
	"github.com/QinYangWang/brus/internal/testutil"
	"github.com/QinYangWang/brus/tools"
	"github.com/egoist/mygo/ui"
)

type fakeGitClient struct {
	mu         sync.Mutex
	st         durable.GitStatus
	diffs      map[string]durable.GitFileChange
	files      map[string]string
	binFiles   map[string]bool
	commit     durable.GitCommitResult
	gotReq     durable.GitCommitRequest
	gotWS      string
	statusHits int
	diffHits   int
	readHits   int
	enteredCh  chan struct{}
	blockCh    chan struct{}
}

func (f *fakeGitClient) WorkspaceGitStatus(ctx context.Context, ws string) (durable.GitStatus, error) {
	f.mu.Lock()
	entered := f.enteredCh
	block := f.blockCh
	f.mu.Unlock()
	if entered != nil {
		select {
		case entered <- struct{}{}:
		default:
		}
	}
	if block != nil {
		select {
		case <-block:
		case <-ctx.Done():
			return durable.GitStatus{}, ctx.Err()
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.statusHits++
	f.gotWS = ws
	return f.st, nil
}

func (f *fakeGitClient) WorkspaceGitDiff(ctx context.Context, ws, path string) (durable.GitFileChange, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.diffHits++
	if f.diffs != nil {
		if fc, ok := f.diffs[path]; ok {
			return fc, nil
		}
	}
	for _, fc := range f.st.Files {
		if fc.Path == path {
			return fc, nil
		}
	}
	return durable.GitFileChange{}, fmt.Errorf("file not found: %s", path)
}

func (f *fakeGitClient) WorkspaceReadFile(ctx context.Context, ws, path string) (durable.WorkspaceFile, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.readHits++
	if f.binFiles != nil && f.binFiles[path] {
		return durable.WorkspaceFile{Path: path, Binary: true}, nil
	}
	if f.files != nil {
		if content, ok := f.files[path]; ok {
			return durable.WorkspaceFile{
				Path:    path,
				Content: content,
				Size:    int64(len(content)),
			}, nil
		}
	}
	if f.diffs != nil {
		if fc, ok := f.diffs[path]; ok && fc.Status != "D" {
			return durable.WorkspaceFile{
				Path:      fc.Path,
				Content:   fc.Proposed,
				Truncated: fc.Truncated,
				Binary:    fc.Binary,
				Size:      int64(len(fc.Proposed)),
			}, nil
		}
	}
	for _, fc := range f.st.Files {
		if fc.Path == path && fc.Status != "D" {
			return durable.WorkspaceFile{
				Path:      fc.Path,
				Content:   fc.Proposed,
				Truncated: fc.Truncated,
				Binary:    fc.Binary,
				Size:      int64(len(fc.Proposed)),
			}, nil
		}
	}
	return durable.WorkspaceFile{}, fmt.Errorf("file not found: %s", path)
}

func (f *fakeGitClient) WorkspaceGitCommit(ctx context.Context, ws string, req durable.GitCommitRequest) (durable.GitCommitResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.gotReq = req
	return f.commit, nil
}

func (f *fakeGitClient) lastCommit() (string, durable.GitCommitRequest) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.gotWS, f.gotReq
}

type gitClientAdapter struct {
	client.Client
	*fakeGitClient
}

func TestRightSidebarFileTreeDiffAndCommit(t *testing.T) {
	fc := &fakeGitClient{
		st: durable.GitStatus{
			IsRepo: true,
			Branch: "feature/sidebar",
			Tree:   []string{"src/app/main.go", "src/app/util.go", "README.md"},
			Files: []durable.GitFileChange{
				{Path: "src/app/main.go", Status: "M", Added: 1, Deleted: 1, Original: "package app\nold\n", Proposed: "package app\nnew\n"},
				{Path: "README.md", Status: "U", Added: 1, Original: "", Proposed: "# docs\n"},
			},
		},
		commit: durable.GitCommitResult{CommitSHA: "abcdef1234567890"},
	}
	queue := make(chan func(), 16)
	a := &app{
		host:     "Local",
		chosen:   true,
		c:        &gitClientAdapter{fakeGitClient: fc},
		sideOpen: true,
		sideTab:  "review",
		sideTabs: []string{"review"},
		dispatch: func(fn func()) { queue <- fn },
	}
	a.init()
	a.snap.Session = durable.Session{ID: "s1", Workspace: "demo", Status: "completed"}
	v := ui.NewTester(func() {
		theme.Apply(theme.Light)
		a.sidePanel(func() float32 { return 640 })
	}, 640, 900)
	v.Frame()
	drainUntil := func(done func() bool) {
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			select {
			case fn := <-queue:
				fn()
			default:
				time.Sleep(5 * time.Millisecond)
			}
			v.Frame()
			if done() {
				return
			}
		}
	}
	drainUntil(func() bool { return a.sideGit != nil && !a.sideGitLoading })

	for _, want := range []string{"main.go", "README.md", "feature/sidebar", translate(localeZhHans, "commit")} {
		if !v.HasText(want) {
			t.Fatalf("review tree missing %q: %v", want, v.Texts())
		}
	}
	if _, ok := v.Find("src/app/util.go"); ok {
		t.Fatalf("unchanged workspace file shown in review changed-only tree: %v", v.Texts())
	}
	if _, ok := v.Find(translate(localeZhHans, "fileTree") + ": src"); !ok {
		t.Fatalf("expected folder row: %v", v.Texts())
	}

	if err := v.Click(translate(localeZhHans, "fileTree") + ": src"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if !a.sideReviewCollapsed["src"] || a.sideWorkspaceCollapsed["src"] {
		t.Fatalf("review collapse leaked or failed: review=%v workspace=%v", a.sideReviewCollapsed, a.sideWorkspaceCollapsed)
	}
	if err := v.Click(translate(localeZhHans, "fileTree") + ": src"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if a.sideReviewCollapsed["src"] {
		t.Fatal("clicking folder again should expand it")
	}

	if err := v.Click("src/app/main.go"); err != nil {
		t.Fatalf("click main.go: %v texts=%v", err, v.Texts())
	}
	v.Frame()
	if a.sideDiffPath != "src/app/main.go" || a.sideFileDiff == nil {
		t.Fatalf("expected git diff open: diffPath=%q", a.sideDiffPath)
	}
	if !v.HasText("src/app/main.go") || !v.HasText("+1") {
		t.Fatalf("diff toolbar missing path or totals: %v", v.Texts())
	}
	if err := v.Click("README.md"); err != nil {
		t.Fatalf("tree row must remain clickable alongside diff: %v", err)
	}
	v.Frame()
	if a.sideDiffPath != "README.md" {
		t.Fatalf("review selection did not update on tree click: %q", a.sideDiffPath)
	}
	if _, ok := v.Find("src/app/main.go"); !ok {
		t.Fatal("tree row missing while git diff is open")
	}

	a.commitInputSig().Set("feat: update main")
	v.Frame()
	if err := v.Click(translate(localeZhHans, "commit")); err != nil {
		t.Fatalf("commit button click failed: %v texts=%v", err, v.Texts())
	}
	drainUntil(func() bool { return !a.sideGitBusy && (a.sideGitNotice != "" || a.sideGitErr != "") })
	if a.sideGitErr != "" {
		t.Fatalf("commit failed: %s", a.sideGitErr)
	}
	gotWS, gotReq := fc.lastCommit()
	if gotReq.Message != "feat: update main" || gotWS != "demo" {
		t.Fatalf("unexpected commit request: ws=%q req=%+v", gotWS, gotReq)
	}
	if a.commitInputSig().Get() != "" || a.sideGitNotice == "" {
		t.Fatalf("expected cleared input and commit notice, got msg=%q notice=%q", a.commitInputSig().Get(), a.sideGitNotice)
	}

	a.openSideTab("files")
	a.bump()
	v.Frame()
	if _, ok := v.Find("src/app/util.go"); !ok {
		t.Fatalf("Files workspace tree missing unchanged util.go: %v", v.Texts())
	}
	if _, ok := v.Find(translate(localeZhHans, "commit")); ok {
		t.Fatalf("Commit button must not appear in Files tab: %v", v.Texts())
	}
	for _, info := range v.AccessAll() {
		if info.Role == ui.RoleButton && info.Name == translate(localeZhHans, "commit") {
			t.Fatal("Commit button exposed in Files accessibility tree")
		}
	}
	prevDiffPath := a.sideDiffPath
	if err := v.Click("src/app/main.go"); err != nil {
		t.Fatalf("click main.go in Files tree: %v", err)
	}
	v.Frame()
	if a.sideSelectedFile != "src/app/main.go" || a.sideView == nil || a.sideDiffPath != prevDiffPath {
		t.Fatalf("Files tree click should only update file preview: selected=%q diffPath=%q", a.sideSelectedFile, a.sideDiffPath)
	}
	if _, ok := v.Find("src/app/util.go"); !ok {
		t.Fatal("workspace tree must stay visible with file preview open")
	}
}

func drainQueueUntil(t *testing.T, v *ui.Tester, queue <-chan func(), done func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case fn := <-queue:
			fn()
		default:
			time.Sleep(3 * time.Millisecond)
		}
		v.Frame()
		if done() {
			return
		}
	}
	t.Fatalf("timed out waiting for UI condition; texts=%v", v.Texts())
}

func TestReviewNewlyAddedMetadataOnlyAndEmptyFiles(t *testing.T) {
	fc := &fakeGitClient{
		st: durable.GitStatus{
			IsRepo: true,
			Branch: "feat/new-files",
			Tree:   []string{"pkg/untracked.go", "pkg/staged_large.go", "pkg/empty.txt", "pkg/logo.png", "pkg/unchanged.go"},
			Files: []durable.GitFileChange{
				{Path: "pkg/untracked.go", Status: "U"},
				{Path: "pkg/staged_large.go", Status: "A", Added: 3, Truncated: true},
				{Path: "pkg/empty.txt", Status: "U", Added: 0},
				{Path: "pkg/logo.png", Status: "A", Binary: true},
			},
		},
		diffs: map[string]durable.GitFileChange{
			"pkg/untracked.go":    {Path: "pkg/untracked.go", Status: "U", Added: 2, Proposed: "package pkg\nvar X = 1\n", Loaded: true},
			"pkg/staged_large.go": {Path: "pkg/staged_large.go", Status: "A", Added: 3, Truncated: true, Proposed: "package pkg\nvar Big = true\n", Loaded: true},
			"pkg/empty.txt":       {Path: "pkg/empty.txt", Status: "U", Added: 0, Original: "", Proposed: "", Loaded: true},
			"pkg/logo.png":        {Path: "pkg/logo.png", Status: "A", Binary: true, Loaded: true},
		},
		files: map[string]string{
			"pkg/unchanged.go": "package pkg\n",
		},
	}
	queue := make(chan func(), 32)
	a := &app{
		host:     "Remote",
		chosen:   true,
		lang:     1,
		c:        &gitClientAdapter{fakeGitClient: fc},
		sideOpen: true,
		sideTab:  "review",
		sideTabs: []string{"review"},
		dispatch: func(fn func()) { queue <- fn },
	}
	a.init()
	a.snap.Session = durable.Session{ID: "s-meta", Workspace: "remote-ws", Status: "completed"}

	v := ui.NewTester(func() {
		theme.Apply(theme.Light)
		a.sidePanel(func() float32 { return 680 })
	}, 680, 900)
	v.Frame()

	drainQueueUntil(t, v, queue, func() bool {
		return a.sideGit != nil && !a.sideGitLoading && !a.sideDiffLoading && a.sideDiffPath == "pkg/untracked.go" && a.sideFileDiff != nil
	})
	if got := a.sideFileDiff.New.String(); got != "package pkg\nvar X = 1\n" {
		t.Fatalf("untracked file diff proposed = %q", got)
	}
	if !v.HasText("+2") {
		t.Fatalf("expected updated +2 line stat from on-demand diff: %v", v.Texts())
	}
	saveDesktopPreview(t, "side-review-new-file", func() *ui.Tester { return v })
	if err := v.Click(a.tr("proposal")); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if a.sideFileCode == nil || a.sideFileCode.Buffer.String() != "package pkg\nvar X = 1\n" {
		t.Fatalf("untracked file proposal buffer mismatch: %v", a.sideFileCode)
	}

	if err := v.Click("pkg/staged_large.go"); err != nil {
		t.Fatalf("click staged_large.go: %v", err)
	}
	drainQueueUntil(t, v, queue, func() bool {
		return !a.sideDiffLoading && a.sideDiffPath == "pkg/staged_large.go" && a.sideFileCode != nil
	})
	if got := a.sideFileCode.Buffer.String(); got != "package pkg\nvar Big = true\n" {
		t.Fatalf("staged truncated file proposal = %q", got)
	}

	prevDiffHits := fc.diffHits
	if err := v.Click("pkg/empty.txt"); err != nil {
		t.Fatalf("click empty.txt: %v", err)
	}
	drainQueueUntil(t, v, queue, func() bool {
		return !a.sideDiffLoading && a.sideDiffPath == "pkg/empty.txt" && a.sideFileDiff != nil && a.sideFileCode != nil
	})
	if a.sideFileDiff.New.String() != "" || a.sideFileCode.Buffer.String() != "" {
		t.Fatalf("0-byte file should have empty buffers, got %q", a.sideFileDiff.New.String())
	}
	if fc.diffHits != prevDiffHits+1 {
		t.Fatalf("expected 1 WorkspaceGitDiff fetch for empty.txt, got %d -> %d", prevDiffHits, fc.diffHits)
	}
	if err := v.Click("pkg/untracked.go"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if err := v.Click("pkg/empty.txt"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if fc.diffHits != prevDiffHits+1 {
		t.Fatalf("expected cached diff for empty.txt without re-fetching, diffHits=%d", fc.diffHits)
	}

	if err := v.Click("pkg/logo.png"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if !a.sideDiffBinary || !v.HasText(a.tr("fileBinaryPreview")) {
		t.Fatalf("expected binary placeholder in Review, texts=%v", v.Texts())
	}
}

func TestRemoteFilesTabLoadsUnchangedAndMetadataOnlyViaWorkspaceReadFile(t *testing.T) {
	fc := &fakeGitClient{
		st: durable.GitStatus{
			IsRepo: true,
			Branch: "main",
			Tree:   []string{"docs/guide.md", "cmd/new.go", "assets/icon.bin"},
			Files: []durable.GitFileChange{
				{Path: "cmd/new.go", Status: "U", Added: 1},
			},
		},
		diffs: map[string]durable.GitFileChange{
			"cmd/new.go": {Path: "cmd/new.go", Status: "U", Added: 1, Proposed: "package main\n", Loaded: true},
		},
		files: map[string]string{
			"docs/guide.md": "# Remote Guide\nLoaded over WorkspaceReadFile.\n",
		},
		binFiles: map[string]bool{
			"assets/icon.bin": true,
		},
	}
	queue := make(chan func(), 32)
	a := &app{
		host:     "Remote",
		chosen:   true,
		lang:     1,
		c:        &gitClientAdapter{fakeGitClient: fc},
		sideOpen: true,
		sideTab:  "files",
		sideTabs: []string{"files"},
		dispatch: func(fn func()) { queue <- fn },
	}
	a.init()
	a.snap.Session = durable.Session{ID: "s-rem", Workspace: "remote-only-ws", Status: "completed"}

	v := ui.NewTester(func() {
		theme.Apply(theme.Light)
		a.sidePanel(func() float32 { return 680 })
	}, 680, 860)
	v.Frame()
	drainQueueUntil(t, v, queue, func() bool { return a.sideGit != nil && !a.sideGitLoading })

	if err := v.Click("docs/guide.md"); err != nil {
		t.Fatalf("click docs/guide.md: %v", err)
	}
	drainQueueUntil(t, v, queue, func() bool {
		return a.sideView != nil && a.sideView.Buffer.String() == "# Remote Guide\nLoaded over WorkspaceReadFile.\n"
	})
	if a.sideView.Buffer.String() == a.tr("fileBodyMissing") {
		t.Fatal("unchanged remote file falsely showed fileBodyMissing")
	}

	if err := v.Click("cmd/new.go"); err != nil {
		t.Fatalf("click cmd/new.go: %v", err)
	}
	drainQueueUntil(t, v, queue, func() bool {
		return a.sideView != nil && a.sideView.Buffer.String() == "package main\n"
	})

	if err := v.Click("assets/icon.bin"); err != nil {
		t.Fatalf("click assets/icon.bin: %v", err)
	}
	drainQueueUntil(t, v, queue, func() bool {
		return a.sideView != nil && a.sideView.Buffer.String() == a.tr("fileBinaryPreview")
	})

	remApp := &app{
		c:         client.Remote{URL: "http://127.0.0.1:1"},
		info:      durable.Info{Workspaces: []string{"server-ws"}},
		workspace: 0,
	}
	remApp.init()
	if roots := remApp.workspaceRoots(); len(roots) != 0 {
		t.Fatalf("client.Remote must never expose client-local cwd as workspace root, got %v", roots)
	}
}

func TestSideGitInvalidationAndCoalescingOnWatchEvents(t *testing.T) {
	entered := make(chan struct{}, 4)
	block := make(chan struct{})
	fc := &fakeGitClient{
		st: durable.GitStatus{
			IsRepo: true,
			Branch: "main",
			Tree:   []string{"existing.go"},
		},
		enteredCh: entered,
		blockCh:   block,
	}
	queue := make(chan func(), 32)
	a := &app{
		host:     "Local",
		chosen:   true,
		lang:     1,
		c:        &gitClientAdapter{fakeGitClient: fc},
		sideOpen: true,
		sideTab:  "review",
		sideTabs: []string{"review"},
		dispatch: func(fn func()) { queue <- fn },
	}
	a.init()
	a.snap.Session = durable.Session{ID: "s-coalesce", Workspace: "demo", Status: "running"}

	v := ui.NewTester(func() {
		theme.Apply(theme.Light)
		a.sidePanel(func() float32 { return 680 })
	}, 680, 860)
	v.Frame()

	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("first WorkspaceGitStatus did not start")
	}
	if !a.sideGitLoading {
		t.Fatal("expected sideGitLoading=true while status call is blocked")
	}
	if !v.HasText(a.tr("loadingFilePreview")) {
		t.Fatalf("expected loadingFilePreview while initial git status loads, texts=%v", v.Texts())
	}

	fc.mu.Lock()
	fc.st = durable.GitStatus{
		IsRepo: true,
		Branch: "main",
		Tree:   []string{"existing.go", "created_by_agent.go"},
		Files: []durable.GitFileChange{
			{Path: "created_by_agent.go", Status: "U", Added: 2},
		},
	}
	fc.diffs = map[string]durable.GitFileChange{
		"created_by_agent.go": {Path: "created_by_agent.go", Status: "U", Added: 2, Proposed: "package demo\n", Loaded: true},
	}
	fc.blockCh = nil
	fc.mu.Unlock()

	a.invalidateWorkspaceGit()
	if !a.sideGitPending {
		t.Fatal("invalidateWorkspaceGit while loading must set sideGitPending=true")
	}

	close(block)
	drainQueueUntil(t, v, queue, func() bool {
		return !a.sideGitLoading && !a.sideGitPending && !a.sideDiffLoading &&
			a.sideDiffPath == "created_by_agent.go" && a.sideFileDiff != nil &&
			a.sideFileDiff.New.String() == "package demo\n"
	})
	fc.mu.Lock()
	hits := fc.statusHits
	fc.mu.Unlock()
	if hits != 2 {
		t.Fatalf("expected initial status + 1 coalesced trailing refresh (2 total), got %d", hits)
	}
	if !v.HasText("created_by_agent.go") {
		t.Fatalf("Review did not render newly added file after invalidation: %v", v.Texts())
	}
}

func TestWatchAutoRefreshAndPreviewNewlyWrittenGitFile(t *testing.T) {
	root := t.TempDir()
	for _, args := range [][]string{
		{"init"},
		{"config", "user.email", "test@example.com"},
		{"config", "user.name", "Test"},
		{"commit", "--allow-empty", "-m", "init"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}

	r, err := durable.Open(durable.Config{
		Path:  filepath.Join(t.TempDir(), "watch_git.db"),
		Roots: map[string]string{"demo": root},
		Tools: tools.Builtins(tools.Options{}),
		Models: map[string]durable.ModelEndpoint{
			"test-model": {
				Model:  ai.Model{ID: "test-model", Name: "test-model", API: ai.APIOpenAICompletions},
				Stream: testutil.Offline{}.Stream,
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	queue := make(chan func(), 64)
	a := &app{
		c:        r,
		ctx:      ctx,
		host:     "Local",
		lang:     1,
		sideOpen: true,
		sideTab:  "review",
		sideTabs: []string{"review"},
		dispatch: func(fn func()) {
			select {
			case queue <- fn:
			case <-ctx.Done():
			}
		},
	}
	v := ui.NewTester(a.view, 1440, 820)
	drain := func(ready func() bool) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			select {
			case fn := <-queue:
				fn()
			default:
				time.Sleep(5 * time.Millisecond)
			}
			v.Frame()
			if a.notice != "" {
				t.Fatal(a.notice)
			}
			if ready() {
				return
			}
		}
		t.Fatalf("timed out waiting; status=%q diffPath=%q texts=%v", a.snap.Session.Status, a.sideDiffPath, v.Texts())
	}

	a.load("", "", nil)
	drain(func() bool { return !a.busy && a.sideGit != nil && !a.sideGitLoading })
	if len(a.sideGit.Files) != 0 {
		t.Fatalf("expected clean initial repo, got %+v", a.sideGit.Files)
	}

	a.load("", "write brand_new.txt hello_from_agent", nil)

	drain(func() bool {
		return a.snap.Session.Status == "completed" && !a.busy &&
			!a.sideGitLoading && !a.sideDiffLoading &&
			a.sideDiffPath == "brand_new.txt" && a.sideFileDiff != nil &&
			a.sideFileDiff.New.String() == "hello_from_agent"
	})
	if a.sideFileCode == nil || a.sideFileCode.Buffer.String() != "hello_from_agent" {
		t.Fatalf("proposal buffer not populated for newly added file: %v", a.sideFileCode)
	}
}

package desktop

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/QinYangWang/brus/client"
	"github.com/QinYangWang/brus/durable"
	"github.com/egoist/mygo/ui"
)

type mockWorkspacesClient struct {
	client.Client
	info     durable.Info
	sessions []durable.Session
}

func (m *mockWorkspacesClient) List(_ context.Context) ([]durable.Session, error) {
	return slices.Clone(m.sessions), nil
}

func (m *mockWorkspacesClient) AddWorkspace(_ context.Context, name, root string) (durable.Info, error) {
	if !slices.Contains(m.info.Workspaces, name) {
		m.info.Workspaces = append(m.info.Workspaces, name)
	}
	_ = root
	return m.info, nil
}

func (m *mockWorkspacesClient) RemoveWorkspace(_ context.Context, name string) (durable.Info, error) {
	m.info.Workspaces = slices.DeleteFunc(m.info.Workspaces, func(w string) bool { return w == name })
	m.sessions = slices.DeleteFunc(m.sessions, func(s durable.Session) bool { return s.Workspace == name })
	return m.info, nil
}

func TestProjectsListAllAuthorizedWorkspaces(t *testing.T) {
	a := &app{
		host: "Local",
		info: durable.Info{Workspaces: []string{"demo", "service", "unused"}},
		sessions: []durable.Session{
			{ID: "s1", Title: "Demo session", Workspace: "demo", Status: "completed"},
		},
	}
	names := a.projects()
	if len(names) != 3 || names[0] != "demo" || names[1] != "service" || names[2] != "unused" {
		t.Fatalf("authorized workspaces = %v", names)
	}
	v := ui.NewTester(a.view, 1000, 720)
	v.Frame()
	for _, name := range names {
		if !v.HasText(name) {
			t.Fatalf("sidebar missing authorized workspace %q: %v", name, v.Texts())
		}
	}
}

func TestSessionSidebarFiltersByProject(t *testing.T) {
	wc := &mockWorkspacesClient{info: durable.Info{Workspaces: []string{"demo", "service", "unused"}}}
	a := &app{
		host: "Local",
		c:    wc,
		targets: []Target{
			{Name: "Local", Client: wc},
			{Name: "Remote"},
		},
		info: wc.info,
		sessions: []durable.Session{
			{ID: "s1", Title: "Demo session", Workspace: "demo", Status: "completed"},
			{ID: "s2", Title: "Service session", Workspace: "service", Status: "running"},
		},
	}
	v := ui.NewTester(a.view, 1000, 720)
	click := func(label string) {
		t.Helper()
		if err := v.Click(label); err != nil {
			t.Fatalf("click %q: %v", label, err)
		}
		v.Frame()
	}
	v.Frame()
	if v.HasText(testTr(a, "allSessions")) || v.HasText(testTr(a, "recentChats")) {
		t.Fatalf("All chats and Recent chats should be removed: %v", v.Texts())
	}
	if !v.HasText("Demo session") || !v.HasText("Service session") {
		t.Fatalf("sessions should be listed under projects: %v", v.Texts())
	}
	// Collapse and expand project group.
	click("demo")
	if v.HasText("Demo session") {
		t.Fatalf("collapsing demo should hide its sessions: %v", v.Texts())
	}
	click("demo")
	if !v.HasText("Demo session") {
		t.Fatalf("expanding demo should show its sessions: %v", v.Texts())
	}

	// Running session shows spinner when not hovered; hover swaps to Archive and More.
	if _, ok := v.Find("Loading"); !ok {
		t.Fatalf("running session should show loading spinner: %v", v.Texts())
	}
	if err := v.Hover("Service session"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if _, ok := v.Find("Loading"); ok {
		t.Fatal("loading spinner should hide while running session is hovered")
	}
	if _, ok := v.Find(testTr(a, "archive") + " Service session"); !ok {
		t.Fatalf("hovering session should show archive button: %v", v.Texts())
	}
	if _, ok := v.Find(testTr(a, "moreActions") + " Service session"); !ok {
		t.Fatalf("hovering session should show more button: %v", v.Texts())
	}

	// Archive hides session from sidebar.
	if err := v.Hover("Demo session"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	click(testTr(a, "archive") + " Demo session")
	if v.HasText("Demo session") {
		t.Fatalf("archived session should be hidden: %v", v.Texts())
	}

	// Project row hover shows menu + new chat button with NO hover background color.
	sidebarBg := v.Image().RGBAAt(12, 700)
	if err := v.Hover("demo"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if _, ok := v.Find(testTr(a, "moreActions") + " demo"); !ok {
		t.Fatalf("hovering project row should show menu button: %v", v.Texts())
	}
	if _, ok := v.Find(testTr(a, "newChat") + " demo"); !ok {
		t.Fatalf("hovering project row should show new chat button: %v", v.Texts())
	}
	if demoRect, ok := v.Find("demo"); ok {
		if gotBg := v.Image().RGBAAt(int(demoRect.X+demoRect.W-6), int(demoRect.Y+demoRect.H/2)); gotBg != sidebarBg {
			t.Fatalf("project row hover should have transparent bg: sidebar=%+v hover=%+v", sidebarBg, gotBg)
		}
	}
	// Projects header shows sort/filter/collapse menu.
	click(testTr(a, "projectOptions"))
	for _, want := range []string{testTr(a, "sortChats"), testTr(a, "filterChats"), testTr(a, "collapseAllProjects")} {
		if !v.HasText(want) {
			t.Fatalf("projects header menu missing %q: %v", want, v.Texts())
		}
	}
	v.Key(0, ui.KeyEscape)
	v.Frame()

	// Session row selected/hover background spans full project width.
	projRect, ok1 := v.Find("service")
	sessRect, ok2 := v.Find("Service session")
	if !ok1 || !ok2 {
		t.Fatalf("missing project or session rect: %v %v", ok1, ok2)
	}
	a.snap.Session = a.sessions[1]
	a.syncState()
	v.Frame()
	if err := v.Hover("Service session"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	img := v.Image()
	rowY := int(sessRect.Y + sessRect.H/2)
	if leftBg := img.RGBAAt(int(projRect.X+2), rowY); leftBg == sidebarBg {
		t.Fatalf("session highlight should span full project width on left: x=%d sidebar=%+v got=%+v", int(projRect.X+2), sidebarBg, leftBg)
	}
	a.snap = durable.Snapshot{}
	a.syncState()
	v.Frame()
	if a.squadDraft.Avatar.Swatch != "" {
		t.Fatalf("unexpected draft swatch")
	}

	// Paw Squad sidebar: testTr(a, "newSquadMember") card is visible and opens the Paw Squad creation dialog.
	if !v.HasText(testTr(a, "squad")) || !v.HasText(testTr(a, "newSquadMember")) {
		t.Fatalf("expected Paw Squad section: %v", v.Texts())
	}
	click(testTr(a, "newSquadMember"))
	if !a.squadDialogOpen || !v.HasText(testTr(a, "createSquadMember")) {
		t.Fatalf("expected Paw Squad dialog open=%v texts=%v", a.squadDialogOpen, v.Texts())
	}
	if a.squadDraft.Avatar.Swatch != "neutral" {
		t.Fatalf("new squad avatar should default to white neutral swatch, got %q", a.squadDraft.Avatar.Swatch)
	}
	if err := v.Click(testTr(a, "squadNamePh")); err != nil {
		t.Fatal(err)
	}
	v.Type("Scout")
	v.Frame()
	click(testTr(a, "createSquadMember"))
	if a.squadDialogOpen || len(a.squad) != 1 || a.squad[0].Name != "Scout" || !v.HasText("Scout") {
		t.Fatalf("squad member creation failed: open=%v squad=%+v texts=%v", a.squadDialogOpen, a.squad, v.Texts())
	}
	click("Scout")
	if a.activeSquadID != a.squad[0].ID || !a.chosen {
		t.Fatalf("clicking squad member did not activate it: active=%q chosen=%v", a.activeSquadID, a.chosen)
	}

	// Projects header shows Create project button and opens the dialog.
	click(testTr(a, "createProject"))
	for _, want := range []string{testTr(a, "projectName"), testTr(a, "sourceFolder"), testTr(a, "server"), testTr(a, "chooseFolder"), testTr(a, "folderPath")} {
		if !v.HasText(want) {
			t.Fatalf("create project dialog missing %q: %v", want, v.Texts())
		}
	}
	if err := v.Click(testTr(a, "projectName")); err != nil {
		t.Fatal(err)
	}
	v.Type("alpha")
	if err := v.Click(testTr(a, "folderPath")); err != nil {
		t.Fatal(err)
	}
	v.Type("/tmp/alpha")
	v.Frame()
	// Submit button shares label testTr(a, "createProject") inside the dialog.
	click(testTr(a, "createProject"))
	if a.createProjOpen || !slices.Contains(a.info.Workspaces, "alpha") || !v.HasText("alpha") {
		t.Fatalf("create project failed: open=%v workspaces=%v err=%q texts=%v", a.createProjOpen, a.info.Workspaces, a.newProjError, v.Texts())
	}

	a.switchTarget(Target{Name: "Remote"})
	if a.sessionProject != "" || a.workspace != 0 || a.host != "Remote" {
		t.Fatalf("device switch did not reset filter: %q %d %q", a.sessionProject, a.workspace, a.host)
	}
}

func TestNavigationBackForwardPreservesDrafts(t *testing.T) {
	a := &app{
		host: "Local",
		info: durable.Info{Workspaces: []string{"demo", "service"}},
		sessions: []durable.Session{
			{ID: "s1", Title: "Demo session", Workspace: "demo", Status: "completed"},
			{ID: "s2", Title: "Service session", Workspace: "service", Status: "completed"},
		},
	}
	v := ui.NewTester(a.view, 1000, 720)
	click := func(label string) {
		t.Helper()
		if err := v.Click(label); err != nil {
			t.Fatalf("click %q: %v", label, err)
		}
		v.Frame()
	}
	v.Frame()
	click("Demo session")
	a.input = "Draft A"
	v.Frame()
	click("Service session")
	if a.input != "" || a.snap.Session.ID != "s2" {
		t.Fatalf("switching session kept draft: %q %q", a.input, a.snap.Session.ID)
	}
	a.input = "Draft B"
	v.Frame()
	v.Key(ui.Cmd, ui.KeyBracketLeft)
	v.Frame()
	if a.input != "Draft A" || a.snap.Session.ID != "s1" {
		t.Fatalf("back draft = %q, session = %q", a.input, a.snap.Session.ID)
	}
	v.Key(ui.Cmd, ui.KeyBracketRight)
	v.Frame()
	if a.input != "Draft B" || a.snap.Session.ID != "s2" {
		t.Fatalf("forward draft = %q, session = %q", a.input, a.snap.Session.ID)
	}

	click(testTr(a, "settings"))
	if canonicalPage(a.page) != "general" || a.input != "Draft B" {
		t.Fatalf("settings page = %q, draft = %q", a.page, a.input)
	}
	click(testTr(a, "pageAppearance"))
	v.Key(ui.Cmd, ui.KeyBracketLeft)
	v.Frame()
	if canonicalPage(a.page) != "general" {
		t.Fatalf("back from appearance = %q", a.page)
	}
	v.Key(ui.Cmd, ui.KeyBracketRight)
	v.Frame()
	if canonicalPage(a.page) != "appearance" {
		t.Fatalf("forward to appearance = %q", a.page)
	}
	click(testTr(a, "backToChat"))
	if a.page != "" || a.snap.Session.ID != "s2" || a.input != "Draft B" {
		t.Fatalf("return to conversation: page=%q session=%q draft=%q", a.page, a.snap.Session.ID, a.input)
	}
}

func TestRemoveProjectFromSidebar(t *testing.T) {
	dir := t.TempDir()
	sentinel := filepath.Join(dir, "keep.txt")
	if err := os.WriteFile(sentinel, []byte("stay"), 0o600); err != nil {
		t.Fatal(err)
	}
	initialSessions := []durable.Session{
		{ID: "s1", Title: "Demo session", Workspace: "demo", Status: "completed"},
		{ID: "s2", Title: "Service session", Workspace: "service", Status: "completed"},
	}
	wc := &mockWorkspacesClient{
		info:     durable.Info{Workspaces: []string{"demo", "service"}},
		sessions: slices.Clone(initialSessions),
	}
	a := &app{
		host:     "Local",
		c:        wc,
		info:     wc.info,
		sessions: slices.Clone(initialSessions),
		snap:     durable.Snapshot{Session: initialSessions[0]},
		chosen:   true,
	}
	v := ui.NewTester(a.view, 1000, 720)
	v.Frame()

	// Remove "demo" via sidebar project row "..." menu.
	if err := v.Hover("demo"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if err := v.Click(testTr(a, "moreActions") + " demo"); err != nil {
		t.Fatalf("click project more menu: %v", err)
	}
	v.Frame()
	if err := v.Click(testTr(a, "removeProject")); err != nil {
		t.Fatalf("click remove project menu item: %v", err)
	}
	v.Frame()
	if !a.removeProjOpen || a.removeProjName != "demo" {
		t.Fatalf("expected remove dialog open for demo, got open=%v name=%q", a.removeProjOpen, a.removeProjName)
	}
	if !v.HasText(testTrf(a, "removeProjectConfirmFmt", "demo")) {
		t.Fatalf("confirmation dialog should clarify local files are preserved: %v", v.Texts())
	}
	if err := v.Click(testTr(a, "removeProject")); err != nil {
		t.Fatalf("confirm remove project: %v", err)
	}
	v.Frame()
	if a.removeProjOpen || slices.Contains(a.info.Workspaces, "demo") || v.HasText("Demo session") {
		t.Fatalf("demo project or its session still present: open=%v ws=%v texts=%v", a.removeProjOpen, a.info.Workspaces, v.Texts())
	}
	if a.chosen || a.snap.Session.ID != "" {
		t.Fatalf("active session in removed project should be cleared: chosen=%v id=%q", a.chosen, a.snap.Session.ID)
	}
	if got, err := os.ReadFile(sentinel); err != nil || string(got) != "stay" {
		t.Fatalf("local file must remain untouched: %q %v", got, err)
	}

	// Remove "service" via sidebar project row "..." menu.
	if err := v.Hover("service"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if err := v.Click(testTr(a, "moreActions") + " service"); err != nil {
		t.Fatalf("click service more menu: %v", err)
	}
	v.Frame()
	if err := v.Click(testTr(a, "removeProject")); err != nil {
		t.Fatalf("click remove service menu item: %v", err)
	}
	v.Frame()
	if !a.removeProjOpen || a.removeProjName != "service" {
		t.Fatalf("expected remove dialog open for service, got open=%v name=%q", a.removeProjOpen, a.removeProjName)
	}
	if err := v.Click(testTr(a, "removeProject")); err != nil {
		t.Fatalf("confirm remove service: %v", err)
	}
	v.Frame()
	if len(a.info.Workspaces) != 0 || a.workspace != 0 {
		t.Fatalf("expected empty workspaces after removing last project, got ws=%v idx=%d", a.info.Workspaces, a.workspace)
	}
}

func TestSquadDialogModelSelectDoesNotOverflow(t *testing.T) {
	models := []string{
		"codex/gpt-5.6-luna",
		"codex/gpt-6-astra",
		"codex/gpt-6-luna",
		"codex/gpt-6-sol",
		"codex/gpt-6.1-sol",
		"codex/gpt-6.1-terra",
		"codex/gpt-6.2-astra",
		"codex/gpt-6.2-sol",
		"codex/gpt-6.3-astra",
		"remote-magpie/google/models/gemini-4-argon",
		"remote-magpie/google/models/gemini-4-carbon",
		"remote-magpie/kimi/k3.1-pro",
		"remote-magpie/kimi/k3.2-flash",
		"remote-magpie/openrouter/openrouter/free",
	}
	a := &app{
		host: "Local",
		info: durable.Info{Models: models},
	}
	a.openNewSquadDialog()
	v := ui.NewTester(a.view, 1000, 720)
	for range 3 {
		v.Frame()
	}
	trig, ok := v.Find(testTr(a, "taskModel"))
	if !ok {
		t.Fatalf("model trigger not found: %v", v.Texts())
	}
	if err := v.Click(testTr(a, "taskModel")); err != nil {
		t.Fatalf("click model trigger: %v", err)
	}
	for range 3 {
		v.Frame()
	}
	if !v.HasText("gpt-5.6-luna") {
		t.Fatalf("model dropdown did not open: %v", v.Texts())
	}
	// Verify no dark text pixels leak below the popup bottom edge onto the backdrop.
	img := v.Image()
	backdrop := img.RGBAAt(int(trig.X), 710)
	limitY := int(trig.Y + trig.H + 4 + 260)
	for y := limitY; y < 720; y++ {
		for x := int(trig.X) - 120; x < int(trig.X+trig.W); x++ {
			if x < 0 || x >= 1000 {
				continue
			}
			px := img.RGBAAt(x, y)
			dr := int(px.R) - int(backdrop.R)
			dg := int(px.G) - int(backdrop.G)
			db := int(px.B) - int(backdrop.B)
			if dr < -40 || dg < -40 || db < -40 {
				t.Fatalf("overflowing dropdown pixel leaked at (%d,%d): got=%+v backdrop=%+v (limitY=%d)", x, y, px, backdrop, limitY)
			}
		}
	}
}

type mockQuestionsClient struct {
	client.Client
	answeredTask string
	answeredText string
}

func (m *mockQuestionsClient) Info(context.Context) (durable.Info, error) {
	return durable.Info{Workspaces: []string{"demo"}}, nil
}

func (m *mockQuestionsClient) Snapshot(context.Context, string, int64) (durable.Snapshot, error) {
	return durable.Snapshot{Session: durable.Session{ID: "s1", Workspace: "demo", Status: "completed"}}, nil
}

func (m *mockQuestionsClient) List(context.Context) ([]durable.Session, error) {
	return []durable.Session{{ID: "s1", Workspace: "demo", Status: "completed"}}, nil
}

func (m *mockQuestionsClient) Answer(_ context.Context, taskID, answer string) error {
	m.answeredTask = taskID
	m.answeredText = answer
	return nil
}

func (m *mockQuestionsClient) Watch(context.Context, string, int64, func(durable.Event) error) error {
	return nil
}

func TestConversationQuestionAndApprovalReason(t *testing.T) {
	mc := &mockQuestionsClient{}
	updates := make(chan func(), 16)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	a := &app{
		host:     "Local",
		ctx:      ctx,
		c:        mc,
		chosen:   true,
		info:     durable.Info{Workspaces: []string{"demo"}},
		dispatch: func(fn func()) { updates <- fn },
		snap: durable.Snapshot{
			Session: durable.Session{ID: "s1", Workspace: "demo", Status: "waiting"},
			Question: &durable.Question{
				TaskID:   "q-task-1",
				Question: "Which option?",
				Options:  []string{"Option A", "Option B"},
			},
		},
	}
	v := ui.NewTester(a.view, 1000, 720)
	for range 3 {
		v.Frame()
	}
	if !v.HasText("Which option?") || !v.HasText("Option A") || !v.HasText("Option B") {
		t.Fatalf("question card missing expected text: %v", v.Texts())
	}
	if err := v.Click("Option B"); err != nil {
		t.Fatalf("click option: %v", err)
	}
	// Drain dispatch queue until Answer + refresh finish.
	for fn := range updates {
		fn()
		if !a.busy {
			break
		}
	}
	cancel()
	v.Frame()
	if mc.answeredTask != "q-task-1" || mc.answeredText != "Option B" {
		t.Fatalf("unexpected Answer call: task=%q text=%q", mc.answeredTask, mc.answeredText)
	}

	// Verify ApprovalReason displays in approval card.
	a.snap = durable.Snapshot{
		Session:        durable.Session{ID: "s1", Workspace: "demo", Status: "waiting"},
		Approval:       "a-task-1",
		Arguments:      `{"command":"rm -rf dist"}`,
		ApprovalReason: "Confirm directory cleanup",
	}
	a.syncState()
	for range 3 {
		v.Frame()
	}
	if !v.HasText("Confirm directory cleanup") {
		t.Fatalf("approval reason missing: %v", v.Texts())
	}
}

func TestSessionsForProjectOmitsChildSessions(t *testing.T) {
	a := &app{sessions: []durable.Session{
		{ID: "other", Workspace: "p", Title: "Other"},
		{ID: "child2", Workspace: "p", Parent: "parent", Title: "Child · two"},
		{ID: "parent", Workspace: "p", Title: "Parent"},
		{ID: "child1", Workspace: "p", Parent: "parent", Title: "Child · one"},
	}}
	got := a.sessionsForProject("p")
	var ids []string
	for _, s := range got {
		ids = append(ids, s.ID)
	}
	// Subagent (child) sessions are not listed in the left sidebar; roots stay in order.
	want := []string{"other", "parent"}
	if strings.Join(ids, ",") != strings.Join(want, ",") {
		t.Fatalf("got %v, want %v", ids, want)
	}
}

func TestNewChatsDefaultToTrustWithoutProjectTrustPrompt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "preferences.json")
	if err := os.WriteFile(path, []byte(`{"theme":"system","effort":"default","trustedProjects":["demo"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	a := &app{
		host:             "Local",
		chosen:           true,
		info:             durable.Info{Workspaces: []string{"demo"}, Models: []string{"m1"}},
		preferencesState: preferencesState{path: path},
	}
	a.restorePreferences()
	v := ui.NewTester(a.view, 1100, 760)
	v.Frame()
	if v.HasText("Trust project folder?") || v.HasText("Trust project folder?") {
		t.Fatalf("project trust prompt should be removed: %v", v.Texts())
	}
	if got := a.submissionProfile().Mode; got != "trust" {
		t.Fatalf("default mode = %q, want trust", got)
	}

	// Navigating from an existing ask session to a new chat resets mode to trust.
	a.snap.Session = durable.Session{ID: "s1", Workspace: "demo", Model: "m1", Mode: "ask", Status: "completed"}
	a.mode = modeAsk
	a.newChat()
	if a.mode != modeTrust || a.submissionProfile().Mode != "trust" {
		t.Fatalf("newChat should reset to trust: mode=%d profile=%q", a.mode, a.submissionProfile().Mode)
	}

	// Saving preferences omits legacy trustedProjects.
	a.savePreferences()
	waitForPreferences(t, &a.preferencesState, path, "system", "default")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "trustedProjects") {
		t.Fatalf("preferences.json should omit legacy trustedProjects: %s", data)
	}
}

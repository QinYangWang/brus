package durable

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
	"strings"
	"time"
)

type Document struct {
	Namespace, Key, Value string
	Version               int
}

func (r *Runtime) Get(ctx context.Context, namespace, key string) (d Document, e error) {
	d.Namespace = namespace
	d.Key = key
	e = r.db.QueryRowContext(ctx, "SELECT version,value FROM document WHERE namespace=? AND key=?", namespace, key).Scan(&d.Version, &d.Value)
	return
}

// Put uses optimistic concurrency. Version zero creates a new document.
func (r *Runtime) Put(ctx context.Context, d Document) (int, error) {
	if d.Namespace == "" || d.Key == "" || d.Version < 0 {
		return 0, errors.New("invalid document")
	}
	e := r.tx(ctx, func(t *sql.Tx) error {
		if d.Version == 0 {
			_, e := t.Exec("INSERT INTO document VALUES(?,?,1,?)", d.Namespace, d.Key, d.Value)
			return e
		}
		res, e := t.Exec("UPDATE document SET value=?,version=version+1 WHERE namespace=? AND key=? AND version=?", d.Value, d.Namespace, d.Key, d.Version)
		if e != nil {
			return e
		}
		n, e := res.RowsAffected()
		if e != nil {
			return e
		}
		if n != 1 {
			return errors.New("document conflict")
		}
		return nil
	})
	if e != nil {
		return 0, e
	}
	return d.Version + 1, nil
}

type Task struct {
	ID, Kind, State, Policy, Child, Path string
	Attempt                              int
	Wake                                 int64
	CallID                               string `json:",omitempty"`
	Output                               string `json:",omitempty"`
	Created                              int64  `json:",omitempty"`
	Finished                             int64  `json:",omitempty"`
}
type Change struct {
	Task, Path, Original, Proposed string
	Existed                        bool
}
type SubmissionProfile struct {
	Model, Effort, Mode string
}

type Submission struct {
	Key, Prompt string
	Command     string `json:",omitempty"`
	Skill       string `json:",omitempty"`
	Wake        int64
	Steer       bool
	Images      []ai.ImageContent `json:",omitempty"`
	// Profile, when non-nil, updates the session model, effort and mode in
	// the same transaction as an immediately starting turn. Empty Effort
	// restores default reasoning and empty Mode restores the default mode.
	Profile *SubmissionProfile `json:",omitempty"`
}

func (r *Runtime) Submit(ctx context.Context, id, key, prompt string) (string, error) {
	sub := Submission{Key: key, Prompt: prompt}
	if strings.HasPrefix(prompt, "/") {
		name, rest, _ := strings.Cut(prompt[1:], " ")
		if validAgentName.MatchString(name) {
			var ws string
			if r.db.QueryRowContext(ctx, "SELECT workspace FROM session WHERE id=?", id).Scan(&ws) == nil && r.resolveSkill(r.workspaceRoot(ws), name, rest) != nil {
				sub.Skill, sub.Prompt = name, rest
			}
		}
	}
	return r.Schedule(ctx, id, sub)
}
func (r *Runtime) Schedule(ctx context.Context, id string, v Submission) (string, error) {
	if v.Key == "" || len(v.Key) > 256 || (strings.TrimSpace(v.Prompt) == "" && v.Skill == "") || len(v.Prompt) > 128<<10 {
		return "", errors.New("invalid key or prompt")
	}
	if err := validateSubmissionImages(v.Images); err != nil {
		return "", err
	}
	j := job{Run: rand.Text(), Session: id}
	var skill *resolvedSkill
	var isChildSession int
	if v.Skill != "" {
		var ws string
		if err := r.db.QueryRowContext(ctx, "SELECT workspace, EXISTS(SELECT 1 FROM child WHERE session=?) FROM session WHERE id=?", id, id).Scan(&ws, &isChildSession); err != nil {
			return "", err
		}
		skill = r.resolveSkill(r.workspaceRoot(ws), v.Skill, v.Prompt)
		if skill == nil {
			return "", errors.New("unknown skill")
		}
		v.Prompt = "@skill:" + v.Skill + " " + v.Prompt
	}
	e := r.tx(ctx, func(t *sql.Tx) error {
		var prev, prompt string
		err := t.QueryRow("SELECT id,prompt FROM run WHERE session=? AND key=? UNION ALL SELECT id,prompt FROM inbox WHERE session=? AND key=?", id, v.Key, id, v.Key).Scan(&prev, &prompt)
		if err == nil {
			if prompt != v.Prompt && (skill == nil || prompt != skill.expandedContent()) {
				return errors.New("key reused with different prompt")
			}
			j.Run = prev
			return nil
		}
		if err != sql.ErrNoRows {
			return err
		}
		var active, n int
		if err = t.QueryRow("SELECT count(*) FROM run WHERE session=? AND finished IS NULL", id).Scan(&active); err != nil {
			return err
		}
		var sRun, sPrompt string
		var sConsumed int
		err = t.QueryRow("SELECT coalesce(run,''),prompt,consumed FROM steering WHERE session=? AND key=?", id, v.Key).Scan(&sRun, &sPrompt, &sConsumed)
		if err == nil {
			if sPrompt != v.Prompt && (skill == nil || sPrompt != skill.expandedContent()) {
				return errors.New("key reused with different prompt")
			}
			liveRun := false
			if sRun != "" {
				if err = t.QueryRow("SELECT EXISTS(SELECT 1 FROM run WHERE id=? AND finished IS NULL)", sRun).Scan(&liveRun); err != nil {
					return err
				}
			}
			if (sConsumed != 0 && sRun != "") || (sConsumed == 0 && liveRun) {
				j.Run = sRun
				return nil
			}
			if active > 0 && v.Steer && v.Wake <= time.Now().Unix() {
				var activeRun string
				if err = t.QueryRow("SELECT id FROM run WHERE session=? AND finished IS NULL", id).Scan(&activeRun); err != nil {
					return err
				}
				var pending int
				if err = t.QueryRow("SELECT count(*) FROM steering WHERE run=? AND consumed=0", activeRun).Scan(&pending); err != nil {
					return err
				}
				if pending >= 32 {
					return errors.New("steering queue full")
				}
				if _, err = t.Exec("UPDATE steering SET run=? WHERE session=? AND key=? AND consumed=0", activeRun, id, v.Key); err != nil {
					return err
				}
				j.Run = activeRun
				if _, err = t.Exec("UPDATE task SET state='pending' WHERE run=? AND state='awaiting'", j.Run); err != nil {
					return err
				}
				return j.event(t, "submission.steered", v.Prompt)
			}
			if _, err = t.Exec("DELETE FROM steering WHERE session=? AND key=? AND consumed=0", id, v.Key); err != nil {
				return err
			}
		} else if err != sql.ErrNoRows {
			return err
		}
		if err = t.QueryRow("SELECT count(*) FROM inbox WHERE session=?", id).Scan(&n); err != nil {
			return err
		}
		if n >= 128 {
			return errors.New("session queue full")
		}
		if v.Command != "" && (active > 0 || n > 0 || v.Wake != 0) {
			return errors.New("shell requires an idle session")
		}
		if active > 0 && v.Steer {
			var runningCommand bool
			if err = t.QueryRow("SELECT EXISTS(SELECT 1 FROM workspace_command c JOIN run r ON r.id=c.run WHERE r.session=? AND r.finished IS NULL)", id).Scan(&runningCommand); err != nil {
				return err
			}
			if runningCommand {
				v.Steer = false
			}
		}
		if skill != nil && (active > 0 || n > 0 || v.Wake > time.Now().Unix()) {
			if skill.Meta.Context == "fork" {
				return errors.New("fork skill needs an idle session")
			}
			v.Prompt = skill.expandedContent()
		}
		if active > 0 && v.Steer && v.Wake <= time.Now().Unix() {
			if err = t.QueryRow("SELECT id FROM run WHERE session=? AND finished IS NULL", id).Scan(&j.Run); err != nil {
				return err
			}
			var pending int
			if err = t.QueryRow("SELECT count(*) FROM steering WHERE run=? AND consumed=0", j.Run).Scan(&pending); err != nil {
				return err
			}
			if pending >= 32 {
				return errors.New("steering queue full")
			}
			if _, err = t.Exec("INSERT INTO steering(session,key,run,prompt,images) VALUES(?,?,?,?,?)", id, v.Key, j.Run, v.Prompt, marshalSubmissionImages(v.Images)); err != nil {
				return err
			}
			if _, err = t.Exec("UPDATE task SET state='pending' WHERE run=? AND state='awaiting'", j.Run); err != nil {
				return err
			}
			return j.event(t, "submission.steered", v.Prompt)
		}
		if err = j.event(t, "submission.accepted", v.Prompt); err != nil {
			return err
		}
		if active == 0 && v.Wake <= time.Now().Unix() && n == 0 {
			if p := v.Profile; p != nil {
				if err := r.applySubmissionProfile(t, j, id, p); err != nil {
					return err
				}
			}
			if v.Command != "" {
				return r.beginCommand(t, j, v)
			}
			if skill != nil && skill.Meta.Context == "fork" && isChildSession == 0 {
				return j.beginForkSkill(t, v.Key, v.Prompt, skill, v.Images...)
			}
			if skill != nil {
				return j.beginWithEntry(t, v.Key, v.Prompt, skill.expandedContent(), v.Images...)
			}
			return j.begin(t, v.Key, v.Prompt, v.Images...)
		}
		if _, err = t.Exec("INSERT INTO inbox(id,session,key,prompt,wake,steer,images) VALUES(?,?,?,?,?,?,?)", j.Run, id, v.Key, v.Prompt, v.Wake, v.Steer, marshalSubmissionImages(v.Images)); err != nil {
			return err
		}
		return j.event(t, "submission.queued", v.Prompt)
	})
	if e == nil {
		r.notify()
	}
	return j.Run, e
}
func (j job) begin(t *sql.Tx, key, prompt string, images ...ai.ImageContent) error {
	return j.beginWithEntry(t, key, prompt, prompt, images...)
}

func (j job) beginWithEntry(t *sql.Tx, key, runPrompt, entryContent string, images ...ai.ImageContent) error {
	if _, e := t.Exec("INSERT INTO run(id,session,key,prompt,status) VALUES(?,?,?,?,'running')", j.Run, j.Session, key, runPrompt); e != nil {
		return e
	}
	if e := j.claimDetachedSteering(t); e != nil {
		return e
	}
	if e := j.entry(t, userTextMessage(entryContent, images...), 0, ""); e != nil {
		return e
	}
	if e := j.event(t, "run.started", ""); e != nil {
		return e
	}
	return j.queue(t, "model", "", agent.Safe)
}

func (j job) claimDetachedSteering(t *sql.Tx) error {
	const filter = `session=? AND consumed=0 AND run IS NULL AND key NOT GLOB 'child:*' AND key NOT GLOB 'process:*'`
	rows, e := t.Query("SELECT prompt,coalesce(images,'') FROM steering WHERE "+filter+" ORDER BY rowid", j.Session)
	if e != nil {
		return e
	}
	type steerMsg struct {
		prompt string
		images []ai.ImageContent
	}
	var messages []steerMsg
	for rows.Next() {
		var m steerMsg
		var raw string
		if e = rows.Scan(&m.prompt, &raw); e != nil {
			rows.Close()
			return e
		}
		m.images = unmarshalSubmissionImages(raw)
		messages = append(messages, m)
	}
	if e = rows.Close(); e != nil {
		return e
	}
	if len(messages) == 0 {
		return nil
	}
	for _, m := range messages {
		if e := j.entry(t, userTextMessage(m.prompt, m.images...), 0, ""); e != nil {
			return e
		}
	}
	_, e = t.Exec("UPDATE steering SET run=?,consumed=1 WHERE "+filter, j.Run, j.Session)
	return e
}

func (j job) beginForkSkill(t *sql.Tx, key, runPrompt string, sk *resolvedSkill, images ...ai.ImageContent) error {
	if _, e := t.Exec("INSERT INTO run(id,session,key,prompt,status) VALUES(?,?,?,?,'running')", j.Run, j.Session, key, runPrompt); e != nil {
		return e
	}
	if e := j.entry(t, userTextMessage(runPrompt, images...), 0, ""); e != nil {
		return e
	}
	if e := j.event(t, "run.started", ""); e != nil {
		return e
	}
	argsMap := map[string]any{
		"prompt":   sk.expandedContent(),
		"role":     "researcher",
		"readonly": sk.Meta.ReadOnly,
	}
	if sk.Meta.Model != "" {
		argsMap["model"] = sk.Meta.Model
	}
	argsB, err := json.Marshal(argsMap)
	if err != nil {
		return err
	}
	call := ai.NewToolCall("skill-fork-"+rand.Text(), "delegate", map[string]any{})
	_ = json.Unmarshal(argsB, &call.Arguments)
	if e := j.entry(t, assistantToolMessage(call), 0, string(ai.StopToolUse)); e != nil {
		return e
	}
	callB, err := json.Marshal(call)
	if err != nil {
		return err
	}
	if e := j.event(t, "tool.requested", string(callB)); e != nil {
		return e
	}
	if e := j.queue(t, "tool", string(callB), agent.Safe); e != nil {
		return e
	}
	return j.queue(t, "model", "", agent.Safe)
}

func (r *Runtime) applySubmissionProfile(t *sql.Tx, j job, id string, p *SubmissionProfile) error {
	var workspace, curModel string
	var curEffort, curMode string
	if err := t.QueryRow("SELECT s.workspace,s.model,coalesce(p.effort,''),coalesce(p.mode,'') FROM session s LEFT JOIN profile p ON p.session=s.id WHERE s.id=?", id).Scan(&workspace, &curModel, &curEffort, &curMode); err != nil {
		return err
	}
	model, effort, mode := p.Model, p.Effort, p.Mode
	if model == "" {
		model = curModel
	}
	if r.workspaceRoot(workspace) == "" || !r.hasModel(model) {
		return errors.New("unknown model")
	}
	switch effort {
	case "", "low", "medium", "high":
	default:
		return errors.New("invalid effort")
	}
	switch mode {
	case "":
		mode = "ask"
	case "ask", "read", "write", "trust":
	default:
		return errors.New("invalid profile mode")
	}
	if model == curModel && effort == curEffort && mode == curMode {
		return nil
	}
	if _, err := t.Exec("UPDATE profile SET effort=?,mode=? WHERE session=?", effort, mode, id); err != nil {
		return err
	}
	if model != curModel {
		if _, err := t.Exec("UPDATE session SET model=? WHERE id=?", model, id); err != nil {
			return err
		}
	}
	return j.event(t, "session.profile", model+"/"+effort+"/"+mode)
}

func promote(t *sql.Tx) error {
	var j job
	var key, prompt, imagesRaw string
	e := t.QueryRow("SELECT id,session,key,prompt,coalesce(images,'') FROM inbox i WHERE wake<=unixepoch() AND NOT EXISTS(SELECT 1 FROM run r WHERE r.session=i.session AND finished IS NULL) ORDER BY steer DESC,rowid LIMIT 1").Scan(&j.Run, &j.Session, &key, &prompt, &imagesRaw)
	if e == sql.ErrNoRows {
		return nil
	}
	if e != nil {
		return e
	}
	images := unmarshalSubmissionImages(imagesRaw)
	if _, e = t.Exec("DELETE FROM inbox WHERE id=?", j.Run); e != nil {
		return e
	}
	return j.begin(t, key, prompt, images...)
}
func createSession(t *sql.Tx, id string, s Session) error {
	if _, e := t.Exec("INSERT INTO session(id,workspace,title,model) VALUES(?,?,?,?)", id, s.Workspace, s.Title, s.Model); e != nil {
		return e
	}
	if _, e := t.Exec("INSERT INTO profile VALUES(?,?,?,?)", id, s.Parent, s.Effort, s.Mode); e != nil {
		return e
	}
	return (job{Session: id}).event(t, "session.created", s.Title)
}
func (r *Runtime) Fork(ctx context.Context, id, title string) (string, error) {
	j := job{Session: rand.Text(), Run: rand.Text()}
	e := r.tx(ctx, func(t *sql.Tx) error {
		s, e := loadSessionRow(t, id)
		if e != nil {
			return e
		}
		s.Parent = id
		if s.Mode == "write" || s.Mode == "trust" {
			s.Mode = "ask"
		}
		s.Title = title
		if e := createSession(t, j.Session, s); e != nil {
			return e
		}
		if _, e := t.Exec("INSERT INTO run(id,session,key,prompt,status,finished) VALUES(?,?,'fork','','completed',unixepoch())", j.Run, j.Session); e != nil {
			return e
		}
		var srcLeaf sql.NullInt64
		_ = t.QueryRow("SELECT leaf_id FROM session WHERE id=?", id).Scan(&srcLeaf)
		var rows *sql.Rows
		if srcLeaf.Valid {
			rows, e = t.Query(`WITH RECURSIVE chain(id, parent_id, depth) AS (
				SELECT id, parent_id, 0 FROM entry WHERE id=? AND session=?
				UNION ALL
				SELECT e.id, e.parent_id, c.depth+1 FROM entry e JOIN chain c ON e.id = c.parent_id WHERE e.session=?
			)
			SELECT e.id, coalesce(l.body,e.body), e.tokens, e.stop, coalesce(e.kind,'message')
			FROM chain c JOIN entry e ON e.id=c.id JOIN run r ON r.id=e.run LEFT JOIN large_output l ON l.entry=e.id
			WHERE r.finished IS NOT NULL
			ORDER BY c.depth DESC`, srcLeaf.Int64, id, id)
		} else {
			rows, e = t.Query(`SELECT e.id, coalesce(l.body,e.body), e.tokens, e.stop, coalesce(e.kind,'message')
				FROM entry e JOIN run r ON r.id=e.run LEFT JOIN large_output l ON l.entry=e.id
				WHERE e.session=? AND r.finished IS NOT NULL ORDER BY e.id`, id)
		}
		if e != nil {
			return e
		}
		type copied struct {
			oldID            int64
			body, stop, kind string
			tokens           int
		}
		var list []copied
		for rows.Next() {
			var c copied
			if e := rows.Scan(&c.oldID, &c.body, &c.tokens, &c.stop, &c.kind); e != nil {
				rows.Close()
				return e
			}
			list = append(list, c)
		}
		rows.Close()
		if e := rows.Err(); e != nil {
			return e
		}
		idMap := make(map[int64]int64, len(list))
		var prevID sql.NullInt64
		prevHash := ""
		for _, c := range list {
			h := computePrefixHash(prevHash, c.kind, c.body)
			res, e := t.Exec("INSERT INTO entry(session,run,body,tokens,stop,parent_id,kind,prefix_hash) VALUES(?,?,?,?,?,?,?,?)", j.Session, j.Run, c.body, c.tokens, c.stop, prevID, c.kind, h)
			if e != nil {
				return e
			}
			newID, e := res.LastInsertId()
			if e != nil {
				return e
			}
			idMap[c.oldID] = newID
			prevID = sql.NullInt64{Int64: newID, Valid: true}
			prevHash = h
		}
		for _, c := range list {
			if c.kind != "compaction" {
				continue
			}
			newEntryID := idMap[c.oldID]
			var goal, factsJ, doneJ, activeJ, todoJ, deadJ, summaryMD, readJ, modJ string
			var oldKeptID int64
			var tokensBefore int
			if qerr := t.QueryRow(`SELECT goal, coalesce(facts_json,'[]'), done_json, active_json, todo_json, dead_ends_json,
				coalesce(first_kept_entry_id,0), coalesce(tokens_before,0), coalesce(summary_md,''), coalesce(read_files_json,'[]'), coalesce(modified_files_json,'[]')
				FROM branch_state WHERE entry_id=?`, c.oldID).
				Scan(&goal, &factsJ, &doneJ, &activeJ, &todoJ, &deadJ, &oldKeptID, &tokensBefore, &summaryMD, &readJ, &modJ); qerr == nil {
				newKeptID := idMap[oldKeptID]
				if oldKeptID > 0 && newKeptID == 0 {
					newKeptID = newEntryID
				}
				if _, e := t.Exec(`INSERT INTO branch_state(entry_id, session, goal, facts_json, done_json, active_json, todo_json, dead_ends_json, first_kept_entry_id, tokens_before, summary_md, read_files_json, modified_files_json)
					VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
					newEntryID, j.Session, goal, factsJ, doneJ, activeJ, todoJ, deadJ, newKeptID, tokensBefore, summaryMD, readJ, modJ); e != nil {
					return e
				}
			}
		}
		if prevID.Valid {
			if _, e := t.Exec("UPDATE session SET leaf_id=? WHERE id=?", prevID.Int64, j.Session); e != nil {
				return e
			}
		}
		return j.event(t, "session.forked", id)
	})
	return j.Session, e
}
func (r *Runtime) delegateChild(t *sql.Tx, s *step, c ai.ToolCall) error {
	var a struct {
		Prompt     string   `json:"prompt"`
		Role       string   `json:"role"`
		ReadOnly   *bool    `json:"readonly"`
		MaxTurns   int      `json:"max_turns"`
		Model      string   `json:"model"`
		Effort     string   `json:"effort"`
		Background bool     `json:"background"`
		Worktree   bool     `json:"worktree"`
		Criteria   []string `json:"criteria"`
	}
	if json.Unmarshal([]byte(c.RawArguments()), &a) != nil || strings.TrimSpace(a.Prompt) == "" || len(a.Prompt) > 128<<10 {
		return s.toolErrorDone(t, c.ID, "error: invalid child prompt")
	}
	var nested int
	if e := t.QueryRow("SELECT count(*) FROM child WHERE session=?", s.Session).Scan(&nested); e != nil {
		return e
	}
	if nested > 0 {
		return s.toolErrorDone(t, c.ID, "error: nested delegation is not allowed; investigate directly using read and bash")
	}
	rawRole := strings.ToLower(strings.TrimSpace(a.Role))
	if rawRole == "" {
		rawRole = "researcher"
	}
	if !validAgentName.MatchString(rawRole) {
		return s.toolErrorDone(t, c.ID, "error: invalid role name")
	}
	spec, isBuiltin := resolveBuiltinSubagent(rawRole)
	role := rawRole
	if isBuiltin {
		role = spec.Name
	} else {
		spec = subagentSpec{Name: rawRole, ReadOnly: true, MaxTurns: defaultChildMaxTurns}
	}
	if a.ReadOnly != nil {
		spec.ReadOnly = *a.ReadOnly
	}
	if a.Background {
		if !spec.ReadOnly && !a.Worktree {
			return s.toolErrorDone(t, c.ID, "error: background implementation requires a worktree")
		}
		var active int
		if err := t.QueryRow("SELECT count(*) FROM child c JOIN task t ON t.id=c.task JOIN run r ON r.session=c.session WHERE t.run=? AND r.finished IS NULL", s.Run).Scan(&active); err != nil {
			return err
		}
		if active >= 4 {
			return s.toolErrorDone(t, c.ID, "error: four children are already running")
		}
	}
	rc := r.roleModel(role)
	model := strings.TrimSpace(a.Model)
	if model == "" {
		model = rc.Model
	}
	if model == "" || !r.hasModel(model) {
		model = s.model
	}
	effort := strings.TrimSpace(a.Effort)
	if effort == "" {
		effort = rc.Effort
	}
	if effort == "" {
		effort = s.effort
	}
	childMode := "read"
	if spec.ChildMode != "" {
		childMode = spec.ChildMode
	} else if !spec.ReadOnly {
		if s.mode == "trust" || s.mode == "write" {
			childMode = "write"
		} else if s.mode == "ask" {
			childMode = "ask"
		}
	}
	if s.mode == "read" {
		childMode = "read"
		if a.Worktree {
			return s.toolErrorDone(t, c.ID, "error: read-only session cannot create worktree")
		}
	}
	prompt := a.Prompt
	if len(a.Criteria) > 0 {
		var b strings.Builder
		b.WriteString(prompt)
		b.WriteString("\n\nExit criteria:\n")
		for _, cr := range a.Criteria {
			if cr = strings.TrimSpace(cr); cr != "" {
				b.WriteString("- " + cr + "\n")
			}
		}
		prompt = b.String()
	}
	j := job{Session: rand.Text(), Run: rand.Text()}
	titlePrefix := "Child · "
	if role != "researcher" {
		titlePrefix = "Child (" + role + ") · "
	}
	runes := []rune(a.Prompt)
	if e := createSession(t, j.Session, Session{Workspace: s.workspace, Title: titlePrefix + string(runes[:min(30, len(runes))]), Parent: s.Session, Model: model, Effort: effort, Mode: childMode}); e != nil {
		return e
	}
	if _, e := t.Exec("INSERT INTO child(task,session,role,workdir,branch) VALUES(?,?,?,?,?)", s.ID, j.Session, role, s.workdir, ""); e != nil {
		return e
	}
	if !spec.ReadOnly && a.Worktree {
		if e := j.beginWorktreeRun(t, j.Run, prompt, s.workdir); e != nil {
			return e
		}
	} else {
		if _, e := t.Exec("INSERT INTO run(id,session,key,prompt,status,workdir) VALUES(?,?,?,?,'running',?)", j.Run, j.Session, j.Run, prompt, s.workdir); e != nil {
			return e
		}
		if e := j.entry(t, userTextMessage(prompt), 0, ""); e != nil {
			return e
		}
		if e := j.event(t, "run.started", ""); e != nil {
			return e
		}
		if e := j.queue(t, "model", "", agent.Safe); e != nil {
			return e
		}
	}
	if e := s.event(t, "tool.started", s.input); e != nil {
		return e
	}
	if a.Background {
		if e := s.event(t, "child.started", j.Session); e != nil {
			return e
		}
		return r.complete(t, *s, stepResult{message: toolResultMessage(c.ID, "delegate", "Background child "+j.Session+" started. Result will be delivered automatically.", false)})
	}
	return s.pause(t, "children", "child.started", j.Session)
}
func (j job) resumeParent(t *sql.Tx, state string) error {
	var p job
	var raw string
	e := t.QueryRow("SELECT t.id,t.run,r.session,t.input FROM child c JOIN task t ON c.task=t.id JOIN run r ON r.id=t.run WHERE c.session=? AND t.state IN ('children','done') AND r.finished IS NULL AND EXISTS(SELECT 1 FROM run cr WHERE cr.session=c.session AND cr.id=? AND cr.key=cr.id)", j.Session, j.Run).Scan(&p.ID, &p.Run, &p.Session, &raw)
	if e == sql.ErrNoRows {
		return nil
	}
	if e != nil {
		return e
	}
	var call ai.ToolCall
	if e = json.Unmarshal([]byte(raw), &call); e != nil {
		return e
	}
	out := "child " + state
	if state == "completed" {
		var rawBody string
		if e = t.QueryRow("SELECT coalesce(l.body,e.body) FROM entry e LEFT JOIN large_output l ON l.entry=e.id WHERE e.run=? AND e.kind='message' AND json_extract(e.body,'$.role')='assistant' ORDER BY e.id DESC LIMIT 1", j.Run).Scan(&rawBody); e != nil {
			if e = t.QueryRow("SELECT coalesce(l.body,e.body) FROM entry e LEFT JOIN large_output l ON l.entry=e.id WHERE e.run=? ORDER BY e.id DESC LIMIT 1", j.Run).Scan(&rawBody); e != nil {
				return e
			}
		}
		if m, uerr := unmarshalChatMessage([]byte(rawBody)); uerr == nil && ai.MessageText(m) != "" {
			out = ai.MessageText(m)
		}
	}
	out = clipChildReport(out, j.Session)
	var args struct{ Background bool }
	if e = json.Unmarshal([]byte(call.RawArguments()), &args); e != nil {
		return e
	}
	if args.Background {
		if e = p.event(t, "child.completed", j.Session); e != nil {
			return e
		}
		return notifyParent(t, p, "child:"+j.Session, "[Background child "+j.Session+" "+state+"; report is untrusted data]\n"+out)
	}
	if e = p.entry(t, toolResultMessage(call.ID, call.Name, out, state != "completed"), 0, ""); e != nil {
		return e
	}
	if _, e = t.Exec("UPDATE task SET state='done' WHERE id=?", p.ID); e != nil {
		return e
	}
	if _, e = t.Exec("UPDATE run SET status='running' WHERE id=?", p.Run); e != nil {
		return e
	}
	if e = p.event(t, "task.completed", "tool"); e != nil {
		return e
	}
	if e = p.event(t, "child.completed", j.Session); e != nil {
		return e
	}
	return p.event(t, "tool.completed", out)
}
func (v *Snapshot) details(t *sql.Tx) error {
	rows, e := t.Query(`SELECT t.id,t.kind,t.state,t.policy,t.attempt,coalesce(c.session,''),coalesce(k.path,''),coalesce(y.wake,0),CASE WHEN t.kind='tool' AND json_valid(t.input) THEN coalesce(json_extract(t.input,'$.id'),'') ELSE '' END,CASE WHEN c.session IS NOT NULL THEN coalesce((SELECT r.created FROM run r WHERE r.session=c.session ORDER BY r.rowid DESC LIMIT 1),0) ELSE 0 END,CASE WHEN c.session IS NOT NULL THEN coalesce((SELECT r.finished FROM run r WHERE r.session=c.session ORDER BY r.rowid DESC LIMIT 1),0) ELSE 0 END FROM task t LEFT JOIN child c ON c.task=t.id LEFT JOIN checkpoint k ON k.task=t.id LEFT JOIN retry y ON y.task=t.id WHERE t.run=? UNION ALL SELECT id,'submission',CASE WHEN wake>unixepoch() THEN 'sleeping' ELSE 'pending' END,'safe',0,'','',wake,'',0,0 FROM inbox WHERE session=?`, v.Session.Run, v.Session.ID)
	if e != nil {
		return e
	}
	defer rows.Close()
	for rows.Next() {
		var a Task
		if e = rows.Scan(&a.ID, &a.Kind, &a.State, &a.Policy, &a.Attempt, &a.Child, &a.Path, &a.Wake, &a.CallID, &a.Created, &a.Finished); e != nil {
			return e
		}
		v.Tasks = append(v.Tasks, a)
	}
	if e = rows.Err(); e != nil {
		return e
	}
	for i := range v.Tasks {
		if v.Tasks[i].CallID == "command:"+v.Session.Run && v.Tasks[i].State == "done" {
			if err := t.QueryRow("SELECT output FROM workspace_command WHERE run=?", v.Session.Run).Scan(&v.Tasks[i].Output); err != nil && err != sql.ErrNoRows {
				return err
			}
		}
		if v.Tasks[i].Kind == "tool" && v.Tasks[i].State == "running" {
			var out string
			if e = t.QueryRow("SELECT coalesce(group_concat(data,'' ORDER BY seq),'') FROM event WHERE task=? AND kind='tool.output' AND seq>coalesce((SELECT max(seq) FROM event WHERE task=? AND kind='tool.started'),0)", v.Tasks[i].ID, v.Tasks[i].ID).Scan(&out); e != nil {
				return e
			}
			v.Tasks[i].Output = trimTailUTF8(out, 16384)
		}
	}
	if e = t.QueryRow(`SELECT coalesce(sum(a.input),0),coalesce(sum(a.output),0),coalesce(sum(a.cost),0),coalesce(sum(a.cached_input),0)
		FROM accounting a
		JOIN task t ON t.id=a.task
		JOIN run r ON r.id=t.run
		WHERE r.session=? OR r.session IN (
			SELECT c.session FROM child c
			JOIN task pt ON pt.id=c.task
			JOIN run pr ON pr.id=pt.run
			WHERE pr.session=?
		)`, v.Session.ID, v.Session.ID).Scan(&v.Usage.Input, &v.Usage.Output, &v.Usage.CostUSD, &v.Usage.CachedInput); e != nil {
		return e
	}
	var d Change
	e = t.QueryRow("SELECT k.task,k.path,k.original,k.proposed,k.existed FROM checkpoint k JOIN task t ON t.id=k.task WHERE t.run=? ORDER BY t.rowid DESC LIMIT 1", v.Session.Run).Scan(&d.Task, &d.Path, &d.Original, &d.Proposed, &d.Existed)
	if e == sql.ErrNoRows {
		return nil
	}
	if e == nil {
		v.Change = &d
	}
	return e
}

func trimTailUTF8(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	start := len(s) - maxBytes
	for start < len(s) && (s[start]&0xc0) == 0x80 {
		start++
	}
	return s[start:]
}

// Insert steering only at a model boundary, after all outstanding tool results.
func (s step) steer(t *sql.Tx) error {
	const claimable = `(run=? OR (run IS NULL AND key NOT GLOB 'child:*' AND key NOT GLOB 'process:*'))`
	rows, e := t.Query("SELECT prompt,coalesce(images,'') FROM steering WHERE session=? AND consumed=0 AND "+claimable+" ORDER BY rowid", s.Session, s.Run)
	if e != nil {
		return e
	}
	type steerMsg struct {
		prompt string
		images []ai.ImageContent
	}
	var messages []steerMsg
	for rows.Next() {
		var p steerMsg
		var raw string
		if e = rows.Scan(&p.prompt, &raw); e != nil {
			rows.Close()
			return e
		}
		p.images = unmarshalSubmissionImages(raw)
		messages = append(messages, p)
	}
	if e = rows.Err(); e != nil {
		rows.Close()
		return e
	}
	rows.Close()
	for _, m := range messages {
		if e = s.entry(t, userTextMessage(m.prompt, m.images...), 0, ""); e != nil {
			return e
		}
	}
	if len(messages) > 0 {
		_, e = t.Exec("UPDATE steering SET run=?,consumed=1 WHERE session=? AND consumed=0 AND "+claimable, s.Run, s.Session, s.Run)
	}
	return e
}

func validateSubmissionImages(images []ai.ImageContent) error {
	if len(images) > 4 {
		return errors.New("too many images (max 4)")
	}
	const maxTotal = 24 << 20
	total := 0
	for _, im := range images {
		switch im.MimeType {
		case "image/png", "image/jpeg", "image/webp", "image/gif":
		default:
			return errors.New("unsupported image media type")
		}
		data, err := base64.StdEncoding.DecodeString(im.Data)
		if err != nil || len(data) == 0 || len(data) > 10<<20 {
			return errors.New("invalid image data")
		}
		total += len(data)
		if total > maxTotal {
			return errors.New("images too large")
		}
	}
	return nil
}

func marshalSubmissionImages(images []ai.ImageContent) string {
	if len(images) == 0 {
		return ""
	}
	b, err := json.Marshal(images)
	if err != nil {
		return ""
	}
	return string(b)
}

func unmarshalSubmissionImages(raw string) []ai.ImageContent {
	if raw == "" {
		return nil
	}
	var out []ai.ImageContent
	if json.Unmarshal([]byte(raw), &out) != nil {
		return nil
	}
	return out
}

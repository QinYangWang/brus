package durable

import (
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/QinYangWang/brus/ai"
	"github.com/QinYangWang/brus/tools"
)

func insertV6Entry(t *testing.T, db *sql.DB, sessionID, runID, body, stop string, parent *int64) int64 {
	t.Helper()
	var parentVal any
	if parent != nil {
		parentVal = *parent
	}
	res, err := db.Exec("INSERT INTO entry(session,run,body,tokens,stop,parent_id,kind,prefix_hash) VALUES(?,?,?,0,?,?,'message','')", sessionID, runID, body, stop, parentVal)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	return id
}

func TestMigrateV6ToV7PreservesHistoryAndToolLinkage(t *testing.T) {
	wsRaw := t.TempDir()
	ws, err := filepath.EvalSymlinks(wsRaw)
	if err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(t.TempDir(), "v6.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	schemaV6 := strings.Replace(schema, "PRAGMA user_version=7", "PRAGMA user_version=6", 1)
	if _, err = db.Exec(schemaV6); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO workspace(id,root) VALUES('w',?)", ws); err != nil {
		t.Fatal(err)
	}
	sid := "s-migrate"
	if _, err = db.Exec("INSERT INTO session(id,workspace,title,model) VALUES(?,?,?,?)", sid, "w", "Old session", "test-model"); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO run(id,session,key,prompt,status,finished) VALUES('r1',?,?,?,?,1)", sid, "k1", "old prompt", "completed"); err != nil {
		t.Fatal(err)
	}

	pngB64 := base64.StdEncoding.EncodeToString([]byte("fake-png-bytes"))
	userBody, _ := json.Marshal(map[string]any{"role": "user", "content": "look at this", "images": []map[string]string{{"MediaType": "image/png", "Base64": pngB64}}})
	p := insertV6Entry(t, db, sid, "r1", string(userBody), "", nil)
	assistantOld := `{"role":"assistant","content":"checking","reasoning":"let me inspect","tool_calls":[{"id":"call_a","type":"function","function":{"name":"read","arguments":"{\"path\":\"demo\"}"}},{"id":"call_b","type":"function","function":{"name":"bash","arguments":"{\"command\":\"false\"}"}}]}`
	p = insertV6Entry(t, db, sid, "r1", assistantOld, "tool_calls", &p)
	p = insertV6Entry(t, db, sid, "r1", `{"role":"tool","content":"file contents","tool_call_id":"call_a"}`, "", &p)
	p = insertV6Entry(t, db, sid, "r1", `{"role":"tool","content":"error: exit status 1","tool_call_id":"call_b"}`, "", &p)

	longOutput := strings.Repeat("long-line-", 1500)
	largeBody, _ := json.Marshal(map[string]any{"role": "tool", "content": longOutput, "tool_call_id": "call_c"})
	p = insertV6Entry(t, db, sid, "r1", `{"role":"assistant","tool_calls":[{"id":"call_c","type":"function","function":{"name":"grep","arguments":"{\"pattern\":\"x\"}"}}]}`, "tool_calls", &p)
	pLarge := insertV6Entry(t, db, sid, "r1", "{}", "", &p)
	if _, err = db.Exec("INSERT INTO large_output VALUES(?,?)", pLarge, string(largeBody)); err != nil {
		t.Fatal(err)
	}
	pFinal := insertV6Entry(t, db, sid, "r1", `{"role":"assistant","content":"done earlier"}`, "stop", &pLarge)

	if _, err = db.Exec("UPDATE session SET leaf_id=? WHERE id=?", pFinal, sid); err != nil {
		t.Fatal(err)
	}
	db.Close()

	var lastOutbound []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/chat/completions") {
			lastOutbound, _ = io.ReadAll(r.Body)
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, "data: {\"id\":\"c2\",\"model\":\"m\",\"choices\":[{\"delta\":{\"content\":\"migrated ok\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
			return
		}
		w.WriteHeader(404)
	}))
	defer srv.Close()

	openCfg := Config{
		Path:  dbPath,
		Roots: map[string]string{"w": wsRaw},
		Tools: tools.Builtins(tools.Options{}),
		Models: map[string]ModelEndpoint{
			"test-model": {
				Model:   ai.Model{ID: "m", API: ai.APIOpenAICompletions, BaseURL: srv.URL + "/v1", ContextWindow: 128000, MaxTokens: 1024},
				Options: ai.StreamOptions{BaseURL: srv.URL + "/v1", APIKey: "sk-test"},
			},
		},
	}
	r, err := Open(openCfg)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	chk, _ := sql.Open("sqlite", dbPath)
	var uv int
	chk.QueryRow("PRAGMA user_version").Scan(&uv)
	chk.Close()
	if uv != 7 {
		t.Fatalf("expected user_version=7 after Open, got %d", uv)
	}

	snap, err := r.Snapshot(t.Context(), sid, 0)
	if err != nil {
		t.Fatal(err)
	}
	var foundUserImg, foundToolA, foundToolB, foundLarge, foundFinal bool
	for _, e := range snap.Entries {
		switch m := e.Message.(type) {
		case ai.UserMessage:
			for _, b := range m.Content {
				switch im := b.(type) {
				case ai.ImageContent:
					if im.MimeType == "image/png" && im.Data == pngB64 {
						foundUserImg = true
					}
				case *ai.ImageContent:
					if im != nil && im.MimeType == "image/png" && im.Data == pngB64 {
						foundUserImg = true
					}
				}
			}
		case ai.ToolResultMessage:
			text := ai.MessageText(m)
			if m.ToolCallID == "call_a" {
				if m.ToolName != "read" || text != "file contents" || m.IsError {
					t.Fatalf("bad call_a result: %+v", m)
				}
				foundToolA = true
			}
			if m.ToolCallID == "call_b" {
				if m.ToolName != "bash" || !m.IsError || text != "error: exit status 1" {
					t.Fatalf("bad call_b result: %+v", m)
				}
				foundToolB = true
			}
			if m.ToolCallID == "call_c" && text == longOutput && m.ToolName == "grep" {
				foundLarge = true
			}
		}
		if ai.MessageText(e.Message) == "done earlier" {
			foundFinal = true
		}
	}
	if !foundUserImg || !foundToolA || !foundToolB || !foundLarge || !foundFinal {
		t.Fatalf("missing migrated content: img=%v a=%v b=%v large=%v final=%v", foundUserImg, foundToolA, foundToolB, foundLarge, foundFinal)
	}

	_, err = r.Submit(t.Context(), sid, "after-migrate", "continue please")
	if err != nil {
		t.Fatal(err)
	}
	done := wait(t, r, sid, "completed")
	if done.Session.Status != "completed" {
		t.Fatalf("post-migration turn failed: %+v", done)
	}
	var wireBody struct {
		Messages []map[string]any `json:"messages"`
	}
	if err := json.Unmarshal(lastOutbound, &wireBody); err != nil || len(wireBody.Messages) == 0 {
		t.Fatalf("invalid outbound request: %v", err)
	}
	toolWireCount := 0
	for _, m := range wireBody.Messages {
		if m["role"] == "tool" {
			toolWireCount++
			if m["tool_call_id"] == nil || m["content"] == nil {
				t.Fatalf("malformed wire tool message: %v", m)
			}
		}
	}
	if toolWireCount != 3 {
		t.Fatalf("expected migrated tool results on wire, got %d", toolWireCount)
	}

	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	r2, err := Open(openCfg)
	if err != nil {
		t.Fatalf("reopen migrated db failed: %v", err)
	}
	r2.Close()
}

func TestRejectsUnsupportedDatabaseVersions(t *testing.T) {
	for _, version := range []int{1, 5, 8} {
		t.Run(fmt.Sprint(version), func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "db.sqlite")
			db, err := sql.Open("sqlite", p)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = db.Exec(fmt.Sprintf("CREATE TABLE legacy_x(v INT); PRAGMA user_version=%d;", version)); err != nil {
				t.Fatal(err)
			}
			db.Close()
			r, err := Open(Config{Path: p, Roots: map[string]string{"w": t.TempDir()}})
			if r != nil {
				r.Close()
			}
			if !errors.Is(err, ErrUnsupportedDatabaseVersion) {
				t.Fatalf("version %d: expected ErrUnsupportedDatabaseVersion, got %v", version, err)
			}
		})
	}
}

func TestMigrateV6FailureRollsBackAtomically(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "rollback.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	schemaV6 := strings.Replace(schema, "PRAGMA user_version=7", "PRAGMA user_version=6", 1)
	if _, err = db.Exec(schemaV6); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO entry(session,run,body,tokens,stop,kind) VALUES('s','r','{\"role\":\"user\",\"content\":\"ok\"}',0,'','message')"); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO entry(session,run,body,tokens,stop,kind) VALUES('s','r','{broken',0,'','message')"); err != nil {
		t.Fatal(err)
	}
	db.Close()

	r, err := Open(Config{Path: dbPath})
	if r != nil {
		r.Close()
	}
	if err == nil {
		t.Fatal("expected migration to fail on malformed entry")
	}
	chk, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer chk.Close()
	var uv int
	if err = chk.QueryRow("PRAGMA user_version").Scan(&uv); err != nil || uv != 6 {
		t.Fatalf("expected user_version to stay 6 after rollback, got %d err=%v", uv, err)
	}
	var first string
	if err = chk.QueryRow("SELECT body FROM entry ORDER BY id LIMIT 1").Scan(&first); err != nil || first != `{"role":"user","content":"ok"}` {
		t.Fatalf("first row was not rolled back: %q err=%v", first, err)
	}
}

func TestMigrateV6TasksAndQueuedImages(t *testing.T) {
	r, err := Open(Config{Path: filepath.Join(t.TempDir(), "t.db"), Roots: map[string]string{"w": t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	pngB64 := base64.StdEncoding.EncodeToString([]byte("png"))
	imgJSON, _ := json.Marshal([]map[string]string{{"MediaType": "image/png", "Base64": pngB64}})
	callInput := `{"id":"pending_call","type":"function","function":{"name":"bash","arguments":"{\"command\":\"echo queued\"}"}}`

	tx, err := r.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err = tx.Exec("INSERT INTO task(id,kind,input,state) VALUES('t-pending','tool',?,'pending')", callInput); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec("INSERT INTO session(id,workspace,title) VALUES('sx','w','queued')"); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec("INSERT INTO steering(session,key,run,prompt,images) VALUES('sx','k1',NULL,'steer',?)", string(imgJSON)); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec("INSERT INTO inbox(id,session,key,prompt,wake,images) VALUES('i1','sx','k2','queued',9999999999,?)", string(imgJSON)); err != nil {
		t.Fatal(err)
	}
	if err = migrateV6ToV7(tx); err != nil {
		t.Fatal(err)
	}
	var gotInput string
	if err = tx.QueryRow("SELECT input FROM task WHERE id='t-pending'").Scan(&gotInput); err != nil {
		t.Fatal(err)
	}
	var tc ai.ToolCall
	if err = json.Unmarshal([]byte(gotInput), &tc); err != nil || tc.Name != "bash" || tc.ID != "pending_call" || tc.Arguments["command"] != "echo queued" {
		t.Fatalf("task input migration failed: %s err=%v", gotInput, err)
	}
	for _, q := range []string{"SELECT images FROM steering WHERE key='k1'", "SELECT images FROM inbox WHERE id='i1'"} {
		var raw string
		if err = tx.QueryRow(q).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		imgs := unmarshalSubmissionImages(raw)
		if len(imgs) != 1 || imgs[0].Data != pngB64 || imgs[0].MimeType != "image/png" {
			t.Fatalf("image JSON migration failed for %s: %s", q, raw)
		}
	}
}

package durable

import (
	"database/sql"
	"github.com/QinYangWang/brus/ai"

	"testing"
)

func TestRecallAndReorderQueue(t *testing.T) {
	r, err := Open(Config{Path: ":memory:"})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	ctx := t.Context()
	err = r.tx(ctx, func(tx *sql.Tx) error {
		_, e := tx.Exec(`INSERT INTO workspace(id,root) VALUES('w','root');
 INSERT INTO session(id,workspace,title,model) VALUES('s','w','a','m');
 INSERT INTO run(id,session,key,prompt,status) VALUES('r','s','busy','busy','running')`)
		if e != nil {
			return e
		}
		return notifyParent(tx, job{Run: "r", Session: "s"}, "child:note", "child event")
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, sub := range []Submission{
		{Key: "a", Prompt: "A"}, {Key: "b", Prompt: "B"},
		{Key: "turn", Steer: true, Prompt: "during", Images: []ai.ImageContent{ai.ImageContent{Type: "image", Data: "AQ==", MimeType: "image/png"}}},
		{Key: "sleep", Prompt: "later", Wake: 1 << 40},
	} {
		if _, err := r.Schedule(ctx, "s", sub); err != nil {
			t.Fatal(err)
		}
	}
	op := func(action, key string) []Submission {
		t.Helper()
		rows, err := r.QueuedInput(ctx, "s", QueueRequest{Action: action, Key: key, Run: "r"})
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	if rows := op("list", ""); len(rows) != 3 || rows[0].Prompt != "during" || len(rows[0].Images) != 0 {
		t.Fatal(rows)
	}
	op("first", "b")
	if rows := op("take", ""); len(rows) != 3 || len(rows[0].Images) != 1 || rows[1].Key != "b" || rows[2].Key != "a" {
		t.Fatal(rows)
	}
	if rows := op("take", ""); len(rows) != 0 {
		t.Fatal(rows)
	}
	var n int
	if err := r.db.QueryRow("SELECT (SELECT COUNT(*) FROM steering)+(SELECT COUNT(*) FROM inbox)").Scan(&n); err != nil || n != 2 {
		t.Fatal(n, err)
	}
}

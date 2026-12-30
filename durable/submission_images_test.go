package durable

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"github.com/QinYangWang/brus/ai"
	"image"
	"image/png"
	"path/filepath"
	"testing"
)

func TestSubmissionImagesImmediateQueuedAndSteer(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	img := ai.ImageContent{Type: "image", Data: base64.StdEncoding.EncodeToString(buf.Bytes()), MimeType: "image/png"}

	r, err := Open(Config{Path: ":memory:"})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	ctx := context.Background()
	sid := "simg"
	err = r.tx(ctx, func(tx *sql.Tx) error {
		if _, e := tx.Exec("INSERT INTO workspace(id,root) VALUES('ws','ws-root')"); e != nil {
			return e
		}
		_, e := tx.Exec("INSERT INTO session(id,workspace,title,model) VALUES(?,?,?,?)", sid, "ws", "img", "m1")
		return e
	})
	if err != nil {
		t.Fatal(err)
	}

	// Immediate run: images land in the user message entry.
	if _, err := r.Schedule(ctx, sid, Submission{Key: "imm", Prompt: "看图", Images: []ai.ImageContent{img}}); err != nil {
		t.Fatal(err)
	}
	snap, err := r.Snapshot(ctx, sid, 0)
	if err != nil {
		t.Fatal(err)
	}
	foundUser := false
	for _, e := range snap.Entries {
		if e.Message.GetRole() == "user" && ai.MessageText(e.Message) == "看图" {
			foundUser = true
			if len(messageImages(e.Message)) != 1 || messageImages(e.Message)[0].Data != img.Data {
				t.Fatalf("user entry lost images: %+v", e.Message)
			}
		}
	}
	if !foundUser {
		t.Fatal("immediate user entry not found")
	}

	// Finish any run created by the immediate Schedule above before inserting a busy run (one_active index).
	err = r.tx(ctx, func(tx *sql.Tx) error {
		if _, e := tx.Exec("UPDATE run SET finished=unixepoch(), status='completed' WHERE session=? AND finished IS NULL", sid); e != nil {
			return e
		}
		_, e := tx.Exec("INSERT INTO run(id,session,key,prompt,status) VALUES('runbusy',?,'busy','busy','running')", sid)
		return e
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Schedule(ctx, sid, Submission{Key: "q1", Prompt: "queued image", Images: []ai.ImageContent{img}, Wake: 1 << 30}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Schedule(ctx, sid, Submission{Key: "st1", Prompt: "steer image", Images: []ai.ImageContent{img}, Steer: true}); err != nil {
		t.Fatal(err)
	}

	// Complete runbusy so promote() can dispatch the queued inbox item, and steer into runbusy.
	err = r.tx(ctx, func(tx *sql.Tx) error {
		s := step{job: job{Run: "runbusy", Session: sid}}
		if e := s.steer(tx); e != nil {
			return e
		}
		if _, e := tx.Exec("UPDATE run SET finished=unixepoch(), status='completed' WHERE id='runbusy'"); e != nil {
			return e
		}
		if _, e := tx.Exec("UPDATE inbox SET wake=0 WHERE session=?", sid); e != nil {
			return e
		}
		return promote(tx)
	})
	if err != nil {
		t.Fatal(err)
	}
	snap2, err := r.Snapshot(ctx, sid, 0)
	if err != nil {
		t.Fatal(err)
	}
	gotQueued, gotSteer := false, false
	for _, e := range snap2.Entries {
		if e.Message.GetRole() != "user" {
			continue
		}
		if ai.MessageText(e.Message) == "queued image" && len(messageImages(e.Message)) == 1 && messageImages(e.Message)[0].Data == img.Data {
			gotQueued = true
		}
		if ai.MessageText(e.Message) == "steer image" && len(messageImages(e.Message)) == 1 && messageImages(e.Message)[0].Data == img.Data {
			gotSteer = true
		}
	}
	if !gotQueued || !gotSteer {
		t.Fatalf("promoted images missing: queued=%v steer=%v", gotQueued, gotSteer)
	}
	_ = filepath.Join
}

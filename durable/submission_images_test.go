package durable

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"image"
	"image/png"
	"path/filepath"
	"testing"

	"github.com/QinYangWang/brus/ai"
)

func TestSubmissionImagesImmediateQueuedAndSteer(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	img := ai.Image{MediaType: "image/png", Base64: base64.StdEncoding.EncodeToString(buf.Bytes())}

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
	if _, err := r.Schedule(ctx, sid, Submission{Key: "imm", Prompt: "看图", Images: []ai.Image{img}}); err != nil {
		t.Fatal(err)
	}
	snap, err := r.Snapshot(ctx, sid, 0)
	if err != nil {
		t.Fatal(err)
	}
	foundUser := false
	for _, e := range snap.Entries {
		if e.Message.Role == "user" && e.Message.Content == "看图" {
			foundUser = true
			if len(e.Message.Images) != 1 || e.Message.Images[0].Base64 != img.Base64 {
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
	if _, err := r.Schedule(ctx, sid, Submission{Key: "q1", Prompt: "queued image", Images: []ai.Image{img}, Wake: 1 << 30}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Schedule(ctx, sid, Submission{Key: "st1", Prompt: "steer image", Images: []ai.Image{img}, Steer: true}); err != nil {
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
		if e.Message.Role != "user" {
			continue
		}
		if e.Message.Content == "queued image" && len(e.Message.Images) == 1 && e.Message.Images[0].Base64 == img.Base64 {
			gotQueued = true
		}
		if e.Message.Content == "steer image" && len(e.Message.Images) == 1 && e.Message.Images[0].Base64 == img.Base64 {
			gotSteer = true
		}
	}
	if !gotQueued || !gotSteer {
		t.Fatalf("promoted images missing: queued=%v steer=%v", gotQueued, gotSteer)
	}
	_ = filepath.Join
}

package durable

import (
	"testing"
)

func TestSnapshotEntryCarriesRunTiming(t *testing.T) {
	c := config(t)
	r := start(t, c)
	defer r.Close()
	id := session(t, r)
	if _, err := r.Submit(t.Context(), id, "k1", "read demo"); err != nil {
		t.Fatal(err)
	}
	s := wait(t, r, id, "completed")
	if len(s.Entries) != 4 {
		t.Fatalf("expected 4 entries, got %d", len(s.Entries))
	}
	for _, e := range s.Entries {
		if e.RunID == "" || e.Created <= 0 || e.Finished <= 0 || e.Status != "completed" {
			t.Fatalf("entry missing run metadata: %+v", e)
		}
	}
	// Model context path stays lean and compatible.
	r.Close()
	r = start(t, c)
	defer r.Close()
	s2, err := r.Snapshot(t.Context(), id, 0)
	if err != nil || len(s2.Entries) != 4 || s2.Entries[0].Created != s.Entries[0].Created {
		t.Fatalf("restart lost run timing: %v %+v", err, s2.Entries)
	}
}

package durable

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
)

func TestMigrationDropsDeliveryAndRunPlanTablesAcrossRestart(t *testing.T) {
	dir := t.TempDir()
	ws := filepath.Join(dir, "ws")
	if err := os.MkdirAll(ws, 0o700); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(dir, "brus.db")
	cfg := Config{Path: dbPath, Roots: map[string]string{"w": ws}}

	r, err := Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}

	raw, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = raw.Exec(`
CREATE TABLE run_plan(run TEXT PRIMARY KEY, goal TEXT);
CREATE TABLE run_delivery(run TEXT PRIMARY KEY, status TEXT);
INSERT INTO run_plan(run, goal) VALUES('legacy', 'ship it');
INSERT INTO run_delivery(run, status) VALUES('legacy', 'active');
PRAGMA user_version=5;`)
	if err != nil {
		raw.Close()
		t.Fatal(err)
	}
	raw.Close()

	r2, err := Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	assertTablesGone := func(rt *Runtime) {
		for _, table := range []string{"run_plan", "run_delivery"} {
			var n int
			if err := rt.db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name=?", table).Scan(&n); err != nil || n != 0 {
				t.Fatalf("expected %s dropped after v6 migration, count=%d err=%v", table, n, err)
			}
		}
	}
	assertTablesGone(r2)
	if err := r2.Close(); err != nil {
		t.Fatal(err)
	}

	// Reopen to verify restart after migration.
	r3, err := Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer r3.Close()
	assertTablesGone(r3)
}

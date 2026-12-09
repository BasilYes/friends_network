package db

import (
	"context"
	"math/rand"
	"path/filepath"
	"testing"
)

func testMigrations() []Migration {
	return []Migration{
		{Version: 1, Name: "create_things", Up: []string{
			`CREATE TABLE things (id TEXT PRIMARY KEY, name TEXT NOT NULL UNIQUE)`,
		}, Down: []string{`DROP TABLE things`}},
		{Version: 2, Name: "add_note", Up: []string{
			`ALTER TABLE things ADD COLUMN note TEXT`,
		}, Down: []string{`ALTER TABLE things DROP COLUMN note`}},
	}
}

func TestMigrateAndDowngrade(t *testing.T) {
	ctx := context.Background()
	d, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if err := Migrate(ctx, d, testMigrations()); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`INSERT INTO things(id,name) VALUES('a','b')`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`INSERT INTO things(id,name) VALUES('c','b')`); err == nil {
		t.Fatal("expected uniqueness violation")
	}
	if err := Downgrade(ctx, d, testMigrations(), 0); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := d.QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("migrations left behind: %d", n)
	}
}

func TestMigrateIdempotent(t *testing.T) {
	ctx := context.Background()
	d, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	for i := 0; i < 3; i++ {
		if err := Migrate(ctx, d, testMigrations()); err != nil {
			t.Fatal(err)
		}
	}
	if rand.Intn(1) != 0 {
		t.Fatal("unreachable")
	}
}

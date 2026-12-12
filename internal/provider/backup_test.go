package provider

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/basilyes/friends_network/internal/pki"
)

// newBackupProvider initializes a provider with one network and returns its
// directory path (the service is closed again).
func newBackupProvider(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if _, err := Init(context.Background(), InitOptions{Dir: dir, ProviderName: "Alice",
		AdminPassword: "password123", AdminAddr: "127.0.0.1:0"}); err != nil {
		t.Fatal(err)
	}
	svc, err := Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateNetwork(context.Background(), "family", nil); err != nil {
		svc.Close()
		t.Fatal(err)
	}
	if err := svc.Close(); err != nil {
		t.Fatal(err)
	}
	return dir
}

func backupNames(t *testing.T, in string) []string {
	t.Helper()
	f, err := os.Open(in)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	var names []string
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if hdr.Typeflag == tar.TypeReg {
			names = append(names, filepath.Base(hdr.Name))
		}
	}
	sort.Strings(names)
	return names
}

// extractBackupEntries unpacks the regular files of an archive into dir. A
// non-empty keep map restricts extraction to the named files.
func extractBackupEntries(t *testing.T, in, dir string, keep map[string]bool) {
	t.Helper()
	f, err := os.Open(in)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		name := filepath.Base(hdr.Name)
		if len(keep) > 0 && !keep[name] {
			continue
		}
		b, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestBackupArchiveIsPrivateAndComplete(t *testing.T) {
	dir := newBackupProvider(t)
	out := filepath.Join(t.TempDir(), "backup.tar.gz")
	if err := Backup(context.Background(), dir, out); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(out)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("archive mode = %v, want 0600", info.Mode().Perm())
	}
	names := backupNames(t, out)
	want := []string{"config.json", "master.key", "provider.db"}
	if len(names) != len(want) {
		t.Fatalf("archive contains %v, want %v", names, want)
	}
	for i := range names {
		if names[i] != want[i] {
			t.Fatalf("archive contains %v, want %v", names, want)
		}
	}
}

func TestDatabaseOnlyBackupIsUnusable(t *testing.T) {
	dir := newBackupProvider(t)
	out := filepath.Join(t.TempDir(), "backup.tar.gz")
	if err := Backup(context.Background(), dir, out); err != nil {
		t.Fatal(err)
	}

	// Without master.key the database cannot even be opened.
	dbOnly := t.TempDir()
	extractBackupEntries(t, out, dbOnly, map[string]bool{"provider.db": true, "config.json": true})
	if _, err := Open(context.Background(), dbOnly); err == nil || !strings.Contains(err.Error(), "master key") {
		t.Fatalf("database-only restore unexpectedly opened: %v", err)
	}

	// A foreign master key opens the config but cannot unlock the stored
	// control-plane key, so the secrets stay sealed.
	foreign := t.TempDir()
	extractBackupEntries(t, out, foreign, map[string]bool{"provider.db": true, "config.json": true})
	key, err := pki.NewMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	if err := SaveMasterKey(filepath.Join(foreign, "master.key"), key); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(context.Background(), foreign); err == nil || !strings.Contains(err.Error(), "unlock control-plane") {
		t.Fatalf("foreign master key unexpectedly opened the backup: %v", err)
	}
}

func TestRestoreRefusesPopulatedDirectory(t *testing.T) {
	dirA := newBackupProvider(t)
	out := filepath.Join(t.TempDir(), "backup.tar.gz")
	if err := Backup(context.Background(), dirA, out); err != nil {
		t.Fatal(err)
	}

	// An existing provider directory is never overwritten by a restore.
	dirB := t.TempDir()
	if _, err := Init(context.Background(), InitOptions{Dir: dirB, ProviderName: "Bob",
		AdminPassword: "password123", AdminAddr: "127.0.0.1:0"}); err != nil {
		t.Fatal(err)
	}
	if _, err := Restore(context.Background(), dirB, out); err == nil || !strings.Contains(err.Error(), "provider already exists") {
		t.Fatalf("restore into a populated directory succeeded: %v", err)
	}

	svcA, err := Open(context.Background(), dirA)
	if err != nil {
		t.Fatal(err)
	}
	defer svcA.Close()
	svcB, err := Open(context.Background(), dirB)
	if err != nil {
		t.Fatal(err)
	}
	defer svcB.Close()
	if svcB.Provider().ID == svcA.Provider().ID {
		t.Fatal("restore overwrote the existing provider")
	}
}

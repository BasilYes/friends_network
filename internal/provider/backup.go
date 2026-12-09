package provider

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

// Backup writes the database, master key and config to a tar.gz archive.
// The archive contains secrets and must be stored with 0600 permissions.
func Backup(ctx context.Context, dir, out string) error {
	svc, err := Open(ctx, dir)
	if err != nil {
		return err
	}
	if _, err := svc.store.DB().ExecContext(ctx, `PRAGMA wal_checkpoint(FULL)`); err != nil {
		svc.Close()
		return err
	}
	paths := svc.Paths()
	svc.Close()
	files := map[string]string{
		filepath.Base(paths.DBPath):        paths.DBPath,
		filepath.Base(paths.MasterKeyPath): paths.MasterKeyPath,
		filepath.Base(paths.ConfigPath):    paths.ConfigPath,
	}
	f, err := os.Create(out)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := f.Chmod(0o600); err != nil {
		return err
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	for name, path := range files {
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: int64(info.Mode().Perm()), Size: int64(len(b)), ModTime: info.ModTime()}); err != nil {
			return err
		}
		if _, err := tw.Write(b); err != nil {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return gz.Close()
}

// Restore extracts a backup into a clean directory and verifies it opens.
func Restore(ctx context.Context, dir, in string) (*ProviderRecord, error) {
	if _, err := os.Stat(Layout(dir).DBPath); err == nil {
		return nil, fmt.Errorf("provider already exists at %s; restore into a clean directory", dir)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	f, err := os.Open(in)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		name := filepath.Base(hdr.Name)
		if name == "." || name == "/" || name == "" {
			continue
		}
		b, err := io.ReadAll(io.LimitReader(tr, 128<<20))
		if err != nil {
			return nil, err
		}
		mode := os.FileMode(hdr.Mode)
		if mode == 0 {
			mode = 0o600
		}
		if err := writeAtomic(filepath.Join(dir, name), b, mode); err != nil {
			return nil, err
		}
	}
	svc, err := Open(ctx, dir)
	if err != nil {
		return nil, err
	}
	defer svc.Close()
	return svc.store.GetProvider(ctx)
}

// Now is a small helper for tests.
func Now() time.Time { return time.Now() }

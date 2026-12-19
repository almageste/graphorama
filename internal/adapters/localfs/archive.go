package localfs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/almageste/graphorama/internal/app"
)

// ArchiveStore files the originals in a folder (external disk, NAS): the cold archive without S3
// (F-25). Only the CLI writes to it.
type ArchiveStore struct{ store }

var _ app.ArchiveStore = ArchiveStore{}

func NewArchiveStore(dir string) (ArchiveStore, error) {
	s, err := openStore(dir)
	return ArchiveStore{s}, err
}

// Stat reads the archived file again to compute its hash: a local disk is quick to read, and no
// stored hash can drift from the actual content.
func (s ArchiveStore) Stat(_ context.Context, key string) (app.ArchivedFile, bool, error) {
	if err := app.CheckFileKey(key); err != nil {
		return app.ArchivedFile{}, false, err
	}
	f, err := s.root.Open(key)
	if errors.Is(err, fs.ErrNotExist) {
		return app.ArchivedFile{}, false, nil
	}
	if err != nil {
		return app.ArchivedFile{}, false, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return app.ArchivedFile{}, false, fmt.Errorf("archive %s: %w", key, err)
	}
	return app.ArchivedFile{Size: n, SHA256: hex.EncodeToString(h.Sum(nil))}, true, nil
}

func (s ArchiveStore) Put(_ context.Context, key string, body io.Reader, size int64, _ string) (err error) {
	if err := app.CheckFileKey(key); err != nil {
		return err
	}
	if dir := filepath.Dir(key); dir != "." {
		if err := s.root.MkdirAll(dir, 0o750); err != nil {
			return err
		}
	}
	tmp := fmt.Sprintf("%s.%d.tmp", key, time.Now().UnixNano())
	f, err := s.root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o640)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = s.root.Remove(tmp)
		}
	}()
	n, err := io.Copy(f, body)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fmt.Errorf("archive %s: %w", key, err)
	}
	if n != size {
		return fmt.Errorf("archive %s: %d bytes written, %d announced", key, n, size)
	}
	return s.root.Rename(tmp, key)
}

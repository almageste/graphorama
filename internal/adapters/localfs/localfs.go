// Package localfs stores the files on disk: the default option when no S3 is configured (SPEC §6).
// The server then serves these files itself: “web” directly, “print” only through an HMAC-signed
// URL.
package localfs

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/almageste/graphorama/internal/app"
)

type store struct {
	root *os.Root // os.Root prevents any escape from the folder, even through a symbolic link
}

func openStore(dir string) (store, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return store{}, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return store{}, err
	}
	return store{root: root}, nil
}

func (s store) Put(ctx context.Context, key string, body []byte, _ app.PutOptions) error {
	return s.Receive(ctx, key, bytes.NewReader(body))
}

// Receive writes a file as it arrives, without holding it in memory. The write is atomic: a reader
// never sees a half-written file, and an interrupted upload leaves nothing.
func (s store) Receive(_ context.Context, key string, body io.Reader) error {
	if err := app.CheckFileKey(key); err != nil {
		return err
	}
	if dir := filepath.Dir(key); dir != "." {
		if err := s.root.MkdirAll(dir, 0o750); err != nil {
			return err
		}
	}
	tmp := fmt.Sprintf("%s.%d.tmp", key, time.Now().UnixNano())
	dst, err := s.root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o640)
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, body)
	if cerr := dst.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = s.root.Rename(tmp, key)
	}
	if err != nil {
		_ = s.root.Remove(tmp)
	}
	return err
}

func (s store) Get(_ context.Context, key string) ([]byte, error) {
	if err := app.CheckFileKey(key); err != nil {
		return nil, err
	}
	body, err := s.root.ReadFile(key)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%s: %w", key, app.ErrFileNotFound)
	}
	return body, err
}

func (s store) GetFirstBytes(_ context.Context, key string, n int) ([]byte, error) {
	if err := app.CheckFileKey(key); err != nil {
		return nil, err
	}
	f, err := s.root.Open(key)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%s: %w", key, app.ErrFileNotFound)
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, int64(max(n, 0))))
}

// Size returns the size of a file in bytes.
func (s store) Size(_ context.Context, key string) (int64, error) {
	if err := app.CheckFileKey(key); err != nil {
		return 0, err
	}
	info, err := s.root.Stat(key)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, fmt.Errorf("%s: %w", key, app.ErrFileNotFound)
	}
	if err != nil {
		return 0, err
	}
	return info.Size(), nil
}

// ReadRange reads a piece of a file.
func (s store) ReadRange(_ context.Context, key string, offset int64, n int) ([]byte, error) {
	if err := app.CheckFileKey(key); err != nil {
		return nil, err
	}
	f, err := s.root.Open(key)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%s: %w", key, app.ErrFileNotFound)
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.NewSectionReader(f, max(offset, 0), int64(max(n, 0))))
}

func (s store) Exists(_ context.Context, key string) (bool, error) {
	if err := app.CheckFileKey(key); err != nil {
		return false, err
	}
	info, err := s.root.Stat(key)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return info.Mode().IsRegular(), nil
}

func (s store) Copy(ctx context.Context, from, to string) error {
	for _, key := range []string{from, to} {
		if err := app.CheckFileKey(key); err != nil {
			return err
		}
	}
	src, err := s.root.Open(from)
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%s: %w", from, app.ErrFileNotFound)
	}
	if err != nil {
		return err
	}
	defer src.Close()
	return s.Receive(ctx, to, src)
}

func (s store) Delete(_ context.Context, key string) error {
	if err := app.CheckFileKey(key); err != nil {
		return err
	}
	if err := s.root.Remove(key); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// Close releases the open folder.
func (s store) Close() error { return s.root.Close() }

// PublicStore serves the web files under a URL prefix, for example “/media”.
type PublicStore struct {
	store
	baseURL string
	uploads *uploads
}

var _ app.PublicFileStore = PublicStore{}

func NewPublicStore(dir, baseURL string) (PublicStore, error) {
	s, err := openStore(dir)
	return PublicStore{store: s, baseURL: strings.TrimSuffix(baseURL, "/")}, err
}

func (s PublicStore) PublicURL(key string) (string, error) {
	if err := app.CheckFileKey(key); err != nil {
		return "", err
	}
	return s.baseURL + "/" + key, nil
}

// PrivateStore keeps the print files; it signs read URLs that the server checks.
type PrivateStore struct {
	store
	signedBaseURL string
	secret        []byte
	clock         app.Clock
	uploads       *uploads
}

var _ app.PrivateFileStore = PrivateStore{}

// MinSecretLength is the minimum length of the HMAC secret.
const MinSecretLength = 32

// NewPrivateStore opens the folder. signedBaseURL is the URL of the route that serves signed files
// (for example https://example.com/files); secret is at least 32 bytes long.
func NewPrivateStore(dir, signedBaseURL, secret string, clock app.Clock) (PrivateStore, error) {
	if len(secret) < MinSecretLength {
		return PrivateStore{}, fmt.Errorf("the signing secret must be at least %d bytes long", MinSecretLength)
	}
	s, err := openStore(dir)
	return PrivateStore{store: s, signedBaseURL: strings.TrimSuffix(signedBaseURL, "/"), secret: []byte(secret), clock: clock}, err
}

func (s PrivateStore) sign(key string, expires int64) string {
	mac := hmac.New(sha256.New, s.secret)
	fmt.Fprintf(mac, "%s\n%d", key, expires)
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (s PrivateStore) SignedGetURL(_ context.Context, key string, ttl time.Duration) (string, error) {
	if err := app.CheckFileKey(key); err != nil {
		return "", err
	}
	if err := app.CheckSignedURLTTL(ttl); err != nil {
		return "", err
	}
	expires := s.clock.Now().Add(ttl).Unix()
	q := url.Values{"expires": {strconv.FormatInt(expires, 10)}, "signature": {s.sign(key, expires)}}
	return s.signedBaseURL + "/" + key + "?" + q.Encode(), nil
}

// Verify checks a signed URL received by the download route.
func (s PrivateStore) Verify(key, expires, signature string) bool {
	if app.CheckFileKey(key) != nil || signature == "" {
		return false
	}
	exp, err := strconv.ParseInt(expires, 10, 64)
	if err != nil || exp < s.clock.Now().Unix() {
		return false
	}
	return hmac.Equal([]byte(s.sign(key, exp)), []byte(signature))
}

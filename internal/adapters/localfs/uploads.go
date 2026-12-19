package localfs

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/almageste/graphorama/internal/app"
)

// uploads signs the direct upload URLs (PUT) to a local folder. The server then receives the file
// itself on /uploads/<area>/<key> and checks the signature (SPEC §9).
type uploads struct {
	area    string // “web” or “print”: a signature is only valid for its location
	baseURL string // for example https://example.com/uploads
	secret  []byte
	clock   app.Clock
}

var ErrUploadsDisabled = errors.New("direct upload not configured for this local storage")

func newUploads(area, baseURL, secret string, clock app.Clock) (*uploads, error) {
	if len(secret) < MinSecretLength {
		return nil, fmt.Errorf("the signing secret must be at least %d bytes long", MinSecretLength)
	}
	return &uploads{area: area, baseURL: strings.TrimSuffix(baseURL, "/"), secret: []byte(secret), clock: clock}, nil
}

func (u *uploads) sign(key, contentType string, expires int64) string {
	mac := hmac.New(sha256.New, u.secret)
	// “PUT” tells these signatures from those of read links (PrivateStore.sign).
	fmt.Fprintf(mac, "PUT\n%s\n%s\n%s\n%d", u.area, key, contentType, expires)
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (u *uploads) signedPutURL(key string, opts app.PutOptions, ttl time.Duration) (app.SignedUpload, error) {
	if u == nil {
		return app.SignedUpload{}, ErrUploadsDisabled
	}
	if err := app.CheckFileKey(key); err != nil {
		return app.SignedUpload{}, err
	}
	if err := app.CheckSignedURLTTL(ttl); err != nil {
		return app.SignedUpload{}, err
	}
	expires := u.clock.Now().Add(ttl).Unix()
	q := url.Values{"expires": {strconv.FormatInt(expires, 10)}, "signature": {u.sign(key, opts.ContentType, expires)}}
	headers := map[string]string{"Content-Type": opts.ContentType}
	return app.SignedUpload{URL: u.baseURL + "/" + u.area + "/" + key + "?" + q.Encode(), Method: "PUT", Headers: headers}, nil
}

// VerifyUpload checks an upload URL received by the /uploads/ route.
func (u *uploads) VerifyUpload(key, contentType, expires, signature string) bool {
	if u == nil || app.CheckFileKey(key) != nil || signature == "" {
		return false
	}
	exp, err := strconv.ParseInt(expires, 10, 64)
	if err != nil || exp < u.clock.Now().Unix() {
		return false
	}
	return hmac.Equal([]byte(u.sign(key, contentType, exp)), []byte(signature))
}

// EnableUploads turns on direct upload to the web folder, served under uploadBaseURL/web/.
func (s PublicStore) EnableUploads(uploadBaseURL, secret string, clock app.Clock) (PublicStore, error) {
	u, err := newUploads("web", uploadBaseURL, secret, clock)
	s.uploads = u
	return s, err
}

func (s PublicStore) SignedPutURL(_ context.Context, key string, opts app.PutOptions, ttl time.Duration) (app.SignedUpload, error) {
	return s.uploads.signedPutURL(key, opts, ttl)
}

func (s PublicStore) VerifyUpload(key, contentType, expires, signature string) bool {
	return s.uploads.VerifyUpload(key, contentType, expires, signature)
}

// EnableUploads turns on direct upload to the print folder, under uploadBaseURL/print/.
func (s PrivateStore) EnableUploads(uploadBaseURL string) (PrivateStore, error) {
	u, err := newUploads("print", uploadBaseURL, string(s.secret), s.clock)
	s.uploads = u
	return s, err
}

func (s PrivateStore) SignedPutURL(_ context.Context, key string, opts app.PutOptions, ttl time.Duration) (app.SignedUpload, error) {
	return s.uploads.signedPutURL(key, opts, ttl)
}

func (s PrivateStore) VerifyUpload(key, contentType, expires, signature string) bool {
	return s.uploads.VerifyUpload(key, contentType, expires, signature)
}

var (
	_ app.UploadSigner = PublicStore{}
	_ app.UploadSigner = PrivateStore{}
)

package s3store

import (
	"context"
	"fmt"
	"io"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"

	"github.com/almageste/graphorama/internal/app"
)

// DefaultArchiveClass is the storage class of the archive: GLACIER (Scaleway Glacier, about €2.5
// excl. VAT per TB per month). The files are never read again by the application.
const DefaultArchiveClass = "GLACIER"

// ArchiveStore sends the originals to a cold-class bucket (F-25). It uses the credentials of the
// CLI, never those of the server.
type ArchiveStore struct {
	store
	class types.StorageClass
}

var _ app.ArchiveStore = ArchiveStore{}

// NewArchiveStore: an empty class means DefaultArchiveClass; “STANDARD” is used by the tests.
func NewArchiveStore(client *s3.Client, bucket, class string) ArchiveStore {
	if class == "" {
		class = DefaultArchiveClass
	}
	return ArchiveStore{store: store{client: client, bucket: bucket}, class: types.StorageClass(class)}
}

// metaSHA256 is the metadata (x-amz-meta-sha256) that keeps the hash of an original: a cold-class
// object cannot be read again, but its metadata stays readable.
const metaSHA256 = "sha256"

func (s ArchiveStore) Stat(ctx context.Context, key string) (app.ArchivedFile, bool, error) {
	if err := app.CheckFileKey(key); err != nil {
		return app.ArchivedFile{}, false, err
	}
	out, err := s.client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key)})
	if isNotFound(err) {
		return app.ArchivedFile{}, false, nil
	}
	if err != nil {
		return app.ArchivedFile{}, false, err
	}
	return app.ArchivedFile{Size: aws.ToInt64(out.ContentLength), SHA256: out.Metadata[metaSHA256]}, true, nil
}

// Put streams the file; beyond 5 GB, a multipart upload would be needed (no RAW file comes close to
// that size).
func (s ArchiveStore) Put(ctx context.Context, key string, body io.Reader, size int64, sha256 string) error {
	if err := app.CheckFileKey(key); err != nil {
		return err
	}
	if size > 5<<30 {
		return fmt.Errorf("archive %s: files over 5 GB are not supported", key)
	}
	_, err := s.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(s.bucket), Key: aws.String(key), Body: body, ContentLength: aws.Int64(size),
		ContentType: aws.String("application/octet-stream"), StorageClass: s.class,
		Metadata: map[string]string{metaSHA256: sha256},
	})
	if err != nil {
		return fmt.Errorf("archive %s: %w", key, err)
	}
	return nil
}

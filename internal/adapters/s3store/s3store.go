// Package s3store stores the files on an S3-compatible service (AWS, OVHcloud, Scaleway,
// Garage…). One logical location = one bucket: “web” is publicly readable, “print” is private and
// only read through a signed URL (S-01).
package s3store

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"

	"github.com/almageste/graphorama/internal/app"
)

// Options describes the connection to the S3 service.
type Options struct {
	Endpoint        string // empty for AWS; https://s3.example.com elsewhere
	Region          string
	AccessKeyID     string
	SecretAccessKey string
	UsePathStyle    bool // needed for most self-hosted S3 servers
}

// NewClient creates an S3 client.
func NewClient(o Options) *s3.Client {
	return s3.New(s3.Options{
		Region:       o.Region,
		Credentials:  credentials.NewStaticCredentialsProvider(o.AccessKeyID, o.SecretAccessKey, ""),
		BaseEndpoint: nilIfEmpty(o.Endpoint),
		UsePathStyle: o.UsePathStyle,
		// Most S3-compatible services do not handle the default CRC checksums.
		RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
		ResponseChecksumValidation: aws.ResponseChecksumValidationWhenRequired,
	})
}

func nilIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return aws.String(s)
}

func isNotFound(err error) bool {
	var apiErr smithy.APIError
	if errors.As(err, &apiErr) {
		switch apiErr.ErrorCode() {
		case "NoSuchKey", "NotFound":
			return true
		}
	}
	var respErr interface{ HTTPStatusCode() int }
	return errors.As(err, &respErr) && respErr.HTTPStatusCode() == http.StatusNotFound
}

// isInvalidRange recognizes the 416 reply of a partial read of an empty object.
func isInvalidRange(err error) bool {
	var apiErr smithy.APIError
	if errors.As(err, &apiErr) && apiErr.ErrorCode() == "InvalidRange" {
		return true
	}
	var respErr interface{ HTTPStatusCode() int }
	return errors.As(err, &respErr) && respErr.HTTPStatusCode() == http.StatusRequestedRangeNotSatisfiable
}

type store struct {
	client *s3.Client
	bucket string
}

func (s store) Put(ctx context.Context, key string, body []byte, opts app.PutOptions) error {
	if err := app.CheckFileKey(key); err != nil {
		return err
	}
	in := &s3.PutObjectInput{
		Bucket:      aws.String(s.bucket),
		Key:         aws.String(key),
		Body:        bytes.NewReader(body),
		ContentType: aws.String(opts.ContentType),
	}
	if opts.CacheControl != "" {
		in.CacheControl = aws.String(opts.CacheControl)
	}
	_, err := s.client.PutObject(ctx, in)
	return err
}

func (s store) Get(ctx context.Context, key string) ([]byte, error) {
	if err := app.CheckFileKey(key); err != nil {
		return nil, err
	}
	out, err := s.client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key)})
	if isNotFound(err) {
		return nil, fmt.Errorf("%s: %w", key, app.ErrFileNotFound)
	}
	if err != nil {
		return nil, err
	}
	defer out.Body.Close()
	return io.ReadAll(out.Body)
}

// GetFirstBytes reads the start of an object with a partial request (Range header).
func (s store) GetFirstBytes(ctx context.Context, key string, n int) ([]byte, error) {
	return s.ReadRange(ctx, key, 0, n)
}

// ReadRange reads a piece of an object with a partial request (Range header).
func (s store) ReadRange(ctx context.Context, key string, offset int64, n int) ([]byte, error) {
	if err := app.CheckFileKey(key); err != nil {
		return nil, err
	}
	if n <= 0 {
		return []byte{}, nil
	}
	offset = max(offset, 0)
	out, err := s.client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key),
		Range: aws.String(fmt.Sprintf("bytes=%d-%d", offset, offset+int64(n)-1))})
	switch {
	case isNotFound(err):
		return nil, fmt.Errorf("%s: %w", key, app.ErrFileNotFound)
	case isInvalidRange(err): // empty object or offset past the end: no byte to read
		return []byte{}, nil
	case err != nil:
		return nil, err
	}
	defer out.Body.Close()
	return io.ReadAll(io.LimitReader(out.Body, int64(n)))
}

// Size returns the size of an object in bytes.
func (s store) Size(ctx context.Context, key string) (int64, error) {
	if err := app.CheckFileKey(key); err != nil {
		return 0, err
	}
	out, err := s.client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key)})
	if isNotFound(err) {
		return 0, fmt.Errorf("%s: %w", key, app.ErrFileNotFound)
	}
	if err != nil {
		return 0, err
	}
	return aws.ToInt64(out.ContentLength), nil
}

func (s store) Exists(ctx context.Context, key string) (bool, error) {
	if err := app.CheckFileKey(key); err != nil {
		return false, err
	}
	_, err := s.client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key)})
	if isNotFound(err) {
		return false, nil
	}
	return err == nil, err
}

// Copy asks the service to copy the object: its content does not go through the server.
func (s store) Copy(ctx context.Context, from, to string) error {
	for _, key := range []string{from, to} {
		if err := app.CheckFileKey(key); err != nil {
			return err
		}
	}
	// CheckFileKey leaves no character to escape in the source.
	_, err := s.client.CopyObject(ctx, &s3.CopyObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(to),
		CopySource: aws.String(s.bucket + "/" + from)})
	if isNotFound(err) {
		return fmt.Errorf("%s: %w", from, app.ErrFileNotFound)
	}
	return err
}

func (s store) Delete(ctx context.Context, key string) error {
	if err := app.CheckFileKey(key); err != nil {
		return err
	}
	_, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key)})
	return err
}

// PublicStore serves the web files. publicBaseURL is the public URL of the bucket, for example
// https://web.s3.example.com.
type PublicStore struct {
	store
	publicBaseURL string
	presign       *s3.PresignClient
}

var _ app.PublicFileStore = PublicStore{}

func NewPublicStore(client *s3.Client, bucket, publicBaseURL string) PublicStore {
	return PublicStore{store: store{client: client, bucket: bucket}, publicBaseURL: strings.TrimSuffix(publicBaseURL, "/"), presign: s3.NewPresignClient(client)}
}

func (s PublicStore) PublicURL(key string) (string, error) {
	if err := app.CheckFileKey(key); err != nil {
		return "", err
	}
	return s.publicBaseURL + "/" + key, nil
}

// PrivateStore keeps the print files.
type PrivateStore struct {
	store
	presign *s3.PresignClient
}

var _ app.PrivateFileStore = PrivateStore{}

func NewPrivateStore(client *s3.Client, bucket string) PrivateStore {
	return PrivateStore{store: store{client: client, bucket: bucket}, presign: s3.NewPresignClient(client)}
}

func (s PrivateStore) SignedGetURL(ctx context.Context, key string, ttl time.Duration) (string, error) {
	if err := app.CheckFileKey(key); err != nil {
		return "", err
	}
	if err := app.CheckSignedURLTTL(ttl); err != nil {
		return "", err
	}
	req, err := s.presign.PresignGetObject(ctx,
		// The file is downloaded (attachment) instead of opening in a tab.
		&s3.GetObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key),
			ResponseContentDisposition: aws.String(`attachment; filename="` + path.Base(key) + `"`)},
		s3.WithPresignExpires(ttl))
	if err != nil {
		return "", err
	}
	return req.URL, nil
}

// ProbeKey is the probe object that the deployment puts in each bucket. The probe reads it instead
// of listing the bucket: the site's key does not need the list permission (B11).
const ProbeKey = "_probe/healthz"

// HealthProbe checks that a bucket can be reached with the server's key.
type HealthProbe struct {
	ProbeName string
	Client    *s3.Client
	Bucket    string
}

func (p HealthProbe) Name() string { return p.ProbeName }

// Check reads the probe object; without one (local environment, tests), it falls back to
// HeadBucket, which requires the list permission.
func (p HealthProbe) Check(ctx context.Context) error {
	_, err := p.Client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(p.Bucket), Key: aws.String(ProbeKey)})
	if err == nil || !isNotFound(err) {
		return err
	}
	_, err = p.Client.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: aws.String(p.Bucket)})
	return err
}

// signedPut presigns a PUT: the client sends the file directly to the bucket, with the signed
// headers returned (Content-Type, Cache-Control). The file does not go through the server.
func (s store) signedPut(ctx context.Context, presign *s3.PresignClient, key string, opts app.PutOptions, ttl time.Duration) (app.SignedUpload, error) {
	if err := app.CheckFileKey(key); err != nil {
		return app.SignedUpload{}, err
	}
	if err := app.CheckSignedURLTTL(ttl); err != nil {
		return app.SignedUpload{}, err
	}
	in := &s3.PutObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key), ContentType: aws.String(opts.ContentType)}
	if opts.CacheControl != "" {
		in.CacheControl = aws.String(opts.CacheControl)
	}
	req, err := presign.PresignPutObject(ctx, in, s3.WithPresignExpires(ttl))
	if err != nil {
		return app.SignedUpload{}, err
	}
	headers := map[string]string{}
	for name, values := range req.SignedHeader {
		if !strings.EqualFold(name, "Host") && len(values) > 0 {
			headers[http.CanonicalHeaderKey(name)] = values[0]
		}
	}
	return app.SignedUpload{URL: req.URL, Method: req.Method, Headers: headers}, nil
}

func (s PublicStore) SignedPutURL(ctx context.Context, key string, opts app.PutOptions, ttl time.Duration) (app.SignedUpload, error) {
	return s.signedPut(ctx, s.presign, key, opts, ttl)
}

func (s PrivateStore) SignedPutURL(ctx context.Context, key string, opts app.PutOptions, ttl time.Duration) (app.SignedUpload, error) {
	return s.signedPut(ctx, s.presign, key, opts, ttl)
}

var (
	_ app.UploadSigner = PublicStore{}
	_ app.UploadSigner = PrivateStore{}
)

// Package s3store stores the files on an S3-compatible service (Scaleway Object Storage, OVHcloud,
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
	Endpoint        string // empty for AWS; https://s3.fr-par.scw.cloud for Scaleway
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
		// Scaleway and most S3-compatible services do not handle the default CRC checksums.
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

func (s store) Delete(ctx context.Context, key string) error {
	if err := app.CheckFileKey(key); err != nil {
		return err
	}
	_, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key)})
	return err
}

// PublicStore serves the web files. publicBaseURL is the public URL of the bucket, for example
// https://web.s3.fr-par.scw.cloud.
type PublicStore struct {
	store
	publicBaseURL string
}

var _ app.PublicFileStore = PublicStore{}

func NewPublicStore(client *s3.Client, bucket, publicBaseURL string) PublicStore {
	return PublicStore{store: store{client: client, bucket: bucket}, publicBaseURL: strings.TrimSuffix(publicBaseURL, "/")}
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
		&s3.GetObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key)},
		s3.WithPresignExpires(ttl))
	if err != nil {
		return "", err
	}
	return req.URL, nil
}

// HealthProbe checks that a bucket can be reached with the server's key.
type HealthProbe struct {
	ProbeName string
	Client    *s3.Client
	Bucket    string
}

func (p HealthProbe) Name() string { return p.ProbeName }

func (p HealthProbe) Check(ctx context.Context) error {
	_, err := p.Client.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: aws.String(p.Bucket)})
	return err
}

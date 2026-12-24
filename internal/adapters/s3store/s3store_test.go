package s3store

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/contracttest"
)

// Integration tests against a real S3 server (Versity S3 Gateway, Apache 2.0) started by
// testcontainers-go.
const (
	access = "graphorama-test"
	secret = "graphorama-test-secret-0123456789"
)

func startS3(t *testing.T) (*s3.Client, string) {
	t.Helper()
	if testing.Short() {
		t.Skip("integration test (Docker) skipped with -short")
	}
	ctx := context.Background()
	ctr, err := testcontainers.Run(ctx, "versity/versitygw:latest",
		testcontainers.WithCmd("--access", access, "--secret", secret, "posix", "/tmp"),
		testcontainers.WithExposedPorts("7070/tcp"),
		testcontainers.WithWaitStrategy(wait.ForListeningPort("7070/tcp")),
	)
	testcontainers.CleanupContainer(t, ctr)
	if err != nil {
		t.Fatal(err)
	}
	endpoint, err := ctr.PortEndpoint(ctx, "7070/tcp", "http")
	if err != nil {
		t.Fatal(err)
	}
	client := NewClient(Options{Endpoint: endpoint, Region: "us-east-1", AccessKeyID: access, SecretAccessKey: secret, UsePathStyle: true})
	for _, b := range []string{"web", "print", "archive"} {
		if _, err := client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: aws.String(b)}); err != nil {
			t.Fatal(err)
		}
	}
	return client, endpoint
}

func TestS3(t *testing.T) {
	client, endpoint := startS3(t)
	ctx := context.Background()

	t.Run("PublicFileStore contract", func(t *testing.T) {
		contracttest.PublicFileStore(t, func(*testing.T) app.PublicFileStore {
			return NewPublicStore(client, "web", endpoint+"/web")
		})
	})
	t.Run("PrivateFileStore contract", func(t *testing.T) {
		contracttest.PrivateFileStore(t, func(*testing.T) app.PrivateFileStore {
			return NewPrivateStore(client, "print")
		})
	})

	t.Run("ArchiveStore contract", func(t *testing.T) {
		// versitygw (posix) accepts the GLACIER class; so does Scaleway.
		contracttest.ArchiveStore(t, func(*testing.T) app.ArchiveStore { return NewArchiveStore(client, "archive", "") })
	})
	t.Run("the archive sends with the GLACIER class (F-25)", func(t *testing.T) {
		// versitygw ignores the storage class: check the header sent.
		rec := &recorder{}
		spy := s3.New(client.Options(), func(o *s3.Options) { o.HTTPClient = rec })
		if err := NewArchiveStore(spy, "archive", "").Put(ctx, "alex/2026/10/P1.RW2", strings.NewReader("raw"), 3, "abc123"); err != nil {
			t.Fatal(err)
		}
		if got := rec.header.Get("X-Amz-Storage-Class"); got != "GLACIER" {
			t.Errorf("storage class sent: %q", got)
		}
		if got := rec.header.Get("X-Amz-Meta-Sha256"); got != "abc123" {
			t.Errorf("hash sent: %q", got)
		}
	})

	t.Run("UploadSigner contract", func(t *testing.T) {
		contracttest.UploadSigner(t, func(*testing.T) app.UploadSigner { return NewPublicStore(client, "web", endpoint+"/web") })
		contracttest.UploadSigner(t, func(*testing.T) app.UploadSigner { return NewPrivateStore(client, "print") })
	})

	t.Run("a presigned upload writes the file with its headers (F-23)", func(t *testing.T) {
		store := NewPublicStore(client, "web", endpoint+"/web")
		up, err := store.SignedPutURL(ctx, "p1/x/480.jpg", app.PutOptions{ContentType: "image/jpeg", CacheControl: app.WebCacheControl}, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		req, _ := http.NewRequestWithContext(ctx, up.Method, up.URL, strings.NewReader("jpeg"))
		for k, v := range up.Headers {
			req.Header.Set(k, v)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("presigned PUT: %s", resp.Status)
		}
		head, err := client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String("web"), Key: aws.String("p1/x/480.jpg")})
		if err != nil || aws.ToString(head.ContentType) != "image/jpeg" || aws.ToString(head.CacheControl) != app.WebCacheControl {
			t.Errorf("object sent: %+v, %v", head, err)
		}
		// A changed header invalidates the signature.
		req, _ = http.NewRequestWithContext(ctx, up.Method, up.URL, strings.NewReader("<html>"))
		for k, v := range up.Headers {
			req.Header.Set(k, v)
		}
		req.Header.Set("Content-Type", "text/html")
		if resp, err := http.DefaultClient.Do(req); err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				t.Error("a PUT with another Content-Type is accepted")
			}
		}
	})

	t.Run("the private bucket refuses anonymous reads and accepts the signed URL (S-01)", func(t *testing.T) {
		store := NewPrivateStore(client, "print")
		key := fmt.Sprintf("print/%d.jpg", time.Now().UnixNano())
		if err := store.Put(ctx, key, []byte("print"), app.PutOptions{ContentType: "image/jpeg"}); err != nil {
			t.Fatal(err)
		}
		anon, err := http.Get(endpoint + "/print/" + key)
		if err != nil {
			t.Fatal(err)
		}
		anon.Body.Close()
		if anon.StatusCode == http.StatusOK {
			t.Error("anonymous read accepted on the private bucket")
		}

		url, err := store.SignedGetURL(ctx, key, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		res, err := http.Get(url)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != http.StatusOK || string(body) != "print" {
			t.Errorf("signed URL: %d %q", res.StatusCode, body)
		}
	})

	t.Run("the health probe detects a missing bucket", func(t *testing.T) {
		if err := (HealthProbe{ProbeName: "web", Client: client, Bucket: "web"}).Check(ctx); err != nil {
			t.Error(err)
		}
		if err := (HealthProbe{ProbeName: "x", Client: client, Bucket: "nonexistent"}).Check(ctx); err == nil {
			t.Error("a missing bucket passes the probe")
		}
	})

	t.Run("the probe reads the probe object when there is one", func(t *testing.T) {
		if _, err := client.PutObject(ctx, &s3.PutObjectInput{Bucket: aws.String("web"), Key: aws.String(ProbeKey), Body: strings.NewReader("ok")}); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_, _ = client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String("web"), Key: aws.String(ProbeKey)})
		})
		if err := (HealthProbe{ProbeName: "web", Client: client, Bucket: "web"}).Check(ctx); err != nil {
			t.Error(err)
		}
	})
}

// recorder keeps the headers of the last request.
type recorder struct{ header http.Header }

func (r *recorder) Do(req *http.Request) (*http.Response, error) {
	r.header = req.Header.Clone()
	return http.DefaultClient.Do(req)
}

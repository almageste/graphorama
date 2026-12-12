package s3store

import (
	"context"
	"fmt"
	"io"
	"net/http"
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
	for _, b := range []string{"web", "print"} {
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
}

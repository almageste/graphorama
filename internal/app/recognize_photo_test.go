package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// A photo published before the record existed: the file number is unknown, the match is uncertain
// and never covered by an answer for the whole batch.
func TestRecognizeWithoutARecord(t *testing.T) {
	ctx := context.Background()
	f := newPush(t)
	if _, err := f.uc.Execute(ctx, f.p, app.PushSource{Name: "P1000001.jpg", Data: []byte("a")}, app.PushOptions{}); err != nil {
		t.Fatal(err)
	}
	meta, _ := f.uc.Exif.Read(nil)
	in := app.PhotoInput{SourceHash: "x", SourceDigest: "x", TakenAt: meta.TakenAt, Technical: meta.Technical}
	got, err := f.client.Recognize(ctx, app.RecognizeRequest{Photo: in, Names: []string{"P1000002.jpg"}})
	if err != nil || len(got) != 1 || got[0].Reason != app.MatchShot || got[0].Certain {
		t.Errorf("same second, no record: %+v, %v", got, err)
	}
	later := meta.TakenAt.Add(time.Second)
	in.TakenAt = &later
	if got, err := f.client.Recognize(ctx, app.RecognizeRequest{Photo: in}); err != nil || len(got) != 0 {
		t.Errorf("another second: %+v, %v", got, err)
	}
}

// PhotoID never creates a photo, nor gives it the identity of another one.
func TestPublishOnAnotherIdentity(t *testing.T) {
	ctx := context.Background()
	f := newPush(t)
	for _, id := range []string{"a", "b"} {
		if _, err := f.uc.Execute(ctx, f.p, app.PushSource{Name: id + ".jpg", Data: []byte(id), Spec: app.PhotoSpec{ID: id}}, app.PushOptions{NewVersion: true}); err != nil {
			t.Fatal(err)
		}
	}
	list, _ := f.client.ListPhotos(ctx)
	first, other := list[0], list[1]
	if _, err := f.client.Conflicts(ctx, app.PhotoInput{SourceHash: other.SourceHash, PhotoID: domain.PhotoID(first.ID)}); err == nil {
		t.Error("identity of another photo accepted")
	}
	if _, err := f.client.Conflicts(ctx, app.PhotoInput{SourceHash: "new", PhotoID: "missing"}); err == nil {
		t.Error("missing photo accepted")
	}
}

package app_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/app/memory"
	"github.com/almageste/graphorama/internal/domain"
)

type bookFixture struct {
	app.Books
	web     *memory.PublicFileStore
	private *memory.PrivateFileStore
}

func newBookFixture() bookFixture {
	web, private := &memory.PublicFileStore{}, &memory.PrivateFileStore{}
	return bookFixture{web: web, private: private, Books: app.Books{Books: memory.NewGallery().Books, WebFiles: web, PrintFiles: private,
		Inspector: memory.BookInspector{}, IDs: &memory.IDGenerator{}, Clock: memory.NewClock(time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC))}}
}

func (f bookFixture) sendPicture(t *testing.T, n string) domain.BookPicture {
	t.Helper()
	prefix := "uploads/a/" + n
	for _, w := range domain.WebWidths {
		if err := f.web.Put(context.Background(), domain.WebKey(prefix, w), memory.JPEG(480, 360), app.PutOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	return domain.BookPicture{WebKeyPrefix: prefix, Width: 1200, Height: 900}
}

var bookEntry = app.BookInput{Title: "Côte Nord", Label: "Hardcover, 21 × 28 cm, 60 pages", PriceCents: 4500}

func TestBookDetails(t *testing.T) {
	ctx := context.Background()
	f := newBookFixture()
	in := bookEntry
	in.Published, in.ForSale = true, true
	b, err := f.Create(ctx, "a", in)
	if err != nil || b.Slug != "cote-nord" || b.Published || b.Product.Active || b.Product.Kind != domain.ProductBook {
		t.Fatalf("created: %+v, %v", b, err)
	}
	if second, err := f.Create(ctx, "a", bookEntry); err != nil || second.Slug != "cote-nord-2" {
		t.Errorf("same title: %q, %v", second.Slug, err)
	}
	if _, err := f.Update(ctx, "a", b.ID, in); !errors.Is(err, domain.ErrBookWithoutPicture) {
		t.Errorf("published without a picture: %v", err)
	}
	in.Published, in.Title = false, "Other title"
	if b, err = f.Update(ctx, "a", b.ID, in); err != nil || b.Slug != "cote-nord" || b.Title != "Other title" {
		t.Errorf("the address must not change: %+v, %v", b, err)
	}
	// F-51: nothing of a portfolio answers another one.
	for name, err := range map[string]error{
		"update": func() error { _, err := f.Update(ctx, "b", b.ID, in); return err }(),
		"delete": f.Delete(ctx, "b", b.ID),
		"file":   func() error { _, err := f.FileURL(ctx, "b", b.ID); return err }(),
		"cover":  f.SetCover(ctx, "b", b.ID, "x"),
		"picture": func() error {
			_, err := f.AddPicture(ctx, "b", b.ID, domain.BookPicture{WebKeyPrefix: "uploads/b/x"})
			return err
		}(),
	} {
		if !errors.Is(err, app.ErrBookNotFound) {
			t.Errorf("%s from another portfolio: %v", name, err)
		}
	}
}

func TestBookPictures(t *testing.T) {
	ctx := context.Background()
	f := newBookFixture()
	b, _ := f.Create(ctx, "a", bookEntry)
	for _, n := range []string{"1", "2", "3"} {
		var err error
		if b, err = f.AddPicture(ctx, "a", b.ID, f.sendPicture(t, n)); err != nil {
			t.Fatal(err)
		}
	}
	keys := func() (out []string) {
		x, _ := f.Find(ctx, "a", b.ID)
		for _, p := range x.Pictures {
			out = append(out, p.WebKeyPrefix)
		}
		return out
	}
	k := keys()
	for _, key := range k {
		if ok, _ := f.web.Exists(ctx, domain.WebKey(key, 1200)); !ok || !strings.HasPrefix(key, "a/") {
			t.Errorf("picture %s: not in its final place", key)
		}
	}
	if ok, _ := f.web.Exists(ctx, "uploads/a/1/480.jpg"); ok {
		t.Error("the upload stays")
	}
	if err := f.SetCover(ctx, "a", b.ID, k[2]); err != nil || !slices.Equal(keys(), []string{k[2], k[0], k[1]}) {
		t.Errorf("cover: %v, %v", keys(), err)
	}
	if err := f.RemovePicture(ctx, "a", b.ID, k[2]); err != nil || !slices.Equal(keys(), k[:2]) {
		t.Errorf("removal: %v, %v", keys(), err)
	}
	if ok, _ := f.web.Exists(ctx, domain.WebKey(k[2], 480)); ok {
		t.Error("the files of a removed picture stay")
	}
	if err := f.RemovePicture(ctx, "a", b.ID, k[2]); !errors.Is(err, app.ErrUnknownPicture) {
		t.Errorf("removed twice: %v", err)
	}
	in := bookEntry
	in.Published = true
	if _, err := f.Update(ctx, "a", b.ID, in); err != nil {
		t.Fatal(err)
	}
	_ = f.RemovePicture(ctx, "a", b.ID, k[0])
	if err := f.RemovePicture(ctx, "a", b.ID, k[1]); !errors.Is(err, domain.ErrBookWithoutPicture) {
		t.Errorf("last picture of a published book: %v", err)
	}
	if ok, _ := f.web.Exists(ctx, domain.WebKey(k[1], 480)); !ok {
		t.Error("a refused removal deleted the files")
	}

	// A file already in place may belong to a photo: it is neither taken nor deleted.
	_ = f.web.Put(ctx, "a/photo/480.jpg", memory.JPEG(480, 360), app.PutOptions{})
	for _, key := range []string{"a/photo", "uploads/b/1", "../a"} {
		if _, err := f.AddPicture(ctx, "a", b.ID, domain.BookPicture{WebKeyPrefix: key, Width: 480, Height: 360}); !errors.Is(err, app.ErrInvalidUpload) {
			t.Errorf("key %s: %v", key, err)
		}
	}
	if ok, _ := f.web.Exists(ctx, "a/photo/480.jpg"); !ok {
		t.Error("the file of a photo was deleted")
	}
	if _, err := f.AddPicture(ctx, "a", b.ID, domain.BookPicture{WebKeyPrefix: "uploads/a/never", Width: 480, Height: 360}); !errors.Is(err, app.ErrMissingFile) {
		t.Errorf("picture never sent: %v", err)
	}
	for i := 1; i < domain.MaxBookPictures; i++ {
		if _, err := f.AddPicture(ctx, "a", b.ID, f.sendPicture(t, "n")); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.AddPicture(ctx, "a", b.ID, f.sendPicture(t, "n")); !errors.Is(err, domain.ErrTooManyPictures) {
		t.Errorf("one picture too many: %v", err)
	}
}

func TestBookFile(t *testing.T) {
	ctx := context.Background()
	f := newBookFixture()
	b, _ := f.Create(ctx, "a", bookEntry)
	send := func(body []byte) (domain.Book, string, error) {
		key, _, err := f.PresignFile(ctx, "a")
		if err != nil {
			t.Fatal(err)
		}
		if body != nil {
			_ = f.private.Put(ctx, key, body, app.PutOptions{})
		}
		b, err := f.SetFile(ctx, "a", b.ID, key, "north.pdf")
		return b, key, err
	}
	b, key, err := send(memory.PDF(33))
	if err != nil || b.File.Pages != 33 || b.File.Name != "north.pdf" || b.File.Bytes != int64(len(memory.PDF(33))) || !strings.HasPrefix(b.File.Key, "a/") {
		t.Fatalf("file: %+v, %v", b.File, err)
	}
	if ok, _ := f.private.Exists(ctx, key); ok {
		t.Error("the upload stays")
	}
	if u, err := f.FileURL(ctx, "a", b.ID); err != nil || !strings.Contains(u, b.File.Key) {
		t.Errorf("link: %s, %v", u, err)
	}
	for _, c := range []struct {
		name string
		body []byte
		want error
	}{
		{"never sent", nil, app.ErrMissingFile},
		{"JPEG", memory.JPEG(40, 30), app.ErrUnreadableBookFile},
		{"protected", append(memory.PDF(2), "/Encrypt"...), app.ErrProtectedBookFile},
		{"too many pages", memory.PDF(domain.MaxBookPages + 1), app.ErrBookFileTooLong},
	} {
		_, key, err := send(c.body)
		if !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", c.name, err, c.want)
		}
		if ok, _ := f.private.Exists(ctx, key); ok {
			t.Errorf("%s: the refused file stays", c.name)
		}
	}
	if x, _ := f.Find(ctx, "a", b.ID); x.File != b.File {
		t.Errorf("a refused file replaced the previous one: %+v", x.File)
	}
	first := b.File.Key
	if b, _, err = send(memory.PDF(40)); err != nil || b.File.Pages != 40 {
		t.Fatalf("replacement: %+v, %v", b.File, err)
	}
	if ok, _ := f.private.Exists(ctx, first); ok {
		t.Error("the replaced file stays")
	}
	for _, key := range []string{b.File.Key, "uploads/b/1/book.pdf", "uploads/a/1/print.jpg"} {
		if _, err := f.SetFile(ctx, "a", b.ID, key, "x"); !errors.Is(err, app.ErrInvalidUpload) {
			t.Errorf("key %s: %v", key, err)
		}
	}
	if err := f.Delete(ctx, "a", b.ID); err != nil {
		t.Fatal(err)
	}
	if ok, _ := f.private.Exists(ctx, b.File.Key); ok {
		t.Error("the PDF of a deleted book stays")
	}
}

// failingRanges is a storage that stops answering.
type failingRanges struct{ *memory.PrivateFileStore }

var errStorage = errors.New("storage down")

func (failingRanges) ReadRange(context.Context, string, int64, int) ([]byte, error) {
	return nil, errStorage
}

// A failure of the storage must not be told as a damaged PDF, nor delete the file.
func TestBookFileStorageFailure(t *testing.T) {
	ctx := context.Background()
	f := newBookFixture()
	f.PrintFiles = failingRanges{f.private}
	b, _ := f.Create(ctx, "a", bookEntry)
	key, _, _ := f.PresignFile(ctx, "a")
	_ = f.private.Put(ctx, key, memory.PDF(3), app.PutOptions{})
	if _, err := f.SetFile(ctx, "a", b.ID, key, "x.pdf"); !errors.Is(err, errStorage) || errors.Is(err, app.ErrUnreadableBookFile) {
		t.Errorf("%v, want the error of the storage", err)
	}
}

func TestStoredFile(t *testing.T) {
	ctx := context.Background()
	files := &memory.PrivateFileStore{}
	body := make([]byte, 1<<20+7)
	for i := range body {
		body[i] = byte(i / 1000)
	}
	_ = files.Put(ctx, "a/x.pdf", body, app.PutOptions{})
	f, err := app.OpenStoredFile(ctx, files, "a/x.pdf", 0)
	if err != nil || f.Size != int64(len(body)) {
		t.Fatalf("%+v, %v", f, err)
	}
	for _, c := range []struct{ off, n int }{{0, 10}, {256<<10 - 5, 10}, {100, 700 << 10}, {len(body) - 3, 3}} {
		got := make([]byte, c.n)
		if n, err := f.ReadAt(got, int64(c.off)); n != c.n || err != nil || !slices.Equal(got, body[c.off:c.off+c.n]) {
			t.Errorf("ReadAt(%d, %d) = %d, %v", c.off, c.n, n, err)
		}
	}
	if n, err := f.ReadAt(make([]byte, 10), f.Size-4); n != 4 || err == nil {
		t.Errorf("past the end: %d, %v", n, err)
	}
	limited, _ := app.OpenStoredFile(ctx, files, "a/x.pdf", 300<<10)
	if _, err := limited.ReadAt(make([]byte, 900<<10), 0); !errors.Is(err, app.ErrTooMuchRead) {
		t.Errorf("limit: %v", err)
	}
	if _, err := app.OpenStoredFile(ctx, files, "a/none.pdf", 0); !errors.Is(err, app.ErrFileNotFound) {
		t.Errorf("missing file: %v", err)
	}
}

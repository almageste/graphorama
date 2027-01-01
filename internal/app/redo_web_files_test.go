package app_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/app/memory"
	"github.com/almageste/graphorama/internal/domain"
)

// stampedImages gives plain files of a 3000 × 2000 px photo; before runs at each photo.
type stampedImages struct{ before func(source string) }

func (s stampedImages) Process(src []byte, o app.ProcessOptions) (app.Renditions, error) {
	if s.before != nil {
		s.before(string(src))
	}
	if string(src) == "broken" {
		return app.Renditions{}, app.ErrUnsupportedImage
	}
	r := app.Renditions{Web: map[int][]byte{}}
	p := domain.Photo{Width: 3000, Height: 2000}
	for _, w := range o.Widths {
		r.Web[w] = memory.JPEG(w, p.HeightFor(w))
	}
	return r, nil
}

type redoFixture struct {
	uc      *app.RedoWebFiles
	photos  app.PhotoRepository
	web     *memory.PublicFileStore
	private *memory.PrivateFileStore
	site    domain.Portfolio
}

func newRedo(t *testing.T, before func(f *redoFixture, source string)) *redoFixture {
	t.Helper()
	g := memory.NewGallery()
	f := &redoFixture{photos: g.Photos, web: &memory.PublicFileStore{}, private: &memory.PrivateFileStore{},
		site: domain.Portfolio{ID: "p1", Name: "Alex"}}
	f.uc = &app.RedoWebFiles{Photos: g.Photos, WebFiles: f.web, PrintFiles: f.private, IDs: &memory.IDGenerator{},
		Clock: memory.NewClock(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)),
		Images: stampedImages{before: func(source string) {
			if before != nil {
				before(f, source)
			}
		}}}
	return f
}

func (f *redoFixture) add(t *testing.T, id, clean string) {
	t.Helper()
	ctx := context.Background()
	p := domain.Photo{ID: domain.PhotoID(id), PortfolioID: "p1", SourceHash: id, Slug: id, Title: id, Width: 3000, Height: 2000,
		WebKeyPrefix: "p1/" + id, Status: domain.PhotoPublished, Revision: 3, PushRevision: 2}
	putWebFiles(t, f.web, p.WebKeyPrefix, 3000, 2000)
	if clean != "" {
		p.CleanKey = "p1/" + id + "-c/clean.jpg"
		_ = f.private.Put(ctx, p.CleanKey, []byte(clean), app.PutOptions{})
	}
	if err := f.photos.Save(ctx, p); err != nil {
		t.Fatal(err)
	}
}

func (f *redoFixture) run(t *testing.T) app.RedoStatus {
	t.Helper()
	work, err := f.uc.Start(context.Background(), f.site)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.uc.Start(context.Background(), f.site); !errors.Is(err, app.ErrRedoRunning) {
		t.Errorf("second run at the same time: %v", err)
	}
	work()
	return f.uc.Status("p1")
}

// shown checks that the files of a photo exist, and returns its prefix.
func (f *redoFixture) shown(t *testing.T, id string) string {
	t.Helper()
	p, err := f.photos.FindByID(context.Background(), "p1", domain.PhotoID(id))
	if err != nil {
		t.Fatal(err)
	}
	if !f.hasFiles(p.WebKeyPrefix) {
		t.Errorf("%s: shows files that do not exist (%s)", id, p.WebKeyPrefix)
	}
	return p.WebKeyPrefix
}

func (f *redoFixture) hasFiles(prefix string) bool {
	for _, w := range domain.WebWidths {
		if ok, _ := f.web.Exists(context.Background(), domain.WebKey(prefix, w)); !ok {
			return false
		}
	}
	return true
}

func TestRedoWebFiles(t *testing.T) {
	f := newRedo(t, nil)
	if _, err := f.uc.Start(context.Background(), f.site); !errors.Is(err, app.ErrNothingToRedo) {
		t.Errorf("without any photo: %v", err)
	}
	f.add(t, "lac", "image")
	f.add(t, "without", "")
	f.add(t, "damaged", "broken")
	var reported []domain.PhotoID
	f.uc.Report = func(id domain.PhotoID, _ error) { reported = append(reported, id) }
	if ready, without, err := f.uc.Count(context.Background(), "p1"); ready != 2 || without != 1 || err != nil {
		t.Errorf("count: %d %d %v", ready, without, err)
	}
	st := f.run(t)
	if st.Running || st.Done != 2 || st.Total != 2 || st.Failed != 1 || st.Interrupted || st.FinishedAt.IsZero() || len(reported) != 1 || reported[0] != "damaged" {
		t.Errorf("status: %+v, reported %v", st, reported)
	}
	if f.shown(t, "lac") == "p1/lac" || f.hasFiles("p1/lac") {
		t.Error("lac: files not replaced, or former files left")
	}
	if f.shown(t, "without") != "p1/without" || f.shown(t, "damaged") != "p1/damaged" {
		t.Error("a photo that cannot be made again must keep its files")
	}
	// The push still sees what was changed in the admin, and nothing more (F-31).
	if p, _ := f.photos.FindByID(context.Background(), "p1", "lac"); p.Revision != 3 || p.PushRevision != 2 {
		t.Errorf("revisions changed: %+v", p)
	}
}

// A photo deleted, sent again or saved in the admin during the run never ends up without its files.
func TestRedoWebFilesDuringChanges(t *testing.T) {
	ctx := context.Background()
	t.Run("deleted", func(t *testing.T) {
		f := newRedo(t, func(f *redoFixture, _ string) { _ = f.photos.Delete(ctx, "p1", "lac") })
		f.add(t, "lac", "image")
		if st := f.run(t); st.Failed != 0 || st.Done != 1 {
			t.Errorf("%+v", st)
		}
	})
	t.Run("sent again", func(t *testing.T) {
		f := newRedo(t, func(f *redoFixture, _ string) {
			_, _ = f.photos.ReplaceWebFiles(ctx, "p1", "lac", "p1/lac", "p1/sent")
			putWebFiles(t, f.web, "p1/sent", 3000, 2000)
		})
		f.add(t, "lac", "image")
		f.run(t)
		if got := f.shown(t, "lac"); got != "p1/sent" {
			t.Errorf("replaced the image just sent: %s", got)
		}
	})
	t.Run("saved with its former files", func(t *testing.T) {
		// The admin read the photo before the change and saves it after: at the next photo.
		var before domain.Photo
		f := newRedo(t, func(f *redoFixture, source string) {
			lac, _ := f.photos.FindByID(ctx, "p1", "lac")
			if lac.WebKeyPrefix == "p1/lac" {
				before = lac
			} else {
				_ = f.photos.Save(ctx, before)
			}
		})
		f.add(t, "lac", "image")
		f.add(t, "mer", "image")
		f.run(t)
		f.shown(t, "lac")
		f.shown(t, "mer")
	})
	t.Run("server stopped", func(t *testing.T) {
		life, stop := context.WithCancel(ctx)
		f := newRedo(t, func(*redoFixture, string) { stop() })
		f.uc.Lifetime = life
		f.add(t, "lac", "image")
		f.add(t, "mer", "image")
		if st := f.run(t); !st.Interrupted || st.Running {
			t.Errorf("%+v", st)
		}
		f.shown(t, "lac")
		f.shown(t, "mer")
	})
}

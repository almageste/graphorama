package app

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/almageste/graphorama/internal/domain"
)

var (
	// ErrRedoRunning: the web files of a site of this server are already being made again.
	ErrRedoRunning = errors.New("the web files are already being made again")
	// ErrNothingToRedo: no photo has a copy without a watermark.
	ErrNothingToRedo = errors.New("no photo has a copy without a watermark")
)

// RedoStatus is the progress of the last run on a site, kept in memory: a restart forgets it, and the
// run can simply be asked again.
type RedoStatus struct {
	Running bool
	// Done counts the photos handled, out of Total; Failed those that kept their former files.
	Done, Total, Failed int
	// FinishedAt is zero while running, and if nothing was run since the start of the server.
	FinishedAt time.Time
	// Interrupted: the run stopped before the end.
	Interrupted bool
}

// RedoWebFiles makes the web files of the photos again with the current watermark, from the private
// copy without a watermark (F-93). One run at a time on the whole server: each one keeps a processor
// busy. A photo stays visible all along: its new files are written under another key first (P-02).
type RedoWebFiles struct {
	Photos     PhotoRepository
	WebFiles   PublicFileStore
	PrintFiles PrivateFileStore
	Images     ImageProcessor
	IDs        IDGenerator
	Clock      Clock
	// Lifetime ends with the server: a run stops between two photos.
	Lifetime context.Context
	// Report receives the error of a photo; optional.
	Report func(photo domain.PhotoID, err error)

	mu      sync.Mutex
	running bool
	last    map[domain.PortfolioID]RedoStatus
}

// Count tells how many photos can be made again, and how many were sent without a clean copy.
func (uc *RedoWebFiles) Count(ctx context.Context, pid domain.PortfolioID) (ready, without int, err error) {
	photos, err := uc.Photos.ListAll(ctx, pid)
	for _, p := range photos {
		if p.CleanKey != "" {
			ready++
		} else {
			without++
		}
	}
	return ready, without, err
}

func (uc *RedoWebFiles) Status(pid domain.PortfolioID) RedoStatus {
	uc.mu.Lock()
	defer uc.mu.Unlock()
	return uc.last[pid]
}

// Start reserves the run and returns the work, which the caller runs in the background.
func (uc *RedoWebFiles) Start(ctx context.Context, p domain.Portfolio) (func(), error) {
	wm, err := p.Settings.Watermark.Resolve(p.Name)
	if err != nil {
		return nil, err
	}
	all, err := uc.Photos.ListAll(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	var photos []domain.Photo
	for _, ph := range all {
		if ph.CleanKey != "" {
			photos = append(photos, ph)
		}
	}
	if len(photos) == 0 {
		return nil, ErrNothingToRedo
	}
	uc.mu.Lock()
	defer uc.mu.Unlock()
	if uc.running {
		return nil, ErrRedoRunning
	}
	uc.running = true
	if uc.last == nil {
		uc.last = map[domain.PortfolioID]RedoStatus{}
	}
	uc.last[p.ID] = RedoStatus{Running: true, Total: len(photos)}
	return func() { uc.run(p.ID, photos, wm) }, nil
}

func (uc *RedoWebFiles) run(pid domain.PortfolioID, photos []domain.Photo, wm domain.Watermark) {
	ctx := uc.Lifetime
	if ctx == nil {
		ctx = context.Background()
	}
	update := func(change func(*RedoStatus)) {
		uc.mu.Lock()
		defer uc.mu.Unlock()
		st := uc.last[pid]
		change(&st)
		uc.last[pid] = st
	}
	replaced := map[domain.PhotoID][2]string{} // former and new prefix
	defer func() {
		// The former files go last. A photo saved in the admin at the very moment of the change may
		// have taken its former prefix back: what it does not use is deleted, never what it shows.
		uc.clean(context.WithoutCancel(ctx), pid, replaced)
		update(func(st *RedoStatus) {
			uc.running = false
			st.Running, st.FinishedAt, st.Interrupted = false, uc.Clock.Now(), st.Done < st.Total
		})
	}()
	for _, p := range photos {
		if ctx.Err() != nil {
			return
		}
		prefix, err := uc.redo(ctx, p, wm)
		if prefix != "" {
			replaced[p.ID] = [2]string{p.WebKeyPrefix, prefix}
		}
		if err != nil && ctx.Err() != nil {
			return
		}
		if err != nil && uc.Report != nil {
			uc.Report(p.ID, err)
		}
		update(func(st *RedoStatus) {
			st.Done++
			if err != nil {
				st.Failed++
			}
		})
	}
}

// redo returns the new prefix, empty if the photo was left as it is: on an error, or because it was
// deleted or sent again meanwhile.
func (uc *RedoWebFiles) redo(ctx context.Context, p domain.Photo, wm domain.Watermark) (string, error) {
	source, err := uc.PrintFiles.Get(ctx, p.CleanKey)
	if err != nil {
		return "", uc.unlessReplaced(ctx, p, err)
	}
	r, err := uc.Images.Process(source, ProcessOptions{Widths: domain.WebWidths, Watermark: wm})
	if err != nil {
		return "", err
	}
	prefix := string(p.PortfolioID) + "/" + uc.IDs.NewID()
	ok := false
	for _, w := range domain.WebWidths {
		if err = p.CheckWebFile(w, r.Web[w]); err != nil {
			break
		}
		if err = uc.WebFiles.Put(ctx, domain.WebKey(prefix, w), r.Web[w],
			PutOptions{ContentType: "image/jpeg", CacheControl: WebCacheControl}); err != nil {
			break
		}
	}
	if err == nil {
		ok, err = uc.Photos.ReplaceWebFiles(ctx, p.PortfolioID, p.ID, p.WebKeyPrefix, prefix)
	}
	if !ok && err == nil {
		uc.remove(ctx, prefix)
		return "", nil
	}
	if err != nil {
		// The change may have reached the database although the reply did not: clean decides from it.
		return prefix, fmt.Errorf("photo %s: %w", p.Slug, err)
	}
	return prefix, nil
}

// unlessReplaced drops the error of a file that disappeared because the photo was deleted or sent again.
func (uc *RedoWebFiles) unlessReplaced(ctx context.Context, p domain.Photo, err error) error {
	now, findErr := uc.Photos.FindByID(ctx, p.PortfolioID, p.ID)
	if errors.Is(findErr, ErrPhotoNotFound) || (findErr == nil && now.CleanKey != p.CleanKey) {
		return nil
	}
	return fmt.Errorf("photo %s: %w", p.Slug, err)
}

func (uc *RedoWebFiles) clean(ctx context.Context, pid domain.PortfolioID, replaced map[domain.PhotoID][2]string) {
	for id, prefixes := range replaced {
		now, err := uc.Photos.FindByID(ctx, pid, id)
		if err != nil && !errors.Is(err, ErrPhotoNotFound) {
			continue // unknown state: an orphan file is better than a broken photo
		}
		for _, prefix := range prefixes {
			if now.WebKeyPrefix != prefix {
				uc.remove(ctx, prefix)
			}
		}
	}
}

func (uc *RedoWebFiles) remove(ctx context.Context, prefix string) {
	for _, w := range domain.WebWidths {
		_ = uc.WebFiles.Delete(ctx, domain.WebKey(prefix, w))
	}
}

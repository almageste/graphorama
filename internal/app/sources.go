package app

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/almageste/graphorama/internal/domain"
)

// Sources manages the master folders and the record of where the photos come from (F-86, F-87).
// It is only for the photographer: nothing of it goes to the public pages.
type Sources struct {
	Gallery
	Sources SourceRepository
	Clock   Clock
}

func (uc Sources) Masters(ctx context.Context, pid domain.PortfolioID) ([]MasterUsage, error) {
	return uc.Sources.ListMasters(ctx, pid)
}

// SaveMaster declares a master folder, or renames it if its identifier is already known.
func (uc Sources) SaveMaster(ctx context.Context, pid domain.PortfolioID, id domain.MasterFolderID, name string) (domain.MasterFolder, error) {
	m, err := domain.NewMasterFolder(domain.MasterFolder{ID: id, PortfolioID: pid, Name: name, CreatedAt: uc.Clock.Now().UTC()})
	if err != nil {
		return m, err
	}
	return m, uc.Sources.SaveMaster(ctx, m)
}

// DeleteMaster forgets a master folder and the places recorded in it; its files are left alone.
func (uc Sources) DeleteMaster(ctx context.Context, pid domain.PortfolioID, id domain.MasterFolderID) error {
	return uc.Sources.DeleteMaster(ctx, pid, id)
}

// plausible excludes a missing date, one in the future, and the very old ones: a date before year 1 could
// no longer be sent to the command.
func plausible(t, now time.Time) bool { return t.Unix() > 0 && !t.After(now) }

// Record notes where a photo that has just been pushed comes from. The places already known of the
// same files are kept. A location without a CheckedAt was seen now, and a source without a PushedAt was
// pushed now: a gallery that is rebuilt keeps the date of its texts (F-90).
func (uc Sources) Record(ctx context.Context, pid domain.PortfolioID, ref string, s domain.PhotoSource) error {
	ap, err := FindPhoto{uc.Gallery}.Execute(ctx, pid, ref)
	if err != nil {
		return err
	}
	now := uc.Clock.Now().UTC()
	s.PhotoID, s.PortfolioID = ap.Photo.ID, pid
	if !plausible(s.PushedAt, now) {
		s.PushedAt = now
	}
	for i, l := range s.Locations {
		if !plausible(l.CheckedAt, now) {
			s.Locations[i].CheckedAt = now
		}
	}
	if s, err = domain.NewPhotoSource(s); err != nil {
		return err
	}
	old, err := uc.Sources.FindSource(ctx, pid, ap.Photo.ID)
	switch {
	case err == nil:
		s = s.After(old)
	case !errors.Is(err, ErrNoSource):
		return err
	}
	return uc.Sources.SaveSource(ctx, s)
}

// Correct replaces the places of a photo after a check of the disks (F-89). A location with a
// CheckedAt was seen now; another one keeps its date. A photo without a record gets one if s is about
// the file that was published. ErrSourceChanged: the photo was pushed again since it was read.
func (uc Sources) Correct(ctx context.Context, pid domain.PortfolioID, ref string, s domain.PhotoSource) error {
	ap, err := FindPhoto{uc.Gallery}.Execute(ctx, pid, ref)
	if err != nil {
		return err
	}
	old, err := uc.Sources.FindSource(ctx, pid, ap.Photo.ID)
	switch {
	case errors.Is(err, ErrNoSource):
		if s.ExportDigest != ap.Photo.SourceDigest {
			return ErrSourceChanged
		}
		s.PushedAt = ap.Photo.UpdatedAt
	case err != nil:
		return err
	case s.ExportDigest != old.ExportDigest || s.OriginalDigest != old.OriginalDigest:
		return ErrSourceChanged
	default:
		s.PushedAt, s.SpecDigest = old.PushedAt, old.SpecDigest
	}
	s.PhotoID, s.PortfolioID = ap.Photo.ID, pid
	now := uc.Clock.Now().UTC()
	for i, l := range s.Locations {
		seen := !l.CheckedAt.IsZero()
		s.Locations[i].CheckedAt = now
		if j := slices.IndexFunc(old.Locations, l.SamePlace); !seen && j >= 0 {
			s.Locations[i].CheckedAt = old.Locations[j].CheckedAt
		}
	}
	if s, err = domain.NewPhotoSource(s); err != nil {
		return err
	}
	return uc.Sources.SaveSource(ctx, s)
}

// CorrectAll corrects several photos in one go: a request for each one would exceed the limit of the
// server. A photo that cannot be corrected does not stop the others.
func (uc Sources) CorrectAll(ctx context.Context, pid domain.PortfolioID, list []domain.PhotoSource) (map[domain.PhotoID]error, error) {
	failed := map[domain.PhotoID]error{}
	for _, s := range list {
		err := uc.Correct(ctx, pid, string(s.PhotoID), s)
		switch {
		case err == nil:
		case errors.Is(err, ErrSourceChanged), errors.Is(err, ErrPhotoNotFound), errors.Is(err, ErrMasterNotFound), errors.Is(err, domain.ErrInvalidSource):
			failed[s.PhotoID] = err
		default:
			return nil, err
		}
	}
	return failed, nil
}

// PhotoWithSource is a photo online with its record.
type PhotoWithSource struct {
	Photo AdminPhoto
	// Products are the names of the formats for sale.
	Products []string
	// Source is nil without a record.
	Source       *domain.PhotoSource
	FilesMissing bool
}

// filesAtOnce bounds the parallel checks of the storage.
const filesAtOnce = 16

// List describes every photo with its record. With web and print, it checks that its files are still
// in the storage; nil: it does not.
func (uc Sources) List(ctx context.Context, pid domain.PortfolioID, catalog ProductRepository, web PublicFileStore, print PrivateFileStore) ([]PhotoWithSource, error) {
	photos, err := ListPhotos{uc.Gallery}.Execute(ctx, pid)
	if err != nil {
		return nil, err
	}
	sources, err := uc.Sources.ListSources(ctx, pid)
	if err != nil {
		return nil, err
	}
	products, err := catalog.List(ctx, pid)
	if err != nil {
		return nil, err
	}
	labels := map[domain.ProductID]string{}
	for _, p := range products {
		labels[p.ID] = p.Label
	}
	byPhoto := map[domain.PhotoID]*domain.PhotoSource{}
	for i, s := range sources {
		byPhoto[s.PhotoID] = &sources[i]
	}
	out := make([]PhotoWithSource, len(photos))
	errs := make([]error, len(photos))
	slots := make(chan struct{}, filesAtOnce)
	var wg sync.WaitGroup
	for i, ap := range photos {
		out[i] = PhotoWithSource{Photo: ap, Source: byPhoto[ap.Photo.ID]}
		ids, err := uc.Photos.ProductIDsOf(ctx, pid, ap.Photo.ID)
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			out[i].Products = append(out[i].Products, labels[id])
		}
		if web == nil || print == nil {
			continue
		}
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			ok, err := photoFilesExist(ctx, ap.Photo, web, print)
			out[i].FilesMissing, errs[i] = !ok, err
		})
	}
	wg.Wait()
	return out, errors.Join(errs...)
}

// photoFilesExist tells whether every file of a photo is in the storage.
func photoFilesExist(ctx context.Context, p domain.Photo, web PublicFileStore, print PrivateFileStore) (bool, error) {
	for _, w := range p.WebSizes() {
		if ok, err := web.Exists(ctx, domain.WebKey(p.WebKeyPrefix, w)); err != nil || !ok {
			return false, err
		}
	}
	if p.PrintKey == "" {
		return true, nil
	}
	return print.Exists(ctx, p.PrintKey)
}

// NamedLocation is a location with the name of its master folder; empty: outside of them.
type NamedLocation struct {
	domain.SourceLocation
	MasterName string
}

// SourceDetails is what the photographer sees of the source of a photo.
type SourceDetails struct {
	domain.PhotoSource
	Originals, Exports []NamedLocation
}

// Find returns ErrNoSource for a photo without a record: uploaded from the browser, or before the
// record existed.
func (uc Sources) Find(ctx context.Context, pid domain.PortfolioID, photo domain.PhotoID) (SourceDetails, error) {
	s, err := uc.Sources.FindSource(ctx, pid, photo)
	if err != nil {
		return SourceDetails{}, err
	}
	masters, err := uc.Sources.ListMasters(ctx, pid)
	if err != nil {
		return SourceDetails{}, err
	}
	return describeSource(s, masters), nil
}

func describeSource(s domain.PhotoSource, masters []MasterUsage) SourceDetails {
	names := map[domain.MasterFolderID]string{}
	for _, m := range masters {
		names[m.Master.ID] = m.Master.Name
	}
	named := func(kind domain.SourceKind) (out []NamedLocation) {
		for _, l := range s.Of(kind) {
			out = append(out, NamedLocation{SourceLocation: l, MasterName: names[l.Master]})
		}
		return out
	}
	return SourceDetails{PhotoSource: s, Originals: named(domain.SourceOriginal), Exports: named(domain.SourceExport)}
}

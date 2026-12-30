package app

import (
	"context"
	"errors"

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

// Record notes where a photo that has just been pushed comes from. The places already known of the
// same files are kept.
func (uc Sources) Record(ctx context.Context, pid domain.PortfolioID, ref string, s domain.PhotoSource) error {
	ap, err := FindPhoto{uc.Gallery}.Execute(ctx, pid, ref)
	if err != nil {
		return err
	}
	now := uc.Clock.Now().UTC()
	s.PhotoID, s.PortfolioID, s.PushedAt = ap.Photo.ID, pid, now
	for i := range s.Locations {
		s.Locations[i].CheckedAt = now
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

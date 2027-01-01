package memory

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

type masterKey struct {
	portfolio domain.PortfolioID
	id        domain.MasterFolderID
}

// SourceRepository keeps the master folders and the sources of the photos in memory, along with
// the gallery data.
type SourceRepository struct{ d *galleryData }

var _ app.SourceRepository = (*SourceRepository)(nil)

func (r *SourceRepository) SaveMaster(_ context.Context, m domain.MasterFolder) error {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	k := masterKey{m.PortfolioID, m.ID}
	for o, x := range r.d.masters {
		if o.portfolio == k.portfolio && o != k && strings.EqualFold(x.Name, m.Name) {
			return app.ErrDuplicateMaster
		}
	}
	if old, ok := r.d.masters[k]; ok {
		m.CreatedAt = old.CreatedAt
	}
	r.d.masters[k] = m
	return nil
}

func (r *SourceRepository) ListMasters(_ context.Context, pid domain.PortfolioID) ([]app.MasterUsage, error) {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	var out []app.MasterUsage
	for k, m := range r.d.masters {
		if k.portfolio != pid {
			continue
		}
		u := app.MasterUsage{Master: m}
		for _, s := range r.d.sources {
			if s.PortfolioID == pid && slices.ContainsFunc(s.Locations, func(l domain.SourceLocation) bool { return l.Master == m.ID }) {
				u.Photos++
			}
		}
		out = append(out, u)
	}
	slices.SortFunc(out, func(a, b app.MasterUsage) int {
		return cmp.Compare(strings.ToLower(a.Master.Name), strings.ToLower(b.Master.Name))
	})
	return out, nil
}

func (r *SourceRepository) DeleteMaster(_ context.Context, pid domain.PortfolioID, id domain.MasterFolderID) error {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	if _, ok := r.d.masters[masterKey{pid, id}]; !ok {
		return app.ErrMasterNotFound
	}
	delete(r.d.masters, masterKey{pid, id})
	for photo, s := range r.d.sources {
		if s.PortfolioID == pid {
			s.Locations = slices.DeleteFunc(slices.Clone(s.Locations), func(l domain.SourceLocation) bool { return l.Master == id })
			r.d.sources[photo] = s
		}
	}
	return nil
}

func (r *SourceRepository) SaveSource(_ context.Context, s domain.PhotoSource) error {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	if p, ok := r.d.photos[s.PhotoID]; !ok || p.PortfolioID != s.PortfolioID {
		return app.ErrPhotoNotFound
	}
	for _, l := range s.Locations {
		if _, ok := r.d.masters[masterKey{s.PortfolioID, l.Master}]; l.Master != "" && !ok {
			return app.ErrMasterNotFound
		}
	}
	s.Locations = slices.Clone(s.Locations)
	r.d.sources[s.PhotoID] = s
	return nil
}

func (r *SourceRepository) FindSource(_ context.Context, pid domain.PortfolioID, photo domain.PhotoID) (domain.PhotoSource, error) {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	s, ok := r.d.sources[photo]
	if !ok || s.PortfolioID != pid {
		return domain.PhotoSource{}, app.ErrNoSource
	}
	return sortedSource(s), nil
}

func (r *SourceRepository) ListSources(_ context.Context, pid domain.PortfolioID) ([]domain.PhotoSource, error) {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	var out []domain.PhotoSource
	for _, s := range r.d.sources {
		if s.PortfolioID == pid {
			out = append(out, sortedSource(s))
		}
	}
	return out, nil
}

func sortedSource(s domain.PhotoSource) domain.PhotoSource {
	s.Locations = slices.Clone(s.Locations)
	slices.SortFunc(s.Locations, func(a, b domain.SourceLocation) int {
		return cmp.Or(cmp.Compare(a.Kind, b.Kind), b.CheckedAt.Compare(a.CheckedAt), cmp.Compare(a.Path, b.Path))
	})
	return s
}

// Forget removes the record of a photo, for the tests: it was published before the record existed.
func (r *SourceRepository) Forget(pid domain.PortfolioID, photo domain.PhotoID) {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	if r.d.sources[photo].PortfolioID == pid {
		delete(r.d.sources, photo)
	}
}

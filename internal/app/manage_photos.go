package app

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/almageste/graphorama/internal/domain"
)

// AdminPhoto is a photo as the admin sees it: every status, with tags and series.
type AdminPhoto struct {
	Photo  domain.Photo
	Tags   []domain.Tag
	Series []domain.Series
	// Products: products offered (F-33); set for a single photo (FindPhoto, UpdatePhoto), not in
	// lists.
	Products []domain.ProductID
}

// ListPhotos lists every photo of the portfolio for the admin API (F-26).
type ListPhotos struct{ Gallery }

func (uc ListPhotos) Execute(ctx context.Context, pid domain.PortfolioID) ([]AdminPhoto, error) {
	photos, err := uc.Photos.ListAll(ctx, pid)
	if err != nil {
		return nil, err
	}
	return uc.describe(ctx, pid, photos)
}

func (g Gallery) describe(ctx context.Context, pid domain.PortfolioID, photos []domain.Photo) ([]AdminPhoto, error) {
	ids := make([]domain.PhotoID, len(photos))
	for i, p := range photos {
		ids[i] = p.ID
	}
	tags, err := g.Photos.TagsOf(ctx, pid, ids)
	if err != nil {
		return nil, err
	}
	all, err := g.Series.List(ctx, pid)
	if err != nil {
		return nil, err
	}
	byID := map[domain.SeriesID]domain.Series{}
	for _, s := range all {
		byID[s.ID] = s
	}
	out := make([]AdminPhoto, 0, len(photos))
	for _, p := range photos {
		ap := AdminPhoto{Photo: p, Tags: tags[p.ID]}
		for _, id := range p.SeriesIDs() {
			if s, ok := byID[id]; ok {
				ap.Series = append(ap.Series, s)
			}
		}
		out = append(out, ap)
	}
	return out, nil
}

// FindPhoto finds a photo by identifier or slug, whatever its status.
type FindPhoto struct{ Gallery }

func (uc FindPhoto) Execute(ctx context.Context, pid domain.PortfolioID, ref string) (AdminPhoto, error) {
	p, err := uc.Photos.FindBySlug(ctx, pid, ref)
	if err != nil {
		if p, err = uc.Photos.FindByID(ctx, pid, domain.PhotoID(ref)); err != nil {
			return AdminPhoto{}, err
		}
	}
	return uc.describeOne(ctx, pid, p)
}

func (g Gallery) describeOne(ctx context.Context, pid domain.PortfolioID, p domain.Photo) (AdminPhoto, error) {
	list, err := g.describe(ctx, pid, []domain.Photo{p})
	if err != nil {
		return AdminPhoto{}, err
	}
	if list[0].Products, err = g.Photos.ProductIDsOf(ctx, pid, p.ID); err != nil {
		return AdminPhoto{}, err
	}
	return list[0], nil
}

// PhotoPatch describes a partial change; a nil field stays unchanged.
type PhotoPatch struct {
	Title     *string
	CaptionMD *string
	Status    *domain.PhotoStatus
	Featured  *bool
	// Position is the rank of the photo outside series (manual order of the general lists, F-31).
	Position *int
	Tags     *[]string
	Series   *[]string
	// Products: products offered (F-33); a photo without a print file has none.
	Products *[]domain.ProductID
	// Artist: author (F-76); empty: the default artist of the portfolio.
	Artist *domain.ArtistID
	// IfRevision is the revision read before the change (admin form): if the photo changed since,
	// the change is refused with the list of the values it would replace, unless Overwrite confirms
	// it (F-31). nil: no check (API).
	IfRevision *int
	Overwrite  bool
}

// UpdatePhoto changes a photo (F-26: hide; part of F-31, for the CLI).
type UpdatePhoto struct {
	Gallery
	IDs   IDGenerator
	Clock Clock
	// Products: catalog, to check the products of a PhotoPatch (F-33).
	Products ProductRepository
}

func (uc UpdatePhoto) Execute(ctx context.Context, pid domain.PortfolioID, id domain.PhotoID, patch PhotoPatch) (AdminPhoto, error) {
	p, err := uc.Photos.FindByID(ctx, pid, id)
	if err != nil {
		return AdminPhoto{}, err
	}
	if patch.IfRevision != nil {
		f := photoFields{Title: patch.Title, CaptionMD: patch.CaptionMD, Status: patch.Status, Featured: patch.Featured,
			Position: patch.Position, Tags: patch.Tags, Series: patch.Series, Products: patch.Products, Artist: patch.Artist}
		if err := uc.checkOverwrite(ctx, pid, p, *patch.IfRevision, patch.Overwrite, f, uc.Products); err != nil {
			return AdminPhoto{}, err
		}
	}
	p.Revision++
	if patch.Title != nil {
		p.Title = *patch.Title
	}
	if patch.CaptionMD != nil {
		p.CaptionMD = strings.TrimSpace(*patch.CaptionMD)
	}
	if patch.Status != nil {
		switch *patch.Status {
		case domain.PhotoPublished, domain.PhotoHidden, domain.PhotoDraft:
			p.Status = *patch.Status
		default:
			return AdminPhoto{}, fmt.Errorf("%q: %w", *patch.Status, ErrInvalidPhotoStatus)
		}
	}
	if patch.Featured != nil {
		p.Featured = *patch.Featured
	}
	if patch.Position != nil {
		if *patch.Position < 0 || *patch.Position > MaxPosition {
			return AdminPhoto{}, fmt.Errorf("rank %d: %w", *patch.Position, ErrInvalidPosition)
		}
		p.Position = *patch.Position
	}
	if patch.Artist != nil {
		p.ArtistID = *patch.Artist
	}
	pub := PublishPhoto{Gallery: uc.Gallery, IDs: uc.IDs, Clock: uc.Clock}
	if patch.Series != nil {
		if p.Series, err = pub.memberships(ctx, pid, p, *patch.Series); err != nil {
			return AdminPhoto{}, err
		}
	}
	var tags []domain.TagID
	if patch.Tags != nil {
		if tags, err = pub.tags(ctx, pid, *patch.Tags); err != nil {
			return AdminPhoto{}, err
		}
	}
	if patch.Products != nil && len(*patch.Products) > 0 {
		if p.PrintKey == "" {
			return AdminPhoto{}, ErrPrintFileRequired
		}
		if uc.Products == nil {
			return AdminPhoto{}, ErrProductNotFound
		}
		for _, id := range *patch.Products {
			if _, err := uc.Products.FindByID(ctx, pid, id); err != nil {
				return AdminPhoto{}, err
			}
		}
	}
	if p, err = domain.NewPhoto(p); err != nil {
		return AdminPhoto{}, err
	}
	p.UpdatedAt = uc.Clock.Now().UTC()
	if err := uc.Photos.Save(ctx, p); err != nil {
		return AdminPhoto{}, err
	}
	if patch.Tags != nil {
		if err := uc.Photos.SetTags(ctx, pid, p.ID, tags); err != nil {
			return AdminPhoto{}, err
		}
	}
	if patch.Products != nil {
		if err := uc.Photos.SetProducts(ctx, pid, p.ID, *patch.Products); err != nil {
			return AdminPhoto{}, err
		}
	}
	return uc.describeOne(ctx, pid, p)
}

// MaxPosition bounds a rank entered by hand.
const MaxPosition = 1_000_000

// ErrInvalidPosition: negative or oversized rank.
var ErrInvalidPosition = errors.New("invalid rank (whole number from 0 to 1,000,000)")

// ListAllSeries returns every series of the portfolio, published or not, by position then title.
type ListAllSeries struct{ Series SeriesRepository }

func (uc ListAllSeries) Execute(ctx context.Context, pid domain.PortfolioID) ([]domain.Series, error) {
	return uc.Series.List(ctx, pid)
}

// DeletePhoto deletes a photo and its files from both locations (F-26). The photo first disappears
// from the database: failing to delete a file leaves an orphan file at worst, never a photo that
// points to a missing file.
type DeletePhoto struct {
	Photos     PhotoRepository
	WebFiles   PublicFileStore
	PrintFiles PrivateFileStore
}

func (uc DeletePhoto) Execute(ctx context.Context, pid domain.PortfolioID, id domain.PhotoID) error {
	p, err := uc.Photos.FindByID(ctx, pid, id)
	if err != nil {
		return err
	}
	if err := uc.Photos.Delete(ctx, pid, p.ID); err != nil {
		return err
	}
	var errs []error
	for _, w := range domain.WebWidths {
		if err := uc.WebFiles.Delete(ctx, domain.WebKey(p.WebKeyPrefix, w)); err != nil {
			errs = append(errs, err)
		}
	}
	for _, key := range []string{p.PrintKey, p.CleanKey} {
		if key == "" {
			continue
		}
		if err := uc.PrintFiles.Delete(ctx, key); err != nil {
			errs = append(errs, err)
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("photo deleted, but some files remain: %w", errs[0])
	}
	return nil
}

// ListVocabulary returns every tag of the portfolio (F-27: sent to the AI model).
type ListVocabulary struct{ Tags TagRepository }

func (uc ListVocabulary) Execute(ctx context.Context, pid domain.PortfolioID) ([]domain.Tag, error) {
	return uc.Tags.List(ctx, pid)
}

package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/almageste/graphorama/internal/domain"
)

// PhotoInput describes a photo sent by the CLI (F-20 to F-24).
type PhotoInput struct {
	// SourceHash is the identity of the photo (F-24): hash of the source file, or identifier chosen
	// in the description file. Pushing again updates it.
	SourceHash string
	// Slug is optional: derived from the title on creation, kept afterwards (stable URLs).
	Slug      string
	Title     string
	CaptionMD string
	TakenAt   *time.Time
	Technical domain.TechnicalData
	Width     int
	Height    int
	// WebKeyPrefix and PrintKey come from PresignUpload; the files must have been sent.
	WebKeyPrefix string
	PrintKey     string
	// CleanKey, optional, is the private copy without a watermark (F-93). Without it, the photo loses
	// the one it had, which shows another version of the image.
	CleanKey string
	// Tags and Series are labels; those that do not exist yet are created.
	Tags   []string
	Series []string
	// Products designates products of the catalog by label or identifier.
	Products []string
	Featured *bool
	// Empty status: published on creation, unchanged on update.
	Status domain.PhotoStatus
	// SourceDigest is the hash of the source file (“sha256:…”); optional.
	SourceDigest string
	// Replace allows replacing the image of an existing photo with one that seems to be another
	// photo (other shot, other proportions).
	Replace bool
	// Overwrite confirms replacing values changed elsewhere (in the admin) since the last push
	// (F-31); without it, the push is refused with the list of changes.
	Overwrite bool
	// PhotoID designates the photo to update when its identity is not the one of the push (F-88):
	// identifier added afterwards, new export.
	PhotoID domain.PhotoID
	// KeepTexts keeps the title, the caption, the tags, the series and the products of an existing
	// photo: the push has no description file.
	KeepTexts bool
}

type PublishResult struct {
	Photo   domain.Photo
	Created bool
	// Replaced: the photo existed and its image changed.
	Replaced bool
}

var (
	ErrMissingFile        = errors.New("file not uploaded")
	ErrPrintFileRequired  = errors.New("a photo for sale requires a print file")
	ErrInvalidSourceHash  = errors.New("invalid photo identity")
	ErrInvalidPhotoStatus = errors.New("invalid photo status")
	// ErrIdentityTaken: PhotoID designates a photo, and SourceHash another one.
	ErrIdentityTaken = errors.New("another photo already has this identity")
	// ErrTargetNotFound: the photo designated by PhotoID does not exist any more.
	ErrTargetNotFound = errors.New("the photo to update does not exist any more")
)

// PublishPhoto creates or updates a photo from files already sent (F-23, F-24). The photo is
// visible as soon as the call ends, without redeploying.
type PublishPhoto struct {
	Gallery
	Products   ProductRepository
	WebFiles   PublicFileStore
	PrintFiles PrivateFileStore
	IDs        IDGenerator
	Clock      Clock
	// Sources helps to recognize a photo already online (F-88); optional.
	Sources SourceRepository
}

func (uc PublishPhoto) Execute(ctx context.Context, pid domain.PortfolioID, in PhotoInput) (PublishResult, error) {
	in.SourceHash = strings.TrimSpace(in.SourceHash)
	if in.SourceHash == "" || len(in.SourceHash) > 200 || domain.CheckText(in.SourceHash, false) != nil ||
		domain.CheckText(in.SourceDigest, false) != nil {
		return PublishResult{}, ErrInvalidSourceHash
	}
	if err := checkOwnKey(pid, in.WebKeyPrefix, true); err != nil {
		return PublishResult{}, err
	}
	for _, key := range []string{in.PrintKey, in.CleanKey} {
		if key == "" {
			continue
		}
		if err := checkOwnKey(pid, key, false); err != nil {
			return PublishResult{}, err
		}
	}
	switch in.Status {
	case "", domain.PhotoPublished, domain.PhotoHidden, domain.PhotoDraft:
	default:
		return PublishResult{}, fmt.Errorf("%q: %w", in.Status, ErrInvalidPhotoStatus)
	}

	now := uc.Clock.Now().UTC()
	old, err := uc.find(ctx, pid, in)
	created := errors.Is(err, ErrPhotoNotFound)
	if err != nil && !created {
		return PublishResult{}, err
	}
	replaced := false
	if !created {
		if in, err = uc.keepTexts(ctx, pid, old, in); err != nil {
			return PublishResult{}, err
		}
		img := ImageIdentity{SourceHash: in.SourceHash, Digest: in.SourceDigest, TakenAt: in.TakenAt, Width: in.Width, Height: in.Height}
		if replaced, err = checkSameImage(old, img); err != nil && !in.Replace {
			return PublishResult{}, err
		}
	}
	p := old
	if created {
		p = domain.Photo{ID: domain.PhotoID(uc.IDs.NewID()), PortfolioID: pid, SourceHash: in.SourceHash,
			Status: domain.PhotoPublished, CreatedAt: now}
	}
	p.SourceHash = in.SourceHash
	if !created {
		p.SourceHash = keptIdentity(old.SourceHash, in.SourceHash)
	}
	p.Title, p.CaptionMD, p.TakenAt, p.Technical = in.Title, in.CaptionMD, in.TakenAt, in.Technical
	p.Width, p.Height, p.WebKeyPrefix, p.PrintKey, p.CleanKey = in.Width, in.Height, in.WebKeyPrefix, in.PrintKey, in.CleanKey
	p.UpdatedAt = now
	if in.SourceDigest != "" {
		p.SourceDigest = in.SourceDigest
	}
	if in.Status != "" {
		p.Status = in.Status
	}
	if in.Featured != nil {
		p.Featured = *in.Featured
	}
	if p.Slug, err = uc.slugFor(ctx, pid, p, in.Slug, created); err != nil {
		return PublishResult{}, err
	}
	if p, err = domain.NewPhoto(p); err != nil {
		return PublishResult{}, err
	}
	web, err := uc.checkWebFiles(ctx, p)
	if err == nil {
		err = uc.checkCleanFile(ctx, p)
	}
	if err != nil {
		if errors.Is(err, domain.ErrInvalidWebFile) {
			// Refused for good: nothing of it stays readable, print file included.
			uc.removeUpload(ctx, pid, in)
		}
		return PublishResult{}, err
	}
	if p.PrintKey != "" {
		if err := mustExist(ctx, uc.PrintFiles, p.PrintKey); err != nil {
			return PublishResult{}, err
		}
	}
	products, err := uc.products(ctx, pid, in.Products)
	if err != nil {
		return PublishResult{}, err
	}
	if len(products) > 0 && p.PrintKey == "" {
		return PublishResult{}, ErrPrintFileRequired
	}
	if !created {
		if err := uc.checkOverwrite(ctx, pid, old, old.PushRevision, in.Overwrite, pushFields(in, products), uc.Products); err != nil {
			return PublishResult{}, err
		}
	}
	// The push sets the reference revision of the next push (F-31).
	p.Revision = old.Revision + 1
	p.PushRevision = p.Revision
	if p.Series, err = uc.memberships(ctx, pid, old, in.Series); err != nil {
		return PublishResult{}, err
	}
	tags, err := uc.tags(ctx, pid, in.Tags)
	if err != nil {
		return PublishResult{}, err
	}

	if p, err = uc.keepUpload(ctx, p, web); err != nil {
		return PublishResult{}, err
	}
	if err := uc.Photos.Save(ctx, p); err != nil {
		uc.removeReplaced(ctx, p, domain.Photo{WebKeyPrefix: in.WebKeyPrefix, PrintKey: in.PrintKey, CleanKey: in.CleanKey})
		return PublishResult{}, err
	}
	if err := uc.Photos.SetTags(ctx, pid, p.ID, tags); err != nil {
		return PublishResult{}, err
	}
	if err := uc.Photos.SetProducts(ctx, pid, p.ID, products); err != nil {
		return PublishResult{}, err
	}
	// The old files are no longer referenced: remove them, on a best-effort basis. A failure leaves
	// an orphan file, never a broken photo.
	if !created {
		uc.removeReplaced(ctx, old, p)
	}
	uc.removeUpload(ctx, pid, in)
	return PublishResult{Photo: p, Created: created, Replaced: replaced}, nil
}

// pushFields: what a CLI push writes to an existing photo.
func pushFields(in PhotoInput, products []domain.ProductID) photoFields {
	f := photoFields{Title: &in.Title, CaptionMD: &in.CaptionMD, Tags: &in.Tags, Series: &in.Series, Products: &products}
	if in.Featured != nil {
		f.Featured = in.Featured
	}
	if in.Status != "" {
		f.Status = &in.Status
	}
	return f
}

// Conflicts tells, before any file is sent, whether publishing in would replace values changed
// elsewhere since the last push (F-31). Empty for a new photo or without a conflict.
func (uc PublishPhoto) Conflicts(ctx context.Context, pid domain.PortfolioID, in PhotoInput) ([]FieldChange, error) {
	old, err := uc.find(ctx, pid, in)
	if errors.Is(err, ErrPhotoNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if in, err = uc.keepTexts(ctx, pid, old, in); err != nil {
		return nil, err
	}
	products, err := uc.products(ctx, pid, in.Products)
	if err != nil {
		return nil, err
	}
	var oe *OverwriteError
	if err := uc.checkOverwrite(ctx, pid, old, old.PushRevision, false, pushFields(in, products), uc.Products); errors.As(err, &oe) {
		return oe.Changes, nil
	} else if err != nil {
		return nil, err
	}
	return nil, nil
}

// checkOwnKey checks that a key designates a file of the portfolio: just sent
// (“uploads/<portfolio>/”) or already in place (“<portfolio>/”).
func checkOwnKey(pid domain.PortfolioID, key string, prefix bool) error {
	check := key
	if prefix {
		check = domain.WebKey(key, domain.WebWidths[0])
	}
	if err := CheckFileKey(check); err != nil || !(isUpload(pid, key) || strings.HasPrefix(key, string(pid)+"/")) {
		return fmt.Errorf("key %q: %w", key, ErrInvalidUpload)
	}
	return nil
}

func isUpload(pid domain.PortfolioID, key string) bool {
	return strings.HasPrefix(key, uploadPrefixOf(pid))
}

// keepUpload gives the files just sent their final keys, which no upload URL designates: a published
// photo can no longer be replaced by whoever still holds one. The web files written are the very bytes
// that were checked. Each publication has its own prefix (versioned names, P-02).
func (uc PublishPhoto) keepUpload(ctx context.Context, p domain.Photo, web map[int][]byte) (domain.Photo, error) {
	kept, sent := p, domain.Photo{WebKeyPrefix: p.WebKeyPrefix, PrintKey: p.PrintKey, CleanKey: p.CleanKey}
	undo := func(err error) (domain.Photo, error) {
		uc.removeReplaced(ctx, kept, sent)
		return domain.Photo{}, err
	}
	if isUpload(p.PortfolioID, p.WebKeyPrefix) {
		kept.WebKeyPrefix = string(p.PortfolioID) + "/" + uc.IDs.NewID()
		for w, body := range web {
			if err := uc.WebFiles.Put(ctx, domain.WebKey(kept.WebKeyPrefix, w), body,
				PutOptions{ContentType: "image/jpeg", CacheControl: WebCacheControl}); err != nil {
				return undo(err)
			}
		}
	}
	for _, private := range []struct {
		key  *string
		name string
	}{{&kept.PrintKey, printFileName}, {&kept.CleanKey, cleanFileName}} {
		from := *private.key
		if !isUpload(p.PortfolioID, from) {
			continue
		}
		*private.key = string(p.PortfolioID) + "/" + uc.IDs.NewID() + private.name
		if err := uc.PrintFiles.Copy(ctx, from, *private.key); err != nil {
			return undo(err)
		}
	}
	return kept, nil
}

// removeUpload deletes the files just sent, on a best-effort basis.
func (uc PublishPhoto) removeUpload(ctx context.Context, pid domain.PortfolioID, in PhotoInput) {
	var sent domain.Photo
	if isUpload(pid, in.WebKeyPrefix) {
		sent.WebKeyPrefix = in.WebKeyPrefix
	}
	if isUpload(pid, in.PrintKey) {
		sent.PrintKey = in.PrintKey
	}
	if isUpload(pid, in.CleanKey) {
		sent.CleanKey = in.CleanKey
	}
	uc.removeReplaced(ctx, sent, domain.Photo{})
}

// checkWebFiles checks the web files before publishing (S-01, S-02): those of the displayed sizes
// must exist, and any file present under the prefix must be a JPEG without metadata, no larger than
// its size. The server does not take the client's word for it: an original sent by mistake to a web
// location is refused (domain.ErrInvalidWebFile). The files are read whole, to see what could follow
// the image, but no image is decoded (F-22). Returns their content by width.
func (uc PublishPhoto) checkWebFiles(ctx context.Context, p domain.Photo) (map[int][]byte, error) {
	required := p.WebSizes()
	files := map[int][]byte{}
	for _, w := range domain.WebWidths {
		key := domain.WebKey(p.WebKeyPrefix, w)
		file, err := uc.WebFiles.GetFirstBytes(ctx, key, domain.MaxWebFileBytes+1)
		if errors.Is(err, ErrFileNotFound) {
			if slices.Contains(required, w) {
				return nil, fmt.Errorf("%s: %w", key, ErrMissingFile)
			}
			continue
		}
		if err != nil {
			return nil, err
		}
		if err := p.CheckWebFile(w, file); err != nil {
			return nil, fmt.Errorf("%s: %w", key, err)
		}
		files[w] = file
	}
	return files, nil
}

// checkCleanFile checks the copy without a watermark of a photo that has one (F-93).
func (uc PublishPhoto) checkCleanFile(ctx context.Context, p domain.Photo) error {
	if p.CleanKey == "" {
		return nil
	}
	file, err := uc.PrintFiles.GetFirstBytes(ctx, p.CleanKey, domain.MaxCleanFileBytes+1)
	if errors.Is(err, ErrFileNotFound) {
		return fmt.Errorf("%s: %w", p.CleanKey, ErrMissingFile)
	}
	if err != nil {
		return err
	}
	if err := p.CheckCleanFile(file); err != nil {
		return fmt.Errorf("%s: %w", p.CleanKey, err)
	}
	return nil
}

func mustExist(ctx context.Context, files FileStore, key string) error {
	ok, err := files.Exists(ctx, key)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%s: %w", key, ErrMissingFile)
	}
	return nil
}

// slugFor keeps the slug of an existing photo, unless explicitly asked; on creation, it derives it
// from the title and adds a suffix (-2, -3…) if another photo already uses it.
func (uc PublishPhoto) slugFor(ctx context.Context, pid domain.PortfolioID, p domain.Photo, wanted string, created bool) (string, error) {
	wanted = domain.Slugify(wanted)
	if wanted == "" {
		if !created {
			return p.Slug, nil
		}
		if wanted = domain.Slugify(p.Title); wanted == "" {
			wanted = "photo"
		}
	}
	return freeSlug(wanted, func(slug string) (bool, error) {
		other, err := uc.Photos.FindBySlug(ctx, pid, slug)
		if errors.Is(err, ErrPhotoNotFound) {
			return true, nil
		}
		return other.ID == p.ID, err
	})
}

// freeSlug adds a suffix (-2, -3…) to a slug until it is free.
func freeSlug(wanted string, free func(slug string) (bool, error)) (string, error) {
	for i := 1; i <= 100; i++ {
		candidate := wanted
		if i > 1 {
			suffix := "-" + strconv.Itoa(i)
			candidate = strings.TrimRight(wanted[:min(len(wanted), 80-len(suffix))], "-") + suffix
		}
		if ok, err := free(candidate); err != nil {
			return "", err
		} else if ok {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("%s: %w", wanted, ErrDuplicateSlug)
}

// products resolves the requested products in the catalog, by identifier or label
// (case-insensitive).
func (uc PublishPhoto) products(ctx context.Context, pid domain.PortfolioID, refs []string) ([]domain.ProductID, error) {
	if len(refs) == 0 {
		return nil, nil
	}
	catalog, err := uc.Products.List(ctx, pid)
	if err != nil {
		return nil, err
	}
	var out []domain.ProductID
	for _, ref := range refs {
		ref = strings.TrimSpace(ref)
		found := false
		for _, pr := range catalog {
			if string(pr.ID) == ref || strings.EqualFold(pr.Label, ref) {
				out = append(out, pr.ID)
				found = true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("product “%s”: %w", ref, ErrProductNotFound)
		}
	}
	return out, nil
}

// memberships resolves the requested series (created if needed). A photo keeps its rank in the
// series it already belonged to; it goes to the end of the new ones (F-10).
func (uc PublishPhoto) memberships(ctx context.Context, pid domain.PortfolioID, old domain.Photo, labels []string) ([]domain.SeriesMembership, error) {
	var out []domain.SeriesMembership
	for _, label := range labels {
		s, err := uc.ensureSeries(ctx, pid, label)
		if err != nil {
			return nil, err
		}
		if containsSeries(out, s.ID) {
			continue
		}
		if i := slices.IndexFunc(old.Series, func(m domain.SeriesMembership) bool { return m.SeriesID == s.ID }); i >= 0 {
			out = append(out, old.Series[i])
			continue
		}
		pos, err := uc.Photos.NextSeriesPosition(ctx, pid, s.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, domain.SeriesMembership{SeriesID: s.ID, Position: pos})
	}
	return out, nil
}

func containsSeries(ms []domain.SeriesMembership, id domain.SeriesID) bool {
	for _, m := range ms {
		if m.SeriesID == id {
			return true
		}
	}
	return false
}

// seriesByLabel returns the index of the series a label designates, -1 if there is none. A series
// renamed in the admin keeps its address: it is found by its address or by its title.
func seriesByLabel(all []domain.Series, label string) int {
	slug := domain.Slugify(label)
	if i := slices.IndexFunc(all, func(s domain.Series) bool { return s.Slug == slug }); i >= 0 {
		return i
	}
	return slices.IndexFunc(all, func(s domain.Series) bool { return domain.Slugify(s.Title) == slug })
}

func (uc PublishPhoto) ensureSeries(ctx context.Context, pid domain.PortfolioID, label string) (domain.Series, error) {
	label = strings.TrimSpace(label)
	all, err := uc.Series.List(ctx, pid)
	if err != nil {
		return domain.Series{}, err
	}
	if i := seriesByLabel(all, label); i >= 0 {
		return all[i], nil
	}
	slug := domain.Slugify(label)
	s, err := domain.NewSeries(domain.Series{ID: domain.SeriesID(uc.IDs.NewID()), PortfolioID: pid, Slug: slug, Title: label, Position: len(all)})
	if err != nil {
		return domain.Series{}, err
	}
	return s, uc.Series.Save(ctx, s)
}

// tags resolves the requested tags by their slug, and creates the missing ones.
func (uc PublishPhoto) tags(ctx context.Context, pid domain.PortfolioID, labels []string) ([]domain.TagID, error) {
	if n := len(slugsOf(labels)); n > domain.MaxPhotoTags {
		return nil, fmt.Errorf("%d tags, at most %d: %w", n, domain.MaxPhotoTags, domain.ErrTextTooLong)
	}
	return EnsureTags(ctx, uc.Tags, uc.IDs, pid, labels)
}

// EnsureTags returns the identifiers of the tags with these labels, created if needed, without
// duplicates.
func EnsureTags(ctx context.Context, repo TagRepository, ids IDGenerator, pid domain.PortfolioID, labels []string) ([]domain.TagID, error) {
	var slugs []string
	wanted := map[string]string{}
	for _, l := range labels {
		l = strings.TrimSpace(l)
		slug := domain.Slugify(l)
		if !domain.IsValidSlug(slug) {
			return nil, fmt.Errorf("tag “%s”: %w", l, domain.ErrInvalidSlug)
		}
		if _, ok := wanted[slug]; !ok {
			wanted[slug] = l
			slugs = append(slugs, slug)
		}
	}
	if len(slugs) == 0 {
		return nil, nil
	}
	existing, err := repo.FindBySlugs(ctx, pid, slugs)
	if err != nil {
		return nil, err
	}
	bySlug := map[string]domain.TagID{}
	for _, t := range existing {
		bySlug[t.Slug] = t.ID
	}
	out := make([]domain.TagID, 0, len(slugs))
	for _, slug := range slugs {
		id, ok := bySlug[slug]
		if !ok {
			t, err := domain.NewTag(domain.TagID(ids.NewID()), pid, wanted[slug])
			if err != nil {
				return nil, err
			}
			if err := repo.Save(ctx, t); err != nil {
				return nil, err
			}
			id = t.ID
		}
		out = append(out, id)
	}
	return out, nil
}

func (uc PublishPhoto) removeReplaced(ctx context.Context, old, p domain.Photo) {
	if old.WebKeyPrefix != "" && old.WebKeyPrefix != p.WebKeyPrefix {
		for _, w := range domain.WebWidths {
			_ = uc.WebFiles.Delete(ctx, domain.WebKey(old.WebKeyPrefix, w))
		}
	}
	if old.PrintKey != "" && old.PrintKey != p.PrintKey {
		_ = uc.PrintFiles.Delete(ctx, old.PrintKey)
	}
	if old.CleanKey != "" && old.CleanKey != p.CleanKey {
		_ = uc.PrintFiles.Delete(ctx, old.CleanKey)
	}
}

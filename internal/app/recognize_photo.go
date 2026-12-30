package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/almageste/graphorama/internal/domain"
)

// MatchReason tells why a file about to be pushed is taken for a photo already online (F-88).
type MatchReason string

const (
	// MatchIdentity: same identifier, or same file without an identifier (F-24).
	MatchIdentity MatchReason = "identity"
	// MatchFile: the very same file, published under another identity.
	MatchFile MatchReason = "file"
	// MatchOriginal: another export of the same original.
	MatchOriginal MatchReason = "original"
	// MatchShot: same camera at the same second, and same file number if it is known.
	MatchShot MatchReason = "shot"
	// MatchPlace: another content at the same place of a master folder.
	MatchPlace MatchReason = "place"
)

// RecognizeRequest describes a file before it is sent.
type RecognizeRequest struct {
	// Photo is what would be published, without the files.
	Photo PhotoInput
	// OriginalDigest is the digest of the original (“sha256:…”); optional.
	OriginalDigest string
	// Names are the names of the export and of its original, for the number given by the camera.
	Names []string
	// Place is where the export is; optional.
	Place domain.SourceLocation
}

// PhotoMatch is a photo online that a file is, or could be.
type PhotoMatch struct {
	Photo  AdminPhoto
	Reason MatchReason
	// Certain: false if the only clue also fits another shot of the same burst.
	Certain bool
	// Unchanged: publishing would change nothing, neither the image nor the texts.
	Unchanged bool
}

// Recognize finds the photos online that a file is, or could be, before anything is sent (F-88).
// With MatchIdentity or MatchFile, no other reason is given. Nothing is written.
func (uc PublishPhoto) Recognize(ctx context.Context, pid domain.PortfolioID, req RecognizeRequest) ([]PhotoMatch, error) {
	in := req.Photo
	photos, err := uc.Photos.ListAll(ctx, pid)
	if err != nil {
		return nil, err
	}
	sources := map[domain.PhotoID]domain.PhotoSource{}
	if uc.Sources != nil {
		list, err := uc.Sources.ListSources(ctx, pid)
		if err != nil {
			return nil, err
		}
		for _, s := range list {
			sources[s.PhotoID] = s
		}
	}
	var same, alike []PhotoMatch
	var samePlace []domain.PhotoID
	for _, p := range photos {
		ap := AdminPhoto{Photo: p}
		if p.SourceHash == strings.TrimSpace(in.SourceHash) {
			same = []PhotoMatch{{Photo: ap, Reason: MatchIdentity, Certain: true}}
			break
		}
		if in.SourceDigest != "" && (p.SourceDigest == in.SourceDigest || p.SourceHash == in.SourceDigest) {
			same = append(same, PhotoMatch{Photo: ap, Reason: MatchFile, Certain: true})
			continue
		}
		src := sources[p.ID]
		atPlace := req.Place.Path != "" && slices.ContainsFunc(src.Of(domain.SourceExport), func(l domain.SourceLocation) bool {
			return l.Master == req.Place.Master && l.Path == req.Place.Path
		})
		m := PhotoMatch{Photo: ap}
		sameShot, sure := matchShot(p, src, in, req.Names)
		switch {
		case req.OriginalDigest != "" && src.OriginalDigest == req.OriginalDigest:
			m.Reason, m.Certain = MatchOriginal, true
		case sameShot:
			m.Reason, m.Certain = MatchShot, sure
		case atPlace && req.Place.Master != "":
			// Another shot can have taken the place of the first one, in a folder of exports.
			m.Reason, m.Certain = MatchPlace, p.TakenAt == nil || in.TakenAt == nil || sameSecond(*p.TakenAt, *in.TakenAt)
		default:
			continue
		}
		alike = append(alike, m)
		if atPlace {
			samePlace = append(samePlace, p.ID)
		}
	}
	out := same
	if len(out) == 0 {
		out = alike
		// Several versions of the same original: the one exported to this very place is meant.
		if len(samePlace) > 0 {
			out = slices.DeleteFunc(out, func(m PhotoMatch) bool { return !slices.Contains(samePlace, m.Photo.Photo.ID) })
		}
	}
	for i, m := range out {
		if out[i].Photo, err = uc.describeOne(ctx, pid, m.Photo.Photo); err != nil {
			return nil, err
		}
		if m.Reason == MatchIdentity || m.Reason == MatchFile {
			if out[i].Unchanged, err = uc.unchanged(ctx, pid, m.Photo.Photo, in); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

// matchShot compares the shooting data. The number given by the camera tells the photos of a burst
// apart; sure is false when one of the names does not have it.
func matchShot(p domain.Photo, src domain.PhotoSource, in PhotoInput, names []string) (same, sure bool) {
	if p.TakenAt == nil || in.TakenAt == nil || in.Technical.Camera == "" || p.Technical.Camera != in.Technical.Camera || !sameSecond(*p.TakenAt, *in.TakenAt) {
		return false, false
	}
	var online, sent []string
	for _, l := range src.Locations {
		online = append(online, domain.ShotNumber(l.Path))
	}
	for _, n := range names {
		sent = append(sent, domain.ShotNumber(n))
	}
	none := func(s string) bool { return s == "" }
	online, sent = slices.DeleteFunc(online, none), slices.DeleteFunc(sent, none)
	if len(online) == 0 || len(sent) == 0 {
		return true, false
	}
	same = slices.ContainsFunc(sent, func(n string) bool { return slices.Contains(online, n) })
	return same, same
}

func sameSecond(a, b time.Time) bool { return a.Truncate(time.Second).Equal(b.Truncate(time.Second)) }

// unchanged: same file, same texts, and every file is still there. A missing one is sent again.
func (uc PublishPhoto) unchanged(ctx context.Context, pid domain.PortfolioID, p domain.Photo, in PhotoInput) (bool, error) {
	if in.SourceDigest == "" || p.SourceDigest != in.SourceDigest || keptIdentity(p.SourceHash, in.SourceHash) != p.SourceHash ||
		(in.Slug != "" && domain.Slugify(in.Slug) != p.Slug) {
		return false, nil
	}
	in, err := uc.keepTexts(ctx, pid, p, in)
	if err != nil {
		return false, err
	}
	products, err := uc.products(ctx, pid, in.Products)
	if err != nil {
		return false, err
	}
	if len(products) > 0 && p.PrintKey == "" {
		return false, nil
	}
	changes, err := uc.fieldChanges(ctx, pid, p, pushFields(in, products), uc.Products)
	if err != nil || len(changes) > 0 {
		return false, err
	}
	for _, w := range p.WebSizes() {
		if ok, err := uc.WebFiles.Exists(ctx, domain.WebKey(p.WebKeyPrefix, w)); err != nil || !ok {
			return false, err
		}
	}
	if p.PrintKey != "" {
		return uc.PrintFiles.Exists(ctx, p.PrintKey)
	}
	return true, nil
}

// find returns the photo that a publication updates: the one designated by PhotoID, otherwise the
// one with the same identity. ErrPhotoNotFound: it creates one.
func (uc PublishPhoto) find(ctx context.Context, pid domain.PortfolioID, in PhotoInput) (domain.Photo, error) {
	same, err := uc.Photos.FindBySourceHash(ctx, pid, strings.TrimSpace(in.SourceHash))
	if in.PhotoID == "" || (err != nil && !errors.Is(err, ErrPhotoNotFound)) {
		return same, err
	}
	if err == nil && same.ID != in.PhotoID {
		return domain.Photo{}, ErrIdentityTaken
	}
	p, err := uc.Photos.FindByID(ctx, pid, in.PhotoID)
	if errors.Is(err, ErrPhotoNotFound) {
		// Never a creation: the photo was deleted since it was recognized.
		return p, ErrTargetNotFound
	}
	return p, err
}

// keptIdentity: a photo takes the identity of its last push, but an identifier chosen by the
// photographer is not lost for the digest of a file.
func keptIdentity(old, pushed string) string {
	if strings.HasPrefix(old, identifierPrefix) && !strings.HasPrefix(pushed, identifierPrefix) {
		return old
	}
	return pushed
}

// keepTexts completes a push without a description file with the texts and the classification
// online; the tags accepted during the push are added.
func (uc PublishPhoto) keepTexts(ctx context.Context, pid domain.PortfolioID, p domain.Photo, in PhotoInput) (PhotoInput, error) {
	if !in.KeepTexts {
		return in, nil
	}
	ap, err := uc.describeOne(ctx, pid, p)
	if err != nil {
		return in, err
	}
	in.Title, in.CaptionMD, in.Featured = p.Title, p.CaptionMD, nil
	in.Series, in.Products = nil, nil
	tags := make([]string, 0, len(ap.Tags)+len(in.Tags))
	for _, t := range ap.Tags {
		tags = append(tags, t.Label)
	}
	in.Tags = append(tags, in.Tags...)
	for _, s := range ap.Series {
		in.Series = append(in.Series, s.Title)
	}
	for _, id := range ap.Products {
		in.Products = append(in.Products, string(id))
	}
	return in, nil
}

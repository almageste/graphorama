package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/almageste/graphorama/internal/domain"
)

// AIImageWidth is the width of the copy sent to the model (S-09).
const AIImageWidth = 1200

// PhotoSpec is the optional description file of a photo (F-20), read next to the export: identity,
// texts, classification and sizes for sale.
type PhotoSpec struct {
	// ID is the identity chosen by the photographer (F-24); empty: hash of the file.
	ID        string
	Slug      string
	Title     string
	CaptionMD string
	Tags      []string
	Series    []string
	Products  []string
	Featured  *bool
	// Hidden publishes the photo hidden (visible only through the API).
	Hidden bool
	// Originals are the paths of the originals (RAW, XMP), relative to the description file.
	Originals []string
}

// OriginalFile is an original to archive (F-25): the CLI opens it when sending it.
type OriginalFile struct {
	Name string
	// Path is where the CLI opens it.
	Path string
	Size int64
	Open func() (io.ReadCloser, error)
	// Place is where the file is on the disks of the photographer (F-87).
	Place domain.SourceLocation
}

// PushSource is an exported file (JPEG or TIFF) and what goes with it.
type PushSource struct {
	Name      string
	Data      []byte
	Spec      PhotoSpec
	Originals []OriginalFile
	// NoSpec: there is no description file; an existing photo keeps its texts (F-88).
	NoSpec bool
	// Target is the photo online to update, when it is known (F-90); nil: it is recognized.
	Target *RemotePhoto
	// Status is the visibility to give; empty: that of Spec.
	Status domain.PhotoStatus
	// SpecDigest is the digest of the description file (F-89); empty without one.
	SpecDigest string
	// PushedAt is the date of the texts of a photo that is put back (F-90): a description file edited
	// since is still a change. Zero: now.
	PushedAt time.Time
	// Place is where the pushed file is (F-87); without a path, nothing is recorded.
	Place domain.SourceLocation
	// Known is the former record of the photo (F-90): it tells where the original is when it is not at hand.
	Known *domain.PhotoSource
	// Original is the file the export comes from, RAW or image; nil: the pushed file itself.
	Original *OriginalFile
}

// PushOptions tunes the push.
type PushOptions struct {
	// WatermarkPNG replaces the text watermark of the portfolio with a logo.
	WatermarkPNG []byte
	// Archive sends the originals to the cold archive (F-25).
	Archive bool
	// NoAI turns tag suggestions off (F-29).
	NoAI bool
	// Review, if given, shows the suggestions before publishing (F-28) and returns the accepted
	// labels; the others are recorded as rejected.
	Review ReviewFunc
	// Replace allows replacing the image of an existing photo (same id) with one that seems to be
	// another photo: other shooting date or other proportions (F-24). It also answers Duplicate, and
	// sends an unchanged photo again.
	Replace bool
	// NewVersion publishes a second photo when the file looks like one already online (F-88);
	// otherwise Duplicate, if given, asks; without it, the push is refused.
	NewVersion bool
	// DryRun stops before anything is asked, sent or recorded: the result tells what would be done.
	DryRun    bool
	Duplicate DuplicateFunc
	// Overwrite replaces, without asking, the values changed in the admin since the last push
	// (F-31). Otherwise ConfirmOverwrite, if given, shows these changes and asks for confirmation;
	// without it, the push is refused.
	Overwrite        bool
	ConfirmOverwrite ConfirmFunc
}

// ConfirmFunc presents the values a push would replace and returns the decision.
type ConfirmFunc func(photo string, changes []FieldChange) (bool, error)

// ErrOverwriteDeclined: the user refused to replace the changes made elsewhere.
var ErrOverwriteDeclined = errors.New("push cancelled: the changes made in the admin are kept")

// ReviewFunc presents the suggestions to the user; current are the tags already planned.
type ReviewFunc func(s Suggestions, current []string) (accepted []string, err error)

// PushResult sums up a push, with the duration of each step (goal: under 30 s).
type PushResult struct {
	Photo   RemotePhoto
	Created bool
	// Replaced: the photo existed and its image changed (new export or --replace).
	Replaced bool
	// Unchanged: the photo was already online as is, nothing was sent.
	Unchanged bool
	// Unrecognized: the server is too old to tell whether the photo is already online.
	Unrecognized bool
	// ExportDigest and OriginalDigest tell the files apart.
	ExportDigest, OriginalDigest string
	// Changes are the values changed in the admin that the push would replace; set by a dry run.
	Changes []FieldChange
	// Match tells how a photo already online was recognized; empty for a new photo.
	Match    MatchReason
	Metadata PhotoMetadata
	Width    int
	Height   int
	Files    int
	Bytes    int
	// Archived lists the keys sent to the archive; AlreadyArchived those already there.
	Archived, AlreadyArchived []string
	// ArchiveErr: archiving failed or no original was found, but the photo is published.
	ArchiveErr error
	// Suggestions of the model (F-27); AIErr: failure, slowness or invalid reply, with no effect on
	// publishing (F-29). Recorded: suggestions recorded as pending or reviewed.
	Suggestions Suggestions
	AIErr       error
	Recorded    int
	// Accepted: tags added on publishing by the review in the terminal (F-28).
	Accepted []string
	// ReviewErr: the review did not complete (no terminal, invalid answers). The suggestions then
	// stay pending, as without --review, and the photo is published.
	ReviewErr error
	// SourceErr: where the photo comes from could not be recorded (F-87), but it is published.
	SourceErr                                    error
	Processing, Suggesting, Uploading, Archiving time.Duration
	Total                                        time.Duration
}

var (
	ErrNoArchive    = errors.New("no archive configured")
	ErrNoOriginals  = errors.New("no original found next to the export")
	ErrInvalidSpec  = errors.New("invalid description file")
	errEmptySource  = errors.New("empty file")
	archiveSanitize = strings.NewReplacer(" ", "-", "(", "", ")", "", "'", "", ",", "",
		"é", "e", "è", "e", "ê", "e", "ë", "e", "à", "a", "â", "a", "ä", "a", "î", "i", "ï", "i", "ô", "o", "ö", "o",
		"ù", "u", "û", "u", "ü", "u", "ç", "c", "É", "E", "È", "E", "Ê", "E", "À", "A", "Â", "A", "Î", "I", "Ô", "O",
		"Ù", "U", "Û", "U", "Ç", "C")
)

// PushPhoto publishes a photo exported from the photographer's computer (F-20 to F-25): EXIF
// reading, watermarked web sizes without metadata, print file if the photo is for sale, direct
// upload to storage, then creation or update through the API.
type PushPhoto struct {
	Client  GalleryClient
	Exif    ExifReader
	Images  ImageProcessor
	Archive ArchiveStore // nil: --archive unavailable
	// Suggester is the vision model (F-27); nil: no suggestions.
	Suggester      TagSuggester
	SuggestTimeout time.Duration
	Clock          Clock
}

func (uc PushPhoto) Execute(ctx context.Context, portfolio RemotePortfolio, src PushSource, opts PushOptions) (PushResult, error) {
	start := uc.Clock.Now()
	var res PushResult
	if len(src.Data) == 0 {
		return res, fmt.Errorf("%s: %w", src.Name, errEmptySource)
	}
	if opts.Archive {
		if uc.Archive == nil {
			return res, ErrNoArchive
		}
	}
	meta, err := uc.Exif.Read(src.Data)
	if err != nil {
		// Unreadable EXIF does not prevent publishing: the photo goes without technical data.
		meta = PhotoMetadata{}
	}
	res.Metadata = meta

	ai := uc.Suggester != nil && !opts.NoAI
	digest := sourceDigest(src.Data)
	identity := SourceHashOf(src.Spec.ID, src.Data)
	originalDigest, originalErr := originalDigestOf(src, digest)
	res.ExportDigest, res.OriginalDigest = digest, originalDigest
	status := domain.PhotoStatus("")
	if src.Spec.Hidden {
		status = domain.PhotoHidden
	}
	if src.Status != "" {
		status = src.Status
	}
	in := PhotoInput{
		SourceHash: identity, SourceDigest: digest, Replace: opts.Replace, Overwrite: opts.Overwrite, Slug: src.Spec.Slug,
		Title: titleOf(src.Spec.Title, src.Name), CaptionMD: src.Spec.CaptionMD,
		TakenAt: meta.TakenAt, Technical: meta.Technical,
		Tags: src.Spec.Tags, Series: src.Spec.Series, Products: src.Spec.Products,
		Featured: src.Spec.Featured, Status: status, KeepTexts: src.NoSpec,
	}
	// Is the photo already online? Asked first: nothing is processed for nothing (F-88).
	names := []string{src.Name}
	if src.Original != nil {
		names = append(names, src.Original.Name)
	}
	target, asked, err := uc.recognize(ctx, RecognizeRequest{Photo: in, OriginalDigest: originalDigest, Names: names, Place: src.Place}, src.Target, opts)
	if errors.Is(err, ErrSourcesUnsupported) {
		res.Unrecognized, err = true, nil
	}
	if err != nil {
		return res, err
	}
	forSale := len(src.Spec.Products) > 0
	if target == nil {
		in.KeepTexts = false
	} else {
		res.Match = target.Reason
		// Asking for something else than the photo itself sends it again.
		if target.Unchanged && !opts.Replace && opts.WatermarkPNG == nil && (!ai || opts.Review == nil) {
			res.Unchanged, res.Photo = true, target.Photo
			if opts.DryRun {
				return res, nil
			}
			res.SourceErr = uc.record(ctx, target.Photo.ID, digest, originalDigest, originalErr, src)
			uc.archiveOriginals(ctx, portfolio, src, opts, &res)
			res.Total = uc.Clock.Now().Sub(start)
			return res, nil
		}
		if target.Reason != MatchIdentity {
			in.PhotoID = domain.PhotoID(target.Photo.ID)
		}
		in.Replace = in.Replace || asked
		if src.Spec.Title == "" {
			in.Title = target.Photo.Title
		}
		if in.KeepTexts {
			forSale = target.Photo.ForSale
		}
	}
	if opts.DryRun {
		if target != nil {
			res.Photo = target.Photo
		}
		res.Created = target == nil
		res.Changes, err = uc.Client.Conflicts(ctx, in)
		return res, err
	}

	widths := portfolio.WebWidths
	if len(widths) == 0 {
		widths = domain.WebWidths
	}
	popts := ProcessOptions{Widths: widths, Orientation: meta.Orientation, Watermark: portfolio.Watermark,
		WatermarkPNG: opts.WatermarkPNG, Print: forSale,
		// The server only knows the text of the watermark: it could not put the logo back (F-93).
		Clean: portfolio.KeepsClean && len(opts.WatermarkPNG) == 0}
	if ai {
		popts.AIWidth = AIImageWidth
	}
	r, err := uc.Images.Process(src.Data, popts)
	if err != nil {
		return res, fmt.Errorf("%s: %w", src.Name, err)
	}
	res.Width, res.Height = r.Width, r.Height
	res.Processing = uc.Clock.Now().Sub(start)

	// Suggestions run while the files are being sent; with --review, they are awaited before
	// publishing. Their failure never blocks publishing (F-29).
	tags := slices.Clone(src.Spec.Tags)
	var suggested chan struct{}
	var aiOut Suggestions
	var aiErr error
	var aiTime time.Duration
	if ai {
		// The context stops if sending fails: the goroutine does not outlive Execute.
		aiCtx, cancel := context.WithCancel(ctx)
		defer cancel()
		suggested = make(chan struct{})
		go func() {
			defer close(suggested)
			aiStart := uc.Clock.Now()
			defer func() { aiTime = uc.Clock.Now().Sub(aiStart) }()
			vocab, err := uc.Client.Vocabulary(aiCtx)
			if err != nil {
				aiErr = fmt.Errorf("%w: vocabulary: %v", ErrSuggesterUnavailable, err)
				return
			}
			aiOut, aiErr = SuggestTags{Suggester: uc.Suggester, Timeout: uc.SuggestTimeout}.Execute(aiCtx,
				SuggestRequest{Image: r.AICopy, Vocabulary: vocab, FocalMM: meta.Technical.FocalMM, TakenAt: meta.TakenAt, Locale: portfolio.Locale}, tags)
		}()
	}
	// waitAI waits for the suggestions to finish and copies them into the result.
	waitAI := func() {
		if suggested != nil {
			<-suggested
			res.Suggestions, res.AIErr, res.Suggesting = aiOut, aiErr, aiTime
		}
	}
	var decided map[string]domain.SuggestionStatus
	if ai && opts.Review != nil {
		waitAI()
		if res.AIErr == nil && len(res.Suggestions.Tags) > 0 {
			accepted, err := opts.Review(res.Suggestions, tags)
			if err != nil {
				// F-29: the review never blocks publishing. Nothing is reviewed: the suggestions
				// stay pending, as without --review.
				res.ReviewErr = err
			} else {
				decided = map[string]domain.SuggestionStatus{}
				for _, t := range res.Suggestions.Tags {
					decided[t.Label] = domain.SuggestionRejected
				}
				for _, a := range accepted {
					if _, ok := decided[a]; ok {
						decided[a] = domain.SuggestionAccepted
					}
					if !slices.ContainsFunc(tags, func(t string) bool { return domain.Slugify(t) == domain.Slugify(a) }) {
						tags = append(tags, a)
						res.Accepted = append(res.Accepted, a)
					}
				}
			}
		}
	}

	upStart := uc.Clock.Now()
	// The identity of the image is checked before sending: an id reused for another photo is
	// refused without sending anything (F-24).
	in.Width, in.Height, in.Tags = r.Width, r.Height, tags
	// What was changed in the admin since the last push is only replaced after confirmation, before
	// sending any file (F-31).
	if !in.Overwrite {
		changes, err := uc.Client.Conflicts(ctx, in)
		if err != nil {
			return res, fmt.Errorf("check before sending: %w", err)
		}
		if len(changes) > 0 {
			if opts.ConfirmOverwrite == nil {
				return res, &OverwriteError{Photo: in.Title, Changes: changes}
			}
			ok, err := opts.ConfirmOverwrite(in.Title, changes)
			if err != nil {
				return res, err
			}
			if !ok {
				return res, ErrOverwriteDeclined
			}
			in.Overwrite = true
		}
	}
	plan, err := uc.Client.Presign(ctx, UploadRequest{Widths: widths, Print: forSale, Clean: popts.Clean, Replace: in.Replace,
		Image: &ImageIdentity{SourceHash: identity, Digest: digest, TakenAt: meta.TakenAt, Width: r.Width, Height: r.Height}})
	if err != nil {
		return res, fmt.Errorf("preparing the upload: %w", err)
	}
	type job struct {
		to   SignedUpload
		body []byte
	}
	var jobs []job
	for _, w := range widths {
		to, ok := plan.Web[w]
		if !ok || r.Web[w] == nil {
			return res, fmt.Errorf("width %d missing from the upload plan: %w", w, ErrInvalidUpload)
		}
		jobs = append(jobs, job{to, r.Web[w]})
	}
	if forSale {
		if plan.Print == nil {
			return res, fmt.Errorf("no URL for the print file: %w", ErrInvalidUpload)
		}
		jobs = append(jobs, job{*plan.Print, r.Print})
	}
	if popts.Clean {
		if plan.Clean == nil {
			return res, fmt.Errorf("no URL for the copy without a watermark: %w", ErrInvalidUpload)
		}
		jobs = append(jobs, job{*plan.Clean, r.Clean})
	}
	// The files are sent in parallel: sending is limited by the network, not by the processor.
	errs := make([]error, len(jobs))
	var wg sync.WaitGroup
	for i, j := range jobs {
		res.Files++
		res.Bytes += len(j.body)
		wg.Go(func() { errs[i] = uc.Client.Upload(ctx, j.to, j.body) })
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return res, fmt.Errorf("sending the files: %w", err)
	}

	in.WebKeyPrefix, in.PrintKey, in.CleanKey = plan.WebKeyPrefix, plan.PrintKey, plan.CleanKey
	res.Photo, res.Created, err = uc.Client.Publish(ctx, in)
	if err != nil {
		return res, fmt.Errorf("publication: %w", err)
	}
	res.Replaced = res.Photo.ImageReplaced
	res.Uploading = uc.Clock.Now().Sub(upStart)
	res.SourceErr = uc.record(ctx, res.Photo.ID, digest, originalDigest, originalErr, src)

	if ai {
		waitAI()
		if res.AIErr == nil && len(res.Suggestions.Tags) > 0 {
			// Without --review, the suggestions stay pending until a human reviews them (F-28).
			res.Recorded, err = uc.Client.RecordSuggestions(ctx, res.Photo.ID, res.Suggestions, decided)
			if err != nil {
				res.AIErr = fmt.Errorf("recording the suggestions: %w", err)
			}
		}
	}

	uc.archiveOriginals(ctx, portfolio, src, opts, &res)
	res.Total = uc.Clock.Now().Sub(start)
	return res, nil
}

// originalDigestOf is the digest of the original, that of the export without another file.
func originalDigestOf(src PushSource, export string) (string, error) {
	if src.Original == nil {
		return export, nil
	}
	sum, err := fileSHA256(*src.Original)
	if err != nil {
		return "", fmt.Errorf("original %s: %w", src.Original.Name, err)
	}
	return "sha256:" + sum, nil
}

// archiveOriginals runs --archive; its failure does not undo the publication (F-25).
func (uc PushPhoto) archiveOriginals(ctx context.Context, portfolio RemotePortfolio, src PushSource, opts PushOptions, res *PushResult) {
	switch {
	case opts.Archive && len(src.Originals) == 0:
		// An export without a RAW file (scan, phone photo) is published anyway.
		res.ArchiveErr = ErrNoOriginals
	case opts.Archive:
		start := uc.Clock.Now()
		res.ArchiveErr = uc.archive(ctx, portfolio.Slug, res.Metadata.TakenAt, src.Originals, res)
		res.Archiving = uc.Clock.Now().Sub(start)
	}
}

// record notes where the export and its original are (F-87), if the place is known.
func (uc PushPhoto) record(ctx context.Context, photo, digest, originalDigest string, originalErr error, src PushSource) error {
	if src.Place.Path == "" || originalErr != nil {
		return originalErr
	}
	s := domain.PhotoSource{ExportDigest: digest, OriginalDigest: originalDigest, SpecDigest: src.SpecDigest, PushedAt: src.PushedAt}
	export, original := src.Place, src.Place
	if src.Original != nil {
		original = src.Original.Place
	}
	export.Kind, original.Kind = domain.SourceExport, domain.SourceOriginal
	s.Locations = []domain.SourceLocation{export, original}
	if src.Known != nil {
		s = s.After(*src.Known)
	}
	return uc.Client.RecordSource(ctx, photo, s)
}

// archive sends the originals missing from the archive or changed since. A file already archived
// with the same SHA-256 hash is not sent again: running --archive again costs nothing, and an
// edited XMP, even of the same size, is archived again.
func (uc PushPhoto) archive(ctx context.Context, portfolio string, takenAt *time.Time, files []OriginalFile, res *PushResult) error {
	for _, f := range files {
		key := ArchiveKey(portfolio, takenAt, f.Name)
		sum, err := fileSHA256(f)
		if err != nil {
			return fmt.Errorf("archive %s: %w", f.Name, err)
		}
		have, found, err := uc.Archive.Stat(ctx, key)
		if err != nil {
			return fmt.Errorf("archive %s: %w", key, err)
		}
		if found && have.Size == f.Size && have.SHA256 == sum {
			res.AlreadyArchived = append(res.AlreadyArchived, key)
			continue
		}
		body, err := f.Open()
		if err != nil {
			return fmt.Errorf("archive %s: %w", f.Name, err)
		}
		err = uc.Archive.Put(ctx, key, body, f.Size, sum)
		body.Close()
		if err != nil {
			return fmt.Errorf("archive %s: %w", key, err)
		}
		res.Archived = append(res.Archived, key)
	}
	return nil
}

// fileSHA256 computes the hash of an original by streaming it.
func fileSHA256(f OriginalFile) (string, error) {
	r, err := f.Open()
	if err != nil {
		return "", err
	}
	defer r.Close()
	h := sha256.New()
	if _, err := io.Copy(h, r); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// ArchiveKey files an original by portfolio and shooting month: “alex/2026/10/P1010234.RW2”, or
// “alex/undated/…” without EXIF.
func ArchiveKey(portfolio string, takenAt *time.Time, name string) string {
	dir := "undated"
	if takenAt != nil {
		dir = takenAt.Format("2006/01")
	}
	name = archiveSanitize.Replace(path.Base(strings.ReplaceAll(name, "\\", "/")))
	var b strings.Builder
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteRune('_')
		}
	}
	return portfolio + "/" + dir + "/" + strings.TrimLeft(b.String(), ".")
}

// identifierPrefix marks an identity chosen in the description file.
const identifierPrefix = "id:"

// SourceHashOf gives the identity of a photo (F-24): the identifier of the description file if
// there is one (it survives a new export), otherwise the SHA-256 hash of the file.
func SourceHashOf(id string, data []byte) string {
	if id = strings.TrimSpace(id); id != "" {
		return identifierPrefix + id
	}
	return sourceDigest(data)
}

// DigestOf is the SHA-256 hash of a file, in the form “sha256:…”.
func DigestOf(r io.Reader) (string, error) {
	h := sha256.New()
	if _, err := io.Copy(h, r); err != nil {
		return "", err
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil)), nil
}

// sourceDigest is the SHA-256 hash of a source file, in the form “sha256:…”.
func sourceDigest(data []byte) string {
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// titleOf: without a title, the file name without its extension (“autumn_lake.jpg” → “autumn
// lake”).
func titleOf(title, name string) string {
	if t := strings.TrimSpace(title); t != "" {
		return t
	}
	base := path.Base(strings.ReplaceAll(name, "\\", "/"))
	base = strings.TrimSuffix(base, path.Ext(base))
	return strings.TrimSpace(strings.NewReplacer("_", " ", "-", " ").Replace(base))
}

package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/almageste/graphorama/internal/domain"
)

// MaxSuggestedTags: a model proposes 3 to 10 tags (F-27); extra ones are ignored.
const MaxSuggestedTags = 10

// DefaultSuggestTimeout bounds the wait for the model: publishing must stay under 30 s.
const DefaultSuggestTimeout = 20 * time.Second

// SuggestTags queries the vision model from the CLI and cleans its reply (F-27, F-29).
type SuggestTags struct {
	Suggester TagSuggester
	Timeout   time.Duration
}

// Execute returns clean suggestions: valid labels without duplicates, attached to the vocabulary
// when they appear in it, without the tags already on the photo. An error is always
// ErrSuggesterUnavailable or ErrInvalidSuggestions: the caller publishes anyway.
func (uc SuggestTags) Execute(ctx context.Context, req SuggestRequest, current []string) (Suggestions, error) {
	timeout := uc.Timeout
	if timeout <= 0 {
		timeout = DefaultSuggestTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	raw, err := uc.Suggester.Suggest(ctx, req)
	switch {
	case err == nil:
	case errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded):
		return Suggestions{}, fmt.Errorf("%w: no reply in %s", ErrSuggesterUnavailable, timeout)
	case errors.Is(err, ErrInvalidSuggestions), errors.Is(err, ErrSuggesterUnavailable):
		return Suggestions{}, err
	default:
		return Suggestions{}, fmt.Errorf("%w: %v", ErrSuggesterUnavailable, err)
	}
	return NormalizeSuggestions(raw, req.Vocabulary, current)
}

// NormalizeSuggestions applies the rules of F-27 to a model's reply. Two labels are identical when
// their slugs are (“Forêt” and “foret”).
func NormalizeSuggestions(raw Suggestions, vocabulary, current []string) (Suggestions, error) {
	vocab := map[string]string{}
	for _, v := range vocabulary {
		vocab[domain.Slugify(v)] = v
	}
	skip := map[string]bool{}
	for _, c := range current {
		skip[domain.Slugify(c)] = true
	}
	// The model's reply is displayed in the terminal (--review): no control character gets through,
	// neither an escape sequence nor a direction override.
	out := Suggestions{Provider: domain.StripControls(raw.Provider), Model: domain.StripControls(raw.Model),
		Title: clip(domain.StripControls(raw.Title), 120), Alt: clip(domain.StripControls(raw.Alt), 300)}
	seen := map[string]int{}
	for _, t := range raw.Tags {
		label := strings.Join(strings.Fields(t.Label), " ")
		slug := domain.Slugify(label)
		if label == "" || len([]rune(label)) > domain.MaxTagLabel || !domain.IsValidSlug(slug) || skip[slug] ||
			domain.CheckText(label, false) != nil ||
			t.Confidence != t.Confidence || t.Confidence < 0 || t.Confidence > 1 {
			continue
		}
		existing, isExisting := vocab[slug]
		if isExisting {
			label = existing
		}
		if i, dup := seen[slug]; dup {
			out.Tags[i].Confidence = max(out.Tags[i].Confidence, t.Confidence)
			continue
		}
		seen[slug] = len(out.Tags)
		out.Tags = append(out.Tags, SuggestedTag{Label: label, Confidence: t.Confidence, Existing: isExisting})
	}
	if len(out.Tags) == 0 && len(raw.Tags) > 0 && !allSkipped(raw.Tags, skip) {
		return Suggestions{}, fmt.Errorf("%w: no usable tag", ErrInvalidSuggestions)
	}
	slices.SortStableFunc(out.Tags, func(a, b SuggestedTag) int { return cmp.Compare(b.Confidence, a.Confidence) })
	if len(out.Tags) > MaxSuggestedTags {
		out.Tags = out.Tags[:MaxSuggestedTags]
	}
	return out, nil
}

func allSkipped(tags []SuggestedTag, skip map[string]bool) bool {
	for _, t := range tags {
		if !skip[domain.Slugify(t.Label)] {
			return false
		}
	}
	return true
}

func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// ---- Server side ----

// SuggestionInput is a suggestion sent by the CLI.
type SuggestionInput struct {
	Label      string
	Confidence float64
	// Empty status: pending. Accepted or Rejected after a review in the terminal (F-28).
	Status domain.SuggestionStatus
}

// RecordSuggestions records the suggestions of a photo (POST /api/photos/:id/suggestions). They
// never touch the published tags: only a human review publishes them.
type RecordSuggestions struct {
	Gallery
	Suggestions TagSuggestionRepository
	IDs         IDGenerator
	Clock       Clock
}

func (uc RecordSuggestions) Execute(ctx context.Context, pid domain.PortfolioID, photo domain.PhotoID, provider, model string, in []SuggestionInput) ([]domain.TagSuggestion, error) {
	if len(in) > 50 {
		return nil, fmt.Errorf("%d suggestions (at most 50): %w", len(in), domain.ErrInvalidSuggestion)
	}
	p, err := uc.Photos.FindByID(ctx, pid, photo)
	if err != nil {
		return nil, err
	}
	vocab, err := uc.Tags.List(ctx, pid)
	if err != nil {
		return nil, err
	}
	bySlug := map[string]domain.Tag{}
	for _, t := range vocab {
		bySlug[t.Slug] = t
	}
	onPhoto, err := uc.Photos.TagsOf(ctx, pid, []domain.PhotoID{p.ID})
	if err != nil {
		return nil, err
	}
	has := map[domain.TagID]bool{}
	for _, t := range onPhoto[p.ID] {
		has[t.ID] = true
	}
	// F-37: two labels with the same slug (“nuit”, “Nuit”) are the same suggestion; a suggestion
	// already reviewed for the photo is no longer offered.
	previous, err := uc.Suggestions.ListByPhoto(ctx, pid, p.ID)
	if err != nil {
		return nil, err
	}
	known := map[string]domain.TagSuggestion{}
	for _, s := range previous {
		known[domain.Slugify(s.Label)] = s
	}
	now := uc.Clock.Now()
	var out []domain.TagSuggestion
	seen := map[string]bool{}
	for _, s := range in {
		sug, err := domain.NewTagSuggestion(domain.TagSuggestion{
			ID: domain.TagSuggestionID(uc.IDs.NewID()), PortfolioID: pid, PhotoID: p.ID, Label: s.Label,
			Confidence: s.Confidence, Provider: provider, Model: model, Status: s.Status, CreatedAt: now,
		})
		if err != nil {
			return nil, err
		}
		slug := domain.Slugify(sug.Label)
		if t, ok := bySlug[slug]; ok {
			// The label of the vocabulary prevails: “foret” becomes “Forêt”.
			sug.Label, sug.ExistingTagID = t.Label, t.ID
			if has[t.ID] && sug.Status == domain.SuggestionPending {
				continue // already on the photo: nothing to review
			}
		}
		if seen[slug] {
			continue
		}
		seen[slug] = true
		if prev, ok := known[slug]; ok {
			if prev.Status != domain.SuggestionPending {
				continue
			}
			sug.Label = prev.Label // same database row: update
		}
		if sug.Status != domain.SuggestionPending {
			sug.DecidedAt = &now
		}
		out = append(out, sug)
	}
	if len(out) == 0 {
		return nil, nil
	}
	return uc.Suggestions.Record(ctx, pid, out)
}

// ListSuggestions returns the suggestions of a photo (GET /api/photos/:id/suggestions).
type ListSuggestions struct {
	Suggestions TagSuggestionRepository
}

func (uc ListSuggestions) Execute(ctx context.Context, pid domain.PortfolioID, photo domain.PhotoID) ([]domain.TagSuggestion, error) {
	return uc.Suggestions.ListByPhoto(ctx, pid, photo)
}

// SuggestOnline runs the suggestions again on photos already online (graphorama suggest, F-29). The
// CLI no longer has the source: it sends the 1,200 px web size, watermarked. The watermark, though
// discreet, can sometimes produce an unrelated tag; the human review remains.
type SuggestOnline struct {
	Client    GalleryClient
	Suggester TagSuggester
	Timeout   time.Duration
}

// OnlineResult is the result for one photo.
type OnlineResult struct {
	Photo       RemotePhoto
	Suggestions Suggestions
	Recorded    int
	Err         error
}

func (uc SuggestOnline) Execute(ctx context.Context, photos []RemotePhoto, each func(OnlineResult)) error {
	portfolio, err := uc.Client.Portfolio(ctx)
	if err != nil {
		return err
	}
	vocab, err := uc.Client.Vocabulary(ctx)
	if err != nil {
		return err
	}
	for _, p := range photos {
		if err := ctx.Err(); err != nil {
			return err
		}
		r := OnlineResult{Photo: p}
		img, err := uc.Client.FetchImage(ctx, p.ImageURL)
		if err == nil {
			r.Suggestions, err = SuggestTags{Suggester: uc.Suggester, Timeout: uc.Timeout}.Execute(ctx,
				SuggestRequest{Image: img, Vocabulary: vocab, Locale: portfolio.Locale}, p.Tags)
		}
		if err == nil && len(r.Suggestions.Tags) > 0 {
			r.Recorded, err = uc.Client.RecordSuggestions(ctx, p.ID, r.Suggestions, nil)
		}
		r.Err = err
		each(r)
	}
	return nil
}

// SuggestForPhoto asks the model for the tags of a photo uploaded from the admin (F-27, F-39). The
// server processes no image: the browser sends the reduced copy, held to the same rules as a web
// file (S-09). The suggestions stay pending until a human reviews them (F-28).
type SuggestForPhoto struct {
	Suggest SuggestTags
	Record  RecordSuggestions
}

// Execute returns the number of suggestions to review. The photo is already online: an error, of the
// model or of the caller, changes nothing about it (F-29).
func (uc SuggestForPhoto) Execute(ctx context.Context, p domain.Portfolio, id domain.PhotoID, image []byte) (int, error) {
	photo, err := uc.Record.Photos.FindByID(ctx, p.ID, id)
	if err != nil {
		return 0, err
	}
	if err := photo.CheckWebFile(AIImageWidth, image); err != nil {
		return 0, err
	}
	vocab, err := uc.Record.Tags.List(ctx, p.ID)
	if err != nil {
		return 0, err
	}
	labels := make([]string, 0, len(vocab))
	for _, t := range vocab {
		labels = append(labels, t.Label)
	}
	onPhoto, err := uc.Record.Photos.TagsOf(ctx, p.ID, []domain.PhotoID{id})
	if err != nil {
		return 0, err
	}
	var current []string
	for _, t := range onPhoto[id] {
		current = append(current, t.Label)
	}
	found, err := uc.Suggest.Execute(ctx, SuggestRequest{Image: image, Vocabulary: labels,
		FocalMM: photo.Technical.FocalMM, TakenAt: photo.TakenAt, Locale: p.Settings.Locale}, current)
	if err != nil || len(found.Tags) == 0 {
		return 0, err
	}
	in := make([]SuggestionInput, 0, len(found.Tags))
	for _, t := range found.Tags {
		in = append(in, SuggestionInput{Label: t.Label, Confidence: t.Confidence})
	}
	saved, err := uc.Record.Execute(ctx, p.ID, id, found.Provider, found.Model, in)
	return len(saved), err
}

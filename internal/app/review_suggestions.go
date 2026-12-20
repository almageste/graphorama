package app

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/almageste/graphorama/internal/domain"
)

// Review queue of the tags suggested by the AI (F-36, F-37). Only a human decision puts a suggested
// tag on a photo: as long as it is pending, a suggestion appears nowhere on the public site.

// PhotoSuggestions groups the pending suggestions of a photo, next to its tags.
type PhotoSuggestions struct {
	Photo   domain.Photo
	Tags    []domain.Tag
	Pending []domain.TagSuggestion
}

// ReviewSuggestions groups the use cases of the review queue.
type ReviewSuggestions struct {
	Gallery
	Suggestions TagSuggestionRepository
	IDs         IDGenerator
	Clock       Clock
}

// Queue returns the photos that have pending suggestions, most recent first.
func (uc ReviewSuggestions) Queue(ctx context.Context, pid domain.PortfolioID) ([]PhotoSuggestions, error) {
	pending, err := uc.Suggestions.ListPending(ctx, pid)
	if err != nil {
		return nil, err
	}
	byPhoto := map[domain.PhotoID][]domain.TagSuggestion{}
	var ids []domain.PhotoID
	for _, s := range pending {
		if _, ok := byPhoto[s.PhotoID]; !ok {
			ids = append(ids, s.PhotoID)
		}
		byPhoto[s.PhotoID] = append(byPhoto[s.PhotoID], s)
	}
	if len(ids) == 0 {
		return nil, nil
	}
	tags, err := uc.Photos.TagsOf(ctx, pid, ids)
	if err != nil {
		return nil, err
	}
	out := make([]PhotoSuggestions, 0, len(ids))
	for _, id := range ids {
		p, err := uc.Photos.FindByID(ctx, pid, id)
		if err != nil {
			continue // deleted in the meantime
		}
		out = append(out, PhotoSuggestions{Photo: p, Tags: tags[id], Pending: byPhoto[id]})
	}
	slices.SortStableFunc(out, func(a, b PhotoSuggestions) int {
		return cmp.Or(b.Photo.CreatedAt.Compare(a.Photo.CreatedAt), cmp.Compare(a.Photo.Title, b.Photo.Title))
	})
	return out, nil
}

// ForPhoto returns the pending suggestions of a photo (edit page).
func (uc ReviewSuggestions) ForPhoto(ctx context.Context, pid domain.PortfolioID, photo domain.PhotoID) ([]domain.TagSuggestion, error) {
	all, err := uc.Suggestions.ListByPhoto(ctx, pid, photo)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(all, func(s domain.TagSuggestion) bool { return s.Status != domain.SuggestionPending }), nil
}

// PendingCount counts the pending suggestions (menu badge).
func (uc ReviewSuggestions) PendingCount(ctx context.Context, pid domain.PortfolioID) (int, error) {
	pending, err := uc.Suggestions.ListPending(ctx, pid)
	return len(pending), err
}

// Stats returns the figures by provider and model (F-37).
func (uc ReviewSuggestions) Stats(ctx context.Context, pid domain.PortfolioID) ([]SuggestionStats, error) {
	return uc.Suggestions.Stats(ctx, pid)
}

// pending returns a suggestion that is still pending.
func (uc ReviewSuggestions) pending(ctx context.Context, pid domain.PortfolioID, id domain.TagSuggestionID) (domain.TagSuggestion, error) {
	s, err := uc.Suggestions.FindByID(ctx, pid, id)
	if err != nil {
		return s, err
	}
	if s.Status != domain.SuggestionPending {
		return s, ErrSuggestionNotFound
	}
	return s, nil
}

// Accept puts the suggested tag on the photo. label, if not empty, replaces the proposed label: if
// it designates an existing tag (same slug), the suggestion is merged into it, otherwise a new tag
// is created under that name (F-36). Returns the tag put on the photo.
func (uc ReviewSuggestions) Accept(ctx context.Context, pid domain.PortfolioID, id domain.TagSuggestionID, label string) (domain.Tag, error) {
	s, err := uc.pending(ctx, pid, id)
	if err != nil {
		return domain.Tag{}, err
	}
	vocab, err := uc.Tags.List(ctx, pid)
	if err != nil {
		return domain.Tag{}, err
	}
	tag, err := uc.resolveTag(ctx, pid, s, vocab, label)
	if err != nil {
		return domain.Tag{}, err
	}
	current, err := uc.Photos.TagsOf(ctx, pid, []domain.PhotoID{s.PhotoID})
	if err != nil {
		return domain.Tag{}, err
	}
	ids := make([]domain.TagID, 0, len(current[s.PhotoID])+1)
	has := false
	for _, t := range current[s.PhotoID] {
		ids = append(ids, t.ID)
		has = has || t.ID == tag.ID
	}
	if !has {
		if err := uc.Photos.SetTags(ctx, pid, s.PhotoID, append(ids, tag.ID)); err != nil {
			return domain.Tag{}, err
		}
		// A tag added from the admin is a change: a CLI push that would remove it will ask for
		// confirmation (F-31).
		if err := uc.touchPhoto(ctx, pid, s.PhotoID); err != nil {
			return domain.Tag{}, err
		}
	}
	if err := uc.Suggestions.Decide(ctx, pid, id, domain.SuggestionAccepted, tag.ID, uc.Clock.Now()); err != nil {
		return domain.Tag{}, err
	}
	return tag, nil
}

// resolveTag finds or creates the tag to put on the photo.
func (uc ReviewSuggestions) resolveTag(ctx context.Context, pid domain.PortfolioID, s domain.TagSuggestion, vocab []domain.Tag, label string) (domain.Tag, error) {
	label = strings.Join(strings.Fields(label), " ")
	if label == "" {
		// Tag designated by the suggestion (followed through merges), otherwise same slug.
		if i := slices.IndexFunc(vocab, func(t domain.Tag) bool { return t.ID == s.ExistingTagID }); s.ExistingTagID != "" && i >= 0 {
			return vocab[i], nil
		}
		label = s.Label
	}
	if len([]rune(label)) > domain.MaxTagLabel {
		return domain.Tag{}, fmt.Errorf("“%s”: %w", label, ErrTagTooLong)
	}
	if err := domain.CheckText(label, false); err != nil {
		return domain.Tag{}, err
	}
	slug := domain.Slugify(label)
	if i := slices.IndexFunc(vocab, func(t domain.Tag) bool { return t.Slug == slug }); i >= 0 {
		return vocab[i], nil
	}
	t, err := domain.NewTag(domain.TagID(uc.IDs.NewID()), pid, label)
	if err != nil {
		return domain.Tag{}, err
	}
	if err := uc.Tags.Save(ctx, t); err != nil {
		return domain.Tag{}, err
	}
	return t, nil
}

// Reject dismisses a suggestion: it will no longer be offered for this photo (F-37).
func (uc ReviewSuggestions) Reject(ctx context.Context, pid domain.PortfolioID, id domain.TagSuggestionID) error {
	if _, err := uc.pending(ctx, pid, id); err != nil {
		return err
	}
	return uc.Suggestions.Decide(ctx, pid, id, domain.SuggestionRejected, "", uc.Clock.Now())
}

// AcceptAbove accepts every pending suggestion whose confidence reaches the threshold (between 0
// and 1), for a photo or, if photo is empty, for the whole portfolio. Returns the number of tags
// added.
func (uc ReviewSuggestions) AcceptAbove(ctx context.Context, pid domain.PortfolioID, photo domain.PhotoID, threshold float64) (int, error) {
	if threshold < 0 || threshold > 1 || threshold != threshold {
		return 0, fmt.Errorf("threshold %v: %w", threshold, domain.ErrInvalidSuggestion)
	}
	pending, err := uc.Suggestions.ListPending(ctx, pid)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, s := range pending {
		if (photo != "" && s.PhotoID != photo) || s.Confidence < threshold {
			continue
		}
		if _, err := uc.Accept(ctx, pid, s.ID, ""); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// RejectRest rejects the suggestions of a photo that are still pending.
func (uc ReviewSuggestions) RejectRest(ctx context.Context, pid domain.PortfolioID, photo domain.PhotoID) (int, error) {
	rest, err := uc.ForPhoto(ctx, pid, photo)
	if err != nil {
		return 0, err
	}
	for _, s := range rest {
		if err := uc.Suggestions.Decide(ctx, pid, s.ID, domain.SuggestionRejected, "", uc.Clock.Now()); err != nil {
			return 0, err
		}
	}
	return len(rest), nil
}

// Vocabulary returns the labels of the vocabulary, to offer a merge when accepting.
func (uc ReviewSuggestions) Vocabulary(ctx context.Context, pid domain.PortfolioID) ([]domain.Tag, error) {
	return uc.Tags.List(ctx, pid)
}

// touchPhoto moves the revision of a photo changed outside UpdatePhoto forward (F-31).
func (g Gallery) touchPhoto(ctx context.Context, pid domain.PortfolioID, id domain.PhotoID) error {
	p, err := g.Photos.FindByID(ctx, pid, id)
	if err != nil {
		return err
	}
	p.Revision++
	return g.Photos.Save(ctx, p)
}

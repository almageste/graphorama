package domain

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// TagSuggestionID identifies a tag suggestion.
type TagSuggestionID string

// SuggestionStatus: a suggestion is pending until a human has reviewed it.
type SuggestionStatus string

const (
	SuggestionPending  SuggestionStatus = "pending"
	SuggestionAccepted SuggestionStatus = "accepted"
	SuggestionRejected SuggestionStatus = "rejected"
)

// TagSuggestion is a tag an AI model proposes for a photo (F-27). It is never published: only a tag
// accepted by a human joins the photo.
type TagSuggestion struct {
	ID          TagSuggestionID
	PortfolioID PortfolioID
	PhotoID     PhotoID
	Label       string
	// ExistingTagID is the tag of the vocabulary that carries this label, if there is one.
	ExistingTagID TagID
	Confidence    float64
	Provider      string
	Model         string
	Status        SuggestionStatus
	CreatedAt     time.Time
	DecidedAt     *time.Time
}

// MaxTagLabel bounds the length of a tag label.
const MaxTagLabel = 60

var ErrInvalidSuggestion = errors.New("invalid tag suggestion")

// NewTagSuggestion checks a suggestion: a short label that gives a valid slug, a confidence between
// 0 and 1, a provider and a model.
func NewTagSuggestion(s TagSuggestion) (TagSuggestion, error) {
	s.Label = strings.Join(strings.Fields(s.Label), " ")
	s.Provider, s.Model = strings.TrimSpace(s.Provider), strings.TrimSpace(s.Model)
	switch {
	case s.Label == "" || utf8.RuneCountInString(s.Label) > MaxTagLabel || !IsValidSlug(Slugify(s.Label)) ||
		CheckText(s.Label, false) != nil:
		return s, fmt.Errorf("label %q: %w", s.Label, ErrInvalidSuggestion)
	case s.Confidence < 0 || s.Confidence > 1 || s.Confidence != s.Confidence:
		return s, fmt.Errorf("confidence %v: %w", s.Confidence, ErrInvalidSuggestion)
	case s.Provider == "" || s.Model == "" || CheckText(s.Provider, false) != nil || CheckText(s.Model, false) != nil:
		return s, fmt.Errorf("missing or invalid provider or model: %w", ErrInvalidSuggestion)
	}
	switch s.Status {
	case "":
		s.Status = SuggestionPending
	case SuggestionPending, SuggestionAccepted, SuggestionRejected:
	default:
		return s, fmt.Errorf("status %q: %w", s.Status, ErrInvalidSuggestion)
	}
	return s, nil
}

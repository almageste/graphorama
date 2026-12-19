package domain

import (
	"errors"
	"math"
	"strings"
	"testing"
)

func TestNewTagSuggestion(t *testing.T) {
	ok := TagSuggestion{Label: "  Lac   de montagne ", Confidence: 0.8, Provider: "scaleway", Model: "m"}
	s, err := NewTagSuggestion(ok)
	if err != nil || s.Label != "Lac de montagne" || s.Status != SuggestionPending {
		t.Errorf("%+v, %v", s, err)
	}
	for name, mut := range map[string]func(*TagSuggestion){
		"empty":           func(s *TagSuggestion) { s.Label = " " },
		"trop long":       func(s *TagSuggestion) { s.Label = strings.Repeat("a", MaxTagLabel+1) },
		"punctuation":     func(s *TagSuggestion) { s.Label = "!!!" },
		"confidence > 1":  func(s *TagSuggestion) { s.Confidence = 1.2 },
		"confidence NaN":  func(s *TagSuggestion) { s.Confidence = math.NaN() },
		"without a model": func(s *TagSuggestion) { s.Model = "" },
		"unknown status":  func(s *TagSuggestion) { s.Status = "published" },
	} {
		bad := ok
		mut(&bad)
		if _, err := NewTagSuggestion(bad); !errors.Is(err, ErrInvalidSuggestion) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

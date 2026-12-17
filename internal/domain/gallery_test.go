package domain

import (
	"errors"
	"slices"
	"testing"
	"time"
)

func validPhoto() Photo {
	return Photo{ID: "p1", PortfolioID: "pf", Slug: "lac", Title: " Lac ", Width: 3000, Height: 2000, WebKeyPrefix: "pf/p1"}
}

func TestNewPhoto(t *testing.T) {
	p, err := NewPhoto(validPhoto())
	if err != nil || p.Title != "Lac" || p.Status != PhotoDraft {
		t.Fatalf("%+v, %v", p, err)
	}
	cases := map[string]func(*Photo){
		"slug":       func(p *Photo) { p.Slug = "Not Good" },
		"title":      func(p *Photo) { p.Title = "  " },
		"dimensions": func(p *Photo) { p.Height = 0 },
		"prefix":     func(p *Photo) { p.WebKeyPrefix = "" },
	}
	for name, mutate := range cases {
		p := validPhoto()
		mutate(&p)
		if _, err := NewPhoto(p); err == nil {
			t.Errorf("invalid %s accepted", name)
		}
	}
}

func TestPhotoSizes(t *testing.T) {
	p := validPhoto()
	if got := p.HeightFor(1200); got != 800 {
		t.Errorf("HeightFor(1200) = %d", got)
	}
	if got := p.DisplayWidth(5000); got != p.Width {
		t.Errorf("DisplayWidth(5000) = %d, want %d", got, p.Width)
	}
	if got := p.DisplayWidth(480); got != 480 {
		t.Errorf("DisplayWidth(480) = %d", got)
	}
	if got := p.HeightFor(5000); got != 2000 {
		t.Errorf("no enlargement: %d", got)
	}
	if got := p.WebSizes(); !slices.Equal(got, []int{480, 1200, 2000}) {
		t.Errorf("WebSizes = %v", got)
	}
	p.Width, p.Height = 1000, 1000
	if got := p.WebSizes(); !slices.Equal(got, []int{480}) {
		t.Errorf("WebSizes petite image = %v", got)
	}
	if WebKey("pf/p1/", 480) != "pf/p1/480.jpg" {
		t.Error("WebKey")
	}
	if p.AltText() != p.Title {
		t.Error("the title is used as alternative text")
	}
}

func TestParseTagFilter(t *testing.T) {
	got, err := ParseTagFilter([]string{"ville", " Montagne", "", "ville"})
	if err != nil || !slices.Equal(got, []string{"montagne", "ville"}) {
		t.Fatalf("%v, %v", got, err)
	}
	if _, err := ParseTagFilter([]string{"a b"}); !errors.Is(err, ErrInvalidSlug) {
		t.Errorf("invalid slug: %v", err)
	}
	if _, err := ParseTagFilter([]string{"a", "b", "c", "d", "e", "f"}); !errors.Is(err, ErrTooManyFilters) {
		t.Errorf("too many tags: %v", err)
	}
}

func TestNeighbors(t *testing.T) {
	photos := []Photo{{ID: "a"}, {ID: "b"}, {ID: "c"}}
	prev, next := Neighbors(photos, "b")
	if prev.ID != "a" || next.ID != "c" {
		t.Fatal("neighbors of b")
	}
	if prev, _ := Neighbors(photos, "a"); prev != nil {
		t.Error("nothing before the first one")
	}
	if _, next := Neighbors(photos, "c"); next != nil {
		t.Error("nothing after the last one")
	}
	if prev, next := Neighbors(photos, "z"); prev != nil || next != nil {
		t.Error("photo not in the list")
	}
}

func TestNewTagAndSeries(t *testing.T) {
	tag, err := NewTag("t1", "pf", " Lac d'Annecy ")
	if err != nil || tag.Slug != "lac-d-annecy" || tag.Label != "Lac d'Annecy" {
		t.Fatalf("%+v, %v", tag, err)
	}
	if _, err := NewTag("t2", "pf", "!!!"); err == nil {
		t.Error("empty tag accepted")
	}
	if _, err := NewSeries(Series{Slug: "alpes", Title: ""}); !errors.Is(err, ErrEmptyTitle) {
		t.Error("series without a title accepted")
	}
}

func TestSettingsNormalize(t *testing.T) {
	s, err := PortfolioSettings{}.Normalize()
	if err != nil || s.GalleryLayout != LayoutGrid || s.PhotoLayout != PhotoStandard {
		t.Fatalf("%+v, %v", s, err)
	}
	if _, err := (PortfolioSettings{GalleryLayout: "carousel"}).Normalize(); !errors.Is(err, ErrInvalidLayout) {
		t.Error("unknown layout accepted")
	}
}

func TestDisplayDate(t *testing.T) {
	created := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	taken := time.Date(2025, 7, 14, 0, 0, 0, 0, time.UTC)
	p := Photo{CreatedAt: created}
	if !p.DisplayDate().Equal(created) {
		t.Error("fallback to the publication date")
	}
	p.TakenAt = &taken
	if !p.DisplayDate().Equal(taken) {
		t.Error("date of the shot")
	}
}

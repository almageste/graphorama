package domain

import (
	"errors"
	"math"
	"slices"
	"testing"
	"time"
)

func TestSlugify(t *testing.T) {
	cases := map[string]string{
		"Lac d'Annecy":   "lac-d-annecy",
		"  Été à Évian ": "ete-a-evian",
		"Cœur de ville":  "coeur-de-ville",
		"Noir & Blanc":   "noir-blanc",
		"---":            "",
	}
	for in, want := range cases {
		if got := Slugify(in); got != want {
			t.Errorf("Slugify(%q) = %q, want %q", in, got, want)
		}
	}
	if !IsValidSlug(Slugify("Montagne, brume et lumière du matin")) {
		t.Error("a label with letters must give a valid slug")
	}
}

func TestNormalizeHostname(t *testing.T) {
	cases := map[string]string{
		"Photos.Example.FR:443": "photos.example.fr",
		"localhost:3000":        "localhost",
		"example.fr.":           "example.fr",
		"[::1]:3000":            "[::1]",
		"":                      "",
	}
	for in, want := range cases {
		if got := NormalizeHostname(in); got != want {
			t.Errorf("NormalizeHostname(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNewPortfolio(t *testing.T) {
	p, err := NewPortfolio("p1", "alex", " Alex ", []string{"Photo.example.fr", "photo.example.fr:443"}, time.Unix(0, 0))
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "Alex" || !slices.Equal(p.Hostnames, []string{"photo.example.fr"}) {
		t.Errorf("badly normalized portfolio: %+v", p)
	}
	if !p.ServesHost("photo.example.fr") {
		t.Error("the portfolio must answer on its hostname")
	}

	if _, err := NewPortfolio("p2", "Not Good", "x", nil, time.Now()); !errors.Is(err, ErrInvalidSlug) {
		t.Errorf("invalid slug accepted: %v", err)
	}
	if _, err := NewPortfolio("p3", "ok", "  ", nil, time.Now()); !errors.Is(err, ErrEmptyName) {
		t.Errorf("empty name accepted: %v", err)
	}
}

func TestWatermarkResolve(t *testing.T) {
	w, err := Watermark{}.Resolve("Photos d'Alex")
	if err != nil || w.Text != "© Photos d'Alex" || w.Position != WatermarkBottomRight || w.Opacity != DefaultWatermarkOpacity || w.Size != 1 {
		t.Errorf("default values: %+v, %v", w, err)
	}
	for _, bad := range []Watermark{{Position: "middle"}, {Opacity: 1.5}, {Opacity: -0.2}, {Size: 0.4}, {Size: 5.1}, {Size: -1}, {Size: math.NaN()}} {
		if _, err := bad.Resolve("x"); !errors.Is(err, ErrInvalidWatermark) {
			t.Errorf("%+v accepted: %v", bad, err)
		}
	}
}

func TestAPITokenSecret(t *testing.T) {
	a, _ := NewAPITokenSecret()
	b, _ := NewAPITokenSecret()
	if a == b || !LooksLikeAPIToken(a) || LooksLikeAPIToken("gra_court") || HashAPIToken(a) == HashAPIToken(b) || len(HashAPIToken(a)) != 64 {
		t.Errorf("tokens: %q %q", a, b)
	}
}

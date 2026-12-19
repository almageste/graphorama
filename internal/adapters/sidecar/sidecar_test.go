package sidecar

import (
	"errors"
	"slices"
	"testing"

	"github.com/almageste/graphorama/internal/app"
)

func TestParse(t *testing.T) {
	spec, err := Parse([]byte(`
id: lac-automne
title: "Lac d'automne"
caption: |
  Brume du matin sur le **lac**.
tags: [lac, automne, " brume "]
series: Alpes
products:
  - Tirage A4
  - Tirage 30x45
featured: true
original: ../P1010234.RW2
originals: [../P1010234.RW2.xmp]
`))
	if err != nil {
		t.Fatal(err)
	}
	if spec.ID != "lac-automne" || spec.Title != "Lac d'automne" || spec.CaptionMD != "Brume du matin sur le **lac**." ||
		!slices.Equal(spec.Tags, []string{"lac", "automne", "brume"}) || !slices.Equal(spec.Series, []string{"Alpes"}) ||
		!slices.Equal(spec.Products, []string{"Tirage A4", "Tirage 30x45"}) || spec.Featured == nil || !*spec.Featured ||
		spec.Hidden || !slices.Equal(spec.Originals, []string{"../P1010234.RW2", "../P1010234.RW2.xmp"}) {
		t.Errorf("%+v", spec)
	}
}

func TestParseEmpty(t *testing.T) {
	spec, err := Parse(nil)
	if err != nil || spec.Title != "" || spec.Featured != nil || spec.Tags != nil {
		t.Errorf("%+v, %v", spec, err)
	}
}

func TestParseRejects(t *testing.T) {
	for name, src := range map[string]string{
		"unknown key":   "tag: lac\n",
		"nested list":   "tags: [[lac]]\n",
		"wrong type":    "featured: maybe\n",
		"invalid YAML":  "title: [\n",
		"map for tags":  "tags: {a: b}\n",
		"list document": "- a\n- b\n",
	} {
		if _, err := Parse([]byte(src)); !errors.Is(err, app.ErrInvalidSpec) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := Parse(make([]byte, MaxSize+1)); !errors.Is(err, app.ErrInvalidSpec) {
		t.Errorf("too large: %v", err)
	}
}

func FuzzParse(f *testing.F) {
	f.Add([]byte("title: a\ntags: [b]\n"))
	f.Fuzz(func(t *testing.T, data []byte) { _, _ = Parse(data) })
}

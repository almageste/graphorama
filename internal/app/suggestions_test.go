package app_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/app/memory"
)

func TestNormalizeSuggestions(t *testing.T) {
	raw := app.Suggestions{Provider: "p", Model: "m", Title: "  Lac   dans la brume ", Tags: []app.SuggestedTag{
		{Label: "foret", Confidence: 0.5}, {Label: "Forêt", Confidence: 0.7}, // duplicate: the highest confidence
		{Label: "lac", Confidence: 0.9}, // already on the photo
		{Label: "Brume", Confidence: 0.8}, {Label: "!!!", Confidence: 0.9}, {Label: "Nuit", Confidence: 1.4},
	}}
	got, err := app.NormalizeSuggestions(raw, []string{"Forêt", "Montagne"}, []string{"Lac"})
	if err != nil {
		t.Fatal(err)
	}
	want := []app.SuggestedTag{{Label: "Brume", Confidence: 0.8}, {Label: "Forêt", Confidence: 0.7, Existing: true}}
	if fmt.Sprint(got.Tags) != fmt.Sprint(want) || got.Title != "Lac dans la brume" || got.Provider != "p" {
		t.Errorf("%+v", got)
	}

	// A booby-trapped reply does not reach the terminal: no escape sequence nor direction override
	// in what --review displays.
	trap := app.Suggestions{Provider: "p\x1b]0;x\x07", Model: "m", Title: "\x1b[2JLac\u202e", Tags: []app.SuggestedTag{
		{Label: "\x1b[8mLac", Confidence: 0.9}, {Label: "Brume\u202e", Confidence: 0.8}, {Label: "Reflet", Confidence: 0.7},
	}}
	got, err = app.NormalizeSuggestions(trap, nil, nil)
	if err != nil || len(got.Tags) != 1 || got.Tags[0].Label != "Reflet" || got.Title != "[2JLac" || got.Provider != "p]0;x" {
		t.Errorf("booby-trapped reply: %+v, %v", got, err)
	}

	var many app.Suggestions
	for i := range 15 {
		many.Tags = append(many.Tags, app.SuggestedTag{Label: fmt.Sprintf("Tag %d", i), Confidence: float64(i) / 20})
	}
	if got, _ := app.NormalizeSuggestions(many, nil, nil); len(got.Tags) != app.MaxSuggestedTags || got.Tags[0].Label != "Tag 14" {
		t.Errorf("limit: %+v", got.Tags)
	}
	if _, err := app.NormalizeSuggestions(app.Suggestions{Tags: []app.SuggestedTag{{Label: "???", Confidence: 0.5}}}, nil, nil); !errors.Is(err, app.ErrInvalidSuggestions) {
		t.Errorf("nothing usable: %v", err)
	}
	// Everything is already on the photo: not an error, simply nothing to offer.
	if got, err := app.NormalizeSuggestions(app.Suggestions{Tags: []app.SuggestedTag{{Label: "Lac", Confidence: 0.5}}}, nil, []string{"lac"}); err != nil || len(got.Tags) != 0 {
		t.Errorf("already added: %+v, %v", got, err)
	}
}

func TestSuggestOnline(t *testing.T) {
	ctx := context.Background()
	f := newPush(t)
	for _, n := range []string{"a", "b"} {
		if _, err := f.uc.Execute(ctx, f.p, app.PushSource{Name: n + ".jpg", Data: []byte(n), Spec: app.PhotoSpec{Tags: []string{"Lac"}}}, app.PushOptions{NewVersion: true}); err != nil {
			t.Fatal(err)
		}
	}
	photos, _ := f.client.ListPhotos(ctx)
	ai := &memory.TagSuggester{Result: aiResult()}
	var got []app.OnlineResult
	if err := (app.SuggestOnline{Client: f.client, Suggester: ai}).Execute(ctx, photos, func(r app.OnlineResult) { got = append(got, r) }); err != nil {
		t.Fatal(err)
	}
	// “lac” is already there: Brume and Reflet remain, for each photo. Image = web size online.
	if len(got) != 2 || got[0].Err != nil || got[0].Recorded != 2 || got[1].Recorded != 2 || !bytes.Equal(ai.Last.Image, fakeWebFile(app.AIImageWidth)) {
		t.Errorf("%+v / %d bytes", got, len(ai.Last.Image))
	}
	ai.Err = errors.New("outage")
	got = nil
	_ = app.SuggestOnline{Client: f.client, Suggester: ai}.Execute(ctx, photos[:1], func(r app.OnlineResult) { got = append(got, r) })
	if len(got) != 1 || !errors.Is(got[0].Err, app.ErrSuggesterUnavailable) {
		t.Errorf("outage: %+v", got)
	}
}

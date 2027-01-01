package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/almageste/graphorama/internal/app"
)

// fakeAI mimics the Scaleway Generative APIs; mode “ok”, “outage” or “slow”.
func fakeAI(t *testing.T, mode string) string {
	t.Helper()
	stop := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch mode {
		case "outage":
			http.Error(w, `{"error":{"message":"service unavailable"}}`, http.StatusServiceUnavailable)
			return
		case "slow":
			select {
			case <-r.Context().Done():
			case <-stop:
			}
			return
		}
		content := `{"tags":[{"label":"lac","confidence":0.93},{"label":"Brume","confidence":0.81},{"label":"Reflet","confidence":0.55}],"title":"Lac au matin","alt":"Un lac calme."}`
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": content}}}})
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(stop) }) // runs before srv.Close
	return srv.URL + "/v1"
}

func TestParseReview(t *testing.T) {
	s := app.Suggestions{Tags: []app.SuggestedTag{{Label: "Lac"}, {Label: "Brume"}, {Label: "Reflet"}}}
	for in, want := range map[string][]string{
		"1 3\n":                       {"Lac", "Reflet"},
		"all\n":                       {"Lac", "Brume", "Reflet"},
		"\n":                          nil,
		"2, +Coucher de soleil +Aube": {"Brume", "Coucher de soleil", "Aube"},
	} {
		got, err := parseReview(in, s)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("%q: %v, %v", in, got, err)
		}
	}
	if _, err := parseReview("4", s); err == nil {
		t.Error("out-of-range number accepted")
	}
}

func TestPushWithAI(t *testing.T) {
	s := startGallery(t)
	dir := t.TempDir()
	photo := filepath.Join(dir, "lac.jpg")
	if err := os.WriteFile(photo, photoWithGPS(t), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "lac.yaml"), []byte("title: Lac\ntags: [Lac]\n"), 0o644)
	ai := map[string]string{"GRAPHORAMA_AI_URL": fakeAI(t, "ok"), "GRAPHORAMA_AI_TIMEOUT": "2s"}

	out, err := cli(t, s, ai, "", "push", photo)
	if err != nil || !strings.Contains(out, "AI tags: 2 suggestion(s) pending") || !strings.Contains(out, "Brume* 81 %") {
		t.Fatalf("push: %v\n%s", err, out)
	}
	// No suggestion is published (F-28).
	if out, _ := cli(t, s, nil, "", "list"); !strings.Contains(out, "published  Lac    Lac") {
		t.Errorf("published tags:\n%s", out)
	}

	// --review: Brume is kept and Aube added; lac is already on the photo.
	out, err = cli(t, s, ai, "1 +Aube\n", "push", "--review", photo)
	if err != nil || !strings.Contains(out, "1. Brume") || !strings.Contains(out, "AI tags: 2 accepted") {
		t.Fatalf("review: %v\n%s", err, out)
	}
	if out, _ := cli(t, s, nil, "", "list"); !strings.Contains(out, "Aube, Brume, Lac") {
		t.Errorf("tags after the review:\n%s", out)
	}

	// suggest --all runs again on the online photo.
	out, err = cli(t, s, ai, "", "suggest", "--all")
	if err != nil || !strings.Contains(out, "✓ lac:") {
		t.Errorf("suggest: %v\n%s", err, out)
	}
	if _, err := cli(t, s, nil, "", "suggest", "--all"); err == nil {
		t.Error("suggest without a provider accepted")
	}
}

// J2 criterion: a simulated outage of the provider does not prevent publication (F-29).
func TestPushWhenAIDown(t *testing.T) {
	for _, mode := range []string{"outage", "slow"} {
		t.Run(mode, func(t *testing.T) {
			s := startGallery(t)
			photo := filepath.Join(t.TempDir(), "lac.jpg")
			_ = os.WriteFile(photo, photoWithGPS(t), 0o644)
			out, err := cli(t, s, map[string]string{"GRAPHORAMA_AI_URL": fakeAI(t, mode), "GRAPHORAMA_AI_TIMEOUT": "300ms"}, "", "push", "--review", photo)
			if err != nil || !strings.Contains(out, "⚠ AI tags") || !strings.Contains(out, "✓ lac (created)") {
				t.Errorf("%v\n%s", err, out)
			}
		})
	}
}

// F-28, F-29: after a typo the question is asked again, and an impossible review (no terminal,
// invalid answers) leaves the suggestions pending without blocking publication (defect M3).
func TestReviewNeverBlocks(t *testing.T) {
	cases := []struct {
		name, stdin string
		want        []string
	}{
		{"typo then right answer", "9\n1\n", []string{"number between 1 and 2 expected; try again", "AI tags: 1 accepted"}},
		{"three invalid answers", "9\nx\n0\n", []string{"3 invalid answers", "2 suggestion(s) left pending"}},
		{"without terminal", "", []string{"no answer (no terminal)", "2 suggestion(s) left pending"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := startGallery(t)
			dir := t.TempDir()
			photo := filepath.Join(dir, "lac.jpg")
			_ = os.WriteFile(photo, photoWithGPS(t), 0o644)
			_ = os.WriteFile(filepath.Join(dir, "lac.yaml"), []byte("title: Lac\ntags: [Lac]\n"), 0o644)
			ai := map[string]string{"GRAPHORAMA_AI_URL": fakeAI(t, "ok"), "GRAPHORAMA_AI_TIMEOUT": "2s"}
			out, err := cli(t, s, ai, c.stdin, "push", "--review", photo)
			if err != nil || !strings.Contains(out, "✓ Lac (created)") {
				t.Fatalf("photo not published: %v\n%s", err, out)
			}
			for _, w := range c.want {
				if !strings.Contains(out, w) {
					t.Errorf("output without %q:\n%s", w, out)
				}
			}
			if c.stdin == "9\n1\n" {
				return
			}
			// Nothing was reviewed: both suggestions are still pending (a rejected suggestion would
			// not be saved again).
			out, err = cli(t, s, ai, "", "push", "--replace", photo)
			if err != nil || !strings.Contains(out, "AI tags: 2 suggestion(s) pending") {
				t.Errorf("suggestions reviewed by mistake: %v\n%s", err, out)
			}
		})
	}
}

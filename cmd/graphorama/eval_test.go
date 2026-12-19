package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/almageste/graphorama/internal/adapters/exif"
	"github.com/almageste/graphorama/internal/adapters/imaging"
	"github.com/almageste/graphorama/internal/adapters/openai"
	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// defaultEvalVocabulary is a landscape photographer's vocabulary, used without a vocabulary.txt
// file.
var defaultEvalVocabulary = []string{"Dawn", "Autumn", "Mist", "Dusk", "Summer", "Forest", "Winter", "Lake", "Sea",
	"Minimalism", "Mountain", "Snow", "Night", "Beach", "Spring", "River", "Rock", "City", "Sky", "Tree"}

// TestLiveEval measures, on real photos and a real model, the share of suggested tags that reuse
// the existing vocabulary (J2 acceptance criterion). It only runs if GRAPHORAMA_AI_EVAL_DIR (folder
// of JPEGs) and GRAPHORAMA_AI_KEY (or GRAPHORAMA_AI_URL) are set:
//
//	GRAPHORAMA_AI_KEY=… GRAPHORAMA_AI_EVAL_DIR=~/Photos/selection go test -run TestLiveEval -v ./cmd/graphorama
//
// A vocabulary.txt file (one tag per line) in the folder replaces the default vocabulary.
func TestLiveEval(t *testing.T) {
	dir := os.Getenv("GRAPHORAMA_AI_EVAL_DIR")
	key, base := os.Getenv("GRAPHORAMA_AI_KEY"), os.Getenv("GRAPHORAMA_AI_URL")
	if dir == "" || (key == "" && base == "") {
		t.Skip("live evaluation: set GRAPHORAMA_AI_EVAL_DIR and GRAPHORAMA_AI_KEY")
	}
	s, err := openai.New(openai.Options{BaseURL: base, APIKey: key, Model: os.Getenv("GRAPHORAMA_AI_MODEL")})
	if err != nil {
		t.Fatal(err)
	}
	vocab := defaultEvalVocabulary
	if b, err := os.ReadFile(filepath.Join(dir, "vocabulary.txt")); err == nil {
		vocab = nil
		for _, l := range strings.Split(string(b), "\n") {
			if l = strings.TrimSpace(l); l != "" {
				vocab = append(vocab, l)
			}
		}
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.[jJ][pP]*[gG]"))
	slices.Sort(files)
	if len(files) > 20 {
		files = files[:20]
	}
	var photos, withExisting, tags, existing, failures int
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		meta, _ := exif.Reader{}.Read(src)
		r, err := imaging.Processor{}.Process(src, app.ProcessOptions{Widths: []int{480}, Orientation: meta.Orientation,
			Watermark: domain.Watermark{Text: "©", Position: domain.WatermarkBottomRight, Opacity: 0.5}, AIWidth: app.AIImageWidth})
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		out, err := app.SuggestTags{Suggester: s}.Execute(context.Background(),
			app.SuggestRequest{Image: r.AICopy, Vocabulary: vocab, FocalMM: meta.Technical.FocalMM, TakenAt: meta.TakenAt}, nil)
		if err != nil {
			failures++
			t.Logf("%s: %v", filepath.Base(f), err)
			continue
		}
		photos++
		n := 0
		var labels []string
		for _, tg := range out.Tags {
			tags++
			mark := "*"
			if tg.Existing {
				n++
				existing++
				mark = ""
			}
			labels = append(labels, tg.Label+mark)
		}
		if n > 0 {
			withExisting++
		}
		t.Logf("%-28s %s", filepath.Base(f), strings.Join(labels, ", "))
	}
	if photos == 0 {
		t.Fatalf("no usable answer (%d failures)", failures)
	}
	t.Logf("%d photos, %d failures; %d/%d photos with at least one existing tag; %d/%d tags reused from the vocabulary (* = new)",
		photos, failures, withExisting, photos, existing, tags)
	if withExisting*10 < photos*8 {
		t.Errorf("less than 80 %% of the photos reuse an existing tag")
	}
}

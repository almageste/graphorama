package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/almageste/graphorama/internal/adapters/openai"
	"github.com/almageste/graphorama/internal/app"
)

// suggester builds the AI provider (F-27, S-09): Scaleway Generative APIs with GRAPHORAMA_AI_KEY,
// or an OpenAI-compatible provider (local Ollama, without a key). nil without configuration:
// suggestions are optional.
func (e env) suggester() (app.TagSuggester, time.Duration, error) {
	if strings.EqualFold(e.get("GRAPHORAMA_AI"), "off") {
		return nil, 0, nil
	}
	timeout := app.DefaultSuggestTimeout
	if v := e.get("GRAPHORAMA_AI_TIMEOUT"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			return nil, 0, fmt.Errorf("GRAPHORAMA_AI_TIMEOUT %q: duration expected, for example 20s", v)
		}
		timeout = d
	}
	key, base := e.get("GRAPHORAMA_AI_KEY"), e.get("GRAPHORAMA_AI_URL")
	if key == "" && base == "" {
		return nil, 0, nil
	}
	s, err := openai.New(openai.Options{BaseURL: base, APIKey: key, Model: e.get("GRAPHORAMA_AI_MODEL")})
	if err != nil {
		return nil, 0, err
	}
	return s, timeout, nil
}

func describeTags(s app.Suggestions) string {
	parts := make([]string, 0, len(s.Tags))
	for _, t := range s.Tags {
		mark := ""
		if !t.Existing {
			mark = "*"
		}
		parts = append(parts, fmt.Sprintf("%s%s %.0f %%", t.Label, mark, t.Confidence*100))
	}
	if len(parts) == 0 {
		return "none"
	}
	return strings.Join(parts, ", ")
}

// alreadyJudged reports the suggestions the server did not keep: a tag already reviewed for the
// photo is not suggested again (F-37). The list shows what the model suggested.
func alreadyJudged(s app.Suggestions, recorded int) string {
	if n := len(s.Tags) - recorded; n > 0 && recorded >= 0 {
		return fmt.Sprintf(" (%d already reviewed for this photo, left out)", n)
	}
	return ""
}

// review shows the suggestions and reads the answer (F-28): numbers to keep, “all”, nothing to
// refuse them all, and “+Label” to add a tag.
func (e env) review(s app.Suggestions, current []string) ([]string, error) {
	fmt.Fprintf(e.stdout, "  Tags suggested by %s (%s):\n", s.Provider, s.Model)
	if s.Title != "" {
		fmt.Fprintf(e.stdout, "    suggested title: %s\n", s.Title)
	}
	for i, t := range s.Tags {
		kind := "new"
		if t.Existing {
			kind = "existing"
		}
		fmt.Fprintf(e.stdout, "    %2d. %-24s %3.0f %%  %s\n", i+1, t.Label, t.Confidence*100, kind)
	}
	if len(current) > 0 {
		fmt.Fprintf(e.stdout, "    already planned: %s\n", strings.Join(current, ", "))
	}
	for attempt := 1; ; attempt++ {
		fmt.Fprint(e.stdout, "  Keep (e.g. “1 3 +Reflection”, “all”, Enter for none): ")
		line, err := e.in().ReadString('\n')
		if err != nil && line == "" {
			// No terminal or closed input: nothing is reviewed, everything stays pending.
			fmt.Fprintln(e.stdout)
			return nil, errNoAnswer
		}
		accepted, err := parseReview(line, s)
		if err == nil {
			fmt.Fprintln(e.stdout)
			return accepted, nil
		}
		if attempt == maxReviewAttempts {
			return nil, fmt.Errorf("%d invalid answers: %w", attempt, err)
		}
		fmt.Fprintf(e.stdout, "  %v; try again.\n", err)
	}
}

// maxReviewAttempts: beyond it, the suggestions stay pending and the photo is published.
const maxReviewAttempts = 3

var errNoAnswer = errors.New("no answer (no terminal)")

func parseReview(line string, s app.Suggestions) ([]string, error) {
	var out []string
	line = strings.TrimSpace(line)
	if strings.EqualFold(line, "all") || strings.EqualFold(line, "a") {
		for _, t := range s.Tags {
			out = append(out, t.Label)
		}
		return out, nil
	}
	// “+Setting sun”: everything after a “+” up to the next one.
	nums, added, _ := strings.Cut(line, "+")
	for _, f := range strings.FieldsFunc(nums, func(r rune) bool { return r == ' ' || r == ',' }) {
		n, err := strconv.Atoi(f)
		if err != nil || n < 1 || n > len(s.Tags) {
			return nil, fmt.Errorf("answer %q: number between 1 and %d expected", f, len(s.Tags))
		}
		out = append(out, s.Tags[n-1].Label)
	}
	if added != "" {
		for _, a := range strings.Split(added, "+") {
			if a = strings.Trim(strings.TrimSpace(a), ","); a != "" {
				out = append(out, a)
			}
		}
	}
	return out, nil
}

// ---- suggest ----------------------------------------------------------------------------

func runSuggest(ctx context.Context, args []string, e env) error {
	fs := flag.NewFlagSet("suggest", flag.ContinueOnError)
	fs.SetOutput(e.stderr)
	all := fs.Bool("all", false, "all the photos of the portfolio")
	if err := fs.Parse(interspersed(args, "all")); err != nil {
		return errUsage
	}
	if *all == (fs.NArg() > 0) {
		return fmt.Errorf("suggest expects identifiers or --all: %w", errUsage)
	}
	client, err := e.client()
	if err != nil {
		return err
	}
	suggester, timeout, err := e.suggester()
	if err != nil {
		return err
	}
	if suggester == nil {
		return errors.New("no AI provider: set GRAPHORAMA_AI_KEY (or GRAPHORAMA_AI_URL)")
	}
	photos, err := client.ListPhotos(ctx)
	if err != nil {
		return err
	}
	if !*all {
		var chosen []app.RemotePhoto
		for _, ref := range fs.Args() {
			found := false
			for _, p := range photos {
				if p.ID == ref || p.Slug == ref {
					chosen, found = append(chosen, p), true
					break
				}
			}
			if !found {
				return fmt.Errorf("%w: %s", app.ErrPhotoNotFound, ref)
			}
		}
		photos = chosen
	}
	fmt.Fprintf(e.stdout, "Suggestions for %d photo(s), from the online web size (watermarked)\n", len(photos))
	var failed int
	err = app.SuggestOnline{Client: client, Suggester: suggester, Timeout: timeout}.Execute(ctx, photos, func(r app.OnlineResult) {
		if r.Err != nil {
			failed++
			fmt.Fprintf(e.stdout, "  ✗ %s: %v\n", r.Photo.Slug, r.Err)
			return
		}
		fmt.Fprintf(e.stdout, "  ✓ %s: %d pending: %s%s\n", r.Photo.Slug, r.Recorded, describeTags(r.Suggestions), alreadyJudged(r.Suggestions, r.Recorded))
	})
	if err != nil {
		return err
	}
	if failed > 0 {
		return fmt.Errorf("%d photo(s) without suggestions", failed)
	}
	return nil
}

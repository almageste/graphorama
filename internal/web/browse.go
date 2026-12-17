package web

import (
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// FilterChip is a tag or series of the filter: a link that adds or removes it (F-03).
type FilterChip struct {
	Label    string
	Count    int
	URL      string
	Selected bool
	// Weight (1 to 5) gives the size of the keyword in the cloud, according to its frequency.
	Weight int
}

type BrowseView struct {
	Heading string
	// Filter sums up the active filters: “minimalism and sea”.
	Filter   string
	Count    string
	Photos   []PhotoCard
	Tags     []FilterChip
	Series   []FilterChip
	ResetURL string // empty if no filter is active
	// Path is the shareable address of the selection.
	Path string
}

// tagWeight spreads the keyword frequencies over 5 sizes.
func tagWeight(count, lo, hi int) int {
	if hi <= lo {
		return 3
	}
	return 1 + (count-lo)*4/(hi-lo)
}

// browseURL builds the shareable URL of a filter. A single tag has a short URL: /tags/montagne.
func browseURL(tags []string, series string) string {
	tags = slices.Sorted(slices.Values(tags))
	if len(tags) == 1 && series == "" {
		return tagURL(tags[0])
	}
	q := url.Values{}
	for _, t := range tags {
		q.Add("tag", t)
	}
	if series != "" {
		q.Set("series", series)
	}
	if len(q) == 0 {
		return "/photos"
	}
	return "/photos?" + q.Encode()
}

func tagURL(slug string) string { return "/tags/" + slug }

func toggle(list []string, item string) []string {
	if i := slices.Index(list, item); i >= 0 {
		return slices.Delete(slices.Clone(list), i, i+1)
	}
	return append(slices.Clone(list), item)
}

// slugifyTags replaces the values that are not slugs with their slug, when it is valid.
func slugifyTags(tags []string) ([]string, bool) {
	out := make([]string, len(tags))
	changed := false
	for i, t := range tags {
		out[i] = t
		if domain.IsValidSlug(t) {
			continue
		}
		if slug := domain.Slugify(t); domain.IsValidSlug(slug) {
			out[i], changed = slug, true
		}
	}
	return out, changed
}

// browse serves /photos?tag=a&tag=b&series=s and /tags/{slug}?tag=b (F-03).
func (s *server) browse(w http.ResponseWriter, r *http.Request, p domain.Portfolio) {
	q := r.URL.Query()
	tags := q["tag"]
	if slug := r.PathValue("slug"); slug != "" {
		tags = append([]string{slug}, tags...)
	}
	// One series at a time: several values would not all be applied.
	if len(q["series"]) > 1 {
		s.notFound(w, r, p)
		return
	}
	// A tag typed by hand (“?tag=Été”) is redirected to its slug (“/tags/ete”).
	if canonical, changed := slugifyTags(tags); changed {
		s.redirect(w, r, browseURL(canonical, q.Get("series")), http.StatusMovedPermanently)
		return
	}
	page, err := app.BrowsePhotos{Gallery: s.opts.Gallery}.Execute(r.Context(), p.ID, app.BrowseQuery{TagSlugs: tags, SeriesSlug: q.Get("series")})
	if errors.Is(err, app.ErrTagNotFound) || errors.Is(err, app.ErrSeriesNotFound) {
		s.notFound(w, r, p)
		return
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}

	tr := s.tr(p)
	var selected []string
	var labels []string
	for _, t := range page.SelectedTags {
		selected = append(selected, t.Slug)
		labels = append(labels, t.Label)
	}
	seriesSlug := ""
	if page.Series != nil {
		seriesSlug = page.Series.Slug
	}

	view := BrowseView{Count: photoCount(tr, len(page.Photos)), Path: s.path(browseURL(selected, seriesSlug))}
	var parts []string
	if page.Series != nil {
		parts = append(parts, page.Series.Title)
	}
	if len(labels) > 0 {
		parts = append(parts, strings.Join(labels, tr.T(" and ")))
	}
	view.Filter = strings.Join(parts, " · ")
	switch {
	case len(labels) > 0 && page.Series != nil:
		view.Heading = page.Series.Title + " · " + strings.Join(labels, " + ")
	case len(labels) > 0:
		view.Heading = strings.Join(labels, " + ")
	case page.Series != nil:
		view.Heading = page.Series.Title
	default:
		view.Heading = tr.T("All photos")
	}
	if len(selected) > 0 || seriesSlug != "" {
		view.ResetURL = s.path("/photos")
	}
	lo, hi := 0, 0
	for i, u := range page.Tags {
		if i == 0 || u.Count < lo {
			lo = u.Count
		}
		hi = max(hi, u.Count)
	}
	for _, u := range page.Tags {
		view.Tags = append(view.Tags, FilterChip{
			Label: u.Tag.Label, Count: u.Count, Weight: tagWeight(u.Count, lo, hi),
			URL:      s.path(browseURL(toggle(selected, u.Tag.Slug), seriesSlug)),
			Selected: slices.Contains(selected, u.Tag.Slug),
		})
	}
	if len(page.AllSeries) > 0 {
		view.Series = append(view.Series, FilterChip{Label: tr.T("All"), URL: s.path(browseURL(selected, "")), Selected: seriesSlug == ""})
	}
	titles := map[domain.SeriesID]string{}
	for _, ss := range page.AllSeries {
		titles[ss.Series.ID] = ss.Series.Title
	}
	for _, ss := range page.AllSeries {
		next := ss.Series.Slug
		if next == seriesSlug {
			next = ""
		}
		view.Series = append(view.Series, FilterChip{
			Label: ss.Series.Title, Count: ss.Count,
			URL:      s.path(browseURL(selected, next)),
			Selected: ss.Series.Slug == seriesSlug,
		})
	}
	seriesOf := func(ph domain.Photo) string {
		if t := titles[firstSeries(ph)]; t != "" {
			return t
		}
		return tr.T("Not in a series")
	}
	if view.Photos, err = s.cards(page.Photos, eagerImages, seriesOf, seriesSlug); err != nil {
		s.serverError(w, r, err)
		return
	}
	description := tr.T("%s by %s", view.Count, p.Name)
	if len(labels) > 0 || page.Series != nil {
		description = tr.T("%s by %s: %s", view.Count, p.Name, view.Heading)
	}
	data := s.newPage(p, view.Heading, description)
	data.Body = view
	data.Nav = "explore"
	var cover *domain.Photo
	if len(page.Photos) > 0 {
		cover = &page.Photos[0]
	}
	s.withOpenGraph(r, &data, p, cover)
	data.OG.Type = "website"
	// The canonical URL of a combination of filters is the short form (/tags/x) or the sorted one.
	data.Canonical = s.baseURL(p) + browseURL(selected, seriesSlug)
	data.OG.URL = data.Canonical
	s.render(w, r, http.StatusOK, "browse", data)
}

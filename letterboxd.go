package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// letterboxd scrapes public Letterboxd watchlists and lists.
//
// Markup note: Letterboxd's list pages stopped emitting data-film-slug and now
// use data-item-name / data-item-link on the LazyPoster component. That change
// is why older bridges (which look for data-film-slug) silently return nothing.
// Parsing both attribute sets keeps this working across the transition.
type letterboxd struct {
	base string // https://letterboxd.com
}

func NewLetterboxd() *letterboxd { return &letterboxd{base: "https://letterboxd.com"} }

func (l *letterboxd) Name() string { return "letterboxd" }
func (l *letterboxd) Kind() string { return "movie" }

var (
	reItemName = regexp.MustCompile(`data-item-name="([^"]*)"`)
	reItemLink = regexp.MustCompile(`data-item-link="/film/([^"/]+)/"`)
	reFilmSlug = regexp.MustCompile(`data-film-slug="([^"]+)"`)
	reFilmName = regexp.MustCompile(`data-film-name="([^"]*)"`)
	reYear     = regexp.MustCompile(`\((\d{4})\)\s*$`)
	reSlugOK   = regexp.MustCompile(`^[A-Za-z0-9_.\-]+$`)
)

// Fetch understands:
//
//	/<user>/watchlist            -> the user's watchlist
//	/<user>/list/<slug>          -> a regular list
//	/<user>/films                -> films the user has watched
//	/<user>/reviews              -> films the user has reviewed
//
// Trailing slashes are optional. Everything is transparently paginated.
func (l *letterboxd) Fetch(path string) ([]Item, error) {
	root, err := l.normalise(path)
	if err != nil {
		return nil, err
	}

	const maxPages = 40 // ~1100 films; runaway guard rather than a hard limit
	var out []Item
	for page := 1; page <= maxPages; page++ {
		url := root
		if page > 1 {
			url = strings.TrimSuffix(root, "/") + fmt.Sprintf("/page/%d/", page)
		}

		code, body, err := get(url, nil)
		if err != nil {
			return nil, fmt.Errorf("letterboxd fetch %s: %w", url, err)
		}
		if code != 200 {
			if page == 1 {
				return nil, statusError("letterboxd "+url, code)
			}
			break // later page missing simply means we reached the end
		}

		items, hasNext := parseLetterboxd(string(body))
		out = append(out, items...)
		if !hasNext {
			break
		}
	}
	return out, nil
}

// normalise validates the path and builds the canonical first-page URL.
func (l *letterboxd) normalise(path string) (string, error) {
	p := strings.Trim(path, "/")
	if p == "" {
		return "", fmt.Errorf("empty path: use /<username>/watchlist, /<user>/list/<slug>, /<user>/films or /<user>/reviews")
	}
	parts := strings.Split(p, "/")

	for _, seg := range parts {
		if !reSlugOK.MatchString(seg) {
			return "", fmt.Errorf("invalid path segment %q: only letters, digits, - _ . are allowed", seg)
		}
	}

	switch {
	case len(parts) == 2 && (parts[1] == "watchlist" || parts[1] == "films" || parts[1] == "reviews"):
		return fmt.Sprintf("%s/%s/%s/", l.base, parts[0], parts[1]), nil
	case len(parts) == 3 && parts[1] == "list":
		return fmt.Sprintf("%s/%s/list/%s/", l.base, parts[0], parts[2]), nil
	default:
		return "", fmt.Errorf("unsupported letterboxd path %q: use /<user>/watchlist, /<user>/films, /<user>/reviews or /<user>/list/<slug>", p)
	}
}

// parseLetterboxd extracts items from one page of HTML and reports whether the
// page advertises a following page.
func parseLetterboxd(html string) ([]Item, bool) {
	names := reItemName.FindAllStringSubmatch(html, -1)
	links := reItemLink.FindAllStringSubmatch(html, -1)

	// Older markup fallback.
	if len(names) == 0 && len(links) == 0 {
		var items []Item
		fs := reFilmSlug.FindAllStringSubmatch(html, -1)
		fn := reFilmName.FindAllStringSubmatch(html, -1)
		for i := 0; i < len(fs) && i < len(fn); i++ {
			title, year := splitTitleYear(fn[i][1])
			items = append(items, Item{Title: title, Year: year, Slug: fs[i][1]})
		}
		return items, hasNextPage(html)
	}

	seen := make(map[string]bool, len(links))
	var items []Item
	for i := 0; i < len(names) && i < len(links); i++ {
		slug := links[i][1]
		if seen[slug] {
			continue
		}
		seen[slug] = true
		title, year := splitTitleYear(names[i][1])
		items = append(items, Item{Title: title, Year: year, Slug: slug})
	}
	return items, hasNextPage(html)
}

// splitTitleYear turns "Your Mother Your Mother Your Mother (2026)" into
// ("Your Mother Your Mother Your Mother", 2026). Titles without a trailing year
// are returned unchanged with year 0.
func splitTitleYear(s string) (string, int) {
	s = strings.TrimSpace(strings.ReplaceAll(s, "&amp;", "&"))
	if m := reYear.FindStringSubmatch(s); m != nil {
		y, err := strconv.Atoi(m[1])
		if err == nil {
			return strings.TrimSpace(s[:len(s)-len(m[0])]), y
		}
	}
	return s, 0
}

// hasNextPage looks for Letterboxd's pagination marker.
func hasNextPage(html string) bool {
	return strings.Contains(html, `class="next"`) ||
		strings.Contains(html, `rel="next"`) ||
		strings.Contains(html, `class="paginate-nextprev"`)
}

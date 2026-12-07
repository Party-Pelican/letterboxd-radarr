package main

import (
	"os"
	"strings"
	"testing"
)

// The fixture is a trimmed copy of a real watchlist page, keeping the current
// LazyPoster markup. If Letterboxd changes the attributes again this test is
// the first thing that fails, which is the point.
func loadFixture(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("testdata/watchlist.html")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	return string(b)
}

func TestParseLetterboxdCurrentMarkup(t *testing.T) {
	items, hasNext := parseLetterboxd(loadFixture(t))
	if len(items) == 0 {
		t.Fatal("parsed zero items from current markup")
	}
	if !hasNext {
		t.Error("expected pagination marker to be detected")
	}

	first := items[0]
	if first.Title == "" {
		t.Error("first item has empty title")
	}
	if first.Year == 0 {
		t.Errorf("first item %q has no year parsed", first.Title)
	}
	if strings.HasSuffix(first.Title, ")") {
		t.Errorf("year not stripped from title: %q", first.Title)
	}
	if first.Slug == "" {
		t.Error("first item has empty slug")
	}
}

func TestSplitTitleYear(t *testing.T) {
	cases := []struct {
		in    string
		title string
		year  int
	}{
		{"Your Mother Your Mother Your Mother (2026)", "Your Mother Your Mother Your Mother", 2026},
		{"Wall-E (2008)", "Wall-E", 2008},
		{"No Year Here", "No Year Here", 0},
		{"Amélie (2001)", "Amélie", 2001},
	}
	for _, c := range cases {
		gotTitle, gotYear := splitTitleYear(c.in)
		if gotTitle != c.title || gotYear != c.year {
			t.Errorf("splitTitleYear(%q) = (%q, %d), want (%q, %d)", c.in, gotTitle, gotYear, c.title, c.year)
		}
	}
}

func TestLetterboxdPathValidation(t *testing.T) {
	l := NewLetterboxd()
	bad := []string{"", "user", "user/unknown", "user/list", "../etc/passwd", "a/b/c/d"}
	for _, p := range bad {
		if _, err := l.normalise(p); err == nil {
			t.Errorf("normalise(%q) accepted an invalid path", p)
		}
	}
	good := []string{"alice/watchlist", "alice/films", "alice/reviews", "alice/list/my-list"}
	for _, p := range good {
		if _, err := l.normalise(p); err != nil {
			t.Errorf("normalise(%q) rejected a valid path: %v", p, err)
		}
	}
}

func TestCacheTTL(t *testing.T) {
	c := newTTLCache(0)
	c.Put("k", []byte("v"))
	if _, ok := c.Get("k"); ok {
		t.Error("entry with zero TTL should be immediately stale")
	}
	c = newTTLCache(60_000_000_000)
	c.Put("k", []byte("v"))
	if v, ok := c.Get("k"); !ok || string(v) != "v" {
		t.Error("fresh entry should be returned")
	}
}

package main

// Item is a single list entry, normalised across sources.
// Any of the id fields may be empty depending on the source and whether a
// resolver was able to enrich the entry.
type Item struct {
	Title  string `json:"title"`
	Year   int    `json:"year,omitempty"`
	TMDBID int    `json:"tmdbId,omitempty"`
	TVDBID int    `json:"tvdbId,omitempty"`
	IMDbID string `json:"imdbId,omitempty"`
	Slug   string `json:"-"`
}

// Source is a provider of list entries: Letterboxd, Trakt, MDBList.
type Source interface {
	// Name is the URL segment used to select the source.
	Name() string
	// Fetch returns the items for a path below the source name.
	// e.g. path "/alice/watchlist" for source "letterboxd".
	Fetch(path string) ([]Item, error)
	// Kind reports which media the source can serve.
	Kind() string // "movie", "show" or "both"
}

package main

import (
	"encoding/json"
	"fmt"
	"strings"
)

// trakt serves both movies and shows, which is what lets Sonarr use the same
// service. Letterboxd has no television content, so Trakt is the source for
// shows (and a native alternative for films).
type trakt struct {
	clientID string
	base     string
}

func NewTrakt(clientID string) *trakt {
	return &trakt{clientID: clientID, base: "https://api.trakt.tv"}
}

func (t *trakt) Name() string { return "trakt" }
func (t *trakt) Kind() string { return "both" }

func (t *trakt) Enabled() bool { return t.clientID != "" }

type traktIDs struct {
	Trakt int    `json:"trakt"`
	Slug  string `json:"slug"`
	TMDB  int    `json:"tmdb"`
	IMDB  string `json:"imdb"`
	TVDB  int    `json:"tvdb"`
}

type traktEntity struct {
	Title string   `json:"title"`
	Year  int      `json:"year"`
	IDs   traktIDs `json:"ids"`
}

// Fetch understands (media is "movies" or "shows"):
//
//	/<user>/watchlist/<movies|shows>
//	/<user>/list/<slug>/<movies|shows>
func (t *trakt) Fetch(path string) ([]Item, error) {
	if !t.Enabled() {
		return nil, fmt.Errorf("trakt source is disabled: set TRAKT_CLIENT_ID")
	}
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) < 3 {
		return nil, fmt.Errorf("unsupported trakt path %q: use /<user>/watchlist/<movies|shows> or /<user>/list/<slug>/<movies|shows>", path)
	}

	user := parts[0]
	media := parts[len(parts)-1]
	if media != "movies" && media != "shows" {
		return nil, fmt.Errorf("trakt media must be 'movies' or 'shows', got %q", media)
	}

	var endpoint string
	switch {
	case parts[1] == "watchlist" && len(parts) == 3:
		endpoint = fmt.Sprintf("%s/users/%s/watchlist/%s?extended=full&limit=100", t.base, user, media)
	case parts[1] == "list" && len(parts) == 4:
		endpoint = fmt.Sprintf("%s/users/%s/lists/%s/items/%s?extended=full&limit=100", t.base, user, parts[2], media)
	default:
		return nil, fmt.Errorf("unsupported trakt path %q", path)
	}

	headers := map[string]string{
		"trakt-api-version": "2",
		"trakt-api-key":     t.clientID,
		"Content-Type":      "application/json",
	}
	code, body, err := get(endpoint, headers)
	if err != nil {
		return nil, fmt.Errorf("trakt fetch: %w", err)
	}
	if code != 200 {
		return nil, statusError("trakt "+endpoint, code)
	}

	// Watchlist and list payloads both wrap the entity in a key named after the
	// media type; lists of the other type are simply absent.
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("trakt decode: %w", err)
	}

	key := "movie"
	if media == "shows" {
		key = "show"
	}
	raw, ok := payload[key]
	if !ok {
		return nil, nil
	}
	var entities []traktEntity
	if err := json.Unmarshal(raw, &entities); err != nil {
		return nil, fmt.Errorf("trakt decode %s: %w", key, err)
	}

	items := make([]Item, 0, len(entities))
	for _, e := range entities {
		items = append(items, Item{
			Title:  e.Title,
			Year:   e.Year,
			TMDBID: e.IDs.TMDB,
			TVDBID: e.IDs.TVDB,
			IMDbID: e.IDs.IMDB,
		})
	}
	return items, nil
}

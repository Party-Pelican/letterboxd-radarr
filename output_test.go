package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// fixedSource serves a canned set of items so handler output can be asserted
// without touching the network.
type fixedSource struct{ items []Item }

func (fixedSource) Name() string { return "letterboxd" }
func (fixedSource) Kind() string { return "movie" }
func (f fixedSource) Fetch(string) ([]Item, error) {
	return f.items, nil
}

// Radarr reads the `id` field (TMDb's own search-result shape), not `tmdbId`.
// A response carrying only tmdbId produces "No results were returned from your
// import list" in Radarr's UI even though the JSON looks correct.
func TestRadarrOutputCarriesIDField(t *testing.T) {
	src := fixedSource{items: []Item{{Title: "Wildwood", Year: 2026, TMDBID: 791523, IMDbID: "tt2056785"}}}
	srv := newServer([]Source{src}, NewTMDBResolver("key", ""), newTTLCache(0))
	rec := httptest.NewRecorder()
	srv.routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/radarr/letterboxd/digital_dino/watchlist", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
	}

	var rows []map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &rows); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("want 1 row, got %d", len(rows))
	}
	if id, _ := rows[0]["id"].(float64); int(id) != 791523 {
		t.Errorf("id = %v, want 791523 (Radarr filters on id > 0)", rows[0]["id"])
	}
	if rd, _ := rows[0]["release_date"].(string); rd != "2026-01-01" {
		t.Errorf("release_date = %q, want 2026-01-01", rows[0]["release_date"])
	}
}

// Sonarr keys on the TVDB id, which only the Trakt source can supply.
func TestSonarrOutputCarriesTVDBID(t *testing.T) {
	src := fixedSource{items: []Item{{Title: "Some Show", Year: 2020, TVDBID: 12345, IMDbID: "tt7654321"}}}
	traktSrc := struct{ fixedSource }{src}
	_ = traktSrc

	srv := newServer([]Source{showSource{src.items}}, NewTMDBResolver("key", ""), newTTLCache(0))
	rec := httptest.NewRecorder()
	srv.routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/sonarr/trakt/alice/watchlist/shows", nil))

	var rows []map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &rows); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("want 1 row, got %d (body %s)", len(rows), rec.Body.String())
	}
	if id, _ := rows[0]["tvdbId"].(float64); int(id) != 12345 {
		t.Errorf("tvdbId = %v, want 12345", rows[0]["tvdbId"])
	}
}

// showSource stands in for the Trakt provider, which serves both media types.
type showSource struct{ items []Item }

func (showSource) Name() string              { return "trakt" }
func (showSource) Kind() string              { return "both" }
func (f showSource) Fetch(string) ([]Item, error) { return f.items, nil }

func TestReleaseDate(t *testing.T) {
	if got := releaseDate(2026); got != "2026-01-01" {
		t.Errorf("releaseDate(2026) = %q", got)
	}
	if got := releaseDate(0); got != "" {
		t.Errorf("releaseDate(0) = %q, want empty", got)
	}
}

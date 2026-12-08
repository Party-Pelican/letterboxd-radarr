package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// emptyListSource is a Source that returns nothing, standing in for a
// Letterboxd watchlist the user has not populated yet.
type emptyListSource struct{}

func (emptyListSource) Name() string        { return "letterboxd" }
func (emptyListSource) Kind() string        { return "movie" }
func (emptyListSource) Fetch(string) ([]Item, error) { return nil, nil }

// A user adds their first film after an empty sync. The empty response must not
// have been cached, otherwise Radarr keeps reporting "no results" for the whole
// TTL and it looks like the service is broken.
func TestEmptyResultIsNotCached(t *testing.T) {
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"results":[{"id":791523,"title":"Wildwood","release_date":"2026-10-23"}]}`))
	}))
	defer stub.Close()

	tmdb := NewTMDBResolver("key", "")
	tmdb.base = stub.URL

	srv := newServer([]Source{emptyListSource{}}, tmdb, newTTLCache(60_000_000_000))
	handler := srv.routes()

	first := httptest.NewRecorder()
	handler.ServeHTTP(first, httptest.NewRequest(http.MethodGet, "/radarr/letterboxd/digital_dino/watchlist", nil))
	if strings.TrimSpace(first.Body.String()) != "[]" {
		t.Fatalf("empty list should marshal as [], got %q", first.Body.String())
	}

	cacheKey := "radarr/letterboxd/digital_dino/watchlist"
	if _, ok := srv.cache.Get(cacheKey); ok {
		t.Error("empty result was cached; a later non-empty list would be masked until the TTL expires")
	}
}

// /raw must render an empty source as [], not null.
func TestRawEmptyIsArray(t *testing.T) {
	srv := newServer([]Source{emptyListSource{}}, NewTMDBResolver("", ""), newTTLCache(0))
	rec := httptest.NewRecorder()
	srv.routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/raw/letterboxd/digital_dino/watchlist", nil))

	body := strings.TrimSpace(rec.Body.String())
	if body != "[]" {
		t.Errorf("want [] for an empty source, got %q", body)
	}
}

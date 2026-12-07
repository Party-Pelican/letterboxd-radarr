package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestTMDBResolver exercises the enrichment path without touching the real TMDB
// API: a stub server returns the same JSON shapes TMDB does.
func TestTMDBResolver(t *testing.T) {
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/search/movie":
			if r.URL.Query().Get("query") == "" {
				t.Error("search request carried no query")
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"results":[
				{"id":27205,"title":"Wrong Year Candidate","release_date":"1999-01-01"},
				{"id":603,"title":"The Matrix","release_date":"1999-03-31"}
			]}`))
		case r.URL.Path == "/movie/603":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"imdb_id":"tt0133093"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer stub.Close()

	res := NewTMDBResolver("test-key", "")
	res.base = stub.URL

	got := res.Resolve([]Item{{Title: "The Matrix", Year: 1999}})
	if len(got) != 1 {
		t.Fatalf("expected 1 resolved item, got %d", len(got))
	}
	if got[0].TMDBID != 603 {
		t.Errorf("tmdbId = %d, want 603 (exact year must win over first result)", got[0].TMDBID)
	}
	if got[0].IMDbID != "tt0133093" {
		t.Errorf("imdbId = %q, want tt0133093", got[0].IMDbID)
	}
}

// Unmatched films are dropped rather than failing the whole list.
func TestTMDBResolverDropsUnmatched(t *testing.T) {
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"results":[]}`))
	}))
	defer stub.Close()

	res := NewTMDBResolver("test-key", "")
	res.base = stub.URL

	got := res.Resolve([]Item{{Title: "Nonexistent Film", Year: 2020}})
	if len(got) != 0 {
		t.Errorf("expected unmatched item to be dropped, got %d items", len(got))
	}
}

func TestHandlerRejectsSonarrForMovies(t *testing.T) {
	srv := newServer([]Source{NewLetterboxd()}, NewTMDBResolver("key", ""), newTTLCache(0))
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/sonarr/letterboxd/alice/watchlist", nil)
	srv.routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", rec.Code)
	}
}

package main

import (
	"encoding/json"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// server wires sources + resolvers into HTTP handlers.
//
// URL shape, designed to be pasted straight into a Radarr/Sonarr Custom Lists
// entry:
//
//	/radarr/letterboxd/<user>/watchlist
//	/radarr/letterboxd/<user>/list/<slug>
//	/radarr/trakt/<user>/watchlist/movies
//	/sonarr/trakt/<user>/watchlist/shows
//
// Query parameters: ?limit=N, ?refresh=1 (bypass the cache)
type server struct {
	sources   map[string]Source
	tmdb      *tmdbResolver
	cache     *ttlCache
	logf      func(string, ...any)
	startedAt time.Time
}

func newServer(sources []Source, tmdb *tmdbResolver, cache *ttlCache) *server {
	m := make(map[string]Source, len(sources))
	for _, s := range sources {
		m[s.Name()] = s
	}
	return &server{sources: m, tmdb: tmdb, cache: cache, logf: log.Printf, startedAt: time.Now()}
}

func (s *server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", s.handleHealth)
	mux.HandleFunc("/raw/", s.handleRaw)
	mux.HandleFunc("/", s.handleList)
	return loggingMiddleware(mux, s.logf)
}

// handleRaw returns a source's items with no id enrichment. Useful for checking
// that a list URL is correct before wiring it into Radarr or Sonarr.
//
//	/raw/letterboxd/<user>/watchlist?limit=5
func (s *server) handleRaw(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/raw/")
	parts := strings.SplitN(strings.Trim(path, "/"), "/", 2)
	if len(parts) != 2 {
		writeError(w, http.StatusBadRequest, "expected /raw/{source}/{list path}")
		return
	}
	src, ok := s.sources[parts[0]]
	if !ok {
		writeError(w, http.StatusNotFound, "unknown source: "+parts[0])
		return
	}
	items, err := src.Fetch(parts[1])
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	// Marshal an empty list as [] rather than null, so "this list is empty"
	// reads differently from "the service returned nothing at all".
	if items == nil {
		items = []Item{}
	}
	if limit := parseLimit(r.URL.Query().Get("limit")); limit > 0 && len(items) > limit {
		items = items[:limit]
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":         "ok",
		"uptime_seconds": int(time.Since(s.startedAt).Seconds()),
		"sources":        s.listSources(),
		"tmdb_enabled":   s.tmdb != nil && s.tmdb.Enabled(),
	})
}

func (s *server) listSources() []map[string]string {
	out := make([]map[string]string, 0, len(s.sources))
	for _, src := range s.sources {
		out = append(out, map[string]string{"name": src.Name(), "media": src.Kind()})
	}
	return out
}

func (s *server) handleList(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeError(w, http.StatusMethodNotAllowed, "only GET is supported")
		return
	}

	path := strings.Trim(r.URL.Path, "/")
	if path == "" {
		writeJSON(w, http.StatusOK, map[string]any{
			"usage":   "/{radarr|sonarr}/{source}/{list path}",
			"sources": s.listSources(),
			"examples": []string{
				"/radarr/letterboxd/<user>/watchlist",
				"/radarr/letterboxd/<user>/list/<slug>",
				"/radarr/trakt/<user>/watchlist/movies",
				"/sonarr/trakt/<user>/watchlist/shows",
			},
		})
		return
	}

	parts := strings.SplitN(path, "/", 3)
	if len(parts) < 3 {
		writeError(w, http.StatusBadRequest, "expected /{radarr|sonarr}/{source}/{list path}")
		return
	}

	target, sourceName, rest := parts[0], parts[1], parts[2]
	if target != "radarr" && target != "sonarr" {
		writeError(w, http.StatusBadRequest, "target must be 'radarr' or 'sonarr'")
		return
	}

	src, ok := s.sources[sourceName]
	if !ok {
		writeError(w, http.StatusNotFound, "unknown source: "+sourceName)
		return
	}
	if target == "sonarr" && src.Kind() == "movie" {
		writeError(w, http.StatusBadRequest, sourceName+" serves movies only; use the trakt source for shows")
		return
	}
	if target == "radarr" && src.Kind() == "show" {
		writeError(w, http.StatusBadRequest, sourceName+" serves shows only")
		return
	}

	cacheKey := target + "/" + sourceName + "/" + rest
	if r.URL.Query().Get("refresh") != "1" {
		if body, ok := s.cache.Get(cacheKey); ok {
			w.Header().Set("X-Cache", "hit")
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(body)
			return
		}
	}

	items, err := src.Fetch(rest)
	if err != nil {
		s.logf("fetch %s/%s: %v", sourceName, rest, err)
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}

	// Movies need a TMDB id for Radarr; enrich only when we have a resolver.
	if target == "radarr" {
		if s.tmdb == nil || !s.tmdb.Enabled() {
			writeError(w, http.StatusFailedDependency,
				"TMDB_API_KEY (or TMDB_ACCESS_TOKEN) is required: Radarr Custom Lists need a tmdbId for every film")
			return
		}
		items = s.tmdb.Resolve(items)
	}

	// Drop entries missing the id the target needs; they cannot be imported.
	out := make([]Item, 0, len(items))
	for _, it := range items {
		if target == "radarr" && it.TMDBID == 0 {
			continue
		}
		if target == "sonarr" && it.TVDBID == 0 && it.IMDbID == "" {
			continue
		}
		out = append(out, it)
	}

	if limit := parseLimit(r.URL.Query().Get("limit")); limit > 0 && len(out) > limit {
		out = out[:limit]
	}

	// Radarr's Custom Lists parser deserialises into TMDB's own search-result
	// shape (MovieResultResource) and keeps items where `Id > 0` - it reads the
	// `id` field, not `tmdbId`. Sonarr's equivalent keys on the TVDB id. Emit
	// both the native field and the specific id so either parser is satisfied.
	var body []byte
	if target == "radarr" {
		rows := make([]radarrRow, 0, len(out))
		for _, it := range out {
			rows = append(rows, radarrRow{
				Title:       it.Title,
				ID:          it.TMDBID,
				TMDBID:      it.TMDBID,
				IMDbID:      it.IMDbID,
				Year:        it.Year,
				ReleaseDate: releaseDate(it.Year),
			})
		}
		body, err = json.Marshal(rows)
	} else {
		rows := make([]sonarrRow, 0, len(out))
		for _, it := range out {
			rows = append(rows, sonarrRow{
				Title:  it.Title,
				ID:     it.TVDBID,
				TVDBID: it.TVDBID,
				IMDbID: it.IMDbID,
				Year:   it.Year,
			})
		}
		body, err = json.Marshal(rows)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "encode: "+err.Error())
		return
	}

	// Never cache an empty result: the usual reason a list is empty is that the
	// user has not populated it yet, and caching that for 30 minutes means
	// Radarr's Test button keeps reporting "no results" after they fix it.
	if len(out) > 0 {
		s.cache.Put(cacheKey, body)
	}
	w.Header().Set("X-Cache", "miss")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
	s.logf("%s %s -> %d items", target, cacheKey, len(out))
}

func parseLimit(v string) int {
	if v == "" {
		return 0
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

// loggingMiddleware records method, path, status and duration.
func loggingMiddleware(next http.Handler, logf func(string, ...any)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		logf("%s %s %d %s", r.Method, r.URL.Path, rec.status, time.Since(start).Round(time.Millisecond))
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

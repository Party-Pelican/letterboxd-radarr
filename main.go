package main

import (
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"time"
)

func main() {
	log.SetFlags(log.LstdFlags | log.LUTC)

	port := envOr("PORT", "8667")

	// Distroless has no shell or curl, so the container healthcheck re-executes
	// this binary with --healthcheck and probes its own /healthz endpoint.
	if len(os.Args) > 1 && os.Args[1] == "--healthcheck" {
		client := &http.Client{Timeout: 4 * time.Second}
		resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%s/healthz", port))
		if err != nil {
			fmt.Fprintln(os.Stderr, "unhealthy:", err)
			os.Exit(1)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			fmt.Fprintln(os.Stderr, "unhealthy: status", resp.StatusCode)
			os.Exit(1)
		}
		os.Exit(0)
	}

	traktID := os.Getenv("TRAKT_CLIENT_ID")
	tmdbKey := os.Getenv("TMDB_API_KEY")
	tmdbToken := os.Getenv("TMDB_ACCESS_TOKEN")

	cacheTTL := 30 * time.Minute
	if v := os.Getenv("CACHE_TTL_MINUTES"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cacheTTL = time.Duration(n) * time.Minute
		}
	}

	sources := []Source{NewLetterboxd()}
	if traktID != "" {
		sources = append(sources, NewTrakt(traktID))
	}

	tmdb := NewTMDBResolver(tmdbKey, tmdbToken)
	if !tmdb.Enabled() {
		log.Printf("warning: no TMDB_API_KEY/TMDB_ACCESS_TOKEN set - /radarr endpoints will return 424 until one is configured")
	}
	if traktID == "" {
		log.Printf("note: no TRAKT_CLIENT_ID set - the trakt source (movies and shows) is unavailable")
	}

	srv := newServer(sources, tmdb, newTTLCache(cacheTTL))

	httpSrv := &http.Server{
		Addr:              ":" + port,
		Handler:           srv.routes(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      120 * time.Second,
		IdleTimeout:       90 * time.Second,
	}

	log.Printf("letterboxd-radarr listening on :%s (cache ttl %s)", port, cacheTTL)
	if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("server error: %v", err)
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

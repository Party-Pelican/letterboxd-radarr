package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// tmdbResolver maps "Title (Year)" to a TMDB id (and IMDb id when available).
//
// Radarr's Custom Lists provider keys on tmdbId, so films scraped from
// Letterboxd cannot be imported without this lookup. Set TMDB_API_KEY (v3) or
// TMDB_ACCESS_TOKEN (v4 read token); without one, movie lists are rejected with
// a clear error instead of silently returning unusable entries.
type tmdbResolver struct {
	apiKey    string
	bearer    string
	base      string
	mu        sync.Mutex
	cache     map[string]cachedIDs
	ttl       time.Duration
	sem       chan struct{} // caps concurrent TMDB calls
	userAgent string
}

type cachedIDs struct {
	ids Item
	at  time.Time
}

func NewTMDBResolver(apiKey, bearer string) *tmdbResolver {
	return &tmdbResolver{
		apiKey: apiKey,
		bearer: bearer,
		base:   "https://api.themoviedb.org/3",
		cache:  make(map[string]cachedIDs),
		ttl:    14 * 24 * time.Hour,
		sem:    make(chan struct{}, 6),
	}
}

func (t *tmdbResolver) Enabled() bool { return t.apiKey != "" || t.bearer != "" }

// Resolve fills TMDBID and IMDbID on every item that lacks one. Failures are
// per-item: an unmatched film is dropped rather than failing the whole list,
// because one obscure short shouldn't break a 400-film import.
func (t *tmdbResolver) Resolve(items []Item) []Item {
	if !t.Enabled() {
		return items
	}

	var wg sync.WaitGroup
	var mu sync.Mutex
	out := make([]Item, 0, len(items))

	for _, it := range items {
		// Items that already carry a TMDB id (Trakt supplies them) need no
		// lookup - re-resolving them wastes API calls and would drop the item
		// entirely if the lookup happened to fail.
		if it.TMDBID != 0 {
			out = append(out, it)
			continue
		}
		wg.Add(1)
		go func(it Item) {
			defer wg.Done()
			if ids, ok := t.lookup(it); ok {
				it.TMDBID = ids.TMDBID
				it.IMDbID = ids.IMDbID
				mu.Lock()
				out = append(out, it)
				mu.Unlock()
			}
		}(it)
	}
	wg.Wait()
	return out
}

func (t *tmdbResolver) lookup(it Item) (Item, bool) {
	key := strings.ToLower(fmt.Sprintf("%s|%d", it.Title, it.Year))

	t.mu.Lock()
	if c, ok := t.cache[key]; ok && time.Since(c.at) < t.ttl {
		t.mu.Unlock()
		return c.ids, c.ids.TMDBID != 0
	}
	t.mu.Unlock()

	t.sem <- struct{}{}
	defer func() { <-t.sem }()

	ids, ok := t.search(it)
	if !ok {
		return Item{}, false
	}

	t.mu.Lock()
	t.cache[key] = cachedIDs{ids: ids, at: time.Now()}
	t.mu.Unlock()
	return ids, true
}

func (t *tmdbResolver) search(it Item) (Item, bool) {
	q := url.Values{}
	q.Set("query", it.Title)
	if it.Year > 0 {
		q.Set("year", strconv.Itoa(it.Year))
	}

	var endpoint string
	if t.bearer != "" {
		endpoint = t.base + "/search/movie?" + q.Encode()
	} else {
		q.Set("api_key", t.apiKey)
		endpoint = t.base + "/search/movie?" + q.Encode()
	}

	headers := map[string]string{}
	if t.bearer != "" {
		headers["Authorization"] = "Bearer " + t.bearer
	}

	code, body, err := get(endpoint, headers)
	if err != nil || code != 200 {
		return Item{}, false
	}

	var res struct {
		Results []struct {
			ID          int    `json:"id"`
			Title       string `json:"title"`
			ReleaseDate string `json:"release_date"`
		} `json:"results"`
	}
	if err := json.Unmarshal(body, &res); err != nil || len(res.Results) == 0 {
		return Item{}, false
	}

	best := res.Results[0]
	bestScore := scoreCandidate(best.Title, best.ReleaseDate, it)
	for _, r := range res.Results[1:] {
		if s := scoreCandidate(r.Title, r.ReleaseDate, it); s > bestScore {
			best, bestScore = r, s
		}
	}

	out := Item{Title: best.Title, TMDBID: best.ID}
	out.IMDbID = t.imdbID(best.ID, headers)
	return out, true
}

// scoreCandidate ranks a TMDB search result against what Letterboxd gave us.
// Exact title beats a year match, because remakes share titles far more often
// than they share release years - and two candidates can both carry the year.
func scoreCandidate(title, releaseDate string, want Item) int {
	score := 0
	if strings.EqualFold(strings.TrimSpace(title), strings.TrimSpace(want.Title)) {
		score += 2
	}
	if want.Year > 0 && strings.HasPrefix(releaseDate, strconv.Itoa(want.Year)) {
		score++
	}
	return score
}

// imdbID is a best-effort enrichment; failure is not an error.
func (t *tmdbResolver) imdbID(tmdbID int, headers map[string]string) string {
	q := url.Values{}
	if t.bearer == "" {
		q.Set("api_key", t.apiKey)
	}
	endpoint := fmt.Sprintf("%s/movie/%d?%s", t.base, tmdbID, q.Encode())
	code, body, err := get(endpoint, headers)
	if err != nil || code != 200 {
		return ""
	}
	var d struct {
		IMDbID string `json:"imdb_id"`
	}
	if json.Unmarshal(body, &d) != nil {
		return ""
	}
	return d.IMDbID
}

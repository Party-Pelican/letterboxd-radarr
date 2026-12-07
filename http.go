package main

import (
	"fmt"
	"io"
	"net/http"
	"time"
)

const userAgent = "letterboxd-radarr/1.0 (+https://github.com/Party-Pelican/letterboxd-radarr)"

// httpClient is shared by every source. Timeouts are deliberately generous:
// Letterboxd is slow and Trakt occasionally is too, but a hung request must
// never wedge the Radarr sync.
var httpClient = &http.Client{
	Timeout: 45 * time.Second,
	Transport: &http.Transport{
		MaxIdleConns:        16,
		MaxIdleConnsPerHost: 4,
		IdleConnTimeout:     90 * time.Second,
	},
}

// get fetches a URL with our UA and any extra headers, returning status+body.
func get(url string, headers map[string]string) (int, []byte, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "text/html,application/json;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "en-US,en;q=0.9")
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()

	// Cap the body: a list page is ~150 KB, and nothing we parse is bigger.
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return resp.StatusCode, nil, err
	}
	return resp.StatusCode, body, nil
}

func statusError(what string, code int) error {
	switch code {
	case http.StatusNotFound:
		return fmt.Errorf("%s: not found (404) - check the username or list slug", what)
	case http.StatusForbidden, http.StatusTooManyRequests:
		return fmt.Errorf("%s: blocked or rate limited (%d) - back off and retry later", what, code)
	default:
		return fmt.Errorf("%s: unexpected status %d", what, code)
	}
}

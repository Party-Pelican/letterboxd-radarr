package main

import "fmt"

// radarrRow mirrors the fields Radarr's Custom Lists parser actually reads.
//
// Radarr deserialises the response into TMDb's MovieResultResource and keeps
// only entries where Id > 0, then sets TmdbId = Id. So the field Radarr obeys is
// `id` - a response carrying only `tmdbId` parses as "no results returned".
// `tmdbId` is kept alongside for anything else that reads this endpoint.
type radarrRow struct {
	Title       string `json:"title"`
	ID          int    `json:"id"`
	TMDBID      int    `json:"tmdbId"`
	IMDbID      string `json:"imdbId,omitempty"`
	Year        int    `json:"year,omitempty"`
	ReleaseDate string `json:"release_date,omitempty"`
}

// sonarrRow is the equivalent for Sonarr, which keys on the TVDB id.
type sonarrRow struct {
	Title  string `json:"title"`
	ID     int    `json:"id"`
	TVDBID int    `json:"tvdbId"`
	IMDbID string `json:"imdbId,omitempty"`
	Year   int    `json:"year,omitempty"`
}

// releaseDate synthesises the YYYY-01-01 form Radarr expects in `release_date`.
// Radarr only reads the year from it, but the field must parse as a date.
func releaseDate(year int) string {
	if year == 0 {
		return ""
	}
	return fmt.Sprintf("%04d-01-01", year)
}

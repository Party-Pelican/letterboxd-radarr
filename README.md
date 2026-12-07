# letterboxd-radarr

A small, self-hostable service that exposes **Letterboxd** and **Trakt** lists in the
JSON shape **Radarr** and **Sonarr** expect from a *Custom List*, so a film
watchlist becomes an import list with no third-party bridge in the middle.

Written in Go, single static binary, no dependencies outside the standard library.

## Why this exists

Radarr has no built-in Letterboxd provider (upstream request:
[Radarr#11053](https://github.com/Radarr/Radarr/issues/11053)). The usual workaround
is a hosted converter, which sleeps on free tiers and times out mid-sync. This does
the same job locally, on your own network, with a cache in front of it.

There is no plugin system for Radarr/Sonarr import lists — a "provider" is really
just an HTTP endpoint that returns a JSON array of media items. That is all this is.

## What it serves

Every endpoint returns a JSON array suitable for a Custom List.

Movies → Radarr:

```
GET /radarr/letterboxd/<user>/watchlist
GET /radarr/letterboxd/<user>/list/<slug>
GET /radarr/letterboxd/<user>/films
GET /radarr/letterboxd/<user>/reviews
GET /radarr/trakt/<user>/watchlist/movies
GET /radarr/trakt/<user>/list/<slug>/movies
```

Shows → Sonarr:

```
GET /sonarr/trakt/<user>/watchlist/shows
GET /sonarr/trakt/<user>/list/<slug>/shows
```

Debug / verification:

```
GET /healthz
GET /raw/<source>/<path>?limit=5     # parsed items with no id enrichment
```

Query parameters:

- `?limit=N` — return at most N entries
- `?refresh=1` — bypass the cache for this request

### Letterboxd has no television

Letterboxd is a film site. `/sonarr/letterboxd/...` returns `400` on purpose rather
than an empty list that looks like a bug. Shows come from the **trakt** source, which
serves both media types and supplies TVDB ids.

## Configuration

| Variable | Required | Purpose |
|---|---|---|
| `PORT` | no (default `8667`) | Listen port |
| `TMDB_API_KEY` | for Letterboxd → Radarr | [TMDB v3 key](https://www.themoviedb.org/settings/api), free |
| `TMDB_ACCESS_TOKEN` | alternative | TMDB v4 read token instead of the v3 key |
| `TRAKT_CLIENT_ID` | for Trakt / shows | Trakt app client id, free |
| `CACHE_TTL_MINUTES` | no (default `30`) | How long a rendered list is reused |

**Why TMDB is required for films:** Radarr's Custom Lists provider keys on `tmdbId`.
Letterboxd gives you a title and a year, nothing more, so each film is looked up
against TMDB and matched by title and release year. Without a key the endpoint
returns `424 Failed Dependency` with an explanation, rather than a list Radarr
silently ignores.

Unmatched films are dropped individually — one obscure short does not break a
400-film import.

## Deploy with Portainer

1. **Stacks → Add stack**, name it `letterboxd-radarr`, and paste this:

```yaml
services:
  letterboxd-radarr:
    image: ghcr.io/party-pelican/letterboxd-radarr:latest
    container_name: letterboxd-radarr
    restart: unless-stopped
    environment:
      PORT: "8667"
      TMDB_API_KEY: ${TMDB_API_KEY}
      TRAKT_CLIENT_ID: ${TRAKT_CLIENT_ID}
    ports:
      - "8667:8667"
    healthcheck:
      test: ["CMD", "/letterboxd-radarr", "--healthcheck"]
      interval: 60s
      timeout: 5s
      retries: 3
      start_period: 10s
```

2. Add the two secrets in Portainer's **Environment variables** panel for the stack
   (not in the compose text, so they are not committed anywhere).
3. Deploy, then confirm:

```
curl http://<host>:8667/healthz
{"status":"ok","sources":[...],"tmdb_enabled":true}
```

4. Check the actual list before wiring it into Radarr:

```
curl "http://<host>:8667/raw/letterboxd/<your-user>/watchlist?limit=5"
```

If that returns titles and years, the scrape works. Then:

```
curl "http://<host>:8667/radarr/letterboxd/<your-user>/watchlist?limit=3"
```

That should now include `tmdbId` and `imdbId` on each item.

## Wire it into Radarr

1. **Settings → Import Lists → + → Custom Lists**
2. **List URL:** `http://<host>:8667/radarr/letterboxd/<your-user>/watchlist`
3. Set **Quality Profile**, **Root Folder**, **Minimum Availability**
4. Enable **Monitor** and **Search on Add**
5. **Test**, then **Save**

For Sonarr, same flow with a Trakt URL and the **Sonarr** URL shape
(`/sonarr/trakt/.../shows`).

Radarr polls import lists roughly every 15 minutes; the service caches for 30 by
default so Letterboxd sees at most two requests per hour per list.

## Build and run locally

```sh
go test ./...          # unit tests, no network required
go build -o lbradarr .
TMDB_API_KEY=xxx PORT=8667 ./lbradarr
```

Docker:

```sh
docker build -t letterboxd-radarr .
docker run --rm -p 8667:8667 -e TMDB_API_KEY=xxx letterboxd-radarr
```

## Design notes

- **One scrape, paginated.** Letterboxd returns 28 films per page; the service walks
  pages until the pagination marker disappears, capped at 40 pages as a runaway guard.
- **Current markup, with a fallback.** Letterboxd's list pages now emit
  `data-item-name` / `data-item-link` on the `LazyPoster` component. Older bridges
  look for `data-film-slug` and now return nothing. Both are parsed; the fixture test
  in `testdata/` fails loudly if Letterboxd changes the shape again.
- **Match scoring, not first-hit.** When TMDB returns several candidates, an exact
  title match outweighs a year match, because remakes share titles far more often
  than they share years.
- **Cache in front of Letterboxd.** Radarr's polling cadence would otherwise mean
  constant scrapes; the TTL keeps us polite and keeps syncs fast.

## Caveats

- **Cloudflare.** Letterboxd sits behind Cloudflare and blocks aggressive or
  unusual request patterns. A single service fetching a couple of lists per hour is
  fine; scraping in a loop will get throttled or blocked. The cache exists to keep
  you well inside that line.
- **Scraping is inherently fragile.** This parses HTML that Letterboxd can change
  without notice. That is also why it is not built into Radarr.
- **Letterboxd's terms.** This reads public pages you could open in a browser, at
  human-ish rates, and caches the results. Do not use it to build a public index or
  a bulk dataset.
- **Trakt pagination.** The Trakt source requests 100 items per call and does not
  walk pages yet; watchlists longer than 100 entries need a follow-up change.

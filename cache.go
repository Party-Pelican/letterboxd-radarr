package main

import (
	"sync"
	"time"
)

// ttlCache keeps rendered list results so Radarr's repeated 15-minute syncs do
// not re-scrape Letterboxd every cycle. Letterboxd is the thing we are being
// polite to here, not Radarr.
type ttlCache struct {
	mu    sync.Mutex
	items map[string]entry
	ttl   time.Duration
}

type entry struct {
	body []byte
	at   time.Time
}

func newTTLCache(ttl time.Duration) *ttlCache {
	return &ttlCache{items: make(map[string]entry), ttl: ttl}
}

func (c *ttlCache) Get(key string) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.items[key]
	if !ok || c.ttl <= 0 || time.Since(e.at) > c.ttl {
		return nil, false
	}
	return e.body, true
}

func (c *ttlCache) Put(key string, body []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	// Opportunistic eviction; the map only ever holds a handful of list keys.
	for k, e := range c.items {
		if time.Since(e.at) > c.ttl {
			delete(c.items, k)
		}
	}
	c.items[key] = entry{body: body, at: time.Now()}
}

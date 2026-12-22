package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// Reads come from a local copy of your activities that never expires: Strava allows 100 reads
// per 15 minutes. `strava sync` adds what started after the newest cached activity; --all
// relists everything, for edits and deletions made in the app.
// ponytail: one JSON file rewritten per change; a few thousand activities stay well under a MB.
var cachePath = func() string {
	d, _ := os.UserCacheDir()
	return filepath.Join(d, "strava", "activities.json")
}()

type Cache struct {
	Activities map[int64]*Activity `json:"activities"`
}

func loadCache() *Cache {
	c := &Cache{Activities: map[int64]*Activity{}}
	b, err := os.ReadFile(cachePath)
	if os.IsNotExist(err) {
		return c
	}
	if err != nil {
		log.Fatal(err)
	}
	if err := json.Unmarshal(b, c); err != nil {
		log.Fatalf("%s: %v (delete it and run `strava sync`)", cachePath, err)
	}
	return c
}

func (c *Cache) save() {
	b, _ := json.Marshal(c)
	if err := os.MkdirAll(filepath.Dir(cachePath), 0o700); err != nil {
		log.Fatal(err)
	}
	tmp := cachePath + ".tmp" // write then rename, so an interrupted save never leaves half a file
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		log.Fatal(err)
	}
	if err := os.Rename(tmp, cachePath); err != nil {
		log.Fatal(err)
	}
}

func (c *Cache) put(a Activity) { c.Activities[a.ID] = &a }

// since returns cached activities starting at local time t or later, oldest first.
func (c *Cache) since(t time.Time) []Activity {
	from := t.Format("2006-01-02T15:04:05")
	var out []Activity
	for _, a := range c.Activities {
		if a.StartLocal >= from {
			out = append(out, *a)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].StartLocal < out[j].StartLocal })
	return out
}

// newest is the UTC start of the latest cached activity; zero when the cache is empty.
func (c *Cache) newest() time.Time {
	var t time.Time
	for _, a := range c.Activities {
		if s, err := time.Parse(time.RFC3339, a.StartDate); err == nil && s.After(t) {
			t = s
		}
	}
	return t
}

// sync fetches activities that started after the newest cached one, plus the description of each
// session-type activity, which only the per-activity call returns. all=true relists everything
// (about 1 call per 200 activities), dropping deleted ones and refreshing names, times and
// distances; cached descriptions are kept, since the CLI writes them itself.
func sync(all bool) *Cache {
	old := loadCache()
	c, after := old, old.newest()
	if all {
		c, after = &Cache{Activities: map[int64]*Activity{}}, time.Time{}
	}
	added := 0
	for _, a := range activitiesAfter(after) {
		if old := old.Activities[a.ID]; old != nil {
			a.Description, a.Detailed = old.Description, old.Detailed
		} else {
			added++
		}
		if pullSports[a.SportType] && !a.Detailed {
			a.Description, a.Detailed = getActivity(a.ID).Description, true
		}
		c.put(a)
		c.save() // after each one, so a rate-limit wait or ^C keeps what was fetched
	}
	c.save()
	fmt.Fprintf(os.Stderr, "cache: %d new, %d total\n", added, len(c.Activities))
	return c
}

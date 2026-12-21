package main

import (
	"path/filepath"
	"testing"
	"time"
)

func TestCacheRoundTrip(t *testing.T) {
	cachePath = filepath.Join(t.TempDir(), "activities.json")
	c := loadCache()
	if len(c.Activities) != 0 || !c.newest().IsZero() {
		t.Fatal("missing cache file should load empty")
	}
	c.put(Activity{ID: 1, SportType: "Yoga", StartDate: "2026-10-08T19:30:00Z", StartLocal: "2026-10-08T20:30:00Z"})
	c.put(Activity{ID: 2, SportType: "Run", StartDate: "2026-12-20T07:31:00Z", StartLocal: "2026-12-20T08:31:00Z", Description: "x", Detailed: true})
	c.save()
	c = loadCache()
	if got := c.newest().Format(time.RFC3339); got != "2026-12-20T07:31:00Z" {
		t.Errorf("newest = %s", got)
	}
	from := time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local)
	if got := c.since(from); len(got) != 1 || got[0].ID != 2 || !got[0].Detailed {
		t.Errorf("since = %+v", got)
	}
	if got := c.since(time.Time{}); len(got) != 2 || got[0].ID != 1 {
		t.Errorf("since(zero) not oldest first: %+v", got)
	}
}

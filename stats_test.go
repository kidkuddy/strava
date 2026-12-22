package main

import (
	"testing"
	"time"
)

func TestRecordsAndStats(t *testing.T) {
	c := &Cache{Activities: map[int64]*Activity{}}
	c.put(Activity{ID: 1, SportType: "Run", StartLocal: "2026-12-13T09:04:00Z", Elapsed: 6120, Distance: 21100, Elevation: 120})
	c.put(Activity{ID: 2, SportType: "WeightTraining", StartLocal: "2026-12-18T11:46:00Z", Elapsed: 2340,
		Description: "felt ok\n\nBEGIN SETS\nRow = ROW_GENERIC: 40kg x10, 50kg x8\nLeg raises = LEG_RAISE_PARALLEL_BARS: x20\nEND SETS"})
	c.put(Activity{ID: 3, SportType: "WeightTraining", StartLocal: "2026-12-21T19:00:00Z", Elapsed: 1800,
		Description: "BEGIN SETS\nRow = ROW_GENERIC: 60kg x5\nDips = BODY_WEIGHT_DIP: x10\nRow = ROW_GENERIC: x1\nEND SETS"}) // superset: Row twice

	all := records(c, filter{until: time.Now().AddDate(1, 0, 0)})
	if len(all) != 3 || all[1].Note != "felt ok" || all[1].Sets != 3 || all[1].Reps != 38 || all[1].VolumeKg != 800 {
		t.Fatalf("records = %+v", all)
	}
	gym := records(c, filter{until: time.Now().AddDate(1, 0, 0), sports: map[string]bool{"weighttraining": true}})
	if len(gym) != 2 {
		t.Errorf("sport filter: %d records", len(gym))
	}

	ex := stats(all, "exercise")
	if ex[0].Key != "ROW_GENERIC" || ex[0].Activities != 2 || ex[0].Sets != 4 || ex[0].VolumeKg != 1100 || ex[0].MaxWeightKg != 60 ||
		ex[0].First != "2026-12-18" || ex[0].Last != "2026-12-21" {
		t.Errorf("by exercise = %+v", ex)
	}
	wk := stats(all, "week")
	if len(wk) != 3 || wk[0].Key != "2026-W50" || wk[0].DistanceKm != 21.1 || wk[2].Key != "2026-W52" {
		t.Errorf("by week = %+v", wk)
	}
	if m := stats(all, "month"); len(m) != 1 || m[0].Activities != 3 || m[0].Minutes != 171 || m[0].VolumeKg != 1100 || m[0].Sets != 6 {
		t.Errorf("by month = %+v", m)
	}
}

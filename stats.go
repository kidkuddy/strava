package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"sort"
	"strings"
	"time"
)

// Record is one activity as `strava activities --json` prints it: everything the cache holds,
// with the sets parsed out of the description for weights sessions.
type Record struct {
	ID         int64         `json:"id"`
	Name       string        `json:"name"`
	Sport      string        `json:"sport"`
	Start      string        `json:"start"` // local time, 2006-01-02T15:04:05
	ElapsedMin float64       `json:"elapsed_min"`
	MovingMin  float64       `json:"moving_min"`
	DistanceKm float64       `json:"distance_km,omitempty"`
	ElevationM float64       `json:"elevation_m,omitempty"`
	AvgHR      float64       `json:"avg_hr,omitempty"`
	MaxHR      float64       `json:"max_hr,omitempty"`
	Visibility string        `json:"visibility"`
	Note       string        `json:"note,omitempty"`
	Exercises  []ExerciseOut `json:"exercises,omitempty"`
	Sets       int           `json:"sets,omitempty"`
	Reps       int           `json:"reps,omitempty"`
	VolumeKg   float64       `json:"volume_kg,omitempty"`
	URL        string        `json:"url"`
}

type ExerciseOut struct {
	Name string   `json:"name"`
	Type string   `json:"type"` // Strava exercise type, e.g. PEC_DECK_BUTTERFLY
	Sets []SetOut `json:"sets"`
}

type SetOut struct {
	WeightKg  float64 `json:"weight_kg,omitempty"`
	Reps      int     `json:"reps,omitempty"`
	DurationS int     `json:"duration_s,omitempty"`
	DistanceM int     `json:"distance_m,omitempty"`
	Note      string  `json:"note,omitempty"`
}

// Row is one group in `strava stats`.
type Row struct {
	Key         string  `json:"key"` // 2026-W51, 2026-12, 2026, a sport, or an exercise type
	Activities  int     `json:"activities"`
	Minutes     float64 `json:"minutes"`
	DistanceKm  float64 `json:"distance_km"`
	ElevationM  float64 `json:"elevation_m"`
	Sets        int     `json:"sets"`
	Reps        int     `json:"reps"`
	VolumeKg    float64 `json:"volume_kg"`
	MaxWeightKg float64 `json:"max_weight_kg,omitempty"` // exercise grouping only
	First       string  `json:"first"`                   // date of the first and last activity in the group
	Last        string  `json:"last"`
}

type filter struct {
	since, until time.Time
	sports       map[string]bool
	json         bool
}

// parseFilter reads --since, --until, --sport and --json; extra flags are added by the caller.
func parseFilter(name string, args []string, extra func(*flag.FlagSet)) filter {
	fs := flag.NewFlagSet(name, flag.ExitOnError)
	since := fs.String("since", "", "first day, YYYY-MM-DD (default: everything)")
	until := fs.String("until", "", "last day, YYYY-MM-DD, inclusive (default: today)")
	sport := fs.String("sport", "", "comma-separated Strava sport types, e.g. Run,TrailRun or WeightTraining")
	asJSON := fs.Bool("json", false, "print JSON")
	if extra != nil {
		extra(fs)
	}
	fs.Parse(args)
	f := filter{json: *asJSON, until: time.Now().AddDate(100, 0, 0)}
	day := func(s string) time.Time {
		t, err := time.ParseInLocation("2006-01-02", s, time.Local)
		if err != nil {
			log.Fatalf("%s: bad date %q, use YYYY-MM-DD", name, s)
		}
		return t
	}
	if *since != "" {
		f.since = day(*since)
	}
	if *until != "" {
		f.until = day(*until).AddDate(0, 0, 1)
	}
	if *sport != "" {
		f.sports = map[string]bool{}
		for _, s := range strings.Split(*sport, ",") {
			f.sports[strings.ToLower(strings.TrimSpace(s))] = true
		}
	}
	return f
}

// records turns the cached activities matching f into Records, oldest first.
func records(c *Cache, f filter) []Record {
	if len(c.Activities) == 0 {
		log.Fatal("the cache is empty: run `strava sync` first")
	}
	var out []Record
	until := f.until.Format("2006-01-02T15:04:05")
	for _, a := range c.since(f.since) {
		if a.StartLocal >= until || f.sports != nil && !f.sports[strings.ToLower(a.SportType)] {
			continue
		}
		r := Record{ID: a.ID, Name: a.Name, Sport: a.SportType, Start: strings.TrimSuffix(a.StartLocal, "Z"),
			ElapsedMin: round(float64(a.Elapsed)/60, 1), MovingMin: round(float64(a.MovingTime)/60, 1),
			DistanceKm: round(a.Distance/1000, 2), ElevationM: round(a.Elevation, 0), AvgHR: a.AvgHR, MaxHR: a.MaxHR,
			Visibility: a.Visibility, Note: strings.TrimSpace(a.Description),
			URL: fmt.Sprintf("https://www.strava.com/activities/%d", a.ID)}
		if note, exercises, err := ParseDescription(a.Description); err != nil {
			fmt.Fprintf(os.Stderr, "activity %d: %v (sets left out)\n", a.ID, err)
		} else {
			r.Note = note
			for _, ex := range exercises {
				eo := ExerciseOut{Name: ex.Name, Type: ex.Type}
				for _, s := range ex.Sets {
					eo.Sets = append(eo.Sets, SetOut{s.Weight, s.Reps, s.Duration, s.Distance, s.Note})
					r.Sets++
					r.Reps += s.Reps
					r.VolumeKg += s.Weight * float64(s.Reps)
				}
				r.Exercises = append(r.Exercises, eo)
			}
		}
		out = append(out, r)
	}
	return out
}

func round(x float64, digits int) float64 {
	p := 1.0
	for range digits {
		p *= 10
	}
	return float64(int64(x*p+0.5)) / p
}

// stats groups records by week, month, year, sport or exercise.
func stats(rs []Record, by string) []Row {
	rows := map[string]*Row{}
	add := func(key, day string) *Row {
		r := rows[key]
		if r == nil {
			r = &Row{Key: key, First: day}
			rows[key] = r
		}
		r.Last = day // records come oldest first
		return r
	}
	for _, rec := range rs {
		day := rec.Start[:10]
		if by == "exercise" {
			counted := map[string]bool{} // a superset lists the same exercise twice in one session
			for _, ex := range rec.Exercises {
				r := add(ex.Type, day)
				if !counted[ex.Type] {
					counted[ex.Type] = true
					r.Activities++
				}
				for _, s := range ex.Sets {
					r.Sets++
					r.Reps += s.Reps
					r.VolumeKg += s.WeightKg * float64(s.Reps)
					r.MaxWeightKg = max(r.MaxWeightKg, s.WeightKg)
				}
			}
			continue
		}
		t, _ := time.Parse("2006-01-02T15:04:05", rec.Start)
		key := map[string]string{"month": day[:7], "year": day[:4], "sport": rec.Sport}[by]
		if by == "week" {
			y, w := t.ISOWeek()
			key = fmt.Sprintf("%d-W%02d", y, w)
		}
		r := add(key, day)
		r.Activities++
		r.Minutes += rec.ElapsedMin
		r.DistanceKm += rec.DistanceKm
		r.ElevationM += rec.ElevationM
		r.Sets += rec.Sets
		r.Reps += rec.Reps
		r.VolumeKg += rec.VolumeKg
	}
	var out []Row
	for _, r := range rows {
		r.Minutes, r.DistanceKm, r.VolumeKg = round(r.Minutes, 0), round(r.DistanceKm, 1), round(r.VolumeKg, 0)
		out = append(out, *r)
	}
	sort.Slice(out, func(i, j int) bool {
		if by == "sport" || by == "exercise" { // biggest first
			return out[i].Activities > out[j].Activities
		}
		return out[i].Key < out[j].Key
	})
	return out
}

func printJSON(v any) {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	enc.Encode(v)
}

func activitiesCmd(args []string) {
	f := parseFilter("activities", args, nil)
	rs := records(loadCache(), f)
	if f.json {
		printJSON(rs)
		return
	}
	for _, r := range rs {
		extra := ""
		if r.DistanceKm > 0 {
			extra = fmt.Sprintf("%.1f km", r.DistanceKm)
		}
		if r.Sets > 0 {
			extra = fmt.Sprintf("%d sets, %.0f kg", r.Sets, r.VolumeKg)
		}
		fmt.Printf("%s  %-15s %4.0f min  %-16s %s\n", strings.Replace(r.Start[:16], "T", " ", 1), r.Sport, r.ElapsedMin, extra, r.Name)
	}
}

func statsCmd(args []string) {
	var by *string
	f := parseFilter("stats", args, func(fs *flag.FlagSet) {
		by = fs.String("by", "month", "group by week, month, year, sport or exercise")
	})
	switch *by {
	case "week", "month", "year", "sport", "exercise":
	default:
		log.Fatalf("stats: --by must be week, month, year, sport or exercise, not %q", *by)
	}
	rows := stats(records(loadCache(), f), *by)
	if f.json {
		printJSON(rows)
		return
	}
	if *by == "exercise" {
		fmt.Printf("%-36s %8s %6s %6s %10s %8s\n", "exercise", "sessions", "sets", "reps", "volume kg", "max kg")
		for _, r := range rows {
			fmt.Printf("%-36s %8d %6d %6d %10.0f %8.4g\n", r.Key, r.Activities, r.Sets, r.Reps, r.VolumeKg, r.MaxWeightKg)
		}
		return
	}
	fmt.Printf("%-16s %10s %8s %8s %10s %6s %10s\n", *by, "activities", "hours", "km", "elev m", "sets", "volume kg")
	for _, r := range rows {
		fmt.Printf("%-16s %10d %8.1f %8.1f %10.0f %6d %10.0f\n", r.Key, r.Activities, r.Minutes/60, r.DistanceKm, r.ElevationM, r.Sets, r.VolumeKg)
	}
}

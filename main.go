// Command strava logs gym sessions to Strava with their exercise list, sets, reps and weights.
//
//	strava auth                one-time browser approval
//	strava ls [word]           your gym's exercise names (gym.txt)
//	strava ls --all [word]     every exercise Strava knows
//	strava show FILE           parse a session file and print what would be uploaded
//	strava log FILE...         upload session files to Strava, skipping ones already there
//	strava describe FILE...    rewrite the description (note + BEGIN SETS block) of uploaded sessions
//	strava pull DATE DIR       rebuild session files in DIR from Strava descriptions since DATE
//	strava recent [DATE]       list cached activities since DATE (default: last 30 days)
//	strava sync [--all]        cache activities added since the newest cached one (--all: relist everything)
//	strava activities [...]    every cached activity, with parsed sets; --json for programs
//	strava stats --by KEY      totals by week, month, year, sport or exercise; --json for programs
//
// Reads come from a cache that never expires (cache.go); log and describe sync it first.
//
// Secrets live in ~/.config/strava/: app.json {"client_id", "client_secret"} from
// https://www.strava.com/settings/api (Authorization Callback Domain: localhost), and tokens.json.
package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Who sees uploaded sessions: everyone, followers_only or only_me.
const visibility = "everyone"

const usage = `usage:
  strava auth                one-time browser approval
  strava ls [word]           your gym's exercise names
  strava ls --all [word]     every exercise Strava knows
  strava show FILE           print what would be uploaded
  strava log FILE...         upload sessions to Strava, skipping ones already there
  strava describe FILE...    rewrite the Strava description of sessions already uploaded
  strava pull DATE DIR       rebuild session files from Strava descriptions since DATE
  strava recent [DATE]       list cached activities since DATE (YYYY-MM-DD, default 30 days)
  strava sync [--all]        cache activities added since the last sync (--all: relist everything)
  strava activities [--since DATE] [--until DATE] [--sport A,B] [--json]
                             every cached activity, with sets for weights sessions
  strava stats --by week|month|year|sport|exercise [--since] [--until] [--sport] [--json]
                             totals: activities, time, km, elevation, sets, reps, volume`

func main() {
	log.SetFlags(0)
	args := append(os.Args[1:], "", "", "")
	switch args[0] {
	case "auth":
		auth()
	case "ls":
		if args[1] == "--all" {
			lsAll(args[2])
		} else {
			lsGym(args[1])
		}
	case "show":
		show(load(args[1]))
	case "log":
		if len(os.Args) < 3 {
			log.Fatal(usage)
		}
		logSessions(os.Args[2:])
	case "describe":
		if len(os.Args) < 3 {
			log.Fatal(usage)
		}
		describe(os.Args[2:])
	case "pull":
		if args[1] == "" || args[2] == "" {
			log.Fatal(usage)
		}
		since, err := time.ParseInLocation("2006-01-02", args[1], time.Local)
		if err != nil {
			log.Fatal(err)
		}
		pull(since, args[2]) // from the cache: run `strava sync` first for the newest activities
	case "activities":
		activitiesCmd(os.Args[2:])
	case "stats":
		statsCmd(os.Args[2:])
	case "sync":
		sync(args[1] == "--all")
	case "recent":
		since := time.Now().AddDate(0, 0, -30)
		if args[1] != "" {
			var err error
			if since, err = time.ParseInLocation("2006-01-02", args[1], time.Local); err != nil {
				log.Fatal(err)
			}
		}
		c := loadCache()
		if len(c.Activities) == 0 {
			log.Fatal("the cache is empty: run `strava sync` first")
		}
		for _, a := range c.since(since) {
			fmt.Printf("%s  %-15s %4d min  %-13s %d  %s\n", strings.Replace(a.StartLocal[:16], "T", " ", 1),
				a.SportType, a.Elapsed/60, a.Visibility, a.ID, a.Name)
		}
	default:
		log.Fatal(usage)
	}
}

// logSessions uploads session files, skipping any already on Strava: the API can't delete duplicates.
func logSessions(paths []string) {
	sessions, first := loadAll(paths) // parse everything first, so a bad file stops the run before any upload
	posted, c := postedSince(first)
	for _, s := range sessions {
		show(s)
		k := s.key()
		if id := posted[k]; id != 0 {
			fmt.Printf("already on Strava: https://www.strava.com/activities/%d\n", id)
			continue
		}
		if s.IsClass() {
			posted[k] = create(s, visibility)
		} else {
			b, _ := json.Marshal(s.Workout())
			posted[k] = upload(b, s.Title, s.Description(), s.ExternalID(), visibility)
		}
		c.put(Activity{ID: posted[k], Name: s.Title, Description: s.Description(), Detailed: true,
			SportType: s.Sport, StartDate: s.Start.UTC().Format(time.RFC3339),
			StartLocal: s.Start.Format("2006-01-02T15:04:05Z"), Elapsed: int(s.End.Sub(s.Start).Seconds()), Visibility: visibility})
		c.save()
		fmt.Printf("https://www.strava.com/activities/%d\n", posted[k])
	}
}

func loadAll(paths []string) ([]*Session, time.Time) {
	var sessions []*Session
	first := time.Now()
	for _, p := range paths {
		s := load(p)
		sessions = append(sessions, s)
		if s.Start.Before(first) {
			first = s.Start
		}
	}
	return sessions, first
}

// postedSince syncs the cache, then maps sport + start minute to the Strava activity id.
// ponytail: an incremental sync only sees activities newer than the newest cached one; one
// backfilled from elsewhere (the app, another machine) needs `strava sync --all` to be seen.
func postedSince(t time.Time) (map[string]int64, *Cache) {
	c := sync(false)
	posted := map[string]int64{}
	for _, a := range c.since(t.Add(-time.Minute)) {
		posted[a.SportType+" "+a.StartLocal[:len("2006-01-02T15:04")]] = a.ID
	}
	return posted, c
}

func (s *Session) key() string { return s.Sport + " " + s.Start.Format("2006-01-02T15:04") }

func describe(paths []string) {
	sessions, first := loadAll(paths)
	posted, c := postedSince(first)
	for _, s := range sessions {
		id := posted[s.key()]
		if id == 0 {
			fmt.Println("not on Strava, skipped:", s.key())
			continue
		}
		setDescription(id, s.Description())
		c.Activities[id].Description, c.Activities[id].Detailed = s.Description(), true
		c.save()
		fmt.Printf("https://www.strava.com/activities/%d\n", id)
	}
}

// Sports pull rebuilds; runs, rides and hikes carry no session file.
var pullSports = map[string]bool{"WeightTraining": true, "Workout": true, "Yoga": true, "Pilates": true,
	"Padel": true, "Tennis": true, "Soccer": true, "HighIntensityIntervalTraining": true, "Crossfit": true}

func pull(since time.Time, dir string) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		log.Fatal(err)
	}
	c := loadCache()
	if len(c.Activities) == 0 {
		log.Fatal("the cache is empty: run `strava sync` first")
	}
	for _, a := range c.since(since) {
		if !pullSports[a.SportType] {
			continue
		}
		if !a.Detailed {
			a.Description, a.Detailed = getActivity(a.ID).Description, true
			c.put(a)
			c.save()
		}
		start, _ := time.ParseInLocation("2006-01-02T15:04:05Z", a.StartLocal, time.Local)
		s := &Session{Title: a.Name, Sport: a.SportType, Start: start, End: start.Add(time.Duration(a.Elapsed) * time.Second)}
		var err error
		if s.Note, s.Exercises, err = ParseDescription(a.Description); err != nil {
			log.Fatalf("activity %d: %v", a.ID, err)
		}
		if !s.IsClass() && len(s.Exercises) == 0 {
			fmt.Printf("no sets block, skipped: https://www.strava.com/activities/%d\n", a.ID)
			continue
		}
		path := filepath.Join(dir, fmt.Sprintf("%s-%d.txt", start.Format("2006-01-02"), a.ID))
		if err := os.WriteFile(path, []byte(s.Text()), 0o644); err != nil {
			log.Fatal(err)
		}
		fmt.Println(path)
	}
}

func load(path string) *Session {
	if path == "" {
		log.Fatal(usage)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		log.Fatal(err)
	}
	s, err := ParseSession(path, string(b))
	if err != nil {
		log.Fatal(err)
	}
	return s
}

func lsGym(word string) {
	for _, a := range gymAliases() {
		if strings.Contains(normalize(strings.Join(a.Names, " ")+" "+a.Type), normalize(word)) {
			fmt.Printf("%-24s %-28s %s\n", strings.Join(a.Names, ", "), a.Type, stravaCategoryOf(a.Type))
		}
	}
}

func lsAll(word string) {
	w := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(word), " ", "_"))
	for _, c := range stravaCategories() {
		var hits []string
		for _, t := range c.Types {
			if strings.Contains(t, w) || strings.Contains(strings.ToUpper(c.Name), strings.ToUpper(word)) {
				hits = append(hits, t)
			}
		}
		if len(hits) > 0 {
			fmt.Printf("%s:\n  %s\n", c.Name, strings.Join(hits, "\n  "))
		}
	}
}

func show(s *Session) {
	fmt.Printf("%s  %s-%s (%d min)  %q\n", s.Start.Format("Mon 2 Jan 2006"), s.Start.Format("15:04"),
		s.End.Format("15:04"), int(s.End.Sub(s.Start).Minutes()), s.Title)
	if s.IsClass() {
		fmt.Println(s.Sport, s.Note)
		return
	}
	var sets, reps int
	var volume float64
	for _, ex := range s.Exercises {
		fmt.Printf("%s -> %s\n", ex.Name, ex.Type)
		for _, set := range ex.Sets {
			fmt.Printf("  %s %s\n", set, set.Note)
			sets++
			reps += set.Reps
			volume += set.Weight * float64(set.Reps)
		}
	}
	fmt.Printf("%d sets, %d reps, %.0f kg volume\n", sets, reps, volume)
	if d := s.Description(); d != "" {
		fmt.Printf("description:\n%s\n", d)
	}
}

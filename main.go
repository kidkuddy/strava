// Command strava logs gym sessions to Strava with their exercise list, sets, reps and weights.
//
//	strava auth                one-time browser approval
//	strava ls [word]           your gym's exercise names (gym.txt)
//	strava ls --all [word]     every exercise Strava knows
//	strava show FILE           parse a session file and print what would be uploaded
//	strava log FILE...         upload session files to Strava, skipping ones already there
//	strava recent [DATE]       list your Strava activities since DATE (default: last 30 days)
//
// Secrets live in ~/.config/strava/: app.json {"client_id", "client_secret"} from
// https://www.strava.com/settings/api (Authorization Callback Domain: localhost), and tokens.json.
package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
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
  strava recent [DATE]       list your activities since DATE (YYYY-MM-DD, default 30 days)`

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
	case "recent":
		since := time.Now().AddDate(0, 0, -30)
		if args[1] != "" {
			var err error
			if since, err = time.ParseInLocation("2006-01-02", args[1], time.Local); err != nil {
				log.Fatal(err)
			}
		}
		for _, a := range activitiesSince(since) {
			fmt.Printf("%s  %-15s %4d min  %-13s %d  %s\n", strings.Replace(a.StartLocal[:16], "T", " ", 1),
				a.SportType, a.Elapsed/60, a.Visibility, a.ID, a.Name)
		}
	default:
		log.Fatal(usage)
	}
}

// logSessions uploads session files, skipping any already on Strava: the API can't delete duplicates.
func logSessions(paths []string) {
	var sessions []*Session // parse everything first, so a bad file stops the run before any upload
	first := time.Now()
	for _, p := range paths {
		s := load(p)
		sessions = append(sessions, s)
		if s.Start.Before(first) {
			first = s.Start
		}
	}
	key := func(sport, start string) string { return sport + " " + start[:len("2006-01-02T15:04")] }
	posted := map[string]int64{}
	for _, a := range activitiesSince(first.Add(-time.Minute)) {
		posted[key(a.SportType, a.StartLocal)] = a.ID
	}
	for _, s := range sessions {
		show(s)
		k := key(s.Sport, s.Start.Format("2006-01-02T15:04"))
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
		fmt.Printf("https://www.strava.com/activities/%d\n", posted[k])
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

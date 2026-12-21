package main

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// A session file is written like gym notes:
//
//	Title Push day          (optional; defaults to "Morning Weight Training" etc.)
//	Date 2026-12-18         (optional when the file is named 2026-12-18.txt)
//	Start 11:46AM
//	Butterfly
//	30kg x15
//	15kg x12 right          (words after the reps are a note, listed in the description)
//	Leg raises
//	x20                     (no weight: bodyweight)
//	60s                     (timed set, e.g. plank)
//	1200s 3800m             (timed set with a distance, or just "700m")
//	End 12:25PM
//
// A class has no exercises, just a sport: "Sport Yoga" (or Pilates, ...) with Start and End.
type Session struct {
	Title      string
	Sport      string // Strava sport_type
	Note       string // free text for the description
	Start, End time.Time
	Exercises  []Exercise
}

type Exercise struct {
	Name, Type string
	Sets       []SetLine
}

type SetLine struct {
	Weight   float64 // kg, 0 = bodyweight
	Reps     int
	Duration int // seconds
	Distance int // meters
	Note     string
}

var (
	repsRe     = regexp.MustCompile(`(?i)^(?:(\d+(?:[.,]\d+)?)\s*kg\s*)?x\s*(\d+)\s*(.*)$`)
	fileDateRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}`)
	durationRe = regexp.MustCompile(`(?i)^(\d+)\s*(s|sec|min)\b(?:\s*(\d+)\s*m\b)?\s*(.*)$`)
	distanceRe = regexp.MustCompile(`(?i)^(\d+)\s*m$`)
	keyRe      = regexp.MustCompile(`(?i)^(title|date|sport|note|start|end)\s+(.+)$`)
)

// parseSet reads "40kg x12 note", "60s", "1200s 3800m" or "700m".
func parseSet(line string) (SetLine, bool) {
	var set SetLine
	if m := repsRe.FindStringSubmatch(line); m != nil {
		if m[1] != "" {
			set.Weight, _ = strconv.ParseFloat(strings.ReplaceAll(m[1], ",", "."), 64)
		}
		set.Reps, _ = strconv.Atoi(m[2])
		set.Note = m[3]
	} else if m := distanceRe.FindStringSubmatch(line); m != nil {
		set.Distance, _ = strconv.Atoi(m[1])
	} else if m := durationRe.FindStringSubmatch(line); m != nil {
		set.Duration, _ = strconv.Atoi(m[1])
		if strings.EqualFold(m[2], "min") {
			set.Duration *= 60
		}
		set.Distance, _ = strconv.Atoi(m[3])
		set.Note = m[4]
	} else {
		return set, false
	}
	return set, true
}

func parseClock(day time.Time, s string) (time.Time, error) {
	s = strings.ToUpper(strings.ReplaceAll(s, " ", ""))
	for _, layout := range []string{"3:04PM", "15:04"} {
		if t, err := time.Parse(layout, s); err == nil {
			return time.Date(day.Year(), day.Month(), day.Day(), t.Hour(), t.Minute(), 0, 0, time.Local), nil
		}
	}
	return time.Time{}, fmt.Errorf("bad time %q (use 11:46AM or 11:46)", s)
}

func ParseSession(path, text string) (*Session, error) {
	s := &Session{Sport: "WeightTraining"}
	var date, start, end string
	// "2026-12-18.txt", or "2026-12-18-yoga.txt" for a second session that day.
	date = fileDateRe.FindString(filepath.Base(path))
	for i, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(raw)
		bad := func(err error) (*Session, error) { return nil, fmt.Errorf("%s line %d %q: %w", path, i+1, line, err) }
		switch {
		case line == "" || strings.HasPrefix(line, "#"):
		case keyRe.MatchString(line):
			m := keyRe.FindStringSubmatch(line)
			switch strings.ToLower(m[1]) {
			case "title":
				s.Title = m[2]
			case "date":
				date = m[2]
			case "sport":
				s.Sport = m[2]
			case "note":
				s.Note = m[2]
			case "start":
				start = m[2]
			case "end":
				end = m[2]
			}
		case repsRe.MatchString(line) || durationRe.MatchString(line) || distanceRe.MatchString(line):
			if len(s.Exercises) == 0 {
				return bad(fmt.Errorf("set before any exercise name"))
			}
			set, _ := parseSet(line)
			ex := &s.Exercises[len(s.Exercises)-1]
			ex.Sets = append(ex.Sets, set)
		default:
			typ, err := resolve(line)
			if err != nil {
				return bad(err)
			}
			s.Exercises = append(s.Exercises, Exercise{Name: line, Type: typ})
		}
	}

	day, err := time.ParseInLocation("2006-01-02", date, time.Local)
	if err != nil {
		return nil, fmt.Errorf("%s: no date: name the file YYYY-MM-DD.txt or add a 'Date 2026-12-18' line", path)
	}
	if start == "" || end == "" {
		return nil, fmt.Errorf("%s: needs both a Start and an End line", path)
	}
	if s.Start, err = parseClock(day, start); err != nil {
		return nil, fmt.Errorf("%s: Start: %w", path, err)
	}
	if s.End, err = parseClock(day, end); err != nil {
		return nil, fmt.Errorf("%s: End: %w", path, err)
	}
	if s.Start.Hour() >= 21 && s.End.Hour() < 5 { // late session that ran past midnight
		s.End = s.End.AddDate(0, 0, 1)
	}
	if !s.End.After(s.Start) {
		return nil, fmt.Errorf("%s: End %s is not after Start %s (AM/PM mix-up?)", path, end, start)
	}
	for _, ex := range s.Exercises {
		if len(ex.Sets) == 0 {
			return nil, fmt.Errorf("%s: %s has no sets", path, ex.Name)
		}
	}
	if s.IsClass() == (len(s.Exercises) > 0) {
		return nil, fmt.Errorf("%s: %s with %d exercises (weights need some, classes take none)", path, s.Sport, len(s.Exercises))
	}
	if s.Title == "" {
		s.Title = partOfDay(s.Start) + " " + strings.Replace(s.Sport, "WeightTraining", "Weight Training", 1)
	}
	return s, nil
}

// IsClass is true for sessions without an exercise list (yoga, Pilates).
func (s *Session) IsClass() bool { return s.Sport != "WeightTraining" }

// partOfDay mimics Strava's own naming ("Evening Yoga").
func partOfDay(t time.Time) string {
	part := "Night"
	switch h := t.Hour(); {
	case h >= 5 && h < 12:
		part = "Morning"
	case h >= 12 && h < 17:
		part = "Afternoon"
	case h >= 17 && h < 21:
		part = "Evening"
	}
	return part
}

// Workout is Strava's JSON strength upload format.
type Workout struct {
	Version     string    `json:"version"`
	StartTime   string    `json:"start_time"`
	UTCOffset   int       `json:"utc_offset"`
	ElapsedTime int       `json:"elapsed_time"`
	Sets        []SetJSON `json:"sets"`
}

type SetJSON struct {
	ExerciseType string  `json:"exercise_type"`
	Repetitions  int     `json:"repetitions,omitempty"`
	Weight       float64 `json:"weight,omitempty"`
	Duration     int     `json:"duration,omitempty"`
	Distance     int     `json:"distance,omitempty"`
}

func (s *Session) Workout() Workout {
	_, offset := s.Start.Zone()
	w := Workout{
		Version: "1.0",
		// Strava fails to process "+01:00" style times; only UTC ("Z") works.
		StartTime:   s.Start.UTC().Format(time.RFC3339),
		UTCOffset:   offset,
		ElapsedTime: int(s.End.Sub(s.Start).Seconds()),
	}
	for _, ex := range s.Exercises {
		for _, set := range ex.Sets {
			w.Sets = append(w.Sets, SetJSON{ExerciseType: ex.Type, Repetitions: set.Reps, Weight: set.Weight, Duration: set.Duration, Distance: set.Distance})
		}
	}
	return w
}

// The activity description carries the sets, because Strava's API can't return them:
//
//	<note>
//
//	BEGIN SETS
//	Butterfly = PEC_DECK_BUTTERFLY: 30kg x15, 40kg x12, 15kg x12 right
//	Leg raises = LEG_RAISE_PARALLEL_BARS: x20, x15
//	END SETS
const beginSets, endSets = "BEGIN SETS", "END SETS"

var setsLineRe = regexp.MustCompile(`^(.+?) = ([A-Z_]+): (.+)$`)

// Description is the session note, then the sets block; classes have no block.
func (s *Session) Description() string {
	var parts []string
	if s.Note != "" {
		parts = append(parts, s.Note)
	}
	if len(s.Exercises) > 0 {
		lines := []string{beginSets}
		for _, ex := range s.Exercises {
			var sets []string
			for _, set := range ex.Sets {
				sets = append(sets, strings.TrimSpace(set.String()+" "+strings.ReplaceAll(set.Note, ",", ";")))
			}
			lines = append(lines, fmt.Sprintf("%s = %s: %s", ex.Name, ex.Type, strings.Join(sets, ", ")))
		}
		parts = append(parts, strings.Join(append(lines, endSets), "\n"))
	}
	return strings.Join(parts, "\n\n")
}

// ParseDescription splits a description written by Description back into the note and the exercises.
func ParseDescription(desc string) (note string, exercises []Exercise, err error) {
	before, rest, found := strings.Cut(desc, beginSets)
	if !found {
		return strings.TrimSpace(desc), nil, nil
	}
	block, after, found := strings.Cut(rest, endSets)
	if !found {
		return "", nil, fmt.Errorf("%s without %s", beginSets, endSets)
	}
	for _, line := range strings.Split(strings.TrimSpace(block), "\n") {
		m := setsLineRe.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			return "", nil, fmt.Errorf("bad line in sets block: %q", line)
		}
		ex := Exercise{Name: m[1], Type: m[2]}
		for _, raw := range strings.Split(m[3], ", ") {
			set, ok := parseSet(strings.TrimSpace(raw))
			if !ok {
				return "", nil, fmt.Errorf("bad set %q in %q", raw, line)
			}
			ex.Sets = append(ex.Sets, set)
		}
		exercises = append(exercises, ex)
	}
	return strings.TrimSpace(before + after), exercises, nil
}

// Text writes the session back as a session file.
func (s *Session) Text() string {
	var b strings.Builder
	if s.Sport != "WeightTraining" {
		fmt.Fprintf(&b, "Sport %s\n", s.Sport)
	}
	fmt.Fprintf(&b, "Title %s\n", s.Title)
	if s.Note != "" {
		fmt.Fprintf(&b, "Note %s\n", strings.Join(strings.Fields(s.Note), " "))
	}
	fmt.Fprintf(&b, "Start %s\n", s.Start.Format("15:04"))
	for _, ex := range s.Exercises {
		name := ex.Name // keep your name when it still means the same exercise
		if typ, err := resolve(name); err != nil || typ != ex.Type {
			name = strings.ToLower(strings.ReplaceAll(ex.Type, "_", " "))
		}
		fmt.Fprintf(&b, "%s\n", name)
		for _, set := range ex.Sets {
			fmt.Fprintf(&b, "%s\n", strings.TrimSpace(set.String()+" "+set.Note))
		}
	}
	fmt.Fprintf(&b, "End %s\n", s.End.Format("15:04"))
	return b.String()
}

// ExternalID lets Strava spot the same session uploaded twice.
func (s *Session) ExternalID() string { return "strava-cli-" + s.Start.Format("2006-01-02T1504") }

func (set SetLine) String() string {
	var b strings.Builder
	if set.Weight > 0 {
		b.WriteString(strconv.FormatFloat(set.Weight, 'f', -1, 64) + "kg ")
	}
	if set.Duration > 0 {
		fmt.Fprintf(&b, "%ds ", set.Duration)
	}
	if set.Distance > 0 {
		fmt.Fprintf(&b, "%dm ", set.Distance)
	}
	if set.Reps > 0 {
		fmt.Fprintf(&b, "x%d", set.Reps)
	}
	return strings.TrimSpace(b.String())
}

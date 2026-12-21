package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// Every gym.txt name must map to a type Strava accepts, or the upload fails on Strava's side.
func TestGymTypesExistInStrava(t *testing.T) {
	for _, a := range gymAliases() {
		if stravaCategoryOf(a.Type) == "" {
			t.Errorf("gym.txt: %v -> %s is not a Strava exercise type", a.Names, a.Type)
		}
	}
}

func TestParseExampleSession(t *testing.T) {
	b, _ := os.ReadFile("examples/2026-01-05.txt")
	s, err := ParseSession("examples/2026-01-05.txt", string(b))
	if err != nil {
		t.Fatal(err)
	}
	if got := s.End.Sub(s.Start).Minutes(); got != 35 {
		t.Errorf("duration = %v min, want 35", got)
	}
	var sets, reps int
	var volume float64
	for _, ex := range s.Exercises {
		for _, set := range ex.Sets {
			sets, reps, volume = sets+1, reps+set.Reps, volume+set.Weight*float64(set.Reps)
		}
	}
	if sets != 7 || reps != 93 || volume != 1770 {
		t.Errorf("sets/reps/volume = %d/%d/%v, want 7/93/1770", sets, reps, volume)
	}
	if d := s.Description(); !strings.Contains(d, "Butterfly = PEC_DECK_BUTTERFLY: 30kg x15, 40kg x12, 15kg x12 right\n") {
		t.Errorf("description = %q", d)
	}
	j, _ := json.Marshal(s.Workout())
	for _, want := range []string{`"elapsed_time":2100`, `Z"`, `{"exercise_type":"LEG_RAISE_PARALLEL_BARS","repetitions":15}`} {
		if !strings.Contains(string(j), want) {
			t.Errorf("workout JSON missing %s: %s", want, j)
		}
	}
}

func TestParseErrors(t *testing.T) {
	for name, text := range map[string]string{
		"AM/PM mix-up":     "Start 11:46AM\nRow\nx10\nEnd 12:25AM",
		"unknown exercise": "Start 11:46AM\nZumba\nx10\nEnd 12:25PM",
		"set first":        "Start 11:46AM\nx10\nEnd 12:25PM",
	} {
		if _, err := ParseSession("2026-12-18.txt", text); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestStravaNameWithSpaces(t *testing.T) {
	if typ, err := resolve("Goblet squat"); err != nil || typ != "GOBLET_SQUAT" {
		t.Errorf("resolve = %q, %v", typ, err)
	}
}

func TestParseClass(t *testing.T) {
	s, err := ParseSession("2026-10-08-yoga.txt", "Sport Yoga\nNote First one back\nStart 20:30\nEnd 21:30")
	if err != nil {
		t.Fatal(err)
	}
	if s.Title != "Evening Yoga" || s.Description() != "First one back" || s.Start.Format("2006-01-02 15:04") != "2026-10-08 20:30" {
		t.Errorf("got %+v", s)
	}
	if _, err := ParseSession("2026-10-08.txt", "Start 20:30\nEnd 21:30"); err == nil {
		t.Error("weights without exercises: no error")
	}
}

func TestTimedAndDistanceSets(t *testing.T) {
	s, err := ParseSession("2026-01-05.txt", "Start 18:00\nRunning\n1200s 3800m\n5 min\nRowing machine\n700m\nPlank generic\n60s left\nEnd 19:00")
	if err != nil {
		t.Fatal(err)
	}
	j, _ := json.Marshal(s.Workout().Sets)
	want := `[{"exercise_type":"RUNNING","duration":1200,"distance":3800},{"exercise_type":"RUNNING","duration":300},` +
		`{"exercise_type":"ROWING_MACHINE","distance":700},{"exercise_type":"PLANK_GENERIC","duration":60}]`
	if string(j) != want || !strings.Contains(s.Description(), "Plank generic = PLANK_GENERIC: 60s left") {
		t.Errorf("got %s, %q", j, s.Description())
	}
}

func TestPastMidnight(t *testing.T) {
	s, err := ParseSession("2025-04-11.txt", "Sport Padel\nStart 23:13\nEnd 01:14")
	if err != nil || s.End.Sub(s.Start).Minutes() != 121 {
		t.Errorf("got %+v, %v", s, err)
	}
}

// What goes into the Strava description must come back as the same session.
func TestDescriptionRoundTrip(t *testing.T) {
	b, _ := os.ReadFile("examples/2026-01-05.txt")
	orig, err := ParseSession("examples/2026-01-05.txt", string(b))
	if err != nil {
		t.Fatal(err)
	}
	orig.Note = "felt strong, ok"
	note, exercises, err := ParseDescription(orig.Description())
	if err != nil {
		t.Fatal(err)
	}
	back := &Session{Title: orig.Title, Sport: orig.Sport, Note: note, Start: orig.Start, End: orig.End, Exercises: exercises}
	again, err := ParseSession("examples/2026-01-05.txt", back.Text())
	if err != nil {
		t.Fatal(err)
	}
	if a, b := orig.Description(), again.Description(); a != b {
		t.Errorf("round trip changed the session:\n%s\n---\n%s", a, b)
	}
	if _, _, err := ParseDescription("x\nBEGIN SETS\nRow = ROW_GENERIC: 10kg x5"); err == nil {
		t.Error("missing END SETS: no error")
	}
}

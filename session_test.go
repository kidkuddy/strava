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

func TestParseRealSession(t *testing.T) {
	b, _ := os.ReadFile("sessions/2026-12-18.txt")
	s, err := ParseSession("sessions/2026-12-18.txt", string(b))
	if err != nil {
		t.Fatal(err)
	}
	if got := s.End.Sub(s.Start).Minutes(); got != 39 {
		t.Errorf("duration = %v min, want 39", got)
	}
	var sets, reps int
	var volume float64
	for _, ex := range s.Exercises {
		for _, set := range ex.Sets {
			sets, reps, volume = sets+1, reps+set.Reps, volume+set.Weight*float64(set.Reps)
		}
	}
	if sets != 17 || reps != 230 || volume != 6405 {
		t.Errorf("sets/reps/volume = %d/%d/%v, want 17/230/6405", sets, reps, volume)
	}
	if d := s.Description(); d != "Butterfly: 15kg x12 right" {
		t.Errorf("description = %q", d)
	}
	j, _ := json.Marshal(s.Workout())
	for _, want := range []string{`"elapsed_time":2340`, `Z"`, `{"exercise_type":"LEG_RAISE_PARALLEL_BARS","repetitions":20}`} {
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

package main

import (
	_ "embed"
	"fmt"
	"strings"
)

// Strava's supported exercise_type values, grouped by category, copied from
// https://developers.strava.com/docs/uploads/ (JSON - Strength Training).
//
//go:embed strava_exercises.txt
var stravaExercisesTxt string

// Your gym's names for exercises, mapped to a Strava exercise_type. Edit, then rebuild.
//
//go:embed gym.txt
var gymTxt string

type Category struct {
	Name  string
	Types []string
}

type Alias struct {
	Names []string // first one is how it's shown
	Type  string
}

// stravaCategories parses "Category: TYPE_A, TYPE_B" lines.
func stravaCategories() []Category {
	var out []Category
	for _, line := range strings.Split(strings.TrimSpace(stravaExercisesTxt), "\n") {
		name, list, _ := strings.Cut(line, ":")
		c := Category{Name: strings.TrimSpace(name)}
		for _, t := range strings.Split(list, ",") {
			c.Types = append(c.Types, strings.TrimSpace(t))
		}
		out = append(out, c)
	}
	return out
}

// stravaCategoryOf returns the category of a Strava exercise type, "" if Strava doesn't know it.
func stravaCategoryOf(typ string) string {
	for _, c := range stravaCategories() {
		for _, t := range c.Types {
			if t == typ {
				return c.Name
			}
		}
	}
	return ""
}

// gymAliases parses "name, other name = STRAVA_TYPE" lines; # starts a comment.
func gymAliases() []Alias {
	var out []Alias
	for _, line := range strings.Split(gymTxt, "\n") {
		line, _, _ = strings.Cut(line, "#")
		names, typ, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		a := Alias{Type: strings.TrimSpace(typ)}
		for _, n := range strings.Split(names, ",") {
			a.Names = append(a.Names, strings.TrimSpace(n))
		}
		out = append(out, a)
	}
	return out
}

func normalize(s string) string { return strings.Join(strings.Fields(strings.ToLower(s)), " ") }

// resolve turns a name from a session file into a Strava exercise type:
// first your gym names, then Strava's own names written with spaces ("goblet squat").
func resolve(name string) (string, error) {
	n := normalize(name)
	for _, a := range gymAliases() {
		for _, an := range a.Names {
			if normalize(an) == n {
				return a.Type, nil
			}
		}
	}
	if typ := strings.ToUpper(strings.ReplaceAll(n, " ", "_")); stravaCategoryOf(typ) != "" {
		return typ, nil
	}
	return "", fmt.Errorf("unknown exercise %q: add it to gym.txt (see `strava ls` and `strava ls --all %s`)",
		name, strings.Fields(n)[len(strings.Fields(n))-1])
}

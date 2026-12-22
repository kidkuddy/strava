# strava

Logs gym sessions to Strava with the exercise list, sets, reps, weights and muscle map,
from plain-text notes. No watch or app needed.

```
go build -o strava .
./strava auth                      # once
./strava ls                        # your gym's exercise names
./strava ls --all row              # Strava's exercise names containing "row"
./strava show examples/2026-01-05.txt
./strava log  sessions/2026-12-18.txt
./strava recent 2026-12-01         # your Strava activities since a date
```

## Session files

One file per session in `sessions/` (git-ignored, your data stays local), named
`YYYY-MM-DD.txt`. See `examples/` for a full one:

```
Title Push day        # optional, else "Morning Weight Training" etc.
Start 11:46AM
Butterfly
30kg x15
15kg x12 right        # words after the reps become a line in the description
Leg raises
x20                   # no weight = bodyweight
Plank
60s                   # timed set
Running
1200s 3800m           # timed set with a distance
End 12:25PM
```

A class has no exercise list. For a second session on the same day, add a suffix to the
file name, e.g. `2026-01-05-yoga.txt`:

```
Sport Yoga            # or Pilates, any Strava sport type
Note Cold shower after
Start 20:30
End 21:30
```

`log` takes several files and skips any session already on Strava (same sport and start time).

Exercise names come from `gym.txt` (your names mapped to Strava's) or Strava's own name
written with spaces (`goblet squat`). Add new machines to `gym.txt` and rebuild.

## Sets in the description

Strava's API takes sets on upload but never returns them, so every weights session's
description ends with a plain-text copy, readable on the phone and parseable:

```
Felt strong today

BEGIN SETS
Butterfly = PEC_DECK_BUTTERFLY: 30kg x15, 40kg x12, 15kg x12 right
Leg raises = LEG_RAISE_PARALLEL_BARS: x20, x15
END SETS
```

One line per exercise: your name, Strava's exercise type, then the sets in session-file
syntax, comma-separated. Anything outside the block is the note.

```
./strava describe sessions/*.txt                  # (re)write descriptions of uploaded sessions
./strava pull 2025-01-01 restored/                # rebuild session files from the cache
```

`pull` covers weights, yoga, Pilates, padel, tennis, football and generic workouts; runs are
left out. Commands that hit the rate limit wait for the next 15-minute window by themselves.

## Cache

Strava allows 100 reads per 15 minutes, so reads come from a local copy of your activities
that never expires (`~/Library/Caches/strava/activities.json` on macOS).

```
./strava sync          # add activities that started after the newest cached one: one call
./strava sync --all    # refetch everything, after edits or deletions made in the app
```

`recent` and `pull` read only the cache. `log` and `describe` sync first, so the duplicate
check sees anything new, and write their own changes into the cache. An incremental sync
only sees activities newer than the newest cached one: an old session added from the app
or another machine needs `sync --all`.

## Reading your data

Both commands read only the cache (no API calls); run `./strava sync` first for anything new.

```
./strava activities [--since DATE] [--until DATE] [--sport Run,TrailRun] [--json]
./strava stats --by week|month|year|sport|exercise [--since DATE] [--until DATE] [--sport ...] [--json]
```

`activities` lists every cached activity of any sport with time, distance, elevation and heart
rate, plus the exercises and sets of weights sessions. `stats` totals them per group:
activities, minutes, km, elevation, sets, reps, volume (kg x reps), and for `--by exercise`
the heaviest set. Dates are local, `--until` is inclusive, sports are Strava sport types.

## Setup

Create an app at https://www.strava.com/settings/api with Authorization Callback Domain
`localhost`, then write `~/.config/strava/app.json`:

```
{"client_id": "...", "client_secret": "..."}
```

## Strava quirks found while building this

- The upload's start time must be UTC (`...Z`). `+01:00` fails with "Error Processing Data".
- The upload's `visibility` field is ignored: every upload comes out public, so the CLI
  sets the visibility with a second call right after.
- The exercise list shows in the Strava phone app, not on strava.com.
- The API cannot delete activities.

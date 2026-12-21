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

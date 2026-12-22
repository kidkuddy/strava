package main

import (
	"bytes"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// ponytail: base URL moves to https://api-v3.strava.com from 2027-01-04; swap this line then
const api = "https://www.strava.com/api/v3"
const oauth = "https://www.strava.com/oauth"
const port = "8723"

// Secrets live outside the repo.
var configDir = func() string { h, _ := os.UserHomeDir(); return filepath.Join(h, ".config", "strava") }()

type App struct {
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
}

type Tokens struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresAt    int64  `json:"expires_at"`
}

func readJSON(name, hint string, v any) {
	b, err := os.ReadFile(filepath.Join(configDir, name))
	if err != nil {
		log.Fatalf("%v\n%s", err, hint)
	}
	if err := json.Unmarshal(b, v); err != nil {
		log.Fatalf("parse %s: %v", name, err)
	}
}

func app() App {
	var a App
	readJSON("app.json", "create it with client_id and client_secret from https://www.strava.com/settings/api", &a)
	return a
}

func saveTokens(t Tokens) {
	b, _ := json.Marshal(t)
	if err := os.WriteFile(filepath.Join(configDir, "tokens.json"), b, 0o600); err != nil {
		log.Fatal(err)
	}
}

// do sends req, fails loudly on a non-2xx answer, and decodes the JSON body into out.
// On Strava's rate limit (100 reads per 15 min) it waits for the next quarter hour and retries.
func do(req *http.Request, out any) {
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		log.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode == http.StatusTooManyRequests && (req.Body == nil || req.GetBody != nil) {
		wait := time.Until(time.Now().Truncate(15 * time.Minute).Add(15*time.Minute + 5*time.Second))
		fmt.Fprintf(os.Stderr, "Strava rate limit reached, waiting %s\n", wait.Round(time.Second))
		time.Sleep(wait)
		retry := req.Clone(req.Context())
		if req.GetBody != nil {
			retry.Body, _ = req.GetBody()
		}
		do(retry, out)
		return
	}
	if res.StatusCode >= 300 {
		log.Fatalf("%s %s -> %d: %s", req.Method, req.URL.Path, res.StatusCode, body)
	}
	if err := json.Unmarshal(body, out); err != nil {
		log.Fatalf("%s %s: %v: %s", req.Method, req.URL.Path, err, body)
	}
}

func postForm(u string, form url.Values, out any) {
	req, _ := http.NewRequest("POST", u, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	do(req, out)
}

func call(method, path string, body io.Reader, contentType string, out any) {
	req, _ := http.NewRequest(method, api+path, body)
	req.Header.Set("Authorization", "Bearer "+token())
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	do(req, out)
}

func auth() {
	a := app()
	// state ties the callback to this run, so another page can't feed us a code for its own account.
	state := rand.Text()
	u := oauth + "/authorize?" + url.Values{
		"client_id": {a.ClientID}, "redirect_uri": {"http://localhost:" + port + "/cb"},
		"response_type": {"code"}, "approval_prompt": {"force"},
		"scope": {"activity:write,activity:read_all"}, "state": {state},
	}.Encode()

	got := make(chan url.Values, 1)
	http.HandleFunc("/cb", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet ||
			subtle.ConstantTimeCompare([]byte(r.URL.Query().Get("state")), []byte(state)) != 1 {
			http.Error(w, "state mismatch", http.StatusForbidden)
			return
		}
		fmt.Fprintln(w, "Done. Back to the terminal.")
		select {
		case got <- r.URL.Query():
		default:
		}
	})
	go func() { log.Fatal(http.ListenAndServe("localhost:"+port, nil)) }()

	fmt.Println("Approve in the browser:", u)
	exec.Command("open", u).Run()
	q := <-got

	if e := q.Get("error"); e != "" {
		log.Fatal("denied: ", e)
	}
	if !strings.Contains(q.Get("scope"), "activity:write") {
		log.Fatalf("upload permission was unticked (granted: %s); run auth again and leave it ticked", q.Get("scope"))
	}
	var t Tokens
	postForm(oauth+"/token", url.Values{"client_id": {a.ClientID}, "client_secret": {a.ClientSecret},
		"code": {q.Get("code")}, "grant_type": {"authorization_code"}}, &t)
	saveTokens(t)
	fmt.Println("saved", filepath.Join(configDir, "tokens.json"))
}

func token() string {
	var t Tokens
	readJSON("tokens.json", "run: strava auth", &t)
	if t.ExpiresAt < time.Now().Unix()+60 { // access tokens last 6h; each refresh rotates the refresh token
		a := app()
		postForm(oauth+"/token", url.Values{"client_id": {a.ClientID}, "client_secret": {a.ClientSecret},
			"grant_type": {"refresh_token"}, "refresh_token": {t.RefreshToken}}, &t)
		saveTokens(t)
	}
	return t.AccessToken
}

// upload sends a workout in Strava's JSON strength format and returns the new activity's id.
func upload(workout []byte, name, description, externalID, visibility string) int64 {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range map[string]string{
		"data_type": "json", "sport_type": "WeightTraining", "name": name,
		"description": description, "external_id": externalID,
	} {
		mw.WriteField(k, v)
	}
	f, _ := mw.CreateFormFile("file", "workout.json")
	f.Write(workout)
	mw.Close()

	var up struct {
		IDStr      string `json:"id_str"`
		Status     string `json:"status"`
		Error      string `json:"error"`
		ActivityID int64  `json:"activity_id"`
	}
	call("POST", "/uploads", &buf, mw.FormDataContentType(), &up)
	for {
		fmt.Println("upload:", up.Status)
		if up.Error != "" {
			log.Fatal("upload failed: ", up.Error)
		}
		if up.ActivityID != 0 {
			break
		}
		time.Sleep(2 * time.Second) // Strava asks for at most one poll a second
		call("GET", "/uploads/"+up.IDStr, nil, "", &up)
	}

	var act struct {
		Visibility string `json:"visibility"`
	}
	// The upload form's visibility field is ignored, so set it once the activity exists.
	if visibility != "everyone" {
		call("PUT", fmt.Sprintf("/activities/%d", up.ActivityID),
			strings.NewReader(`{"visibility":"`+visibility+`"}`), "application/json", &act)
		if act.Visibility != visibility {
			fmt.Printf("WARNING: activity is %q, not %q. Change it by hand.\n", act.Visibility, visibility)
		}
	}
	return up.ActivityID
}

type Activity struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`        // only in getActivity, not in lists
	Detailed    bool   `json:"detailed,omitempty"` // ours: Description has been fetched
	SportType   string `json:"sport_type"`
	StartDate   string `json:"start_date"`       // UTC
	StartLocal  string `json:"start_date_local"` // local clock time with a misleading Z
	Elapsed     int    `json:"elapsed_time"`
	Visibility  string `json:"visibility"`
	// From the activity list too; `strava sync --all` fills them in for activities cached before they were kept.
	MovingTime int     `json:"moving_time"`
	Distance   float64 `json:"distance"`             // meters
	Elevation  float64 `json:"total_elevation_gain"` // meters
	AvgHR      float64 `json:"average_heartrate,omitempty"`
	MaxHR      float64 `json:"max_heartrate,omitempty"`
}

// activitiesAfter lists your activities that started after t (zero: all of them). Use the cache instead.
func activitiesAfter(t time.Time) []Activity {
	after := max(t.Unix(), 0)
	var all []Activity
	for page := 1; ; page++ {
		var got []Activity
		call("GET", fmt.Sprintf("/athlete/activities?after=%d&per_page=200&page=%d", after, page), nil, "", &got)
		if len(got) == 0 {
			return all
		}
		all = append(all, got...)
	}
}

// create posts a session without an exercise list (yoga, Pilates) as a manual activity.
func create(s *Session, visibility string) int64 {
	form := url.Values{
		"name": {s.Title}, "sport_type": {s.Sport}, "description": {s.Description()},
		"start_date_local": {s.Start.Format("2006-01-02T15:04:05Z")}, // local clock time; Strava ignores the Z
		"elapsed_time":     {fmt.Sprint(int(s.End.Sub(s.Start).Seconds()))},
	}
	if visibility != "everyone" {
		form.Set("visibility", visibility)
	}
	var a Activity
	call("POST", "/activities", strings.NewReader(form.Encode()), "application/x-www-form-urlencoded", &a)
	return a.ID
}

func getActivity(id int64) Activity {
	var a Activity
	call("GET", fmt.Sprintf("/activities/%d", id), nil, "", &a)
	return a
}

func setDescription(id int64, description string) {
	b, _ := json.Marshal(map[string]string{"description": description})
	var a Activity
	call("PUT", fmt.Sprintf("/activities/%d", id), bytes.NewReader(b), "application/json", &a)
}

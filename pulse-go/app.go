package main

import (
	"bytes"
	"cmp"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	maxBody        = 65_536
	maxEvery       = 3_650
	sessionSecs    = 7_776_000
	triesPerMinute = 10
	policy         = "default-src 'none'; style-src 'self'; img-src 'self'; manifest-src 'self'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'"
	htmlType       = "text/html; charset=utf-8"
)

//go:embed public
var public embed.FS

type app struct {
	store    *store
	zone     *time.Location
	password string

	mu     sync.Mutex // Guards the login throttle.
	minute int64
	tries  int
}

type reply struct {
	status   int
	kind     string
	body     string
	location string
	cookie   *http.Cookie
}

// visit is one request, with what most handlers need worked out.
type visit struct {
	*http.Request
	now   int64
	today int
}

func (v visit) field(name string) string { return strings.TrimSpace(v.PostForm.Get(name)) }

// refused is what a form got wrong.
type refused string

func (r refused) Error() string { return string(r) }

func html(status int, body string) reply { return reply{status: status, kind: htmlType, body: body} }
func text(status int, body string) reply {
	return reply{status: status, kind: "text/plain", body: body}
}
func see(path string) reply { return reply{status: http.StatusSeeOther, location: path} }

func oops(status int, title, detail string) reply { return html(status, problemPage(title, detail)) }

func missing() reply {
	return oops(404, "Not here", "There's nothing at this address. It may have been deleted.")
}

func asJSON(status int, value any) (reply, error) {
	var out bytes.Buffer
	e := json.NewEncoder(&out)
	e.SetEscapeHTML(false)
	err := e.Encode(value)
	return reply{status: status, kind: "application/json", body: strings.TrimSuffix(out.String(), "\n")}, err
}

type apiProblem struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// same hashes first so both sides have one length and the comparison gives nothing away.
func same(a, b string) bool {
	x, y := sha256.Sum256([]byte(a)), sha256.Sum256([]byte(b))
	return subtle.ConstantTimeCompare(x[:], y[:]) == 1
}

func isHTTPS(r *http.Request) bool { return r.Header.Get("X-Forwarded-Proto") == "https" }

func safeSlug(to string) string {
	if slugify(to) == to {
		return to
	}
	return ""
}

func crossSite(r *http.Request) bool {
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" {
		return site != "same-origin" && site != "none"
	}
	origin := r.Header.Get("Origin")
	return origin != "" && origin != "http://"+r.Host && origin != "https://"+r.Host
}

func readEvery(value string) (*int, error) {
	if value == "" {
		return nil, nil
	}
	n, err := strconv.ParseUint(value, 10, 31)
	if err != nil || n < 1 || n > maxEvery {
		return nil, refused(fmt.Sprintf("The rhythm has to be a whole number of days from 1 to %d.", maxEvery))
	}
	every := int(n)
	return &every, nil
}

func readName(name string) (string, error) {
	if name == "" {
		return "", refused("Give it a name.")
	}
	if utf8.RuneCountInString(name) > maxName {
		return "", refused(fmt.Sprintf("Keep the name under %d characters.", maxName))
	}
	return name, nil
}

// readWhen returns nil for today or no date.
func (a *app) readWhen(value string, today int) (*int64, error) {
	if value == "" {
		return nil, nil
	}
	day, ok := parseDay(value)
	switch {
	case !ok:
		return nil, refused("That date isn't one Pulse can read.")
	case day > today:
		return nil, refused("That day hasn't happened yet.")
	case day < 0:
		return nil, refused("Pulse only goes back to 1970.")
	case day == today:
		return nil, nil
	}
	at := noon(day, a.zone)
	return &at, nil
}

func (a *app) sign(value string) (string, error) {
	key, err := a.store.secret("session")
	mac := hmac.New(sha256.New, []byte(key+":"+a.password))
	mac.Write([]byte(value))
	return hex.EncodeToString(mac.Sum(nil)), err
}

func cookie(r *http.Request, value string, age int) *http.Cookie {
	return &http.Cookie{Name: "pulse", Value: value, Path: "/", MaxAge: age, SameSite: http.SameSiteLaxMode, HttpOnly: true, Secure: isHTTPS(r)}
}

func (a *app) signedIn(v visit) (bool, error) {
	if a.password == "" {
		return true, nil
	}
	c, err := v.Cookie("pulse")
	if err != nil {
		return false, nil
	}
	until, mark, _ := strings.Cut(c.Value, ".")
	want, err := a.sign(until)
	if err != nil || !same(mark, want) {
		return false, err
	}
	end, err := strconv.ParseInt(until, 10, 64)
	return err == nil && end > v.now, nil
}

func (a *app) cards(today int) ([]card, error) {
	records, err := a.store.all()
	cards := make([]card, len(records))
	for i, r := range records {
		cards[i] = newCard(r, a.zone, today)
	}
	// Soonest due first, then things with no rhythm yet by name.
	slices.SortStableFunc(cards, func(x, y card) int {
		switch {
		case x.reading.due != nil && y.reading.due != nil:
			return cmp.Compare(*x.reading.due, *y.reading.due)
		case x.reading.due != nil:
			return -1
		case y.reading.due != nil:
			return 1
		}
		return cmp.Compare(x.thing.slug, y.thing.slug)
	})
	return cards, err
}

func (a *app) justDone(v visit) (*justDone, error) {
	id, err := strconv.ParseInt(v.URL.Query().Get("done"), 10, 64)
	if err != nil {
		return nil, nil
	}
	slug, name, err := a.store.ownerOf(id)
	if slug == "" {
		return nil, err
	}
	return &justDone{id, name}, err
}

func (a *app) login(v visit) (reply, error) {
	if a.password == "" {
		return see("/"), nil
	}
	to := safeSlug(v.field("to"))
	a.mu.Lock()
	if minute := v.now / 60; a.minute != minute {
		a.minute, a.tries = minute, 0
	}
	a.tries++
	tooMany := a.tries > triesPerMinute
	a.mu.Unlock()
	if tooMany {
		return html(429, loginPage(to, "Too many tries. Wait a minute.")), nil
	}
	if !same(v.PostForm.Get("password"), a.password) {
		return html(401, loginPage(to, "That isn't the password.")), nil
	}
	until := strconv.FormatInt(v.now+sessionSecs, 10)
	mark, err := a.sign(until)
	r := see("/")
	if to != "" {
		r = see("/t/" + to)
	}
	r.cookie = cookie(v.Request, until+"."+mark, sessionSecs)
	return r, err
}

func (a *app) logout(v visit) (reply, error) {
	r := see("/login")
	r.cookie = cookie(v.Request, "", -1)
	return r, nil
}

func (a *app) calendar(v visit) (reply, error) {
	key, err := a.store.secret("calendar")
	if err != nil || !same(v.URL.Query().Get("key"), key) {
		return text(403, "wrong key\n"), err
	}
	cards, err := a.cards(v.today)
	return reply{status: 200, kind: "text/calendar; charset=utf-8", body: feed(cards, v.today)}, err
}

func (a *app) apiThings(v visit) (reply, error) {
	type row struct {
		Slug      string  `json:"slug"`
		Name      string  `json:"name"`
		State     string  `json:"state"`
		EveryDays *int    `json:"every_days"`
		Chosen    bool    `json:"chosen"`
		DaysSince *int    `json:"days_since"`
		Last      *string `json:"last"`
		Due       *string `json:"due"`
	}
	cards, err := a.cards(v.today)
	if err != nil {
		return reply{}, err
	}
	rows := make([]row, len(cards))
	for i, c := range cards {
		rows[i] = row{Slug: c.thing.slug, Name: c.thing.name, State: c.reading.state, EveryDays: c.reading.every, Chosen: c.thing.every != nil, DaysSince: c.reading.since}
		if n := len(c.beats); n > 0 {
			last := stamp(c.beats[n-1].at)
			rows[i].Last = &last
		}
		if c.reading.due != nil {
			due := iso(*c.reading.due)
			rows[i].Due = &due
		}
	}
	return asJSON(200, rows)
}

func (a *app) apiBeat(v visit) (reply, error) {
	slug := v.PathValue("slug")
	found, err := a.store.find(slug)
	if errors.Is(err, sql.ErrNoRows) {
		return asJSON(404, apiProblem{"not_found", "no thing has that address"})
	}
	if err != nil {
		return reply{}, err
	}
	b, err := a.store.beatNow(found.thing.id, v.now, "")
	if err != nil {
		return reply{}, err
	}
	return asJSON(200, struct {
		Slug string `json:"slug"`
		At   string `json:"at"`
	}{slug, stamp(b.at)})
}

func (a *app) home(v visit) (reply, error) {
	cards, err := a.cards(v.today)
	if err != nil {
		return reply{}, err
	}
	done, err := a.justDone(v)
	return html(200, homePage(cards, done, v.today)), err
}

func (a *app) add(v visit) (reply, error) {
	name, err := readName(v.field("name"))
	if err != nil {
		return reply{}, err
	}
	every, err := readEvery(v.field("every"))
	if err != nil {
		return reply{}, err
	}
	at, err := a.readWhen(v.field("on"), v.today)
	if err != nil {
		return reply{}, err
	}
	if at == nil && v.field("on") != "" {
		at = &v.now
	}
	return see("/"), a.store.add(name, every, at)
}

func (a *app) thing(v visit, found record) (reply, error) {
	done, err := a.justDone(v)
	return html(200, thingPage(newCard(found, a.zone, v.today), done, v.today)), err
}

func (a *app) beat(v visit, found record) (reply, error) {
	note := v.field("note")
	if len(note) > maxNote*4 {
		return reply{}, refused("That note is too long.")
	}
	at, err := a.readWhen(v.field("on"), v.today)
	if err != nil {
		return reply{}, err
	}
	var saved beat
	if at == nil {
		saved, err = a.store.beatNow(found.thing.id, v.now, note)
	} else {
		saved, err = a.store.beat(found.thing.id, *at, note)
	}
	back := "/"
	if v.field("back") != "home" {
		back = "/t/" + found.thing.slug
	}
	return see(fmt.Sprintf("%s?done=%d", back, saved.id)), err
}

func (a *app) edit(v visit, found record) (reply, error) {
	name, err := readName(v.field("name"))
	if err != nil {
		return reply{}, err
	}
	every, err := readEvery(v.field("every"))
	if err != nil {
		return reply{}, err
	}
	return see("/t/" + found.thing.slug), a.store.edit(found.thing.id, name, every)
}

func (a *app) remove(_ visit, found record) (reply, error) {
	return see("/"), a.store.remove(found.thing.id)
}

func (a *app) unbeat(v visit) (reply, error) {
	id, err := strconv.ParseInt(v.PathValue("id"), 10, 64)
	if err != nil {
		return see("/"), nil
	}
	slug, err := a.store.unbeat(id)
	if slug == "" || v.field("back") == "home" {
		return see("/"), err
	}
	return see("/t/" + slug), err
}

func (a *app) settings(v visit) (reply, error) {
	api, err := a.store.secret("api")
	if err != nil {
		return reply{}, err
	}
	calendar, err := a.store.secret("calendar")
	scheme := "http"
	if isHTTPS(v.Request) {
		scheme = "https"
	}
	return html(200, settingsPage(scheme+"://"+v.Host, api, calendar, a.password != "")), err
}

func (a *app) export(v visit) (reply, error) {
	type beatRow struct {
		At   string `json:"at"`
		Note string `json:"note"`
	}
	type thingRow struct {
		Slug      string    `json:"slug"`
		Name      string    `json:"name"`
		EveryDays *int      `json:"every_days"`
		Beats     []beatRow `json:"beats"`
	}
	records, err := a.store.all()
	if err != nil {
		return reply{}, err
	}
	things := make([]thingRow, len(records))
	for i, r := range records {
		beats := make([]beatRow, len(r.beats))
		for j, b := range r.beats {
			beats[j] = beatRow{stamp(b.at), b.note}
		}
		things[i] = thingRow{r.thing.slug, r.thing.name, r.thing.every, beats}
	}
	return asJSON(200, struct {
		ExportedAt string     `json:"exported_at"`
		Things     []thingRow `json:"things"`
	}{stamp(v.now), things})
}

type handler func(visit) (reply, error)

// withThing looks up the thing a path names.
func (a *app) withThing(work func(visit, record) (reply, error)) handler {
	return func(v visit) (reply, error) {
		found, err := a.store.find(v.PathValue("slug"))
		if errors.Is(err, sql.ErrNoRows) {
			return missing(), nil
		}
		if err != nil {
			return reply{}, err
		}
		return work(v, found)
	}
}

// trying turns what a form got wrong into a page.
func trying(title string, work handler) handler {
	return func(v visit) (reply, error) {
		r, err := work(v)
		if wrong, ok := errors.AsType[refused](err); ok {
			return oops(400, title, string(wrong)), nil
		}
		return r, err
	}
}

// private asks for a sign-in first.
func (a *app) private(work handler) handler {
	return func(v visit) (reply, error) {
		in, err := a.signedIn(v)
		if err != nil {
			return reply{}, err
		}
		if in {
			return work(v)
		}
		if slug := safeSlug(v.PathValue("slug")); slug != "" && v.Method != http.MethodPost {
			return see("/login?to=" + slug), nil
		}
		return see("/login"), nil
	}
}

// keyed asks for the API key.
func (a *app) keyed(work handler) handler {
	return func(v visit) (reply, error) {
		key, err := a.store.secret("api")
		if err != nil {
			return reply{}, err
		}
		scheme, given, _ := strings.Cut(v.Header.Get("Authorization"), " ")
		if !strings.EqualFold(scheme, "Bearer") || !same(given, key) {
			return asJSON(401, apiProblem{"unauthorized", "send the key from Settings as a bearer token"})
		}
		return work(v)
	}
}

func (a *app) serve(work handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxBody)
		now := time.Now().Unix()
		var out reply
		var err error
		if err := r.ParseForm(); err != nil {
			out = text(400, "Bad Request")
			if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
				out = text(413, "Content Too Large")
			}
		} else if r.Method == http.MethodPost && !strings.HasPrefix(r.URL.Path, "/api/") && crossSite(r) {
			out = oops(403, "Blocked", "Another site tried to change something here.")
		} else {
			out, err = work(visit{r, now, dayOf(now, a.zone)})
		}
		if err != nil {
			log.Print("pulse: ", err)
			out = oops(500, "Something broke", "Pulse couldn't read or save its data. The server's log says why.")
		}
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		if out.kind != "" {
			h.Set("Content-Type", out.kind)
		}
		if out.location != "" {
			h.Set("Location", out.location)
		}
		if out.cookie != nil {
			http.SetCookie(w, out.cookie)
		}
		h.Set("Content-Length", strconv.Itoa(len(out.body)))
		w.WriteHeader(out.status)
		w.Write([]byte(out.body))
	}
}

func asset(name, kind string) http.HandlerFunc {
	body, err := public.ReadFile("public/" + name)
	if err != nil {
		panic(err) // The file is built in, so this can only be a typo here.
	}
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Cache-Control", "max-age=3600")
		w.Header().Set("Content-Type", kind)
		w.Write(body)
	}
}

func (a *app) handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /style.css", asset("style.css", "text/css; charset=utf-8"))
	mux.Handle("GET /icon.svg", asset("icon.svg", "image/svg+xml"))
	mux.Handle("GET /manifest.webmanifest", asset("manifest.webmanifest", "application/manifest+json"))
	for route, work := range map[string]handler{
		"GET /healthz": func(visit) (reply, error) { return text(200, "ok\n"), a.store.ping() },
		"GET /login": func(v visit) (reply, error) {
			return html(200, loginPage(safeSlug(v.URL.Query().Get("to")), "")), nil
		},
		"POST /login":                  a.login,
		"POST /logout":                 a.logout,
		"GET /calendar.ics":            a.calendar,
		"GET /api/things":              a.keyed(a.apiThings),
		"POST /api/things/{slug}/beat": a.keyed(a.apiBeat),
		"GET /{$}":                     a.private(a.home),
		"POST /things":                 a.private(trying("Couldn't add that", a.add)),
		"GET /t/{slug}":                a.private(a.withThing(a.thing)),
		"POST /t/{slug}/beat":          a.private(trying("Couldn't record that", a.withThing(a.beat))),
		"POST /t/{slug}/edit":          a.private(trying("Couldn't save that", a.withThing(a.edit))),
		"POST /t/{slug}/delete":        a.private(a.withThing(a.remove)),
		"POST /beats/{id}/delete":      a.private(a.unbeat),
		"GET /settings":                a.private(a.settings),
		"POST /settings/reset":         a.private(func(visit) (reply, error) { return see("/settings"), a.store.resetKeys() }),
		"GET /export.json":             a.private(a.export),
	} {
		mux.Handle(route, a.serve(work))
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", policy)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		mux.ServeHTTP(w, r)
	})
}

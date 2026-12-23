//! The routes. Every change is a POST that redirects, so reloading a page never records anything.

use std::{
    borrow::Cow,
    cmp::Ordering,
    sync::{Arc, Mutex, PoisonError},
};

use axum::{
    Router,
    body::{Body, Bytes},
    extract::{DefaultBodyLimit, State},
    http::{HeaderMap, HeaderName, Method, StatusCode, Uri, header},
    response::{IntoResponse, Response},
};
use hmac::{Hmac, KeyInit, Mac};
use jiff::{Timestamp, tz::TimeZone};
use serde::Serialize;
use sha2::{Digest, Sha256};
use subtle::ConstantTimeEq;

use crate::{
    calendar, days,
    store::{MAX_NAME, MAX_NOTE, Record, Store, slugify},
    views::{self, Card, JustDone},
};

const MAX_BODY: usize = 65_536;
const MAX_EVERY: i64 = 3_650;
const SESSION_SECS: i64 = 7_776_000;
const TRIES_PER_MINUTE: u32 = 10;
const COMMON: [(HeaderName, &str); 3] = [
    (
        header::CONTENT_SECURITY_POLICY,
        "default-src 'none'; style-src 'self'; img-src 'self'; manifest-src 'self'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'",
    ),
    (header::X_CONTENT_TYPE_OPTIONS, "nosniff"),
    (header::REFERRER_POLICY, "same-origin"),
];

pub struct App {
    pub store: Store,
    pub zone: TimeZone,
    pub password: String,
    /// The minute being counted, and the sign-in tries in it.
    pub throttle: (i64, u32),
}

enum Fault {
    /// What a form got wrong.
    Refused(String),
    Store(rusqlite::Error),
}

impl From<rusqlite::Error> for Fault {
    fn from(e: rusqlite::Error) -> Fault {
        Fault::Store(e)
    }
}

type Answer = Result<Response, Fault>;

fn refused<T>(why: impl Into<String>) -> Result<T, Fault> {
    Err(Fault::Refused(why.into()))
}

/// Turns what a form got wrong into a page.
fn trying(title: &str, answer: Answer) -> Answer {
    match answer {
        Err(Fault::Refused(why)) => Ok(oops(400, title, &why)),
        other => other,
    }
}

fn reply(status: u16, kind: &'static str, body: impl Into<Body>) -> Response {
    let status = StatusCode::from_u16(status).expect("every status here is a real one");
    (status, [(header::CONTENT_TYPE, kind)], body.into()).into_response()
}

fn html(status: u16, body: String) -> Response {
    reply(status, "text/html; charset=utf-8", body)
}

fn text(status: u16, body: &'static str) -> Response {
    reply(status, "text/plain", body)
}

fn json(status: u16, value: &impl Serialize) -> Response {
    reply(status, "application/json", serde_json::to_vec(value).expect("these types always serialize"))
}

fn asset(kind: &'static str, body: &'static str) -> Response {
    let mut r = reply(200, kind, body);
    r.headers_mut().insert(header::CACHE_CONTROL, "max-age=3600".parse().expect("valid"));
    r
}

fn see(path: &str) -> Response {
    (StatusCode::SEE_OTHER, [(header::LOCATION, path)]).into_response()
}

fn see_with_cookie(path: &str, cookie: String) -> Response {
    (StatusCode::SEE_OTHER, [(header::LOCATION, path), (header::SET_COOKIE, &cookie)]).into_response()
}

fn oops(status: u16, title: &str, detail: &str) -> Response {
    html(status, views::problem(title, detail))
}

fn missing() -> Response {
    oops(404, "Not here", "There's nothing at this address. It may have been deleted.")
}

#[derive(Serialize)]
struct ApiProblem {
    code: &'static str,
    message: &'static str,
}

/// Hashes first, so both sides have one length and the comparison gives nothing away.
fn same(a: &str, b: &str) -> bool {
    Sha256::digest(a).ct_eq(&Sha256::digest(b)).into()
}

fn safe_slug(to: &str) -> &str {
    if slugify(to) == to { to } else { "" }
}

/// The digits of an id or a time, and nothing else.
fn number(s: &str) -> Option<i64> {
    s.bytes().all(|b| b.is_ascii_digit()).then(|| s.parse().ok())?
}

fn read_every(value: &str) -> Result<Option<i64>, Fault> {
    if value.is_empty() {
        return Ok(None);
    }
    match number(value) {
        Some(n @ 1..=MAX_EVERY) => Ok(Some(n)),
        _ => refused(format!("The rhythm has to be a whole number of days from 1 to {MAX_EVERY}.")),
    }
}

fn read_name(name: &str) -> Result<&str, Fault> {
    if name.is_empty() {
        return refused("Give it a name.");
    }
    if name.chars().count() > MAX_NAME {
        return refused(format!("Keep the name under {MAX_NAME} characters."));
    }
    Ok(name)
}

/// One request, with what most handlers need worked out.
struct Visit<'a> {
    headers: &'a HeaderMap,
    query: &'a str,
    form: Vec<(Cow<'a, str>, Cow<'a, str>)>,
    now: i64,
    today: i64,
}

impl Visit<'_> {
    fn header(&self, name: impl header::AsHeaderName) -> Option<&str> {
        self.headers.get(name)?.to_str().ok()
    }

    fn raw_field(&self, name: &str) -> &str {
        self.form.iter().find(|(k, _)| k == name).map_or("", |(_, v)| v)
    }

    fn field(&self, name: &str) -> &str {
        self.raw_field(name).trim()
    }

    fn param(&self, name: &str) -> Cow<'_, str> {
        form_urlencoded::parse(self.query.as_bytes()).find(|(k, _)| k == name).map_or("".into(), |(_, v)| v)
    }

    fn is_https(&self) -> bool {
        self.header("x-forwarded-proto") == Some("https")
    }

    fn cross_site(&self) -> bool {
        if let Some(site) = self.header("sec-fetch-site") {
            return site != "same-origin" && site != "none";
        }
        let host = self.header(header::HOST).unwrap_or_default();
        self.header(header::ORIGIN)
            .is_some_and(|origin| origin.strip_prefix("https://").or_else(|| origin.strip_prefix("http://")) != Some(host))
    }

    fn cookie(&self, value: &str, age: i64) -> String {
        let secure = if self.is_https() { "; Secure" } else { "" };
        format!("pulse={value}; Path=/; Max-Age={age}; SameSite=Lax; HttpOnly{secure}")
    }
}

impl App {
    fn sign(&self, value: &str) -> rusqlite::Result<String> {
        let key = format!("{}:{}", self.store.key("session")?, self.password);
        let mut mac = Hmac::<Sha256>::new_from_slice(key.as_bytes()).expect("HMAC takes a key of any length");
        mac.update(value.as_bytes());
        Ok(mac.finalize().into_bytes().iter().map(|b| format!("{b:02x}")).collect())
    }

    fn signed_in(&self, v: &Visit) -> rusqlite::Result<bool> {
        if self.password.is_empty() {
            return Ok(true);
        }
        let cookies = v.header(header::COOKIE).unwrap_or_default();
        let found = cookies.split(';').find_map(|c| c.trim().strip_prefix("pulse=")?.split_once('.'));
        let Some((until, mark)) = found else { return Ok(false) };
        Ok(same(mark, &self.sign(until)?) && number(until).is_some_and(|end| end > v.now))
    }

    fn cards(&self, today: i64) -> rusqlite::Result<Vec<Card>> {
        let mut cards: Vec<Card> = self.store.all()?.into_iter().map(|r| Card::new(r, &self.zone, today)).collect();
        // Soonest due first, then things with no rhythm yet by name.
        cards.sort_by(|a, b| match (a.reading.due, b.reading.due) {
            (Some(x), Some(y)) => x.cmp(&y),
            (Some(_), None) => Ordering::Less,
            (None, Some(_)) => Ordering::Greater,
            (None, None) => a.record.thing.slug.cmp(&b.record.thing.slug),
        });
        Ok(cards)
    }

    /// The time a form's date means, or `None` for today or no date.
    fn read_when(&self, value: &str, today: i64) -> Result<Option<i64>, Fault> {
        if value.is_empty() {
            return Ok(None);
        }
        match days::parse(value) {
            None => refused("That date isn't one Pulse can read."),
            Some(day) if day > today => refused("That day hasn't happened yet."),
            Some(day) if day < 0 => refused("Pulse only goes back to 1970."),
            Some(day) => Ok((day != today).then(|| days::noon(day, &self.zone))),
        }
    }

    fn just_done(&self, v: &Visit) -> rusqlite::Result<Option<JustDone>> {
        let Some(id) = number(&v.param("done")) else { return Ok(None) };
        Ok(self.store.owner(id)?.map(|(_, name)| JustDone { id, name }))
    }

    fn login(&mut self, v: &Visit) -> Answer {
        if self.password.is_empty() {
            return Ok(see("/"));
        }
        let to = safe_slug(v.field("to"));
        let minute = v.now / 60;
        if self.throttle.0 != minute {
            self.throttle = (minute, 0);
        }
        self.throttle.1 += 1;
        if self.throttle.1 > TRIES_PER_MINUTE {
            return Ok(html(429, views::login(to, "Too many tries. Wait a minute.")));
        }
        if !same(v.raw_field("password"), &self.password) {
            return Ok(html(401, views::login(to, "That isn't the password.")));
        }
        let until = (v.now + SESSION_SECS).to_string();
        let cookie = v.cookie(&format!("{until}.{}", self.sign(&until)?), SESSION_SECS);
        let path = if to.is_empty() { "/".into() } else { format!("/t/{to}") };
        Ok(see_with_cookie(&path, cookie))
    }

    fn api(&self, method: &Method, path: &[&str], v: &Visit) -> Answer {
        #[derive(Serialize)]
        struct Row<'a> {
            slug: &'a str,
            name: &'a str,
            state: &'a str,
            every_days: Option<i64>,
            chosen: bool,
            days_since: Option<i64>,
            last: Option<String>,
            due: Option<String>,
        }
        #[derive(Serialize)]
        struct Done<'a> {
            slug: &'a str,
            at: String,
        }
        let given = v.header(header::AUTHORIZATION).and_then(|a| a.split_once(' '));
        let given = given.filter(|(scheme, _)| scheme.eq_ignore_ascii_case("bearer")).map_or("", |(_, key)| key);
        if !same(given, &self.store.key("api")?) {
            return Ok(json(401, &ApiProblem { code: "unauthorized", message: "send the key from Settings as a bearer token" }));
        }
        match (method.as_str(), path) {
            ("GET", ["things"]) => {
                let cards = self.cards(v.today)?;
                let rows: Vec<_> = cards
                    .iter()
                    .map(|Card { record, reading, .. }| Row {
                        slug: &record.thing.slug,
                        name: &record.thing.name,
                        state: reading.state.name(),
                        every_days: reading.every,
                        chosen: record.thing.every.is_some(),
                        days_since: reading.since,
                        last: record.beats.last().map(|b| days::stamp(b.at)),
                        due: reading.due.map(days::iso),
                    })
                    .collect();
                Ok(json(200, &rows))
            }
            ("POST", ["things", slug, "beat"]) => {
                let Some(found) = self.store.find(slug)? else {
                    return Ok(json(404, &ApiProblem { code: "not_found", message: "no thing has that address" }));
                };
                let (_, at) = self.store.beat_now(found.thing.id, v.now, "")?;
                Ok(json(200, &Done { slug, at: days::stamp(at) }))
            }
            _ => Ok(text(404, "Not Found")),
        }
    }

    fn add(&self, v: &Visit) -> Answer {
        let name = read_name(v.field("name"))?;
        let every = read_every(v.field("every"))?;
        let at = self.read_when(v.field("on"), v.today)?.unwrap_or(v.now);
        let id = self.store.add(name, every)?;
        if !v.field("on").is_empty() {
            self.store.beat(id, at, "")?;
        }
        Ok(see("/"))
    }

    fn beat(&self, v: &Visit, Record { thing, .. }: &Record) -> Answer {
        let note = v.field("note");
        if note.len() > MAX_NOTE * 4 {
            return refused("That note is too long.");
        }
        let id = match self.read_when(v.field("on"), v.today)? {
            Some(at) => self.store.beat(thing.id, at, note)?,
            None => self.store.beat_now(thing.id, v.now, note)?.0,
        };
        Ok(see(&if v.field("back") == "home" { format!("/?done={id}") } else { format!("/t/{}?done={id}", thing.slug) }))
    }

    fn edit(&self, v: &Visit, Record { thing, .. }: &Record) -> Answer {
        self.store.edit(thing.id, read_name(v.field("name"))?, read_every(v.field("every"))?)?;
        Ok(see(&format!("/t/{}", thing.slug)))
    }

    fn unbeat(&self, v: &Visit, id: &str) -> Answer {
        let slug = number(id).map_or(Ok(None), |id| self.store.unbeat(id))?;
        Ok(match slug {
            Some(slug) if v.field("back") != "home" => see(&format!("/t/{slug}")),
            _ => see("/"),
        })
    }

    fn settings(&self, v: &Visit) -> Answer {
        let scheme = if v.is_https() { "https" } else { "http" };
        let origin = format!("{scheme}://{}", v.header(header::HOST).unwrap_or("localhost"));
        Ok(html(200, views::settings(&origin, &self.store.key("api")?, &self.store.key("calendar")?, !self.password.is_empty())))
    }

    fn export(&self, now: i64) -> Answer {
        #[derive(Serialize)]
        struct Export {
            exported_at: String,
            things: Vec<ThingRow>,
        }
        #[derive(Serialize)]
        struct ThingRow {
            slug: String,
            name: String,
            every_days: Option<i64>,
            beats: Vec<BeatRow>,
        }
        #[derive(Serialize)]
        struct BeatRow {
            at: String,
            note: String,
        }
        let things = self.store.all()?.into_iter().map(|Record { thing, beats }| ThingRow {
            slug: thing.slug,
            name: thing.name,
            every_days: thing.every,
            beats: beats.into_iter().map(|b| BeatRow { at: days::stamp(b.at), note: b.note }).collect(),
        });
        Ok(json(200, &Export { exported_at: days::stamp(now), things: things.collect() }))
    }

    /// The pages behind the password.
    fn private(&self, method: &Method, path: &[&str], v: &Visit) -> Answer {
        let (work, slug) = match (method.as_str(), path) {
            ("GET", [""]) => return Ok(html(200, views::home(&self.cards(v.today)?, self.just_done(v)?.as_ref(), v.today))),
            ("POST", ["things"]) => return trying("Couldn't add that", self.add(v)),
            ("POST", ["beats", id, "delete"]) => return self.unbeat(v, id),
            ("GET", ["settings"]) => return self.settings(v),
            ("POST", ["settings", "reset"]) => {
                self.store.reset_keys()?;
                return Ok(see("/settings"));
            }
            ("GET", ["export.json"]) => return self.export(v.now),
            ("GET", ["t", slug]) => ("", slug),
            ("POST", ["t", slug, work @ ("beat" | "edit" | "delete")]) => (*work, slug),
            _ => return Ok(text(404, "Not Found")),
        };
        let Some(found) = self.store.find(slug)? else { return Ok(missing()) };
        match work {
            "beat" => trying("Couldn't record that", self.beat(v, &found)),
            "edit" => trying("Couldn't save that", self.edit(v, &found)),
            "delete" => {
                self.store.remove(found.thing.id)?;
                Ok(see("/"))
            }
            _ => {
                let card = Card::new(found, &self.zone, v.today);
                Ok(html(200, views::thing(&card, self.just_done(v)?.as_ref(), v.today)))
            }
        }
    }

    fn answer(&mut self, method: &Method, path: &str, v: &Visit) -> Answer {
        let parts: Vec<&str> = path.trim_start_matches('/').split('/').collect();
        if let ["api", rest @ ..] = parts.as_slice() {
            return self.api(method, rest, v);
        }
        if method == Method::POST && v.cross_site() {
            return Ok(oops(403, "Blocked", "Another site tried to change something here."));
        }
        match (method.as_str(), parts.as_slice()) {
            ("GET", ["style.css"]) => Ok(asset("text/css; charset=utf-8", include_str!("../public/style.css"))),
            ("GET", ["icon.svg"]) => Ok(asset("image/svg+xml", include_str!("../public/icon.svg"))),
            ("GET", ["manifest.webmanifest"]) => Ok(asset("application/manifest+json", include_str!("../public/manifest.webmanifest"))),
            ("GET", ["healthz"]) => {
                self.store.ping()?;
                Ok(text(200, "ok\n"))
            }
            ("GET", ["login"]) => Ok(html(200, views::login(safe_slug(&v.param("to")), ""))),
            ("POST", ["login"]) => self.login(v),
            ("POST", ["logout"]) => Ok(see_with_cookie("/login", v.cookie("", 0))),
            ("GET", ["calendar.ics"]) if same(&v.param("key"), &self.store.key("calendar")?) => {
                Ok(reply(200, "text/calendar; charset=utf-8", calendar::feed(&self.cards(v.today)?, v.today)))
            }
            ("GET", ["calendar.ics"]) => Ok(text(403, "wrong key\n")),
            (_, parts) if self.signed_in(v)? => self.private(method, parts, v),
            ("GET", ["t", slug]) if !safe_slug(slug).is_empty() => Ok(see(&format!("/login?to={slug}"))),
            _ => Ok(see("/login")),
        }
    }
}

async fn serve(State(app): State<Arc<Mutex<App>>>, method: Method, uri: Uri, headers: HeaderMap, body: Bytes) -> Response {
    // The server has one thread and SQLite answers quickly, so requests simply take turns.
    let mut app = app.lock().unwrap_or_else(PoisonError::into_inner);
    let now = Timestamp::now().as_second();
    let v = Visit {
        headers: &headers,
        query: uri.query().unwrap_or_default(),
        form: form_urlencoded::parse(&body).collect(),
        now,
        today: days::day_of(now, &app.zone),
    };
    let method = if method == Method::HEAD { Method::GET } else { method };
    let mut response = app.answer(&method, uri.path(), &v).unwrap_or_else(|fault| {
        match fault {
            Fault::Refused(why) => eprintln!("pulse: {why}"),
            Fault::Store(e) => eprintln!("pulse: {e}"),
        }
        oops(500, "Something broke", "Pulse couldn't read or save its data. The server's log says why.")
    });
    let headers = response.headers_mut();
    for (name, value) in COMMON {
        headers.insert(name, header::HeaderValue::from_static(value));
    }
    headers.entry(header::CACHE_CONTROL).or_insert(header::HeaderValue::from_static("no-store"));
    response
}

pub fn router(app: App) -> Router {
    Router::new().fallback(serve).layer(DefaultBodyLimit::max(MAX_BODY)).with_state(Arc::new(Mutex::new(app)))
}

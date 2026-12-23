// The routes. Every change is a POST that redirects, so reloading a page never records anything.
import { createHash, createHmac, timingSafeEqual } from "node:crypto";
import { readFileSync } from "node:fs";
import { createServer } from "node:http";
import { feed } from "./calendar.js";
import { dayOf, iso, noon, parseDay } from "./days.js";
import { MAX_NAME, MAX_NOTE, slugify } from "./store.js";
import * as views from "./views.js";

const MAX_BODY = 65_536;
const SESSION_SECS = 7_776_000;
const TRIES_PER_MINUTE = 10;
const MAX_EVERY = 3_650;
const COMMON = {
  "Content-Security-Policy": "default-src 'none'; style-src 'self'; img-src 'self'; manifest-src 'self'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'",
  "X-Content-Type-Options": "nosniff",
  "Referrer-Policy": "same-origin",
};

const asset = (name, type) => ({ status: 200, type, body: readFileSync(new URL(`public/${name}`, import.meta.url)), headers: { "Cache-Control": "max-age=3600" } });
const ASSETS = {
  "/style.css": asset("style.css", "text/css; charset=utf-8"),
  "/icon.svg": asset("icon.svg", "image/svg+xml"),
  "/manifest.webmanifest": asset("manifest.webmanifest", "application/manifest+json"),
};

const html = (status, body) => ({ status, type: "text/html; charset=utf-8", body });
const text = (status, body) => ({ status, type: "text/plain", body });
const json = (status, value) => ({ status, type: "application/json", body: JSON.stringify(value) });
const see = (path, headers = {}) => ({ status: 303, body: "", headers: { Location: path, ...headers } });
const oops = (status, title, detail) => html(status, views.problem(title, detail));
const missing = () => oops(404, "Not here", "There's nothing at this address. It may have been deleted.");

const sha = (s) => createHash("sha256").update(s).digest();
/** Hashing first makes both sides the same length, so the comparison gives nothing away. */
const same = (a, b) => timingSafeEqual(sha(a), sha(b));
const stamp = (at) => new Date(at * 1000).toISOString().replace(".000Z", "Z");
const isHttps = (req) => req.headers["x-forwarded-proto"] === "https";
const safeSlug = (to) => (to && slugify(to) === to ? to : "");

/** What a form got wrong. */
class Refused extends Error {}

function readEvery(value) {
  if (!value) return null;
  const n = /^\d+$/.test(value) ? Number(value) : 0;
  if (n < 1 || n > MAX_EVERY) throw new Refused(`The rhythm has to be a whole number of days from 1 to ${MAX_EVERY}.`);
  return n;
}

function readName(name) {
  if (!name) throw new Refused("Give it a name.");
  if ([...name].length > MAX_NAME) throw new Refused(`Keep the name under ${MAX_NAME} characters.`);
  return name;
}

function crossSite(req) {
  const site = req.headers["sec-fetch-site"];
  if (site !== undefined) return site !== "same-origin" && site !== "none";
  const { origin, host = "" } = req.headers;
  return origin !== undefined && origin !== `http://${host}` && origin !== `https://${host}`;
}

export function createApp({ store, offset, password }) {
  let minute = 0, tries = 0;

  const sign = (value) => createHmac("sha256", `${store.key("session")}:${password}`).update(value).digest("hex");
  const cookie = (req, value, age) => ({
    "Set-Cookie": `pulse=${value}; Path=/; Max-Age=${age}; SameSite=Lax; HttpOnly${isHttps(req) ? "; Secure" : ""}`,
  });

  function signedIn(req, now) {
    if (!password) return true;
    const found = /(?:^|;\s*)pulse=(\d+)\.([0-9a-f]{64})(?:;|$)/.exec(req.headers.cookie ?? "");
    return !!found && same(found[2], sign(found[1])) && Number(found[1]) > now;
  }

  // Soonest due first, then things with no rhythm yet by name.
  const cards = (today) =>
    store.all().map((r) => views.card(r, offset, today)).sort((a, b) => {
      const [x, y] = [a.reading.due ?? Infinity, b.reading.due ?? Infinity];
      if (x !== y) return x - y;
      return x === Infinity && a.thing.slug < b.thing.slug ? -1 : x === Infinity ? 1 : 0;
    });

  function readWhen(value, today) {
    if (!value) return null;
    const day = parseDay(value);
    if (day === null) throw new Refused("That date isn't one Pulse can read.");
    if (day > today) throw new Refused("That day hasn't happened yet.");
    if (day < 0) throw new Refused("Pulse only goes back to 1970.");
    return day === today ? null : noon(day, offset);
  }

  /** Runs a form's work, turning a `Refused` into a page. */
  function trying(title, work) {
    try {
      return work();
    } catch (e) {
      if (e instanceof Refused) return oops(400, title, e.message);
      throw e;
    }
  }

  const doneNotice = ({ query }) => {
    const id = /^\d{1,15}$/.test(query.get("done") ?? "") ? Number(query.get("done")) : 0;
    const owner = id ? store.owner(id) : null;
    return owner ? { id, name: owner.name } : null;
  };

  const withThing = (work, none = missing) => (c) => {
    const found = store.find(c.param);
    return found ? work(c, found) : none();
  };

  function login({ req, form, now, field }) {
    if (!password) return see("/");
    const thisMinute = Math.floor(now / 60);
    if (minute !== thisMinute) [minute, tries] = [thisMinute, 0];
    const to = safeSlug(field("to"));
    if (tries++ >= TRIES_PER_MINUTE) return html(429, views.login(to, "Too many tries. Wait a minute."));
    if (!same(form.get("password") ?? "", password)) return html(401, views.login(to, "That isn't the password."));
    const until = String(now + SESSION_SECS);
    return see(to ? `/t/${to}` : "/", cookie(req, `${until}.${sign(until)}`, SESSION_SECS));
  }

  // Open to anyone, or guarded by their own key.
  const PUBLIC = {
    "GET /healthz": () => (store.ping(), text(200, "ok\n")),
    "GET /login": ({ query }) => html(200, views.login(safeSlug(query.get("to") ?? ""), "")),
    "POST /login": login,
    "POST /logout": ({ req }) => see("/login", cookie(req, "", 0)),
    "GET /calendar.ics": ({ query, today }) =>
      same(query.get("key") ?? "", store.key("calendar"))
        ? { status: 200, type: "text/calendar; charset=utf-8", body: feed(cards(today), today) }
        : text(403, "wrong key\n"),
    "GET /api/things": ({ today }) =>
      json(200, cards(today).map(({ thing, beats, reading }) => ({
        slug: thing.slug, name: thing.name, state: reading.state, every_days: reading.every, chosen: thing.every !== null,
        days_since: reading.since, last: beats.length ? stamp(beats.at(-1).at) : null, due: reading.due === null ? null : iso(reading.due),
      }))),
    "POST /api/things/:/beat": withThing(
      ({ param, now }, { thing }) => json(200, { slug: param, at: stamp(store.beatNow(thing.id, now, "").at) }),
      () => json(404, { code: "not_found", message: "no thing has that address" })),
  };

  // Behind the password.
  const PRIVATE = {
    "GET /": (c) => html(200, views.home(cards(c.today), doneNotice(c), c.today)),
    "POST /things": ({ field, now, today }) => trying("Couldn't add that", () => {
      const name = readName(field("name"));
      const every = readEvery(field("every"));
      const at = readWhen(field("on"), today) ?? now;
      const thing = store.add(name, every);
      if (field("on")) store.beat(thing.id, at, "");
      return see("/");
    }),
    "GET /t/:": withThing((c, found) => html(200, views.thing(views.card(found, offset, c.today), doneNotice(c), c.today))),
    "POST /t/:/beat": withThing(({ param, field, now, today }, { thing }) => trying("Couldn't record that", () => {
      const note = field("note");
      if (Buffer.byteLength(note) > MAX_NOTE * 4) throw new Refused("That note is too long.");
      const at = readWhen(field("on"), today);
      const saved = at === null ? store.beatNow(thing.id, now, note) : store.beat(thing.id, at, note);
      return see(field("back") === "home" ? `/?done=${saved.id}` : `/t/${param}?done=${saved.id}`);
    })),
    "POST /t/:/edit": withThing(({ param, field }, { thing }) => trying("Couldn't save that", () => {
      store.edit(thing.id, readName(field("name")), readEvery(field("every")));
      return see(`/t/${param}`);
    })),
    "POST /t/:/delete": withThing((_, { thing }) => (store.remove(thing.id), see("/"))),
    "POST /beats/:/delete": ({ param, field }) => {
      const slug = /^\d{1,15}$/.test(param) ? store.unbeat(Number(param)) : null;
      return see(!slug || field("back") === "home" ? "/" : `/t/${slug}`);
    },
    "GET /settings": ({ req }) => html(200, views.settings({
      origin: `${isHttps(req) ? "https" : "http"}://${req.headers.host ?? "localhost"}`,
      apiKey: store.key("api"), calendarKey: store.key("calendar"), hasPassword: !!password,
    })),
    "POST /settings/reset": () => (store.resetKeys(), see("/settings")),
    "GET /export.json": ({ now }) => json(200, {
      exported_at: stamp(now),
      things: store.all().map(({ thing, beats }) => ({
        slug: thing.slug, name: thing.name, every_days: thing.every, beats: beats.map((b) => ({ at: stamp(b.at), note: b.note })),
      })),
    }),
  };

  function answer(req, body) {
    const [path, search = ""] = req.url.split("?", 2);
    const method = req.method === "HEAD" ? "GET" : req.method;
    if (method === "GET" && Object.hasOwn(ASSETS, path)) return ASSETS[path];
    // `/t/<name>`, `/beats/<id>/…` and `/api/things/<name>/…` carry one parameter.
    const m = /^(\/t\/|\/beats\/|\/api\/things\/)([^/]+)(.*)$/.exec(path);
    const route = `${method} ${m ? `${m[1]}:${m[3]}` : path}`;
    const open = Object.hasOwn(PUBLIC, route) ? PUBLIC[route] : null;
    const handler = open ?? (Object.hasOwn(PRIVATE, route) ? PRIVATE[route] : null);
    if (!handler) return text(404, "Not Found");

    const now = Math.floor(Date.now() / 1000);
    const form = new URLSearchParams(body);
    const c = {
      req, form, now, today: dayOf(now, offset), param: m?.[2] ?? "",
      query: new URLSearchParams(search), field: (name) => (form.get(name) ?? "").trim(),
    };
    if (path.startsWith("/api/")) {
      const key = /^Bearer (.*)$/i.exec(req.headers.authorization ?? "")?.[1] ?? "";
      if (!same(key, store.key("api"))) return json(401, { code: "unauthorized", message: "send the key from Settings as a bearer token" });
    } else if (method === "POST" && crossSite(req)) {
      return oops(403, "Blocked", "Another site tried to change something here.");
    }
    if (!open && !signedIn(req, now)) return see(route === "GET /t/:" ? `/login?to=${safeSlug(c.param)}` : "/login");
    return handler(c);
  }

  function send(res, { status, type, body, headers }) {
    if (type) res.setHeader("Content-Type", type);
    res.writeHead(status, { "Cache-Control": "no-store", ...COMMON, "Content-Length": Buffer.byteLength(body), ...headers });
    res.end(body);
  }

  return createServer((req, res) => {
    const chunks = [];
    let size = 0;
    req.on("data", (chunk) => {
      size += chunk.length;
      if (size <= MAX_BODY) chunks.push(chunk);
    });
    req.on("end", () => {
      if (size > MAX_BODY) return send(res, text(413, "Content Too Large"));
      try {
        send(res, answer(req, Buffer.concat(chunks).toString()));
      } catch (e) {
        console.error("pulse:", e);
        send(res, oops(500, "Something broke", "Pulse couldn't read or save its data. The server's log says why."));
      }
    });
  });
}

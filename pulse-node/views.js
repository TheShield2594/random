// The pages. Text that came from a person only reaches HTML through `esc`.
import * as days from "./days.js";
import * as rhythm from "./rhythm.js";
import { svg } from "./trace.js";

const ENTITIES = { "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" };
const esc = (s) => s.replace(/[&<>"']/g, (c) => ENTITIES[c]);

export function card({ thing, beats }, offset, today) {
  const at = beats.map((b) => days.dayOf(b.at, offset));
  return { thing, beats, days: at, reading: rhythm.read(at, thing.every, today) };
}

function page(title, nav, body) {
  const top = nav ? '<header class="top"><a class="brand" href="/">Pulse</a><nav><a href="/settings">Settings</a></nav></header>' : "";
  return `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>${esc(title)}</title><link rel="stylesheet" href="/style.css"><link rel="icon" href="/icon.svg" type="image/svg+xml"><link rel="manifest" href="/manifest.webmanifest"></head><body>${top}<main>${body}</main></body></html>`;
}

function when(c) {
  const { since, every } = c.reading;
  let tail;
  if (every !== null) {
    tail = `${c.thing.every !== null ? ", aiming for " : ", usually "}${days.every(every)}`;
  } else {
    const left = 3 - Math.min(2, rhythm.gaps(c.days).length + (c.days.length ? 1 : 0));
    tail = left === 1 ? ", once more to learn the rhythm" : `, ${left} more times to learn the rhythm`;
  }
  return `<p class="when"><b>${since === null ? "never yet" : days.ago(since)}</b>${tail}</p>`;
}

const strip = (c, today) => `<div class="strip">${svg(c.days, c.reading.due, today)}</div>`;

function row(c, today) {
  const { slug, name } = c.thing;
  return `<li class="thing ${c.reading.state}"><div class="what"><a class="name" href="/t/${slug}">${esc(name)}</a>${when(c)}</div>${strip(c, today)}<form method="post" action="/t/${slug}/beat"><input type="hidden" name="back" value="home"><button aria-label="Did it: ${esc(name)}">Did it</button></form></li>`;
}

const notice = (done, back) =>
  done ? `<div class="notice" role="status"><span>Recorded: ${esc(done.name)}</span><form method="post" action="/beats/${done.id}/delete"><input type="hidden" name="back" value="${back}"><button class="plain">Undo</button></form></div>` : "";

function group(title, state, cards, today) {
  const some = cards.filter((c) => c.reading.state === state);
  if (!some.length) return "";
  return `<h2>${title} <span>${some.length}</span></h2><ul class="things">${some.map((c) => row(c, today)).join("")}</ul>`;
}

const thingFields = (name, every) =>
  `<label class="wide">What is it?<input name="name" required maxlength="80" autocomplete="off" placeholder="Change the furnace filter"${name ? ` value="${esc(name)}"` : ""}></label><label>Every how many days? <small>optional</small><input name="every" type="number" inputmode="numeric" min="1" max="3650" placeholder="Learn it"${every !== null ? ` value="${every}"` : ""}></label>`;

export function home(cards, done, today) {
  const none = cards.length === 0;
  const intro = none ? "<h1>When did I last…?</h1><p>Add something you do now and then but never on a schedule. Tap <b>Did it</b> whenever you do it. After three different days Pulse knows your usual rhythm and tells you when you've slipped.</p>" : "";
  return page("Pulse", true,
    notice(done, "home") + intro +
    group("Overdue", "overdue", cards, today) + group("Due about now", "soon", cards, today) +
    group("On rhythm", "steady", cards, today) + group("Still learning", "learning", cards, today) +
    `<details${none ? " open" : ""}><summary>Add a thing</summary><form class="fields" method="post" action="/things">${thingFields("", null)}<label>Last done <small>optional</small><input name="on" type="date" max="${days.iso(today)}"></label><button>Add</button></form></details>`);
}

export function thing(c, done, today) {
  const { slug, name, every } = c.thing;
  const { due, state } = c.reading;
  const now = days.iso(today);
  let history = "";
  if (c.days.length) {
    let rows = "";
    for (let i = c.days.length - 1; i >= 0; i--) {
      const day = days.long(c.days[i]);
      const gap = i ? c.days[i] - c.days[i - 1] : null;
      rows += `<tr><td>${day}</td><td>${gap === null ? "" : gap === 0 ? "same day" : days.span(gap)}</td><td class="note">${esc(c.beats[i].note)}</td><td><form method="post" action="/beats/${c.beats[i].id}/delete"><input type="hidden" name="back" value="${slug}"><button class="plain" aria-label="Remove ${day}">Remove</button></form></td></tr>`;
    }
    history = `<h2>History <span>${c.days.length}</span></h2><table><thead><tr><th>Day</th><th>Gap</th><th>Note</th><th></th></tr></thead><tbody>${rows}</tbody></table>`;
  }
  const next = due !== null && due >= today ? `<p class="when">Next expected ${days.long(due)}</p>` : "";
  return page(name, true,
    `${notice(done, slug)}<div class="big ${state}"><h1>${esc(name)}</h1>${when(c)}${next}${strip(c, today)}</div><form class="fields" method="post" action="/t/${slug}/beat"><label>When<input name="on" type="date" required value="${now}" max="${now}"></label><label>Note <small>optional</small><input name="note" maxlength="280" autocomplete="off"></label><button>Did it</button></form>${history}<details><summary>Edit</summary><form class="fields" method="post" action="/t/${slug}/edit">${thingFields(name, every)}<button>Save</button></form></details><details><summary>Delete</summary><form method="post" action="/t/${slug}/delete"><p>This deletes the thing and its whole history. It can't be undone.</p><button class="danger">Delete for good</button></form></details>`);
}

export function settings({ origin, apiKey, calendarKey, hasPassword }) {
  const calendar = esc(`${origin}/calendar.ics?key=${calendarKey}`);
  const curl = esc(`curl -X POST -H 'Authorization: Bearer ${apiKey}' \\\n  ${origin}/api/things/furnace-filter/beat`);
  const out = hasPassword ? '<form method="post" action="/logout"><p></p><button class="quiet">Sign out</button></form>' : "";
  return page("Settings · Pulse", true,
    `<h1>Settings</h1><h2>Calendar</h2><p>Subscribe to this address in any calendar app to see what's due. Anyone with the address can read it.</p><pre>${calendar}</pre><h2>Shortcuts and scripts</h2><p>Record something from a phone shortcut, a smart button or a script. Swap in the last part of the thing's address.</p><pre>${curl}</pre><p>The same key reads everything as JSON from <code>/api/things</code>.</p><h2>Your data</h2><p><a href="/export.json" download="pulse.json">Download everything as JSON</a></p><h2>Access</h2><form method="post" action="/settings/reset"><p>Make new keys and sign out every device. Calendars and scripts using the old keys stop working.</p><button class="danger">Reset keys</button></form>${out}`);
}

export function login(to, wrong) {
  const alert = wrong ? `<div class="notice bad" role="alert">${esc(wrong)}</div>` : "";
  return page("Sign in · Pulse", false,
    `<div class="login"><h1>Pulse</h1>${alert}<form method="post" action="/login"><input type="hidden" name="to" value="${esc(to)}"><label>Password<input name="password" type="password" required autofocus autocomplete="current-password"></label><button>Sign in</button></form></div>`);
}

export const problem = (title, detail) =>
  page(title, true, `<h1>${esc(title)}</h1><p>${esc(detail)}</p><p><a href="/">Back to everything</a></p>`);

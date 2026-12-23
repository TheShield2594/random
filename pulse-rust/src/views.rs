//! The pages. Text that came from a person only reaches HTML through `Esc`.

use std::fmt::{self, Display, Formatter, Write};

use jiff::tz::TimeZone;

use crate::{
    days,
    rhythm::{self, Reading, State},
    store::Record,
    trace,
};

struct Esc<'a>(&'a str);

impl Display for Esc<'_> {
    fn fmt(&self, f: &mut Formatter) -> fmt::Result {
        let mut rest = self.0;
        while let Some(i) = rest.find(['&', '<', '>', '"', '\'']) {
            f.write_str(&rest[..i])?;
            f.write_str(match rest.as_bytes()[i] {
                b'&' => "&amp;",
                b'<' => "&lt;",
                b'>' => "&gt;",
                b'"' => "&quot;",
                _ => "&#39;",
            })?;
            rest = &rest[i + 1..];
        }
        f.write_str(rest)
    }
}

pub struct Card {
    pub record: Record,
    pub days: Vec<i64>,
    pub reading: Reading,
}

impl Card {
    pub fn new(record: Record, zone: &TimeZone, today: i64) -> Card {
        let days: Vec<i64> = record.beats.iter().map(|b| days::day_of(b.at, zone)).collect();
        let reading = rhythm::read(&days, record.thing.every, today);
        Card { record, days, reading }
    }
}

/// The beat a page offers to undo.
pub struct JustDone {
    pub id: i64,
    pub name: String,
}

fn page(title: &str, nav: bool, body: impl FnOnce(&mut String) -> fmt::Result) -> String {
    let mut out = format!(
        r#"<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>{}</title><link rel="stylesheet" href="/style.css"><link rel="icon" href="/icon.svg" type="image/svg+xml"><link rel="manifest" href="/manifest.webmanifest"></head><body>"#,
        Esc(title)
    );
    if nav {
        out += r#"<header class="top"><a class="brand" href="/">Pulse</a><nav><a href="/settings">Settings</a></nav></header>"#;
    }
    out += "<main>";
    body(&mut out).expect("writing to a String can't fail");
    out + "</main></body></html>"
}

fn when(out: &mut String, card: &Card) -> fmt::Result {
    let since = card.reading.since.map_or("never yet".into(), days::ago);
    write!(out, r#"<p class="when"><b>{since}</b>"#)?;
    if let Some(every) = card.reading.every {
        let how = if card.record.thing.every.is_some() { "aiming for" } else { "usually" };
        write!(out, ", {how} {}", days::every(every))?;
    } else {
        let seen = rhythm::gaps(&card.days).len() + usize::from(!card.days.is_empty());
        match 3 - seen.min(2) {
            1 => out.push_str(", once more to learn the rhythm"),
            left => write!(out, ", {left} more times to learn the rhythm")?,
        }
    }
    out.write_str("</p>")
}

fn strip(out: &mut String, card: &Card, today: i64) -> fmt::Result {
    out.push_str(r#"<div class="strip">"#);
    trace::write(out, &card.days, card.reading.due, today)?;
    out.write_str("</div>")
}

fn notice(out: &mut String, done: Option<&JustDone>, back: &str) -> fmt::Result {
    let Some(JustDone { id, name }) = done else { return Ok(()) };
    write!(
        out,
        r#"<div class="notice" role="status"><span>Recorded: {}</span><form method="post" action="/beats/{id}/delete"><input type="hidden" name="back" value="{back}"><button class="plain">Undo</button></form></div>"#,
        Esc(name)
    )
}

fn group(out: &mut String, title: &str, state: State, cards: &[Card], today: i64) -> fmt::Result {
    let some = || cards.iter().filter(|c| c.reading.state == state);
    let count = some().count();
    if count == 0 {
        return Ok(());
    }
    write!(out, r#"<h2>{title} <span>{count}</span></h2><ul class="things">"#)?;
    for card in some() {
        let (slug, name) = (&card.record.thing.slug, Esc(&card.record.thing.name));
        write!(out, r#"<li class="thing {}"><div class="what"><a class="name" href="/t/{slug}">{name}</a>"#, state.name())?;
        when(out, card)?;
        out.push_str("</div>");
        strip(out, card, today)?;
        write!(
            out,
            r#"<form method="post" action="/t/{slug}/beat"><input type="hidden" name="back" value="home"><button aria-label="Did it: {name}">Did it</button></form></li>"#
        )?;
    }
    out.write_str("</ul>")
}

fn thing_fields(out: &mut String, name: &str, every: Option<i64>) -> fmt::Result {
    out.push_str(r#"<label class="wide">What is it?<input name="name" required maxlength="80" autocomplete="off" placeholder="Change the furnace filter""#);
    if !name.is_empty() {
        write!(out, r#" value="{}""#, Esc(name))?;
    }
    out.push_str(r#"></label><label>Every how many days? <small>optional</small><input name="every" type="number" inputmode="numeric" min="1" max="3650" placeholder="Learn it""#);
    if let Some(every) = every {
        write!(out, r#" value="{every}""#)?;
    }
    out.write_str("></label>")
}

pub fn home(cards: &[Card], done: Option<&JustDone>, today: i64) -> String {
    page("Pulse", true, |out| {
        notice(out, done, "home")?;
        if cards.is_empty() {
            out.push_str("<h1>When did I last…?</h1><p>Add something you do now and then but never on a schedule. Tap <b>Did it</b> whenever you do it. After three different days Pulse knows your usual rhythm and tells you when you've slipped.</p>");
        }
        group(out, "Overdue", State::Overdue, cards, today)?;
        group(out, "Due about now", State::Soon, cards, today)?;
        group(out, "On rhythm", State::Steady, cards, today)?;
        group(out, "Still learning", State::Learning, cards, today)?;
        let open = if cards.is_empty() { " open" } else { "" };
        write!(out, r#"<details{open}><summary>Add a thing</summary><form class="fields" method="post" action="/things">"#)?;
        thing_fields(out, "", None)?;
        write!(
            out,
            r#"<label>Last done <small>optional</small><input name="on" type="date" max="{}"></label><button>Add</button></form></details>"#,
            days::iso(today)
        )
    })
}

pub fn thing(card: &Card, done: Option<&JustDone>, today: i64) -> String {
    let Record { thing, beats } = &card.record;
    let (slug, now) = (&thing.slug, days::iso(today));
    page(&thing.name, true, |out| {
        notice(out, done, slug)?;
        write!(out, r#"<div class="big {}"><h1>{}</h1>"#, card.reading.state.name(), Esc(&thing.name))?;
        when(out, card)?;
        if let Some(due) = card.reading.due.filter(|&due| due >= today) {
            write!(out, r#"<p class="when">Next expected {}</p>"#, days::long(due))?;
        }
        strip(out, card, today)?;
        write!(
            out,
            r#"</div><form class="fields" method="post" action="/t/{slug}/beat"><label>When<input name="on" type="date" required value="{now}" max="{now}"></label><label>Note <small>optional</small><input name="note" maxlength="280" autocomplete="off"></label><button>Did it</button></form>"#
        )?;
        if !beats.is_empty() {
            write!(
                out,
                "<h2>History <span>{}</span></h2><table><thead><tr><th>Day</th><th>Gap</th><th>Note</th><th></th></tr></thead><tbody>",
                beats.len()
            )?;
            for (i, beat) in beats.iter().enumerate().rev() {
                let day = days::long(card.days[i]);
                let gap = match i.checked_sub(1).map(|before| card.days[i] - card.days[before]) {
                    None => String::new(),
                    Some(0) => "same day".into(),
                    Some(gap) => days::span(gap),
                };
                write!(
                    out,
                    r#"<tr><td>{day}</td><td>{gap}</td><td class="note">{}</td><td><form method="post" action="/beats/{}/delete"><input type="hidden" name="back" value="{slug}"><button class="plain" aria-label="Remove {day}">Remove</button></form></td></tr>"#,
                    Esc(&beat.note),
                    beat.id
                )?;
            }
            out.push_str("</tbody></table>");
        }
        write!(out, r#"<details><summary>Edit</summary><form class="fields" method="post" action="/t/{slug}/edit">"#)?;
        thing_fields(out, &thing.name, thing.every)?;
        write!(
            out,
            r#"<button>Save</button></form></details><details><summary>Delete</summary><form method="post" action="/t/{slug}/delete"><p>This deletes the thing and its whole history. It can't be undone.</p><button class="danger">Delete for good</button></form></details>"#
        )
    })
}

pub fn settings(origin: &str, api_key: &str, calendar_key: &str, has_password: bool) -> String {
    page("Settings · Pulse", true, |out| {
        let calendar = format!("{origin}/calendar.ics?key={calendar_key}");
        let curl = format!("curl -X POST -H 'Authorization: Bearer {api_key}' \\\n  {origin}/api/things/furnace-filter/beat");
        write!(
            out,
            r#"<h1>Settings</h1><h2>Calendar</h2><p>Subscribe to this address in any calendar app to see what's due. Anyone with the address can read it.</p><pre>{}</pre><h2>Shortcuts and scripts</h2><p>Record something from a phone shortcut, a smart button or a script. Swap in the last part of the thing's address.</p><pre>{}</pre><p>The same key reads everything as JSON from <code>/api/things</code>.</p><h2>Your data</h2><p><a href="/export.json" download="pulse.json">Download everything as JSON</a></p><h2>Access</h2><form method="post" action="/settings/reset"><p>Make new keys and sign out every device. Calendars and scripts using the old keys stop working.</p><button class="danger">Reset keys</button></form>"#,
            Esc(&calendar),
            Esc(&curl)
        )?;
        if has_password {
            out.push_str(r#"<form method="post" action="/logout"><p></p><button class="quiet">Sign out</button></form>"#);
        }
        Ok(())
    })
}

pub fn login(to: &str, wrong: &str) -> String {
    page("Sign in · Pulse", false, |out| {
        out.push_str(r#"<div class="login"><h1>Pulse</h1>"#);
        if !wrong.is_empty() {
            write!(out, r#"<div class="notice bad" role="alert">{}</div>"#, Esc(wrong))?;
        }
        write!(
            out,
            r#"<form method="post" action="/login"><input type="hidden" name="to" value="{}"><label>Password<input name="password" type="password" required autofocus autocomplete="current-password"></label><button>Sign in</button></form></div>"#,
            Esc(to)
        )
    })
}

pub fn problem(title: &str, detail: &str) -> String {
    page(title, true, |out| write!(out, r#"<h1>{}</h1><p>{}</p><p><a href="/">Back to everything</a></p>"#, Esc(title), Esc(detail)))
}

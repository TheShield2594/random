//! The iCalendar feed (RFC 5545).

use crate::{
    days::{ago, compact},
    views::Card,
};

/// Keeps each line, with its line ending, inside the 75 bytes the standard allows.
const FOLD_AT: usize = 73;

/// Escapes text and folds it, never inside a character.
fn line(out: &mut String, name: &str, value: &str) {
    let mut size = 0;
    let mut put = |c: char| {
        if size + c.len_utf8() > FOLD_AT {
            out.push_str("\r\n ");
            size = 0;
        }
        out.push(c);
        size += c.len_utf8();
    };
    name.chars().for_each(&mut put);
    put(':');
    for c in value.chars() {
        if matches!(c, '\\' | ';' | ',') {
            put('\\');
        }
        put(if c < ' ' { ' ' } else { c });
    }
    out.push_str("\r\n");
}

pub fn feed(cards: &[Card], today: i64) -> String {
    let mut out = String::from(
        "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//pulse//pulse//EN\r\nX-WR-CALNAME:Pulse\r\nREFRESH-INTERVAL;VALUE=DURATION:PT6H\r\nX-PUBLISHED-TTL:PT6H\r\n",
    );
    for card in cards {
        let (Some(due), Some(since)) = (card.reading.due, card.reading.since) else { continue };
        let day = due.max(today);
        out += &format!(
            "BEGIN:VEVENT\r\nUID:thing-{}@pulse\r\nDTSTAMP:{}T000000Z\r\nDTSTART;VALUE=DATE:{}\r\nDTEND;VALUE=DATE:{}\r\n",
            card.record.thing.id,
            compact(today),
            compact(day),
            compact(day + 1)
        );
        line(&mut out, "SUMMARY", &card.record.thing.name);
        line(&mut out, "DESCRIPTION", &format!("Last done {}", ago(since)));
        out += "TRANSP:TRANSPARENT\r\nEND:VEVENT\r\n";
    }
    out + "END:VCALENDAR\r\n"
}

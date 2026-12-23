//! Local calendar days, counted from 1 January 1970, and the words for them.

use jiff::{Timestamp, ToSpan, civil::Date, tz::TimeZone};

const DAY: i64 = 86_400;
const EPOCH: Date = Date::constant(1970, 1, 1);

fn offset(zone: &TimeZone, at: i64) -> i64 {
    // A time too far out for the calendar can only come from a damaged file; read it as UTC.
    Timestamp::from_second(at).map_or(0, |t| zone.to_offset(t).seconds().into())
}

pub fn day_of(at: i64, zone: &TimeZone) -> i64 {
    (at + offset(zone, at)).div_euclid(DAY)
}

/// Midday on a local day, as Unix seconds.
pub fn noon(day: i64, zone: &TimeZone) -> i64 {
    let local = day * DAY + DAY / 2;
    local - offset(zone, local)
}

fn date(day: i64) -> Date {
    EPOCH.saturating_add(day.days())
}

pub fn iso(day: i64) -> String {
    date(day).to_string()
}

pub fn compact(day: i64) -> String {
    date(day).strftime("%Y%m%d").to_string()
}

pub fn long(day: i64) -> String {
    date(day).strftime("%a %-d %b %Y").to_string()
}

pub fn stamp(at: i64) -> String {
    Timestamp::from_second(at).unwrap_or_default().to_string()
}

/// Reads the `YYYY-MM-DD` a date input sends.
pub fn parse(text: &str) -> Option<i64> {
    let date: Date = text.parse().ok()?;
    let day = (date - EPOCH).get_days().into();
    (iso(day) == text).then_some(day)
}

pub fn span(n: i64) -> String {
    match n {
        1 => "1 day".into(),
        ..60 => format!("{n} days"),
        60..730 => format!("{} months", (n + 15) / 30),
        730.. => format!("{} years", (n + 182) / 365),
    }
}

pub fn ago(n: i64) -> String {
    match n {
        ..=0 => "today".into(),
        1 => "yesterday".into(),
        _ => format!("{} ago", span(n)),
    }
}

pub fn every(n: i64) -> String {
    match n {
        1 => "every day".into(),
        7 => "every week".into(),
        _ => format!("every {}", span(n)),
    }
}

//! Draws beats as a heart monitor would.

use std::fmt::{Result, Write};

const WIDTH: i64 = 320;
const FLOOR: i64 = 34;
const EDGE: i64 = 8;
const SPIKE: i64 = 9;
const MAX_SPIKES: usize = 14;

pub fn write(out: &mut String, days: &[i64], due: Option<i64>, today: i64) -> Result {
    let mut shown: Vec<i64> = days.iter().copied().filter(|&day| day <= today).collect();
    shown.dedup();
    let shown = &shown[shown.len().saturating_sub(MAX_SPIKES)..];
    let start = shown.first().map_or(today - 14, |&first| first.min(today - 14));
    let x = |day: i64| EDGE + (day - start) * (WIDTH - 2 * EDGE) / (today - start).max(1);
    let mut xs: Vec<i64> = shown.iter().map(|&day| x(day)).collect();
    // Spread out spikes that would overlap: leftwards from the right edge, then back.
    let mut limit = WIDTH - EDGE;
    for at in xs.iter_mut().rev() {
        *at = (*at).min(limit);
        limit = *at - SPIKE;
    }
    let mut least = EDGE;
    for at in &mut xs {
        *at = (*at).max(least);
        least = *at + SPIKE;
    }
    write!(
        out,
        r#"<svg class="trace" viewBox="0 0 {WIDTH} 48" preserveAspectRatio="none" aria-hidden="true"><path class="beats" d="M0 {FLOOR}"#
    )?;
    for at in &xs {
        write!(out, "H{}l2 3 2-29 2 36 2-10", at - 4)?;
    }
    let flat = match (due, xs.last()) {
        (Some(due), Some(last)) if due < today => x(due).max(last + 4),
        _ => WIDTH,
    };
    write!(out, r#"H{flat}"/>"#)?;
    if flat < WIDTH {
        write!(out, r#"<path class="late" d="M{flat} {FLOOR}H{WIDTH}"/>"#)?;
    }
    out.write_str("</svg>")
}

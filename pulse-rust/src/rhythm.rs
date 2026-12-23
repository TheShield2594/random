//! Learning a rhythm and deciding what's overdue. Whole local days only, in ascending order.

#[derive(Clone, Copy, PartialEq, Eq)]
pub enum State {
    Overdue,
    Soon,
    Steady,
    Learning,
}

impl State {
    pub fn name(self) -> &'static str {
        match self {
            State::Overdue => "overdue",
            State::Soon => "soon",
            State::Steady => "steady",
            State::Learning => "learning",
        }
    }
}

pub struct Reading {
    pub state: State,
    pub since: Option<i64>,
    pub every: Option<i64>,
    pub due: Option<i64>,
}

/// The days between beats, leaving out repeats on one day.
pub fn gaps(days: &[i64]) -> Vec<i64> {
    days.windows(2).map(|w| w[1] - w[0]).filter(|&gap| gap > 0).collect()
}

/// The median of the last 8 gaps, once there are 2.
fn learned(days: &[i64]) -> Option<i64> {
    let mut all = gaps(days);
    if all.len() < 2 {
        return None;
    }
    let mut recent = all.split_off(all.len().saturating_sub(8));
    recent.sort_unstable();
    let mid = recent.len() / 2;
    Some(if recent.len() % 2 == 1 { recent[mid] } else { (recent[mid - 1] + recent[mid] + 1) / 2 })
}

pub fn read(days: &[i64], chosen: Option<i64>, today: i64) -> Reading {
    let every = chosen.or_else(|| learned(days));
    let since = days.last().map(|last| (today - last).max(0));
    let (Some(since), Some(n)) = (since, every) else {
        return Reading { state: State::Learning, since, every, due: None };
    };
    let slack = if chosen.is_none() { n / 4 } else { 0 };
    let state = if since > n + slack {
        State::Overdue
    } else if since >= n - n / 5 {
        State::Soon
    } else {
        State::Steady
    };
    Reading { state, since: Some(since), every, due: Some(today - since + n) }
}

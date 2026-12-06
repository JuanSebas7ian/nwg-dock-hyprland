//! When to check. Pure: every input is passed in, so the whole schedule can be
//! tested without a clock, a filesystem or pacman.

/// Quiet time after the last package change before checking (an update touches
/// hundreds of entries in a few minutes; check once it stops).
pub const DEBOUNCE: u64 = 45;
/// Delay for the first check after the daemon starts (let the session settle).
pub const FIRST_DELAY: u64 = 90;
/// Longest sleep, so a changed config or a clock jump is noticed.
pub const MAX_SLEEP: u64 = 60;
/// Retry backoff: 5 min, 10, 20 … never beyond the check interval.
pub const BACKOFF_BASE: u64 = 300;

#[derive(Debug, Clone, Default)]
pub struct Inputs {
    pub now: u64,
    pub started: u64,
    pub auto: bool,
    pub interval: u64,         // seconds
    pub last_check: u64,       // unix time of the last finished check (0 = never)
    pub last_event: Option<u64>, // last time the package database changed
    pub fails: u32,            // consecutive failed checks
    pub retry_at: u64,         // when to try again after a failure
    pub busy: bool,            // pacman or omarchy update running
    pub game: bool,            // game mode on
}

#[derive(Debug, PartialEq, Eq)]
pub enum Plan {
    /// Nothing to do for this many seconds.
    Sleep(u64),
    /// Run a check now; the reason goes to the log.
    Check(&'static str),
}

pub fn next(i: &Inputs) -> Plan {
    if !i.auto {
        return Plan::Sleep(MAX_SLEEP);
    }
    let (at, reason) = due(i);
    if i.now < at {
        return Plan::Sleep((at - i.now).min(MAX_SLEEP));
    }
    // Due, but not while the system is being changed or a game runs.
    if i.busy || i.game {
        return Plan::Sleep(MAX_SLEEP);
    }
    Plan::Check(reason)
}

fn due(i: &Inputs) -> (u64, &'static str) {
    if i.fails > 0 {
        return (i.retry_at, "retry");
    }
    let by_interval = if i.last_check == 0 { i.started + FIRST_DELAY } else { i.last_check + i.interval };
    match i.last_event {
        // Only a change newer than the last check matters.
        Some(e) if e > i.last_check => {
            let by_event = e + DEBOUNCE;
            if by_event <= by_interval {
                (by_event, "packages changed")
            } else {
                (by_interval, "interval")
            }
        }
        _ => (by_interval, if i.last_check == 0 { "first check" } else { "interval" }),
    }
}

/// Next retry time after `fails` consecutive failures.
pub fn retry_at(now: u64, fails: u32, interval: u64) -> u64 {
    let step = BACKOFF_BASE.saturating_mul(1u64 << fails.saturating_sub(1).min(10));
    now + step.min(interval.max(BACKOFF_BASE))
}

#[cfg(test)]
mod tests {
    use super::*;

    fn base() -> Inputs {
        Inputs { now: 10_000, started: 9_000, auto: true, interval: 6 * 3600, last_check: 9_500, ..Default::default() }
    }

    #[test]
    fn off_never_checks() {
        let mut i = base();
        i.auto = false;
        i.last_check = 0;
        i.now = 1_000_000;
        assert_eq!(next(&i), Plan::Sleep(MAX_SLEEP));
    }

    #[test]
    fn waits_for_the_interval() {
        let i = base();
        assert_eq!(next(&i), Plan::Sleep(MAX_SLEEP));
        let mut i = base();
        i.now = i.last_check + i.interval - 10;
        assert_eq!(next(&i), Plan::Sleep(10));
        i.now = i.last_check + i.interval;
        assert_eq!(next(&i), Plan::Check("interval"));
    }

    #[test]
    fn first_check_after_a_short_delay() {
        let mut i = base();
        i.last_check = 0;
        i.now = i.started + 30;
        assert_eq!(next(&i), Plan::Sleep(MAX_SLEEP.min(FIRST_DELAY - 30)));
        i.now = i.started + FIRST_DELAY;
        assert_eq!(next(&i), Plan::Check("first check"));
    }

    #[test]
    fn package_change_checks_after_quiet_time() {
        let mut i = base();
        i.last_event = Some(9_800);
        i.now = 9_800 + DEBOUNCE - 1;
        assert_eq!(next(&i), Plan::Sleep(1));
        i.now = 9_800 + DEBOUNCE;
        assert_eq!(next(&i), Plan::Check("packages changed"));
    }

    #[test]
    fn a_burst_keeps_pushing_the_check_back() {
        let mut i = base();
        i.last_event = Some(9_800);
        i.now = 9_840;
        i.last_event = Some(9_840); // still installing
        assert_eq!(next(&i), Plan::Sleep(DEBOUNCE.min(MAX_SLEEP)));
    }

    #[test]
    fn old_change_does_not_retrigger() {
        let mut i = base();
        i.last_event = Some(9_000); // before the last check
        i.now = 20_000;
        assert_eq!(next(&i), Plan::Sleep(MAX_SLEEP));
    }

    #[test]
    fn postpones_while_busy_or_gaming() {
        let mut i = base();
        i.now = i.last_check + i.interval;
        i.busy = true;
        assert_eq!(next(&i), Plan::Sleep(MAX_SLEEP));
        i.busy = false;
        i.game = true;
        assert_eq!(next(&i), Plan::Sleep(MAX_SLEEP));
        i.game = false;
        assert_eq!(next(&i), Plan::Check("interval"));
    }

    #[test]
    fn failures_retry_with_growing_backoff_not_the_full_interval() {
        let mut i = base();
        i.fails = 1;
        i.retry_at = retry_at(10_000, 1, i.interval);
        assert_eq!(i.retry_at, 10_000 + 300);
        i.now = i.retry_at;
        assert_eq!(next(&i), Plan::Check("retry"));
        assert_eq!(retry_at(0, 2, 6 * 3600), 600);
        assert_eq!(retry_at(0, 3, 6 * 3600), 1200);
    }

    #[test]
    fn backoff_never_exceeds_the_interval() {
        assert_eq!(retry_at(0, 20, 3600), 3600);
        assert_eq!(retry_at(0, 40, 3600), 3600);
        // a tiny interval still waits the base step
        assert_eq!(retry_at(0, 1, 60), 300);
    }
}

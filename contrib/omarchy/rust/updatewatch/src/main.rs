//! omarchy-updatewatch: the clock behind the automatic update check.
//!
//! It never touches packages. It decides *when* to run
//! `omarchy-drivers check --notify --quiet` (which judges the update and tells
//! the user once): on an interval, shortly after any install/removal changes
//! pacman's database (so the Drivers tab is never stale), and again with
//! growing delays when the network was down. It waits while pacman or
//! `omarchy update` is running and while game mode is on.
//!
//!   omarchy-updatewatch daemon   run (user service)
//!   omarchy-updatewatch plan     print what it would do now, as JSON
mod plan;

use plan::{Inputs, Plan};
use std::fs;
use std::os::fd::{AsRawFd, FromRawFd, OwnedFd};
use std::path::PathBuf;
use std::process::{Command, Stdio};
use std::time::{SystemTime, UNIX_EPOCH};

/// Pacman's database folder; the variable exists so tests can fake it.
fn pacman_dir() -> PathBuf {
    PathBuf::from(std::env::var("OMARCHY_UPDATEWATCH_PACMAN_DIR").unwrap_or_else(|_| "/var/lib/pacman".into()))
}

fn now() -> u64 {
    SystemTime::now().duration_since(UNIX_EPOCH).map(|d| d.as_secs()).unwrap_or(0)
}

fn home() -> PathBuf {
    PathBuf::from(std::env::var("HOME").unwrap_or_default())
}

fn log(msg: &str) {
    eprintln!("omarchy-updatewatch: {msg}");
}

struct Settings {
    auto: bool,
    interval: u64,
}

fn read_json(p: &PathBuf) -> Option<serde_json::Value> {
    serde_json::from_str(&fs::read_to_string(p).ok()?).ok()
}

/// Same defaults and limits as the Go side (internal/updates).
fn settings() -> Settings {
    let v = read_json(&home().join(".config/omarchy-drivers/config.json"));
    let auto = v.as_ref().and_then(|v| v["autoCheck"].as_bool()).unwrap_or(true);
    let hours = v.as_ref().and_then(|v| v["intervalHours"].as_u64()).unwrap_or(6).clamp(1, 168);
    Settings { auto, interval: hours * 3600 }
}

fn last_check() -> u64 {
    read_json(&home().join(".local/state/omarchy-drivers/auto.json"))
        .and_then(|v| v["checkedAt"].as_u64())
        .unwrap_or(0)
}

fn game_on() -> bool {
    read_json(&home().join(".local/state/omarchy-game/state.json")).and_then(|v| v["on"].as_bool()).unwrap_or(false)
}

/// True while pacman holds its lock or `omarchy update` holds its own.
fn system_busy() -> bool {
    if fs::metadata(pacman_dir().join("db.lck")).is_ok() {
        return true;
    }
    let dir = std::env::var("XDG_RUNTIME_DIR").unwrap_or_default();
    if dir.is_empty() {
        return false;
    }
    let Ok(f) = fs::File::open(PathBuf::from(dir).join("omarchy-update.lock")) else {
        return false;
    };
    // A non-blocking flock that fails means somebody holds it.
    let held = unsafe { libc::flock(f.as_raw_fd(), libc::LOCK_EX | libc::LOCK_NB) } != 0;
    if !held {
        unsafe { libc::flock(f.as_raw_fd(), libc::LOCK_UN) };
    }
    held
}

/// Watches pacman's package directory; `drain` says whether anything changed.
struct Watch {
    fd: Option<OwnedFd>,
}

impl Watch {
    fn new() -> Watch {
        let raw = unsafe { libc::inotify_init1(libc::IN_NONBLOCK | libc::IN_CLOEXEC) };
        if raw < 0 {
            log("inotify unavailable: only the interval will trigger checks");
            return Watch { fd: None };
        }
        let fd = unsafe { OwnedFd::from_raw_fd(raw) };
        let path = std::ffi::CString::new(pacman_dir().join("local").to_string_lossy().as_bytes()).unwrap();
        let mask = libc::IN_CREATE | libc::IN_DELETE | libc::IN_MOVED_TO | libc::IN_MOVED_FROM;
        if unsafe { libc::inotify_add_watch(fd.as_raw_fd(), path.as_ptr(), mask) } < 0 {
            log("cannot watch the pacman database: only the interval will trigger checks");
            return Watch { fd: None };
        }
        Watch { fd: Some(fd) }
    }

    /// Wait up to `secs` for a change; true if there was one.
    fn wait(&self, secs: u64) -> bool {
        let ms = (secs.min(i32::MAX as u64 / 1000) * 1000) as i32;
        let Some(fd) = &self.fd else {
            std::thread::sleep(std::time::Duration::from_secs(secs));
            return false;
        };
        let mut p = libc::pollfd { fd: fd.as_raw_fd(), events: libc::POLLIN, revents: 0 };
        let r = unsafe { libc::poll(&mut p, 1, ms) };
        if r <= 0 {
            return false;
        }
        let mut buf = [0u8; 4096];
        while unsafe { libc::read(fd.as_raw_fd(), buf.as_mut_ptr().cast(), buf.len()) } > 0 {}
        true
    }
}

fn run_check() -> bool {
    let bin = home().join(".local/bin/omarchy-drivers");
    match Command::new(&bin).args(["check", "--notify", "--quiet"]).stdin(Stdio::null()).status() {
        Ok(s) => s.success(),
        Err(e) => {
            log(&format!("cannot run {}: {e}", bin.display()));
            false
        }
    }
}

fn inputs(started: u64, last_event: Option<u64>, fails: u32, retry_at: u64) -> Inputs {
    let s = settings();
    Inputs {
        now: now(),
        started,
        auto: s.auto,
        interval: s.interval,
        last_check: last_check(),
        last_event,
        fails,
        retry_at,
        busy: system_busy(),
        game: game_on(),
    }
}

fn daemon() -> i32 {
    let started = now();
    let watch = Watch::new();
    let (mut last_event, mut fails, mut retry) = (None::<u64>, 0u32, 0u64);
    log("started");
    loop {
        match plan::next(&inputs(started, last_event, fails, retry)) {
            Plan::Check(reason) => {
                log(&format!("checking ({reason})"));
                if run_check() {
                    fails = 0;
                } else {
                    fails += 1;
                    retry = plan::retry_at(now(), fails, settings().interval);
                    log(&format!("check failed ({fails} in a row); trying again in {} s", retry.saturating_sub(now())));
                }
                // The check itself may have touched nothing, but ignore our own noise.
                last_event = None;
            }
            Plan::Sleep(s) => {
                if watch.wait(s) {
                    last_event = Some(now());
                }
            }
        }
    }
}

fn show_plan() -> i32 {
    let i = inputs(now(), None, 0, 0);
    let p = plan::next(&i);
    let (action, detail) = match p {
        Plan::Check(r) => ("check", r.to_string()),
        Plan::Sleep(s) => ("sleep", s.to_string()),
    };
    println!(
        "{}",
        serde_json::json!({"action": action, "detail": detail, "auto": i.auto, "intervalSeconds": i.interval,
            "lastCheck": i.last_check, "busy": i.busy, "game": i.game})
    );
    0
}

fn main() {
    unsafe { libc::signal(libc::SIGPIPE, libc::SIG_DFL) };
    let cmd = std::env::args().nth(1).unwrap_or_else(|| "daemon".into());
    let code = match cmd.as_str() {
        "daemon" => daemon(),
        "plan" => show_plan(),
        _ => {
            eprintln!("usage: omarchy-updatewatch daemon | plan");
            3
        }
    };
    std::process::exit(code);
}

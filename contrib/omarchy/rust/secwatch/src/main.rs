//! omarchy-secwatch: the always-on half of the local security agent.
//!
//!   update   download the public advisory lists (nothing about this PC is sent)
//!   match    cross them with the installed packages -> threats.json
//!   once     both, then ask omarchy-secai to re-check and notify
//!   daemon   do it every few hours and whenever packages change

mod threats;

use serde_json::{json, Value};
use std::collections::{BTreeMap, BTreeSet};
use std::path::PathBuf;
use std::process::Command;
use std::time::{Duration, SystemTime, UNIX_EPOCH};
use std::{env, fs, thread};

/// Fixed list: id, name, url. Public files, plain GET.
const FEEDS: [(&str, &str, &str); 4] = [
    ("arch", "Arch Security Tracker", "https://security.archlinux.org/issues/all.json"),
    ("kev", "CISA: explotadas activamente", "https://www.cisa.gov/sites/default/files/feeds/known_exploited_vulnerabilities.json"),
    ("archnews", "Noticias de Arch", "https://archlinux.org/feeds/news/"),
    ("aur", "Lista aur-general", "https://lists.archlinux.org/archives/list/aur-general@lists.archlinux.org/feed/"),
];
const UPDATE_EVERY: u64 = 6 * 3600;
const RETRY_EVERY: u64 = 30 * 60;

fn dir(var: &str, fallback: &str, leaf: &str) -> PathBuf {
    let base = env::var_os(var).map(PathBuf::from).unwrap_or_else(|| PathBuf::from(env::var_os("HOME").unwrap_or_default()).join(fallback));
    base.join(leaf)
}
fn cache() -> PathBuf { dir("XDG_CACHE_HOME", ".cache", "omarchy-secwatch") }
fn output() -> PathBuf { dir("XDG_STATE_HOME", ".local/state", "omarchy-agents/security").join("threats.json") }
fn now() -> i64 { SystemTime::now().duration_since(UNIX_EPOCH).map_or(0, |d| d.as_secs() as i64) }

fn age(path: &PathBuf) -> Option<u64> {
    fs::metadata(path).ok()?.modified().ok()?.elapsed().ok().map(|d| d.as_secs())
}

/// Downloads every feed; a failure keeps the previous copy. True when all arrived.
fn update() -> bool {
    let _ = fs::create_dir_all(cache());
    let mut all = true;
    for (id, _, url) in FEEDS {
        let (path, tmp) = (cache().join(id), cache().join(format!("{id}.tmp")));
        let ok = Command::new("curl")
            .args(["-q", "-fsS", "--proto", "=https", "--tlsv1.2", "--max-time", "90", "--max-filesize", "20000000", "-A", "omarchy-secwatch", "-o"])
            .arg(&tmp).arg(url)
            .status().is_ok_and(|s| s.success());
        if ok {
            all &= fs::rename(&tmp, &path).is_ok();
        } else {
            let _ = fs::remove_file(&tmp);
            all = false;
        }
    }
    all
}

/// Version ranges from NVD for every recently exploited CVE (all of them, not only ours). Cached; one request every
/// 7 s, the public limit. A record still without ranges is asked again the next day.
fn ranges() {
    let dir = cache().join("nvd");
    let _ = fs::create_dir_all(&dir);
    let kev = parsed("kev");
    for v in threats::recent(&kev, now()) {
        let id = v["cveID"].as_str().unwrap_or("");
        let path = dir.join(id);
        let have = age(&path);
        if !threats::is_cve(id) || have.is_some_and(|a| a < 86_400 || fs::read_to_string(&path).unwrap_or_default().contains("cpeMatch")) {
            continue;
        }
        let tmp = dir.join(format!("{id}.tmp"));
        let ok = Command::new("curl")
            .args(["-q", "-fsS", "--proto", "=https", "--tlsv1.2", "--max-time", "30", "--max-filesize", "5000000", "-A", "omarchy-secwatch", "-o"])
            .arg(&tmp).arg(format!("https://services.nvd.nist.gov/rest/json/cves/2.0?cveId={id}"))
            .status().is_ok_and(|s| s.success());
        if ok {
            let _ = fs::rename(&tmp, &path);
        } else {
            let _ = fs::remove_file(&tmp);
        }
        thread::sleep(Duration::from_secs(7));
    }
}

fn nvd(id: &str) -> Value {
    if threats::is_cve(id) { parsed(&format!("nvd/{id}")) } else { Value::Null }
}

fn pacman(args: &[&str]) -> Vec<(String, String)> {
    let out = Command::new("pacman").args(args).env("LC_ALL", "C").output().map(|o| o.stdout).unwrap_or_default();
    String::from_utf8_lossy(&out).lines().filter_map(|l| l.split_once(' ').map(|(a, b)| (a.to_string(), b.to_string()))).collect()
}

fn older(a: &str, b: &str) -> bool {
    Command::new("vercmp").args([a, b]).output().is_ok_and(|o| String::from_utf8_lossy(&o.stdout).trim() == "-1")
}

fn read(id: &str) -> String { fs::read_to_string(cache().join(id)).unwrap_or_default() }
fn parsed(id: &str) -> Value { serde_json::from_str(&read(id)).unwrap_or(Value::Null) }

fn matching() -> std::io::Result<usize> {
    let have = threats::Installed {
        all: pacman(&["-Q"]).into_iter().collect::<BTreeMap<_, _>>(),
        foreign: pacman(&["-Qm"]).into_iter().map(|(n, _)| n).collect::<BTreeSet<_>>(),
    };
    let (kev, tracker) = (parsed("kev"), parsed("arch"));
    let mut items = threats::arch(&tracker, &threats::kev_ids(&kev), &have, &older);
    items.extend(threats::exploited_lately(&kev, &have, now(), &nvd, &older));
    items.extend(threats::news(&read("archnews"), "Noticias de Arch", &have, now()));
    items.extend(threats::news(&read("aur"), "Lista aur-general", &have, now()));
    let sources: Vec<Value> = FEEDS.iter().map(|(id, name, url)| {
        let age = age(&cache().join(id));
        let readable = match *id { "arch" => tracker.is_array(), "kev" => kev.is_object(), _ => read(id).contains("<item>") };
        json!({"id": id, "name": name, "url": url, "ok": readable, "fetched": age.map(|a| now() - a as i64)})
    }).collect();
    let path = output();
    fs::create_dir_all(path.parent().unwrap_or(&path))?;
    let n = items.len();
    let tmp = path.with_extension("tmp");
    fs::write(&tmp, serde_json::to_vec_pretty(&json!({"schema": 1, "at": now(), "installed": have.all.len(), "sources": sources, "items": items}))?)?;
    fs::rename(tmp, path)?;
    Ok(n)
}

fn secai() {
    let bin = dir("HOME", "", ".local/bin/omarchy-secai");
    let _ = Command::new(bin).arg("watch").status();
}

fn pacman_stamp() -> Option<SystemTime> { fs::metadata("/var/lib/pacman/local").ok()?.modified().ok() }

fn daemon() {
    let (mut stamp, mut checked, mut tried) = (None, 0i64, 0i64);
    loop {
        let stale = FEEDS.iter().any(|(id, _, _)| age(&cache().join(id)).is_none_or(|a| a >= UPDATE_EVERY));
        let mut fetched = false;
        if stale && now() - tried >= RETRY_EVERY as i64 {
            tried = now();
            update();
            ranges();
            fetched = true;
        }
        // packages changed (and pacman is done), new data, or a day without a look
        let changed = pacman_stamp() != stamp && !PathBuf::from("/var/lib/pacman/db.lck").exists();
        if fetched || changed || now() - checked >= threats::DAY {
            stamp = pacman_stamp();
            checked = now();
            if let Err(e) = matching() {
                eprintln!("match: {e}");
            }
            secai();
        }
        thread::sleep(Duration::from_secs(600));
    }
}

fn main() {
    let fail = |e: std::io::Error| {
        eprintln!("omarchy-secwatch: {e}");
        std::process::exit(1);
    };
    match env::args().nth(1).as_deref() {
        Some("update") => {
            let ok = update();
            ranges();
            std::process::exit(i32::from(!ok))
        }
        Some("match") => match matching() {
            Ok(n) => println!("{n} avisos -> {}", output().display()),
            Err(e) => fail(e),
        },
        Some("once") => {
            let fresh = update();
            ranges();
            if let Err(e) = matching() {
                fail(e);
            }
            secai();
            std::process::exit(i32::from(!fresh));
        }
        Some("daemon") => daemon(),
        _ => {
            eprintln!("usage: omarchy-secwatch update|match|once|daemon");
            std::process::exit(2);
        }
    }
}

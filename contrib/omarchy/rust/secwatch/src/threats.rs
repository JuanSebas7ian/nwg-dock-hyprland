//! Matches public advisories against what is installed. Pure functions: no network, no commands.

use serde_json::{json, Value};
use std::collections::{BTreeMap, BTreeSet};

pub const DAY: i64 = 86_400;
const WORDS: [&str; 9] = ["malicious", "malware", "compromis", "backdoor", "hijack", "supply chain", "infected", "trojan", "stealer"];

/// (vendor or product word in the CISA catalogue, installed package that it means)
const SOFTWARE: [(&str, &str); 12] = [
    ("linux kernel", "linux"), ("chromium", "google-chrome"), ("chrome", "google-chrome"), ("openssl", "openssl"),
    ("sudo", "sudo"), ("docker", "docker"), ("firefox", "firefox"), ("systemd", "systemd"), ("openssh", "openssh"),
    ("nvidia", "nvidia-utils"), ("ollama", "ollama"), ("git", "git"),
];

pub struct Installed {
    /// name -> version
    pub all: BTreeMap<String, String>,
    /// names that do not come from the official repositories (AUR)
    pub foreign: BTreeSet<String>,
}

fn item(key: String, level: &str, kind: &str, title: String, evidence: String, fix: &str, url: String) -> Value {
    json!({"key": key, "level": level, "kind": kind, "title": clean(&title, 160), "evidence": clean(&evidence, 280), "fix": fix, "url": url})
}

/// Text from the internet: no control characters, no markup, bounded.
pub fn clean(s: &str, n: usize) -> String {
    s.chars().filter(|c| !c.is_control() && *c != '<' && *c != '>').take(n).collect()
}

fn texts(v: &Value) -> Vec<&str> {
    v.as_array().map(|a| a.iter().filter_map(Value::as_str).collect()).unwrap_or_default()
}

fn level_of(severity: &str) -> &'static str {
    match severity {
        "Critical" | "High" => "high",
        "Medium" => "medium",
        _ => "low",
    }
}

/// Arch security tracker against the installed versions. `older(a, b)` says whether a is older than b.
pub fn arch(tracker: &Value, kev: &BTreeSet<String>, have: &Installed, older: &dyn Fn(&str, &str) -> bool) -> Vec<Value> {
    // package -> (level, cves, fixed version)
    let mut fixable: BTreeMap<String, (&'static str, BTreeSet<String>, String)> = BTreeMap::new();
    let mut unfixed: BTreeSet<String> = BTreeSet::new();
    let mut exploited: BTreeMap<String, BTreeSet<String>> = BTreeMap::new();
    let rank = |l: &str| match l { "high" => 2, "medium" => 1, _ => 0 };
    for e in tracker.as_array().into_iter().flatten() {
        let status = e["status"].as_str().unwrap_or("");
        if status == "Not affected" || status == "Unknown" {
            continue;
        }
        for name in texts(&e["packages"]) {
            let Some(version) = have.all.get(name) else { continue };
            let cves: BTreeSet<String> = texts(&e["issues"]).iter().map(|s| s.to_string()).collect();
            match e["fixed"].as_str() {
                Some(fixed) if older(version, fixed) => {
                    let level = level_of(e["severity"].as_str().unwrap_or(""));
                    let entry = fixable.entry(name.to_string()).or_insert((level, BTreeSet::new(), fixed.to_string()));
                    if rank(level) > rank(entry.0) {
                        entry.0 = level;
                    }
                    if older(&entry.2, fixed) {
                        entry.2 = fixed.to_string();
                    }
                    entry.1.extend(cves.iter().cloned());
                }
                None if status != "Fixed" => {
                    unfixed.insert(name.to_string());
                }
                _ => continue,
            }
            let hit: BTreeSet<String> = cves.intersection(kev).cloned().collect();
            if !hit.is_empty() {
                exploited.entry(name.to_string()).or_default().extend(hit);
            }
        }
    }
    let mut out = Vec::new();
    for (name, (level, cves, fixed)) in fixable {
        let level = if exploited.contains_key(&name) { "critical" } else { level };
        out.push(item(format!("pkg-{name}"), level, "package", format!("{name} es vulnerable y hay arreglo"),
            format!("instalado {}, arreglado en {fixed}; {}", have.all[&name], cves.iter().take(4).cloned().collect::<Vec<_>>().join(", ")),
            "omarchy update", format!("https://security.archlinux.org/package/{name}")));
        exploited.remove(&name);
    }
    for (name, cves) in exploited {
        out.push(item(format!("kev-{name}"), "critical", "package", format!("{name}: fallo que se está explotando, sin arreglo publicado"),
            cves.into_iter().collect::<Vec<_>>().join(", "), "Vigila la actualización o desinstálalo.", format!("https://security.archlinux.org/package/{name}")));
    }
    if !unfixed.is_empty() {
        out.push(item("unfixed".into(), "info", "package", format!("{} paquetes con CVE sin arreglo publicado", unfixed.len()),
            unfixed.into_iter().collect::<Vec<_>>().join(", "), "Sin acción: Arch aún no tiene versión corregida.", "https://security.archlinux.org/".into()));
    }
    out
}

pub fn kev_ids(kev: &Value) -> BTreeSet<String> {
    kev["vulnerabilities"].as_array().into_iter().flatten().filter_map(|v| v["cveID"].as_str().map(String::from)).collect()
}

/// Days since 1970 of a civil date.
pub fn days(y: i64, m: i64, d: i64) -> i64 {
    let y = if m <= 2 { y - 1 } else { y };
    let era = y.div_euclid(400);
    let yoe = y - era * 400;
    let doy = (153 * (if m > 2 { m - 3 } else { m + 9 }) + 2) / 5 + d - 1;
    era * 146_097 + yoe * 365 + yoe / 4 - yoe / 100 + doy - 719_468
}

/// Vulnerabilities CISA added in the last 30 days that touch installed software.
pub fn exploited_lately(kev: &Value, have: &Installed, now: i64) -> Vec<Value> {
    let mut by_pkg: BTreeMap<&str, Vec<(String, String)>> = BTreeMap::new();
    for v in kev["vulnerabilities"].as_array().into_iter().flatten() {
        let p: Vec<i64> = v["dateAdded"].as_str().unwrap_or("").split('-').filter_map(|x| x.parse().ok()).collect();
        if p.len() != 3 || now / DAY - days(p[0], p[1], p[2]) > 30 {
            continue;
        }
        let what = format!(" {} {} ", v["vendorProject"].as_str().unwrap_or(""), v["product"].as_str().unwrap_or("")).to_lowercase();
        if let Some((_, pkg)) = SOFTWARE.iter().find(|(word, pkg)| what.contains(&format!(" {word} ")) && have.all.contains_key(*pkg)) {
            by_pkg.entry(pkg).or_default().push((v["cveID"].as_str().unwrap_or("").to_string(), v["dateAdded"].as_str().unwrap_or("").to_string()));
        }
    }
    by_pkg.into_iter().map(|(pkg, list)| {
        item(format!("exploited-{pkg}-{}", list[0].0), "medium", "exploited", format!("Se está explotando un fallo reciente de {pkg}"),
            format!("{}; tienes {}", list.iter().map(|(c, d)| format!("{c} ({d})")).collect::<Vec<_>>().join(", "), have.all[pkg]),
            "Comprueba que esté en la última versión.", "https://www.cisa.gov/known-exploited-vulnerabilities-catalog".into())
    }).collect()
}

fn tag<'a>(block: &'a str, name: &str) -> &'a str {
    let Some(start) = block.find(&format!("<{name}>")) else { return "" };
    let rest = &block[start + name.len() + 2..];
    let end = rest.find(&format!("</{name}>")).unwrap_or(0);
    rest[..end].trim().trim_start_matches("<![CDATA[").trim_end_matches("]]>")
}

/// "Tue, 29 Dec 2026 10:00:00 +0000" -> days since 1970.
pub fn rss_day(date: &str) -> Option<i64> {
    const MONTHS: [&str; 12] = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];
    let p: Vec<&str> = date.split_whitespace().collect();
    let i = p.iter().position(|w| MONTHS.contains(w))?;
    let m = MONTHS.iter().position(|x| *x == p[i])? as i64 + 1;
    Some(days(p.get(i + 1)?.parse().ok()?, m, p.get(i.checked_sub(1)?)?.parse().ok()?))
}

/// Attack alerts from the Arch news and AUR mailing list feeds, last 30 days.
pub fn news(rss: &str, source: &str, have: &Installed, now: i64) -> Vec<Value> {
    let mut out: Vec<Value> = Vec::new();
    let mut seen = BTreeSet::new();
    for block in rss.split("<item>").skip(1) {
        let block = block.split("</item>").next().unwrap_or("");
        let title = tag(block, "title");
        let lower = title.to_lowercase();
        if !WORDS.iter().any(|w| lower.contains(w)) || !rss_day(tag(block, "pubDate")).is_some_and(|d| now / DAY - d <= 30) {
            continue;
        }
        let words: BTreeSet<&str> = lower.split(|c: char| !(c.is_ascii_alphanumeric() || c == '-' || c == '_' || c == '.' || c == '+')).collect();
        let mine: Vec<&String> = have.foreign.iter().filter(|p| p.len() > 3 && words.contains(p.as_str())).collect();
        let topic = lower.trim_start_matches("re:").trim().to_string();
        if !seen.insert(topic) || out.len() >= 8 {
            continue;
        }
        let link = tag(block, "link");
        let url = if link.starts_with("https://") { clean(link, 200) } else { String::new() };
        out.push(if mine.is_empty() {
            item(format!("news-{}", clean(title, 60)), "info", "news", title.to_string(), source.to_string(), "Léelo si usas algo de lo que menciona.", url)
        } else {
            item(format!("news-{}", mine[0]), "high", "news", format!("Alerta que nombra un paquete tuyo: {}", mine[0]), title.to_string(), "Lee la alerta antes de actualizar ese paquete.", url)
        });
    }
    out
}

#[cfg(test)]
mod tests {
    use super::*;

    fn have() -> Installed {
        Installed {
            all: [("openssl", "3.0-1"), ("vim", "9.0-1"), ("linux", "7.3-1"), ("spotify", "1-1")].iter().map(|(a, b)| (a.to_string(), b.to_string())).collect(),
            foreign: ["spotify".to_string()].into(),
        }
    }

    #[test]
    fn matches_only_what_is_installed_and_older() {
        let tracker = json!([
            {"packages":["openssl"],"status":"Fixed","severity":"Medium","fixed":"3.1-1","issues":["CVE-1"]},
            {"packages":["vim"],"status":"Fixed","severity":"High","fixed":"8.0-1","issues":["CVE-2"]},
            {"packages":["linux"],"status":"Vulnerable","severity":"Low","fixed":null,"issues":["CVE-3"]},
            {"packages":["absent"],"status":"Vulnerable","severity":"High","fixed":null,"issues":["CVE-4"]}
        ]);
        let older = |a: &str, b: &str| a < b;
        let out = arch(&tracker, &BTreeSet::new(), &have(), &older);
        assert_eq!(out.iter().map(|i| i["key"].as_str().unwrap()).collect::<Vec<_>>(), ["pkg-openssl", "unfixed"]);
        assert_eq!(out[0]["level"], "medium");
        let kev: BTreeSet<String> = ["CVE-1".to_string(), "CVE-3".to_string()].into();
        let out = arch(&tracker, &kev, &have(), &older);
        assert!(out.iter().any(|i| i["key"] == "pkg-openssl" && i["level"] == "critical"));
        assert!(out.iter().any(|i| i["key"] == "kev-linux" && i["level"] == "critical"));
    }

    #[test]
    fn dates_and_recent_exploits() {
        assert_eq!(days(1970, 1, 1), 0);
        assert_eq!(rss_day("Thu, 01 Jan 1970 00:00:00 +0000"), Some(0));
        assert_eq!(rss_day("Tue, 29 Dec 2026 10:00:00 +0000"), Some(days(2026, 12, 29)));
        let now = days(2026, 12, 29) * DAY;
        let kev = json!({"vulnerabilities":[
            {"cveID":"CVE-a","vendorProject":"Linux","product":"Kernel","dateAdded":"2026-12-20"},
            {"cveID":"CVE-b","vendorProject":"Linux","product":"Kernel","dateAdded":"2026-10-01"},
            {"cveID":"CVE-c","vendorProject":"Digital","product":"Gizmo","dateAdded":"2026-12-20"}]});
        let out = exploited_lately(&kev, &have(), now);
        assert_eq!(out.len(), 1);
        assert!(out[0]["evidence"].as_str().unwrap().contains("CVE-a"));
        assert!(!out[0]["evidence"].as_str().unwrap().contains("CVE-b"));
    }

    #[test]
    fn news_flags_installed_packages_and_strips_markup() {
        let now = days(2026, 12, 29) * DAY;
        let rss = "<rss><item><title>Malware found in spotify AUR package <script></title><link>javascript:x</link><pubDate>Mon, 28 Dec 2026 1:00 +0000</pubDate></item>\
                   <item><title>Old malware</title><pubDate>Mon, 01 Jun 2026 1:00 +0000</pubDate></item>\
                   <item><title>Weekly meeting</title><pubDate>Mon, 28 Dec 2026 1:00 +0000</pubDate></item></rss>";
        let out = news(rss, "aur", &have(), now);
        assert_eq!(out.len(), 1);
        assert_eq!(out[0]["level"], "high");
        assert_eq!(out[0]["url"], "");
        assert!(!out[0]["evidence"].as_str().unwrap().contains('<'));
    }
}

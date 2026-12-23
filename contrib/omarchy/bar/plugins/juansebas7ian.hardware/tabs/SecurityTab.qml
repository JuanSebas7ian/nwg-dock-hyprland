import QtQuick
import qs.Commons
import qs.Ui
import "../ui"
import ".."

// Security: what the scan found (computed by code, shown as it is), and the state of drivers, firmware and BIOS.
// The agent explains these; it cannot remove or soften them. Updates open the OFFICIAL update in a terminal.
Column {
  id: tab
  property var hw: null
  spacing: Style.space(10)

  readonly property var sec: hw ? hw.sec : null
  readonly property var trk: hw ? hw.track : null
  readonly property var ap: hw ? hw.ap : null
  readonly property var findings: sec ? sec.findings : []
  readonly property var partial: sec && sec.partial ? sec.partial : []
  readonly property var shown: findings.filter(function(f) { return f.level !== "info" || !f.accepted })
  readonly property int fwReady: trk ? trk.firmware.filter(function(u) { return u.verified && !u.system }).length : 0

  function levelMark(l) { return l === "critical" ? "⛔ " : l === "high" ? "✖ " : l === "medium" ? "⚠ " : l === "low" ? "• " : "· " }

  Section { title: "Security" }
  Line {
    visible: !!tab.hw && !tab.sec
    text: tab.hw && tab.hw.secBusy ? "Scanning…" : "No scan yet."
    tone: "dim"
  }
  Notice {
    visible: !!tab.sec && tab.sec.verdict === "clean"
    level: "info"
    text: "✓ Nothing to worry about in what was checked (" + (tab.sec ? tab.sec.checked.length : 0) + " checks). This is not an antivirus: it reads configuration, versions and signals, not files or processes."
  }
  Repeater {
    model: tab.shown
    Column {
      required property var modelData
      width: tab.width
      spacing: Style.space(2)
      Notice {
        width: parent.width
        level: modelData.level === "critical" || modelData.level === "high" ? "crit" : modelData.level === "medium" ? "warn" : "info"
        text: tab.levelMark(modelData.level) + modelData.title + "\n" + modelData.evidence + "\n→ " + modelData.fix + (modelData.accepted ? "\n(risk accepted)" : "")
      }
      Flow {
        width: parent.width
        spacing: Style.space(4)
        Chip {
          visible: !modelData.accepted && modelData.level !== "critical" && modelData.key.indexOf("usb-new:") !== 0 && modelData.key.indexOf("ports-") !== 0
          label: "Accept this risk"
          onClicked: tab.hw.setAccepted(modelData.key, true)
        }
        Chip {
          visible: modelData.key.indexOf("usb-new:") === 0
          label: "I recognise this device"
          onClicked: tab.hw.trustUsb(modelData.key.slice(8))
        }
        Chip { visible: !!modelData.accepted; label: "Stop accepting"; onClicked: tab.hw.setAccepted(modelData.key, false) }
      }
    }
  }
  Line {
    visible: tab.partial.length > 0
    text: "Could not check: " + tab.partial.join(", ")
    tone: "dim"
  }
  Flow {
    width: parent.width
    spacing: Style.space(4)
    Chip { label: tab.hw && tab.hw.secBusy ? "󰑐 Scanning…" : "󰒃 Scan again"; onClicked: tab.hw.scanSecurity(false) }
    Chip { label: "Deep scan (package integrity, ~1 min)"; onClicked: tab.hw.scanSecurity(true) }
  }

  Section { title: "Autopilot" }
  Line {
    text: !tab.ap ? "Not run yet." : "Last pass " + Qt.formatDateTime(new Date(tab.ap.at * 1000), "ddd HH:mm") + " · scans every 2 hours · automatic fixes " + (tab.ap.fixOn ? "ON" : "OFF")
    tone: "dim"
  }
  Line {
    visible: !!tab.ap && tab.ap.recent.length === 0
    text: "Nothing has needed fixing so far. It only fixes small reversible things that need no root (file permissions of credentials, one failed user service)."
    tone: "dim"
  }
  Repeater {
    model: tab.ap ? tab.ap.recent.slice().reverse().slice(0, 5) : []
    Line {
      required property var modelData
      text: "• " + Qt.formatDateTime(new Date(modelData.at * 1000), "ddd HH:mm") + "  " + (modelData.kind === "perms" ? "tightened " : "restarted ") + modelData.target
        + (modelData.from ? "  (" + modelData.from + " → " + modelData.to + ")" : "") + (modelData.undone ? "  [undone]" : "")
      tone: "dim"
    }
  }
  Repeater {
    model: tab.ap ? tab.ap.suggested : []
    Column {
      required property var modelData
      width: tab.width
      spacing: Style.space(2)
      Notice { width: parent.width; level: "info"; text: "✦ " + modelData.action.label + "\n" + modelData.reason }
      Flow {
        width: parent.width
        spacing: Style.space(4)
        Chip { label: "Apply"; onClicked: tab.hw.apApply(modelData.id) }
        Chip { label: "Not now (1 week)"; onClicked: tab.hw.apDismiss(modelData.id) }
      }
    }
  }
  Flow {
    width: parent.width
    spacing: Style.space(4)
    Chip { label: tab.hw && tab.hw.apBusy ? "󰑐 Working…" : "󰑮 Run now"; onClicked: tab.hw.apRun() }
    Chip { label: tab.ap && tab.ap.fixOn ? "Automatic fixes: ON" : "Automatic fixes: OFF"; on: !!tab.ap && tab.ap.fixOn; onClicked: tab.hw.apFix(!(tab.ap && tab.ap.fixOn)) }
    Chip { visible: !!tab.ap && tab.ap.recent.some(function(r) { return r.kind === "perms" && !r.undone }); label: "Undo permission changes"; onClicked: tab.hw.apUndo() }
  }

  Section { title: "Drivers and firmware" }
  Line {
    visible: !!tab.hw && !tab.trk
    text: tab.hw && tab.hw.trackBusy ? "Checking…" : "Not checked yet."
    tone: "dim"
  }
  Line {
    visible: !!tab.trk
    text: tab.trk ? (tab.trk.pending.length === 0 ? "✓ No package updates waiting" : tab.trk.pending.length + " package updates waiting"
      + (tab.trk.pending.filter(function(p) { return p.risky }).length > 0 ? " · includes kernel/NVIDIA/firmware/boot: reboot after" : "")) : ""
  }
  Repeater {
    model: tab.trk ? tab.trk.pending.slice(0, 8) : []
    Line {
      required property var modelData
      text: (modelData.risky ? "⚠ " : "  ") + modelData.name + "  " + modelData.from + " → " + modelData.to
      tone: "dim"
    }
  }
  Repeater {
    model: tab.trk ? tab.trk.firmware : []
    Line {
      required property var modelData
      text: "Firmware · " + modelData.device + " " + modelData.from + " → " + modelData.version + (modelData.why ? " — " + modelData.why : "")
      tone: modelData.why ? "dim" : "normal"
    }
  }
  Line {
    visible: !!tab.trk && !!tab.trk.bios && !!tab.trk.bios.latest
    text: tab.trk && tab.trk.bios ? "BIOS " + tab.trk.bios.installed + (tab.trk.bios.newer ? " → " + tab.trk.bios.latest + (tab.trk.bios.beta ? " (beta)" : "") + " available: install it by hand with EZ Flash, never from here" : " is the latest") : ""
    tone: "dim"
  }
  Repeater {
    model: tab.trk && tab.trk.changes ? tab.trk.changes : []
    Line { required property var modelData; text: "Changed: " + modelData.key + " " + modelData.from + " → " + modelData.to; tone: "dim" }
  }
  Notice {
    visible: !!tab.trk && !!tab.trk.validation
    level: tab.trk && tab.trk.validation && (tab.trk.validation.fail > 0 || tab.trk.validation.compat === "blocked") ? "crit" : tab.trk && tab.trk.validation && (tab.trk.validation.warn > 0 || tab.trk.validation.compat !== "ok") ? "warn" : "info"
    text: tab.trk && tab.trk.validation ? "Validation: " + tab.trk.validation.ok + " ok · " + tab.trk.validation.warn + " warnings · " + tab.trk.validation.fail + " failures · next update compatibility: " + tab.trk.validation.compat
      + (tab.trk.validation.items && tab.trk.validation.items.length > 0 ? "\n" + tab.trk.validation.items.slice(0, 4).join("\n") : "") : ""
  }
  Flow {
    width: parent.width
    spacing: Style.space(4)
    Chip { label: tab.hw && tab.hw.trackBusy ? "󰑐 Checking…" : "󰚰 Check updates"; onClicked: tab.hw.loadTracking(true) }
    Chip { label: "󰄬 Validate"; onClicked: tab.hw.validateNow() }
    Chip { visible: !!tab.trk && tab.trk.pending.length > 0; label: "Open driver update…"; onClicked: tab.hw.launchUpdate("drivers") }
    Chip { visible: tab.fwReady > 0; label: "Open firmware update…"; onClicked: tab.hw.launchUpdate("firmware") }
  }
  Notice {
    visible: !!tab.hw && tab.hw.secNote !== ""
    level: "warn"
    text: tab.hw ? tab.hw.secNote : ""
  }
  Caption { text: "Updates open in a terminal where you type your password. Before opening, the compatibility check and the hardware validation run again." }
}

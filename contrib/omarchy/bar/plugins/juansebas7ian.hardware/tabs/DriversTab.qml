import QtQuick
import QtQuick.Layouts
import Quickshell
import Quickshell.Io
import qs.Commons
import qs.Ui
import "../ui"

// Drivers: one clear verdict at the top, then every driver component of this
// PC (installed → available, reboot pending), DKMS, firmware (fwupd) and BIOS,
// with the actions that update them. Status comes from the Go backend
// omarchy-drivers (shares checkupdates/BIOS caches with omarchy-hardwared); health and
// loaded modules still come from omarchy-hardwared.
Column {
  id: tab
  property var hw: null
  spacing: Style.space(10)

  readonly property string bin: Quickshell.env("HOME") + "/.local/bin/omarchy-drivers"
  property var st: null
  property bool checking: false
  property bool showOther: false
  readonly property var d: hw ? hw.drivers : null
  readonly property var counts: d ? (d.health.counts || {}) : {}
  readonly property int fails: (counts.fail || 0) + (counts.regression || 0)

  function refresh(force) {
    if (statusProc.running) return
    checking = true
    statusProc.command = [bin, "status"].concat(force ? ["--force"] : [])
    statusProc.running = true
  }
  // Automatic checks (omarchy-drivers auto / check; the clock is omarchy-updatewatch)
  property var auto: null
  property bool checkingNow: false
  readonly property var hourChoices: [1, 3, 6, 12, 24, 72]
  readonly property var remindChoices: [0, 1, 3, 7, 14]
  function loadAuto(args) {
    if (autoProc.running) return
    autoProc.command = [bin, "auto"].concat(args || [])
    autoProc.running = true
  }
  function cycle(list, cur) { var i = list.indexOf(cur); return list[(i + 1) % list.length] }
  function checkNow() {
    if (checkProc.running) return
    checkingNow = true
    checkProc.command = [bin, "check", "--quiet"]
    checkProc.running = true
  }
  // What the latest Omarchy releases bring (omarchy-drivers news)
  property var news: null
  property string openRelease: ""
  Process {
    id: newsProc
    command: [tab.bin, "news"]
    stdout: StdioCollector {
      waitForEnd: true
      onStreamFinished: { try { tab.news = JSON.parse(text) } catch (e) {} }
    }
  }
  Component.onCompleted: { refresh(false); loadAuto([]); newsProc.running = true }
  Process {
    id: autoProc
    stdout: StdioCollector {
      waitForEnd: true
      onStreamFinished: { try { tab.auto = JSON.parse(text) } catch (e) {} }
    }
  }
  Process {
    id: checkProc
    onExited: { tab.checkingNow = false; tab.loadAuto([]); tab.refresh(false) }
  }

  Process {
    id: statusProc
    stdout: StdioCollector {
      waitForEnd: true
      onStreamFinished: { tab.checking = false; try { tab.st = JSON.parse(text) } catch (e) {} }
    }
  }

  Line { visible: !tab.st; text: "Checking drivers, firmware and updates…"; tone: "dim" }

  // ------------------------------------------------------------ verdict
  Rectangle {
    visible: !!tab.st
    width: tab.width
    implicitHeight: verdict.implicitHeight + Style.space(18)
    radius: Style.cornerRadius
    readonly property color tint: !tab.st ? Theme.foreground : tab.st.state === "ok" ? Color.accent : Theme.urgent
    color: Qt.alpha(tint, 0.12)
    border.width: 1
    border.color: Qt.alpha(tint, 0.5)
    Row {
      id: verdict
      anchors.left: parent.left
      anchors.right: parent.right
      anchors.verticalCenter: parent.verticalCenter
      anchors.margins: Style.space(10)
      spacing: Style.space(10)
      Text {
        text: !tab.st ? "" : tab.st.state === "ok" ? "󰄬" : tab.st.state === "reboot" ? "󰜉" : "󰚰"
        color: parent.parent.tint
        font.family: Theme.fontFamily
        font.pixelSize: Style.font.display
      }
      Column {
        width: parent.width - Style.space(60)
        spacing: Style.space(2)
        Text {
          width: parent.width
          text: tab.st ? tab.st.summary : ""
          color: Theme.foreground
          font.family: Theme.fontFamily
          font.pixelSize: Style.font.body
          font.bold: true
          wrapMode: Text.WordWrap
        }
        Text {
          width: parent.width
          text: !tab.st ? "" : (tab.checking ? "Checking now…" : "Checked " + (tab.st.checkedAt ? Theme.ago(tab.st.checkedAt) : "never"))
            + " · " + tab.st.totalUpdates + " updates in total (" + tab.st.otherUpdates.length + " are apps)"
          color: Theme.dim
          font.family: Theme.fontFamily
          font.pixelSize: Style.font.caption
          wrapMode: Text.WordWrap
        }
      }
    }
  }
  ActionRow {
    readonly property bool drivers: !!tab.st && tab.st.components.some(function(c) { return c.status === "update" })
    visible: !!tab.st && tab.st.totalUpdates > 0
    icon: "󰚰"
    label: drivers ? "Update the drivers" : "Update " + (tab.st ? tab.st.totalUpdates : 0) + " apps (runs omarchy update)"
    hint: "with the whole system: compatibility check first, then omarchy update, then omarchy-hwcheck"
    onActivated: tab.hw.inTerminal(tab.bin + " update")
  }
  ActionRow {
    visible: !!tab.st && tab.st.firmware.length > 0
    icon: "󰍛"
    label: "Update the firmware (" + (tab.st ? tab.st.firmware.length : 0) + ")"
    hint: "fwupdmgr update; some devices finish on the next reboot"
    onActivated: tab.hw.inTerminal(tab.bin + " firmware")
  }
  ActionRow {
    visible: !!tab.st && tab.st.state === "reboot"
    icon: "󰜉"
    label: "Reboot to load the new drivers"
    hint: "the running kernel/NVIDIA module is older than the installed one"
    onActivated: tab.hw.runAndClose("omarchy system reboot")
  }
  ActionRow {
    icon: "󰑐"
    label: tab.checking ? "Checking…" : "Check again now"
    hint: "pacman mirrors, fwupd (LVFS) and DKMS"
    onActivated: tab.refresh(true)
  }


  // ------------------------------------------------------------ what's new
  Section { title: "WHAT'S NEW IN OMARCHY"; visible: !!tab.news }
  Text {
    visible: !!tab.news && !tab.news.ok
    width: parent.width
    text: "The release notes could not be downloaded (offline?)."
    color: Theme.dim
    font.family: Theme.fontFamily
    font.pixelSize: Style.font.caption
  }
  Repeater {
    model: tab.news ? tab.news.releases : []
    Column {
      id: release
      required property var modelData
      readonly property bool open: tab.openRelease === modelData.version
      width: tab.width
      spacing: Style.space(2)
      Text {
        width: parent.width
        textFormat: Text.PlainText
        text: "Omarchy " + release.modelData.version + " · " + release.modelData.date + (release.modelData.new ? " · not installed yet" : " · installed")
        color: release.modelData.new ? Theme.urgent : Theme.foreground
        font.family: Theme.fontFamily
        font.pixelSize: Style.font.bodySmall
        font.bold: true
      }
      Text {
        width: parent.width
        textFormat: Text.PlainText
        text: release.modelData.summary
        color: Theme.dim
        font.family: Theme.fontFamily
        font.pixelSize: Style.font.caption
        wrapMode: Text.WordWrap
      }
      Repeater {
        model: release.open ? release.modelData.highlights : []
        Text {
          required property var modelData
          width: release.width
          textFormat: Text.PlainText
          text: "• " + modelData
          color: Theme.foreground
          font.family: Theme.fontFamily
          font.pixelSize: Style.font.caption
          wrapMode: Text.WordWrap
        }
      }
      ActionRow {
        visible: release.modelData.highlights.length > 0
        icon: release.open ? "󰅃" : "󰅀"
        label: release.open ? "Hide highlights" : "Show highlights"
        onActivated: tab.openRelease = release.open ? "" : release.modelData.version
      }
      ActionRow {
        icon: "󰖟"
        label: "Full release notes"
        onActivated: tab.hw.runAndClose("xdg-open " + release.modelData.url)
      }
    }
  }

  // ------------------------------------------------------------ automatic checks
  Section { title: "AUTOMATIC CHECKS" }
  Pair {
    visible: !!tab.auto
    small: true
    label: "Last check"
    value: !tab.auto ? "" : tab.auto.state.checkedAt ? Theme.ago(tab.auto.state.checkedAt) + (tab.auto.state.error ? " · failed (offline?)" : "") : "never"
    hot: !!tab.auto && !!tab.auto.state.error
  }
  Pair {
    visible: !!tab.auto && tab.auto.config.autoCheck
    small: true
    label: "Next check"
    value: !tab.auto || !tab.auto.nextCheckAt ? "" : tab.auto.nextCheckAt * 1000 <= Date.now() ? "due now" : "in " + Math.max(1, Math.round((tab.auto.nextCheckAt * 1000 - Date.now()) / 60000)) + " min"
  }
  Pair {
    visible: !!tab.auto && tab.auto.state.total > 0
    small: true
    label: "Compatibility of the pending update"
    value: !tab.auto ? "" : tab.auto.state.risk === "ok" ? "OK" : tab.auto.state.risk === "warn" ? "OK, with things to do afterwards" : tab.auto.state.risk === "blocked" ? "would break something: " + tab.auto.state.riskLines.join(" · ") : "could not be evaluated"
    hot: !!tab.auto && tab.auto.state.risk === "blocked"
  }
  RowLayout {
    visible: !!tab.auto
    width: parent.width
    ColumnLayout {
      Layout.fillWidth: true
      spacing: 0
      Text { text: "Check by itself"; color: Theme.foreground; font.family: Theme.fontFamily; font.pixelSize: Style.font.bodySmall }
      Text {
        Layout.fillWidth: true
        text: "A light background service (omarchy-updatewatch) checks for Omarchy, driver and system updates and judges the risk. By default it never installs anything."
        color: Theme.dim
        font.family: Theme.fontFamily
        font.pixelSize: Style.font.caption
        wrapMode: Text.WordWrap
      }
    }
    ToggleSwitch {
      checked: !!tab.auto && tab.auto.config.autoCheck
      onToggled: tab.loadAuto(["set", "autoCheck", checked ? "off" : "on"])
    }
  }
  RowLayout {
    visible: !!tab.auto
    width: parent.width
    ColumnLayout {
      Layout.fillWidth: true
      spacing: 0
      Text { text: "Notify me"; color: Theme.foreground; font.family: Theme.fontFamily; font.pixelSize: Style.font.bodySmall }
      Text {
        Layout.fillWidth: true
        text: "One notice per new set of updates (with an Update now button), and one when a reboot is needed. Never because the network was down."
        color: Theme.dim
        font.family: Theme.fontFamily
        font.pixelSize: Style.font.caption
        wrapMode: Text.WordWrap
      }
    }
    ToggleSwitch {
      checked: !!tab.auto && tab.auto.config.notify
      onToggled: tab.loadAuto(["set", "notify", checked ? "off" : "on"])
    }
  }
  // Install mode: ask me first (default) or low-risk updates by themselves (root helper, opt-in).
  readonly property var au: tab.auto && tab.auto.autoUpdate ? tab.auto.autoUpdate : null
  readonly property bool autoOn: !!au && !!au.status && au.status.mode === "safe"
  RowLayout {
    visible: !!tab.au && tab.au.installed
    width: parent.width
    ColumnLayout {
      Layout.fillWidth: true
      spacing: 0
      Text { text: "Install low-risk updates by themselves"; color: Theme.foreground; font.family: Theme.fontFamily; font.pixelSize: Style.font.bodySmall }
      Text {
        Layout.fillWidth: true
        text: tab.autoOn ? "On. Apps and libraries only, all or nothing, after a snapshot. Anything delicate waits for you." : "Off: every update waits for your approval. Turning it on asks for your password once."
        color: Theme.dim
        font.family: Theme.fontFamily
        font.pixelSize: Style.font.caption
        wrapMode: Text.WordWrap
      }
    }
    ToggleSwitch {
      checked: tab.autoOn
      onToggled: tab.loadAuto(["mode", checked ? "ask" : "safe"])
    }
  }
  Pair {
    visible: tab.autoOn && !!tab.au.status.at && tab.au.status.result !== "off"
    small: true
    label: "Last automatic run"
    value: !tab.autoOn ? "" : Theme.ago(tab.au.status.at) + " · " + tab.au.status.reason
    hot: tab.autoOn && tab.au.status.result === "failed"
  }
  Pair {
    visible: tab.autoOn && !!tab.au.status.needsApproval && tab.au.status.needsApproval.length > 0
    small: true
    label: "Waiting for your approval"
    value: !tab.autoOn || !tab.au.status.needsApproval ? "" : tab.au.status.needsApproval.slice(0, 5).join(", ") + (tab.au.status.needsApproval.length > 5 ? " +" + (tab.au.status.needsApproval.length - 5) : "")
  }
  Line {
    visible: !!tab.auto && !tab.autoOn && !(tab.au && tab.au.installed)
    tone: "dim"
    small: true
    text: "Automatic installs are not set up. Run once, with your password: sudo contrib/omarchy/autoupdate/install.sh (from the nwg-dock-hyprland-dnd repo). It stays off until you turn it on here."
  }
  ActionRow {
    visible: !!tab.auto
    icon: "󰔟"
    label: "Check every " + (tab.auto ? tab.auto.config.intervalHours : 6) + " h"
    hint: "click to change (1, 3, 6, 12, 24, 72 h)"
    onActivated: tab.loadAuto(["set", "intervalHours", String(tab.cycle(tab.hourChoices, tab.auto.config.intervalHours))])
  }
  ActionRow {
    visible: !!tab.auto
    icon: "󰂞"
    label: !tab.auto ? "" : tab.auto.config.remindDays === 0 ? "Never repeat the same notice" : "Repeat the same notice after " + tab.auto.config.remindDays + " day" + (tab.auto.config.remindDays > 1 ? "s" : "")
    hint: "click to change (never, 1, 3, 7, 14 days)"
    onActivated: tab.loadAuto(["set", "remindDays", String(tab.cycle(tab.remindChoices, tab.auto.config.remindDays))])
  }
  ActionRow {
    icon: "󰑐"
    label: tab.checkingNow ? "Checking…" : "Check and judge the risk now"
    hint: "same check the service runs; it also runs right after any package change and waits while pacman or a game runs"
    onActivated: tab.checkNow()
  }
  Line {
    tone: "dim"
    small: true
    text: "Why anything delicate still waits for you: kernel, NVIDIA/CUDA, firmware, boot, Mesa, Hyprland, Omarchy and security packages change what the next boot loads, can need the disk password again, and omarchy update also runs migrations. The automatic mode never touches them: it installs only when every pending package is low-risk, the compatibility check is clean, there is disk space and a snapshot exists. Otherwise you get one notice with an Update now button (your password, in a terminal). Everything is judged by root-owned code, so nothing running as you can widen what it installs."
  }

  // ------------------------------------------------------------ components
  Section { title: "DRIVERS ON THIS PC" }
  Repeater {
    model: tab.st ? tab.st.components : []
    Column {
      required property var modelData
      width: tab.width
      spacing: Style.space(1)
      Row {
        width: parent.width
        spacing: Style.space(6)
        Text {
          text: modelData.status === "ok" ? "✓" : modelData.status === "reboot" ? "↻" : "↑"
          color: modelData.status === "ok" ? Color.accent : Theme.urgent
          font.family: Theme.fontFamily
          font.pixelSize: Style.font.body
          font.bold: true
        }
        Text {
          text: modelData.name
          color: Theme.foreground
          font.family: Theme.fontFamily
          font.pixelSize: Style.font.body
          font.bold: modelData.status !== "ok"
        }
        Text {
          text: modelData.status === "ok" ? "up to date" : modelData.status === "reboot" ? "reboot pending" : "update available"
          color: modelData.status === "ok" ? Theme.dim : Theme.urgent
          font.family: Theme.fontFamily
          font.pixelSize: Style.font.caption
          anchors.baseline: parent.children[1].baseline
        }
      }
      Line { text: modelData.why; tone: "dim"; small: true }
      Repeater {
        model: modelData.packages
        Pair {
          required property var modelData
          small: true
          label: "   " + modelData.name
          value: modelData.available ? modelData.installed + " → " + modelData.available : modelData.installed
          hot: !!modelData.available
        }
      }
      Line { visible: !!modelData.note; text: modelData.note || ""; tone: "urgent"; small: true }
    }
  }
  Line {
    visible: !!tab.st
    text: tab.st ? (tab.st.dkmsOk ? "DKMS: " + tab.st.dkms.length + " modules built for this kernel (" + tab.st.dkms.map(function(l) { return l.split("/")[0] }).join(", ") + ")"
      : "DKMS: a module is not built — " + tab.st.dkms.join(" · ")) : ""
    tone: tab.st && !tab.st.dkmsOk ? "urgent" : "dim"
    small: true
  }
  Line {
    tone: "dim"
    small: true
    text: "Arch updates drivers together with the system: updating only some packages can leave the NVIDIA module built for the wrong kernel, so the button runs the whole update after a compatibility check."
  }

  // ------------------------------------------------------------ firmware
  Section { title: "FIRMWARE (fwupd / LVFS)" }
  Line {
    visible: !!tab.st && tab.st.firmware.length === 0
    text: tab.st && tab.st.firmwareError ? tab.st.firmwareError : "No firmware updates for this PC's devices (BIOS is checked below; ASUS does not publish it on LVFS)"
    tone: "dim"
    small: true
  }
  Repeater {
    model: tab.st ? tab.st.firmware : []
    Pair { required property var modelData; label: modelData.device; value: modelData.current + " → " + modelData.available; hot: true; small: true }
  }

  // ------------------------------------------------------------ BIOS
  Section { title: "BIOS · " + (tab.d ? tab.d.board.name : "") }
  Pair { visible: !!tab.d; label: "Installed"; value: tab.d ? tab.d.board.bios + " · " + tab.d.board.biosDate : "" }
  Line {
    visible: !!tab.d
    text: !tab.d ? "" : tab.d.bios.error ? "Could not check ASUS: " + tab.d.bios.error
      : tab.d.bios.newer ? "BIOS " + tab.d.bios.version + " available (" + tab.d.bios.date + ")" + (tab.d.bios.beta ? " · ASUS marks it as beta: better wait for the stable one" : "")
      : "Up to date (latest " + tab.d.bios.version + ", " + tab.d.bios.date + ")"
    tone: tab.d && tab.d.bios.newer ? "normal" : "dim"
    bold: !!tab.d && tab.d.bios.newer
  }
  ActionRow {
    visible: !!tab.d && tab.d.bios.newer
    icon: "󰖟"
    label: "Open the ASUS BIOS page"
    hint: "flash it from the BIOS with EZ Flash after a snapshot; never from Linux"
    onActivated: tab.hw.runAndClose("xdg-open " + tab.hw.Util.shellQuote(tab.d.bios.page))
  }

  // ------------------------------------------------------------ other updates
  Section { title: "OTHER UPDATES (APPS, NOT DRIVERS)" }
  ActionRow {
    visible: !!tab.st && tab.st.otherUpdates.length > 0
    icon: tab.showOther ? "󰅃" : "󰅀"
    label: (tab.st ? tab.st.otherUpdates.length : 0) + " apps can be updated"
    hint: tab.showOther ? "hide" : "show the list"
    onActivated: tab.showOther = !tab.showOther
  }
  Repeater {
    model: tab.showOther && tab.st ? tab.st.otherUpdates : []
    Pair { required property var modelData; small: true; label: modelData.name; value: modelData.installed + " → " + modelData.available }
  }
  ActionRow {
    visible: !!tab.st && tab.st.totalUpdates > 0
    icon: "󰚰"
    label: "Update everything"
    hint: "same as above: compatibility check + omarchy update"
    onActivated: tab.hw.inTerminal(tab.bin + " update")
  }

  // ------------------------------------------------------------ health
  Section { title: "HEALTH (omarchy-hwcheck)" }
  Line {
    visible: !!tab.d
    text: tab.d && tab.d.health.error ? "omarchy-hwcheck: " + tab.d.health.error
      : (tab.counts.ok || 0) + " OK · " + (tab.counts.info || 0) + " info · " + (tab.counts.warn || 0) + " warnings · " + tab.fails + " failures"
    tone: tab.fails > 0 ? "urgent" : "normal"
  }
  Repeater {
    model: tab.d ? tab.d.health.issues : []
    Column {
      required property var modelData
      width: tab.width
      spacing: Style.space(2)
      Line { text: (modelData.level === "warn" ? "⚠ " : "✖ ") + modelData.id + "  " + modelData.title; tone: modelData.level === "warn" ? "normal" : "urgent" }
      Line { visible: modelData.details.length > 0; text: modelData.details.join("\n"); tone: "dim"; small: true }
    }
  }
  ActionRow {
    icon: ""
    label: "Full report in a terminal"
    hint: "omarchy-hwcheck · omarchy-hwcheck diff"
    onActivated: tab.hw.inTerminal("omarchy-hwcheck; omarchy-hwcheck diff")
  }

  // ------------------------------------------------------------ loaded
  Section { title: "LOADED DRIVERS" }
  Repeater {
    model: tab.d ? tab.d.loaded : []
    Pair { required property var modelData; label: modelData.label; value: modelData.version }
  }
}

import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import Quickshell
import Quickshell.Io
import qs.Commons
import qs.Ui
import "parts"

// Game mode in one click: background uploads, backups and indexing are frozen while playing (no CPU, disk or
// upload bandwidth, progress kept) and resume afterwards. GameMode switches it by itself for games launched with
// gamemoderun. Backend: omarchy-game (Go).
Panel {
  id: root
  moduleName: "juansebas7ian.game"
  ipcTarget: "juansebas7ian.game"
  manageIpc: false

  readonly property string ctl: Quickshell.env("HOME") + "/.local/bin/omarchy-game"
  readonly property color foreground: bar ? bar.foreground : Color.foreground
  readonly property color dim: Qt.darker(foreground, 1.55)
  readonly property string fontFamily: bar ? bar.fontFamily : Style.font.family
  property var info: null
  readonly property bool on: !!info && !!info.state && info.state.on
  property string message: ""
  property string screen: "mode"
  property var stats: null
  readonly property var games: stats && stats.games ? stats.games : []
  readonly property var sessions: stats && stats.sessions ? stats.sessions : []
  readonly property var fps: stats && stats.fps ? stats.fps : []

  function hm(secs) { secs = Math.round(secs); if (secs < 90) return secs + " s"; if (secs < 3600) return Math.round(secs / 60) + " min"; return Math.floor(secs / 3600) + " h " + ("0" + Math.round((secs % 3600) / 60)).slice(-2) + " min" }
  function when(t) { return Qt.formatDateTime(new Date(t * 1000), "d MMM HH:mm") }
  function verdictText(v) { return v === "good" ? "good" : v === "warn" ? "so-so" : v === "bad" ? "bad" : "too short" }

  function refresh() {
    if (!statusProcess.running) statusProcess.running = true
    if (opened && screen === "stats" && !statsProcess.running) statsProcess.running = true
  }
  onScreenChanged: if (opened) refresh()
  function toggleMode() { if (!toggleProcess.running) toggleProcess.running = true }

  implicitWidth: button.implicitWidth
  implicitHeight: button.implicitHeight
  onOpenedChanged: if (opened) refresh()

  Timer { interval: root.opened ? 3000 : 15000; running: true; repeat: true; triggeredOnStart: true; onTriggered: root.refresh() }
  Process {
    id: statusProcess
    command: [root.ctl, "status"]
    stdout: StdioCollector { waitForEnd: true; onStreamFinished: { try { root.info = JSON.parse(text) } catch (e) {} } }
  }
  Process {
    id: statsProcess
    command: [Quickshell.env("HOME") + "/.local/bin/omarchy-gameai", "ui"]
    stdout: StdioCollector { waitForEnd: true; onStreamFinished: { try { var d = JSON.parse(text); if (d.ok !== false) root.stats = d } catch (e) {} } }
  }
  Process {
    id: toggleProcess
    command: [root.ctl, "toggle"]
    stdout: StdioCollector {
      waitForEnd: true
      onStreamFinished: {
        try { var r = JSON.parse(text.trim().split("\n").pop()); root.message = r.ok === false ? (r.error || "failed") : "" } catch (e) {}
        root.refresh()
      }
    }
  }

  IpcHandler {
    target: root.ipcTarget
    function toggle(): void { root.toggleMode() }
    function screen(name: string): void { root.screen = name === "stats" ? "stats" : "mode"; root.open() }
    function open(): void { root.open() }
    function close(): void { root.close() }
  }

  BarIconButton {
    id: button
    anchors.fill: parent
    bar: root.bar
    text: "󰊴"
    dimmed: !root.on
    tooltipText: root.on ? "Game mode on" + (root.info.state.auto ? " (a game is running)" : "") + " · " + (root.info.state.frozen || []).length + " background jobs paused · click to switch off"
      : "Game mode off · click to pause background uploads, backups and indexing while you play"
    onPressed: function(code) {
      if (code === Qt.RightButton) root.toggle()
      else root.toggleMode()
    }
  }

  KeyboardPanel {
    id: panel
    anchorItem: button
    owner: root
    bar: root.bar
    open: root.opened
    focusTarget: keyCatcher
    contentWidth: panel.fittedContentWidth(Style.space(420))
    contentHeight: panel.fittedContentHeight(column.implicitHeight, Style.space(760))

    PanelKeyCatcher {
      id: keyCatcher
      anchors.fill: parent
      onCloseRequested: root.close()
      onTabRequested: function(direction) { root.switchPanel(direction) }

      Column {
        id: column
        width: parent.width - Style.space(12)
        spacing: Style.space(8)
        PanelHero {
          width: parent.width
          title: "Game mode"
          meta: root.on ? (root.info.state.auto ? "On · switched on by the game" : "On · switched on by hand") : "Off"
          foreground: root.foreground
          fontFamily: root.fontFamily
          iconComponent: Component { Text { text: "󰊴"; color: root.foreground; font.family: root.fontFamily; font.pixelSize: Style.font.display } }
          trailingControl: Component {
            PanelActionButton { iconText: root.on ? "󰓛" : "󰐊"; tooltipText: root.on ? "Switch off" : "Switch on"; foreground: root.foreground; fontFamily: root.fontFamily; onClicked: root.toggleMode() }
          }
        }
        Text { visible: root.message !== ""; width: parent.width; text: root.message; color: bar ? bar.urgent : Color.urgent; font.family: root.fontFamily; font.pixelSize: Style.font.bodySmall; wrapMode: Text.WordWrap }
        Flow {
          width: parent.width
          spacing: Style.space(4)
          AskChip { foreground: root.foreground; fontFamily: root.fontFamily; label: "Mode"; on: root.screen === "mode"; onClicked: root.screen = "mode" }
          AskChip { foreground: root.foreground; fontFamily: root.fontFamily; label: "Statistics"; on: root.screen === "stats"; onClicked: { root.screen = "stats"; root.refresh() } }
        }
        AskBox {
          width: parent.width
          opened: root.opened
          view: root.screen
          foreground: root.foreground
          urgent: bar ? bar.urgent : Color.urgent
          fontFamily: root.fontFamily
          onReleaseFocus: keyCatcher.forceActiveFocus()
          onChanged: root.refresh()
        }
        Text {
          visible: root.screen === "mode"
          width: parent.width
          text: "CPU waiting: " + (root.info ? root.info.cpuPressure.toFixed(1) + "%" : "—") + " · upload: " + (root.info ? root.info.uploadKBps + " KB/s" : "—")
          color: root.foreground
          font.family: root.fontFamily
          font.pixelSize: Style.font.bodySmall
        }
        PanelSectionHeader { visible: root.on && root.screen === "mode"; text: "PAUSED WHILE YOU PLAY"; foreground: root.foreground; fontFamily: root.fontFamily }
        Repeater {
          model: root.on && root.screen === "mode" ? (root.info.state.frozen || []).concat(root.info.state.stopped || []) : []
          Text {
            required property var modelData
            width: column.width
            text: "· " + modelData.replace(/\.service$/, "").replace(/\.(timer|path)$/, " (scheduler)")
            color: root.dim
            font.family: root.fontFamily
            font.pixelSize: Style.font.caption
            elide: Text.ElideRight
          }
        }
        Text {
          visible: root.screen === "mode"
          width: parent.width
          text: "Paused: device backups and their Google Drive uploads, Google Photos uploads, the daily backup and the file indexer. They resume where they were. Games launched with gamemoderun switch this on and off by themselves; Proton's Xalia helper is disabled."
          color: root.dim
          font.family: root.fontFamily
          font.pixelSize: Style.font.caption
          wrapMode: Text.WordWrap
        }
        Column {
          visible: root.screen === "stats"
          width: parent.width
          spacing: Style.space(6)
          Text {
            visible: root.sessions.length === 0
            width: parent.width
            text: "No sessions yet. They are measured while game mode is on (automatic with gamemoderun, or by hand); stretches under a minute are not kept."
            color: root.dim; font.family: root.fontFamily; font.pixelSize: Style.font.caption; wrapMode: Text.WordWrap
          }
          PanelSectionHeader { visible: root.games.length > 0; text: "GAMES"; foreground: root.foreground; fontFamily: root.fontFamily }
          Repeater {
            model: root.games.slice(0, 8)
            Text {
              required property var modelData
              width: column.width
              textFormat: Text.PlainText
              text: modelData.name + " — " + root.hm(modelData.secs) + " total · " + root.hm(modelData.secs7d) + " this week · " + modelData.sessions + (modelData.sessions === 1 ? " session" : " sessions") + (modelData.badSessions > 0 ? " · " + modelData.badSessions + " rough" : "")
              color: root.foreground; font.family: root.fontFamily; font.pixelSize: Style.font.caption; wrapMode: Text.WordWrap
            }
          }
          PanelSectionHeader { visible: root.sessions.length > 0; text: "LATEST SESSIONS"; foreground: root.foreground; fontFamily: root.fontFamily }
          Repeater {
            model: root.sessions.slice(0, 6)
            Column {
              required property var modelData
              width: column.width
              spacing: Style.space(1)
              Text {
                width: parent.width
                textFormat: Text.PlainText
                text: root.when(modelData.start) + " · " + root.hm(modelData.end - modelData.start) + " · " + (modelData.games.length > 0 ? modelData.games[0].name : "no game seen") + " · " + root.verdictText(modelData.verdict)
                color: modelData.verdict === "bad" ? (bar ? bar.urgent : Color.urgent) : root.foreground
                font.family: root.fontFamily; font.pixelSize: Style.font.caption; elide: Text.ElideRight
              }
              Text {
                width: parent.width
                textFormat: Text.PlainText
                text: "CPU waited " + modelData.avgPressure.toFixed(1) + "% (max " + modelData.maxPressure.toFixed(0) + "%) · RAM max " + modelData.maxMem.toFixed(0) + "% · GPU max " + modelData.maxGpuTemp.toFixed(0) + " °C · VRAM max " + modelData.maxVramMB + " MB"
                color: root.dim; font.family: root.fontFamily; font.pixelSize: Style.font.caption; wrapMode: Text.WordWrap
              }
            }
          }
          PanelSectionHeader { visible: root.fps.length > 0; text: "FRAME RATES (MANGOHUD)"; foreground: root.foreground; fontFamily: root.fontFamily }
          Repeater {
            model: root.fps.slice(0, 5)
            Text {
              required property var modelData
              width: column.width
              textFormat: Text.PlainText
              text: modelData.game + " — " + modelData.avgFps.toFixed(0) + " fps on average · 1% low " + modelData.low1Fps.toFixed(0) + " fps"
              color: root.foreground; font.family: root.fontFamily; font.pixelSize: Style.font.caption; elide: Text.ElideRight
            }
          }
        }
      }
    }
  }
}

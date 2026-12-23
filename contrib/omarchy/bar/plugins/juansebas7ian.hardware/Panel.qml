import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import Quickshell
import Quickshell.Io
import qs.Commons
import qs.Ui
import "ui"

// Hardware: one bar icon and one panel with tabs for the whole machine.
// All data comes from omarchy-hardwared (Go), a single long-running process
// that streams JSON lines; the panel tells it which tab is visible so it
// samples fast only what is on screen. Each tab lives in tabs/<Name>Tab.qml
// and gets this object as `hw`.
Panel {
  id: root
  moduleName: "juansebas7ian.hardware"
  ipcTarget: "juansebas7ian.hardware"
  manageIpc: false

  readonly property string backend: Quickshell.env("HOME") + "/.local/bin/omarchy-hardwared"
  readonly property string ctl: Quickshell.env("HOME") + "/.local/bin/omarchy-hw"
  readonly property color foreground: bar ? bar.foreground : Color.foreground
  readonly property color urgent: bar ? bar.urgent : Color.urgent
  readonly property string fontFamily: bar ? bar.fontFamily : Style.font.family
  readonly property int historySize: 120

  Binding { target: Theme; property: "foreground"; value: root.foreground }
  Binding { target: Theme; property: "urgent"; value: root.urgent }
  Binding { target: Theme; property: "fontFamily"; value: root.fontFamily }

  // ------------------------------------------------------------------ state
  property string tab: "summary"
  readonly property var tabFiles: ({ summary: "SummaryTab", cpu: "CpuTab", gpu: "GpuTab",
                                     storage: "StorageTab", drivers: "DriversTab", devices: "DevicesTab", security: "SecurityTab" })
  readonly property var tabOrder: ["summary", "cpu", "gpu", "storage", "drivers", "devices", "security"]

  property var live: null
  property var hist: ({ tctl: [], load: [], cooler: [], gpu: [] })
  property real tempPeak: 0
  property var fanMax: ({})
  property var gpuProcs: []
  property var drivers: null
  property var storage: ({ overview: null, breakdown: null, cleanup: null, steam: null, firmware: null })
  property var dirView: null
  property var dirStack: []
  property var devices: null
  property var alerts: []
  property string message: ""
  property var pendingBt: ({})

  readonly property var cpu: live ? live.cpu : null
  readonly property real tctl: cpu && cpu.tctl !== null ? cpu.tctl : 0
  readonly property var gpu: live && live.gpus && live.gpus.length > 0 ? live.gpus[0] : null
  readonly property var pump: live ? live.fans.filter(function(f) { return f.role === "pump" })[0] : null
  readonly property int critCount: alerts.filter(function(a) { return a.level === "crit" }).length
  readonly property int updateCount: drivers ? drivers.updates.drivers.length + (drivers.bios && drivers.bios.newer ? 1 : 0) : 0

  // Wireless keyboard / mouse batteries (Logitech through solaar, kernel power_supply).
  readonly property var wireless: devices && devices.batteries ? devices.batteries.filter(function(b) { return b.percent !== null && b.percent !== undefined }) : []
  readonly property var lowestWireless: wireless.length > 0 ? wireless.reduce(function(a, b) { return b.percent < a.percent ? b : a }) : null
  // Show the lowest battery in the bar only once it is worth looking at (alerts fire at batteryWarn, 15 %).
  readonly property int batteryBarShow: 30

  // ---- the Hardware agent (omarchy-hw): security scan, tracking and questions. Findings come from code, not the model.
  property var sec: null
  property var track: null
  property bool secBusy: false
  property bool trackBusy: false
  property string secNote: ""
  // autopilot: what it fixed, what it suggests (one click), and the switch for automatic fixes
  property var ap: null
  property bool apBusy: false
  function loadAutopilot() {
    if (apStateProc.running) return
    apStateProc.running = true
  }
  function apDo(args) {
    if (apProc.running) return
    apBusy = true
    apProc.command = [ctl].concat(args)
    apProc.running = true
  }
  function apApply(id) { apDo(["ask-apply", id]) }
  function apDismiss(id) { apDo(["autopilot-dismiss", id]) }
  function apUndo() { apDo(["autopilot", "undo"]) }
  function apRun() { apDo(["autopilot"]) }
  function apFix(on) { apDo(["autopilot", "set", "fix", on ? "on" : "off"]) }
  readonly property int secHighCount: sec ? sec.findings.filter(function(f) { return f.level === "critical" || f.level === "high" }).length : 0
  readonly property string secBadge: secHighCount > 0 ? String(secHighCount) : ""
  readonly property bool secHot: sec ? sec.verdict === "risk" : false

  property string askReply: ""
  property var askApplied: []
  property var askProps: []
  property var askDropped: []
  property bool asking: false
  property double askAt: 0
  property string askNote: ""
  property var models: []
  property string modelName: ""
  property string modelPinned: ""
  property string modelNote: ""
  property bool showModels: false
  property var suggestions: []
  property bool suggestAgain: false
  function loadSuggestions() {
    if (suggestProc.running) { suggestAgain = true; return }
    suggestAgain = false
    suggestProc.command = [ctl, "suggest", "--view", tab]
    suggestProc.running = true
  }
  function ask(q) {
    q = String(q || "").trim()
    if (q === "" || askProc.running) return
    asking = true
    askNote = ""
    askAt = Date.now()
    askProc.command = [ctl, "ask", q, "--view", tab, "--alerts", JSON.stringify(alerts.slice(0, 12))]
    askProc.running = true
  }
  function askApply(id) {
    if (askApplyProc.running) return
    askApplyProc.command = [ctl, "ask-apply", id]
    askApplyProc.running = true
  }
  function applyAgentState(r) {
    models = r.models || []
    modelName = r.model || ""
    modelPinned = r.pinned || ""
    modelNote = r.modelNote || ""
  }
  function pickModel(name) {
    if (modelProc.running) return
    showModels = false
    modelProc.command = [ctl, "model", name]
    modelProc.running = true
  }
  function scanSecurity(deep) {
    if (secProc.running) return
    secBusy = true
    secNote = ""
    secProc.command = [ctl, "security"].concat(deep ? ["--deep"] : [])
    secProc.running = true
  }
  function loadTracking(force) {
    if (trackProc.running) return
    trackBusy = true
    trackProc.command = [ctl, "track"].concat(force ? ["--force"] : [])
    trackProc.running = true
  }
  function validateNow() {
    if (valProc.running) return
    trackBusy = true
    valProc.running = true
  }
  // a click on an update button: the backend re-checks everything and opens the official update in a terminal
  function launchUpdate(kind) {
    if (launchProc.running) return
    secNote = ""
    launchProc.command = [ctl, "launch", kind]
    launchProc.running = true
  }
  function setAccepted(key, on) {
    Quickshell.execDetached([ctl, on ? "accept" : "unaccept", key])
    scanTimer.restart()
  }
  function trustUsb(id) {
    Quickshell.execDetached([ctl, "trust", id])
    scanTimer.restart()
  }
  Timer { id: scanTimer; interval: 700; onTriggered: root.scanSecurity(false) }

  function alertsFor(t) { return alerts.filter(function(a) { return a.tab === t }) }
  function tabBadge(t) {
    var n = alertsFor(t).length
    if (t === "drivers" && updateCount > 0) return String(updateCount)
    if (t === "security") return secBadge
    return n > 0 ? "!" : ""
  }
  readonly property var tabs: [
    { id: "summary", label: "Summary", badge: alerts.length > 0 ? String(alerts.length) : "", hot: critCount > 0 },
    { id: "cpu", label: "CPU", badge: tabBadge("cpu"), hot: alertsFor("cpu").some(function(a) { return a.level === "crit" }) },
    { id: "gpu", label: "GPU", badge: tabBadge("gpu"), hot: false },
    { id: "storage", label: "Disks", badge: tabBadge("storage"), hot: alertsFor("storage").some(function(a) { return a.level === "crit" }) },
    { id: "drivers", label: "Drivers", badge: tabBadge("drivers"), hot: alertsFor("drivers").some(function(a) { return a.level === "crit" }) },
    { id: "devices", label: "Devices", badge: tabBadge("devices"), hot: false },
    { id: "security", label: "Security", badge: secBadge, hot: secHot }
  ]

  // ------------------------------------------------------------------ backend
  function send(obj) { if (proc.running) proc.write(JSON.stringify(obj) + "\n") }
  function sendView() { send({ cmd: "view", open: root.opened, tab: root.tab }) }
  function setTab(id) {
    if (!tabFiles[id]) return
    tab = id
    dirView = null
    dirStack = []
  }
  function stepTab(d) {
    var i = tabOrder.indexOf(tab)
    setTab(tabOrder[(i + d + tabOrder.length) % tabOrder.length])
  }
  function refreshTab() {
    if (tab === "drivers") send({ cmd: "refresh", what: "drivers", force: true })
    else if (tab === "storage") send({ cmd: "refresh", what: "storage" })
    else if (tab === "devices") send({ cmd: "refresh", what: "peripherals" })
    else send({ cmd: "refresh", what: "drivers" })
  }
  function openDir(path) {
    dirStack = dirView ? dirStack.concat([dirView.path]) : []
    send({ cmd: "dir", path: path })
  }
  function back() {
    if (dirStack.length === 0) { dirView = null; return }
    var prev = dirStack[dirStack.length - 1]
    dirStack = dirStack.slice(0, -1)
    send({ cmd: "dir", path: prev })
  }
  function bt(action, mac, on) {
    var p = Object.assign({}, pendingBt); p[mac || "adapter"] = action; pendingBt = p
    send({ cmd: "bt", action: action, mac: mac, on: on })
  }
  function inTerminal(cmd) {
    root.bar.run("omarchy-launch-floating-terminal-with-presentation " + Util.shellQuote(cmd))
    root.close()
  }
  function runAndClose(cmd) { root.bar.run(cmd); root.close() }
  function push(list, value) {
    var out = list.slice(Math.max(0, list.length - historySize + 1))
    out.push(value)
    return out
  }

  function ingest(msg) {
    var d = msg.data
    switch (msg.type) {
    case "live":
      live = d
      if (d.gpus && d.gpus.length > 0 && d.gpus[0].processes) gpuProcs = d.gpus[0].processes
      var cooler = 0
      for (var i = 0; i < d.fans.length; i++) if (d.fans[i].role === "cpu") cooler = Math.max(cooler, d.fans[i].rpm)
      hist = { tctl: push(hist.tctl, d.cpu.tctl || 0), load: push(hist.load, d.cpu.load || 0),
               cooler: push(hist.cooler, cooler), gpu: push(hist.gpu, d.gpus && d.gpus.length > 0 ? d.gpus[0].util : 0) }
      tempPeak = Math.max(tempPeak, d.cpu.tctl || 0)
      var m = Object.assign({}, fanMax)
      for (var j = 0; j < d.fans.length; j++) m[d.fans[j].id] = Math.max(m[d.fans[j].id] || 0, d.fans[j].rpm)
      fanMax = m
      break
    case "history":
      hist = { tctl: d.map(function(s) { return s.tctl || 0 }), load: d.map(function(s) { return s.load || 0 }),
               cooler: d.map(function(s) { return s.cooler || 0 }), gpu: d.map(function(s) { return s.gpu || 0 }) }
      tempPeak = Math.max.apply(null, hist.tctl.concat([0]))
      break
    case "drivers": drivers = d; break
    case "storage.dir": dirView = d; break
    case "peripherals": devices = d; break
    case "alerts": alerts = d; break
    case "result":
      if (d.mac !== undefined) { var p = Object.assign({}, pendingBt); delete p[d.mac || "adapter"]; pendingBt = p }
      message = d.ok ? (d.action === "selftest" ? "Short self-test started (about 2 min)." : "")
                     : (d.action || "Action") + " failed: " + (d.error || "unknown error")
      break
    default:
      if (msg.type.indexOf("storage.") === 0) {
        var s = Object.assign({}, storage)
        s[msg.type.slice(8)] = d
        storage = s
      }
    }
  }

  onOpenedChanged: {
    sendView()
    if (opened) {
      loadSuggestions()
      // proposals live 15 minutes: never show an old answer or an old Apply button
      if (askAt > 0 && Date.now() - askAt > 15 * 60 * 1000) { askReply = ""; askProps = []; askApplied = []; askDropped = [] }
      if (!askStateProc.running) askStateProc.running = true
      if (!sec && !secProc.running) scanSecurity(false)
      loadAutopilot()
      Qt.callLater(function() { keyCatcher.forceActiveFocus() })
    } else message = ""
  }
  // an answer with proposals is dropped from the screen when they expire
  Timer {
    interval: 60000
    running: root.askProps.length > 0
    repeat: true
    onTriggered: if (root.askAt > 0 && Date.now() - root.askAt > 15 * 60 * 1000) { root.askProps = []; root.askReply = "" }
  }
  onTabChanged: {
    sendView(); message = ""; loadTab()
    if (opened) loadSuggestions()
    if (tab === "security" && !track) loadTracking(false)
  }

  Process {
    id: proc
    running: true
    stdinEnabled: true
    command: [root.backend]
    stdout: SplitParser {
      onRead: function(line) { try { root.ingest(JSON.parse(line)) } catch (e) {} }
    }
    onRunningChanged: if (running) Qt.callLater(root.sendView)
    // Never leave the bar without data: restart if the backend dies.
    onExited: restartTimer.start()
  }
  Timer { id: restartTimer; interval: 3000; onTriggered: proc.running = true }

  Process {
    id: suggestProc
    stdout: StdioCollector {
      waitForEnd: true
      onStreamFinished: {
        try { var r = JSON.parse(text); root.suggestions = r.ok ? (r.suggestions || []) : [] } catch (e) { root.suggestions = [] }
        if (root.suggestAgain) root.loadSuggestions()
      }
    }
  }
  Process {
    id: askProc
    stdout: StdioCollector {
      waitForEnd: true
      onStreamFinished: {
        root.asking = false
        try {
          var r = JSON.parse(text)
          if (r.model) { root.modelName = r.model; root.modelNote = r.modelNote || "" }
          if (!r.ok) { root.askNote = r.error || "The agent did not answer"; return }
          root.askReply = r.reply || ""
          root.askApplied = r.applied || []
          root.askProps = r.proposals || []
          root.askDropped = r.dropped || []
          if ((r.searched || []).length > 0) { secReload.restart() }
        } catch (e) { root.askNote = "The agent did not answer" }
      }
    }
  }
  // the agent may have run a scan or a tracking pass: show what it just stored
  Timer { id: secReload; interval: 300; onTriggered: { root.secLoadStored() } }
  function secLoadStored() { if (!storedProc.running) storedProc.running = true }
  Process {
    id: storedProc
    command: ["sh", "-c", "cat \"${XDG_STATE_HOME:-$HOME/.local/state}/omarchy-agents/hardware/security.json\" 2>/dev/null; echo; echo @@; cat \"${XDG_STATE_HOME:-$HOME/.local/state}/omarchy-agents/hardware/tracking.json\" 2>/dev/null"]
    stdout: StdioCollector {
      waitForEnd: true
      onStreamFinished: {
        var parts = text.split("@@")
        try { var a = JSON.parse(parts[0]); if (a && a.findings) root.sec = a } catch (e) {}
        try { var b = JSON.parse(parts[1]); if (b && b.pending) root.track = b } catch (e) {}
      }
    }
  }
  Process {
    id: askStateProc
    command: [root.ctl, "ask-state"]
    stdout: StdioCollector {
      waitForEnd: true
      onStreamFinished: {
        try {
          var r = JSON.parse(text)
          root.askProps = r.proposals || []
          root.applyAgentState(r)
          var h = r.history || []
        } catch (e) {}
      }
    }
  }
  Process {
    id: askApplyProc
    stdout: StdioCollector {
      waitForEnd: true
      onStreamFinished: {
        try {
          var r = JSON.parse(text)
          root.askNote = r.ok ? ("Done: " + (r.applied || []).join(", ")) : (r.error || "Could not apply")
        } catch (e) { root.askNote = "Could not apply" }
        askStateProc.running = true
        root.scanSecurity(false)
      }
    }
  }
  Process {
    id: modelProc
    stdout: StdioCollector {
      waitForEnd: true
      onStreamFinished: {
        try {
          var r = JSON.parse(text)
          if (r.ok === false) root.askNote = r.error || "Could not change the model"
          else root.applyAgentState(r)
        } catch (e) { root.askNote = "Could not change the model" }
      }
    }
  }
  Process {
    id: secProc
    stdout: StdioCollector {
      waitForEnd: true
      onStreamFinished: {
        root.secBusy = false
        try { root.sec = JSON.parse(text) } catch (e) { root.secNote = "The scan did not finish" }
      }
    }
  }
  Process {
    id: trackProc
    stdout: StdioCollector {
      waitForEnd: true
      onStreamFinished: {
        root.trackBusy = false
        try { root.track = JSON.parse(text) } catch (e) { root.secNote = "The update check did not finish" }
      }
    }
  }
  Process {
    id: valProc
    command: [root.ctl, "validate"]
    stdout: StdioCollector {
      waitForEnd: true
      onStreamFinished: {
        root.trackBusy = false
        try { var v = JSON.parse(text); var t = Object.assign({}, root.track || { pending: [], firmware: [], bios: {}, changes: [] }); t.validation = v; root.track = t } catch (e) { root.secNote = "The validation did not finish" }
      }
    }
  }
  Process {
    id: apStateProc
    command: [root.ctl, "autopilot-state"]
    stdout: StdioCollector {
      waitForEnd: true
      onStreamFinished: { try { root.ap = JSON.parse(text) } catch (e) {} }
    }
  }
  Process {
    id: apProc
    stdout: StdioCollector {
      waitForEnd: true
      onStreamFinished: {
        root.apBusy = false
        try {
          var r = JSON.parse(text)
          if (r.ok === false) root.secNote = r.error || "That did not work"
          else if (r.restored) root.secNote = "Put back: " + r.restored.join(", ")
          else if (r.applied) root.secNote = "Opened in a terminal: type your password there."
          else if (r.fixed) root.secNote = r.fixed.length > 0 ? "Fixed " + r.fixed.length + " thing(s)." : "Nothing needed fixing."
        } catch (e) { root.secNote = "That did not work" }
        root.loadAutopilot()
        root.scanSecurity(false)
      }
    }
  }
  Process {
    id: launchProc
    stdout: StdioCollector {
      waitForEnd: true
      onStreamFinished: {
        try {
          var r = JSON.parse(text)
          root.secNote = r.ok ? "Opened in a terminal: type your password there." : (r.error || "Could not open the update")
          if (r.ok) root.close()
        } catch (e) { root.secNote = "Could not open the update" }
      }
    }
  }

  IpcHandler {
    target: root.ipcTarget
    function open(): void { root.open() }
    function close(): void { root.close() }
    function toggle(): void { root.toggle() }
    function tab(name: string): void { root.setTab(name); root.open() }
  }

  // ------------------------------------------------------------------ bar icon
  implicitWidth: button.implicitWidth
  implicitHeight: button.implicitHeight

  BarIconButton {
    id: button
    anchors.fill: parent
    bar: root.bar
    // BarIconButton is one icon wide; this widget also shows text (counts, °, %, country),
    // which spilled over its neighbours. Grow with the painted text instead.
    fixedWidth: vertical ? -1 : Math.max(slotSize, Math.ceil(glyphPaintedWidth) + Style.space(10))
    text: "󰔏 " + (root.cpu ? Math.round(root.tctl) + "°" : "") + (root.updateCount > 0 ? "  " + root.updateCount : "")
      + (root.lowestWireless && root.lowestWireless.percent <= root.batteryBarShow ? "  󰁹" + root.lowestWireless.percent + "%" : "")
    active: root.alerts.length > 0
    tooltipText: !root.live ? "Hardware"
      : "CPU " + Math.round(root.tctl) + "°C " + Math.round(root.cpu.load) + "%"
        + (root.gpu ? " · GPU " + root.gpu.temp + "°C " + root.gpu.util + "%" : "")
        + " · RAM " + Theme.gb(root.live.mem.used) + "/" + Theme.gb(root.live.mem.total) + " GB"
        + (root.pump ? " · pump " + root.pump.rpm + " RPM" : "")
        + (root.wireless.length > 0 ? "\n" + root.wireless.map(function(b) { return "󰁹 " + b.name + " " + b.percent + "%" + (b.status && b.status !== "discharging" ? " (" + b.status + ")" : "") }).join("\n") : "")
        + (root.alerts.length > 0 ? "\n" + root.alerts.map(function(a) { return (a.level === "crit" ? "✖ " : "⚠ ") + a.title }).join("\n") : "")
        + (root.updateCount > 0 ? "\n" + root.updateCount + " driver/BIOS update(s)" : "")
    onPressed: function(code) {
      if (code === Qt.RightButton) { if (root.bar) root.bar.run("omarchy-launch-or-focus-tui btop") }
      else root.toggle()
    }
  }

  // ------------------------------------------------------------------ panel
  function loadTab() {
    flick.contentY = 0
    loader.setSource(Qt.resolvedUrl("tabs/" + tabFiles[tab] + ".qml"), { hw: root })
  }
  Component.onCompleted: loadTab()

  KeyboardPanel {
    id: panel
    anchorItem: button
    owner: root
    bar: root.bar
    open: root.opened
    focusTarget: keyCatcher
    contentWidth: panel.fittedContentWidth(Style.space(460))
    contentHeight: panel.fittedContentHeight(header.implicitHeight + Style.space(10) + (loader.item ? loader.item.implicitHeight : 0), Style.space(1100))

    PanelKeyCatcher {
      id: keyCatcher
      anchors.fill: parent
      onMoveRequested: function(dx, dy) {
        if (dx !== 0) root.stepTab(dx)
        if (dy !== 0) flick.contentY = Math.max(0, Math.min(flick.contentHeight - flick.height, flick.contentY + dy * Style.space(56)))
      }
      onCloseRequested: root.dirView ? root.back() : root.close()
      onTabRequested: function(direction) { root.switchPanel(direction) }
      onTextKey: function(t) {
        if (t === "r" || t === "R") root.refreshTab()
        else if (t === "b") { root.runAndClose("omarchy-launch-or-focus-tui btop") }
        else if (t >= "1" && t <= "7") root.setTab(root.tabOrder[Number(t) - 1])
      }

      Column {
        id: header
        anchors.left: parent.left
        anchors.right: parent.right
        anchors.top: parent.top
        spacing: Style.space(10)

        PanelHero {
          width: parent.width
          title: root.drivers ? root.drivers.board.name.replace(" GAMING WIFI", "") : "Hardware"
          meta: !root.live ? "Reading sensors…"
            : root.alerts.length === 0 ? "All good · CPU " + Math.round(root.tctl) + "°C" + (root.gpu ? " · GPU " + root.gpu.temp + "°C" : "")
            : root.alerts.length + (root.alerts.length === 1 ? " alert" : " alerts") + (root.critCount > 0 ? " · " + root.critCount + " critical" : "")
          foreground: root.foreground
          fontFamily: root.fontFamily
          iconComponent: Component {
            Text { text: "󰍛"; color: root.critCount > 0 ? root.urgent : root.foreground; font.family: root.fontFamily; font.pixelSize: Style.font.display }
          }
          trailingControl: Component {
            PanelActionButton {
              iconText: "󰑐"
              tooltipText: "Check again (r) · b = btop"
              foreground: root.foreground
              fontFamily: root.fontFamily
              onClicked: root.refreshTab()
            }
          }
        }

        TabBar {
          tabs: root.tabs
          current: root.tab
          onPicked: function(id) { root.setTab(id) }
        }

        Notice {
          visible: root.message !== ""
          text: root.message
          level: "warn"
        }

        // ------------------------------------------------ ask the Hardware agent (every tab)
        RowLayout {
          width: parent.width
          spacing: Style.space(6)
          TextField {
            id: askField
            Layout.fillWidth: true
            foreground: root.foreground
            placeholderText: "✦ Ask: «¿qué GPU tengo?», «¿es seguro actualizar?», «¿cómo está mi seguridad?»"
            enabled: !root.asking
            onAccepted: { root.ask(text); text = "" }
            Keys.onEscapePressed: keyCatcher.forceActiveFocus()
            onActiveFocusChanged: if (activeFocus && root.models.length === 0 && !askStateProc.running) askStateProc.running = true
          }
          PanelActionButton {
            iconText: root.asking ? "󰑐" : "󰒊"
            tooltipText: "Ask (local model)"
            foreground: root.foreground
            fontFamily: root.fontFamily
            onClicked: { root.ask(askField.text); askField.text = "" }
          }
        }
        Flow {
          visible: root.suggestions.length > 0 && !root.asking
          width: parent.width
          spacing: Style.space(4)
          Repeater {
            model: root.suggestions
            Chip { required property var modelData; label: "✦ " + modelData.label; onClicked: root.ask(modelData.ask) }
          }
        }
        Flow {
          visible: root.models.length > 0 || root.modelName !== ""
          width: parent.width
          spacing: Style.space(4)
          Chip { label: "󰧑 " + (root.modelName || "model") + (root.modelPinned === "" ? "" : " 󰐃"); on: root.showModels; onClicked: root.showModels = !root.showModels }
          Repeater {
            model: root.showModels ? root.models : []
            Chip { required property var modelData; label: modelData; on: modelData === root.modelName; onClicked: root.pickModel(modelData) }
          }
          Chip { visible: root.showModels && root.modelPinned !== ""; label: "Shared default"; onClicked: root.pickModel("default") }
        }
        Text {
          visible: root.modelNote !== ""
          width: parent.width
          textFormat: Text.PlainText
          text: "⚠ " + root.modelNote
          color: root.urgent
          font.family: root.fontFamily
          font.pixelSize: Style.font.caption
          wrapMode: Text.WordWrap
        }
        Column {
          visible: root.asking || root.askReply !== "" || root.askNote !== "" || root.askProps.length > 0
          width: parent.width
          spacing: Style.space(4)
          Text {
            visible: root.asking
            width: parent.width
            text: "Thinking… (local model; it may run a scan first)"
            color: root.foreground
            opacity: 0.6
            font.family: root.fontFamily
            font.pixelSize: Style.font.caption
          }
          Text {
            visible: root.askReply !== "" && !root.asking
            width: parent.width
            textFormat: Text.PlainText
            text: "✦ " + root.askReply
            color: root.foreground
            font.family: root.fontFamily
            font.pixelSize: Style.font.bodySmall
            wrapMode: Text.WordWrap
          }
          Repeater {
            model: root.askProps
            RowLayout {
              required property var modelData
              width: parent.width
              spacing: Style.space(6)
              Text {
                Layout.fillWidth: true
                textFormat: Text.PlainText
                text: modelData.action.label
                color: root.foreground
                font.family: root.fontFamily
                font.pixelSize: Style.font.caption
                wrapMode: Text.WordWrap
              }
              Chip { label: "Apply"; onClicked: root.askApply(modelData.id) }
            }
          }
          Flow {
            visible: root.askProps.length > 0
            width: parent.width
            spacing: Style.space(4)
            Chip { visible: root.askProps.length > 1; label: "Apply all"; onClicked: root.askApply("all") }
            Chip { label: "Discard"; onClicked: { root.askProps = []; Quickshell.execDetached([root.ctl, "ask-discard"]) } }
          }
          Text {
            visible: root.askDropped.length > 0 && !root.asking
            width: parent.width
            textFormat: Text.PlainText
            text: "Not done: " + root.askDropped.join(" · ")
            color: root.urgent
            font.family: root.fontFamily
            font.pixelSize: Style.font.caption
            wrapMode: Text.WordWrap
          }
          Text {
            visible: root.askNote !== ""
            width: parent.width
            textFormat: Text.PlainText
            text: root.askNote
            color: root.urgent
            font.family: root.fontFamily
            font.pixelSize: Style.font.caption
            wrapMode: Text.WordWrap
          }
        }
      }

      Flickable {
        id: flick
        anchors.left: parent.left
        anchors.right: parent.right
        anchors.top: header.bottom
        anchors.topMargin: Style.space(10)
        anchors.bottom: parent.bottom
        contentWidth: width
        contentHeight: loader.item ? loader.item.implicitHeight : 0
        clip: true
        boundsBehavior: Flickable.StopAtBounds
        interactive: contentHeight > height
        ScrollBar.vertical: ScrollBar { policy: ScrollBar.AsNeeded }

        Loader {
          id: loader
          // Leave room for the scrollbar so it never covers the value column.
          // Always leave the scrollbar gutter. Making the width depend on flick.interactive
          // was a loop: scrollbar on -> narrower -> content (photo grid) shorter -> no
          // scrollbar -> wider -> taller -> ... The shell spun at 100 % and its panel kept the
          // keyboard, so nothing could be typed anywhere (2026-10-08 09:40).
          width: flick.width - Style.space(12)
          onLoaded: item.width = Qt.binding(function() { return loader.width })
        }
      }
    }
  }
}

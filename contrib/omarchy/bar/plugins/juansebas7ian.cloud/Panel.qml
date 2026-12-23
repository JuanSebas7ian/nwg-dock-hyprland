import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import Quickshell
import Quickshell.Io
import qs.Commons
import qs.Ui
import "ui"

// Cloud: one bar icon and one tabbed panel for Google Drive, iCloud Drive,
// Google Photos and Dropbox. The Go backend omarchy-cloud reads all four in one process;
// actions go to each service's own CLI. Each tab is tabs/<Name>Tab.qml and
// gets this object as `cloud`.
Panel {
  id: root
  moduleName: "juansebas7ian.cloud"
  ipcTarget: "juansebas7ian.cloud"
  manageIpc: false

  readonly property string ctl: Quickshell.env("HOME") + "/.local/bin/omarchy-cloud"
  readonly property string gphotosSync: Quickshell.env("HOME") + "/.local/bin/gphotos-sync"
  readonly property color foreground: bar ? bar.foreground : Color.foreground
  readonly property color urgent: bar ? bar.urgent : Color.urgent
  readonly property string fontFamily: bar ? bar.fontFamily : Style.font.family

  Binding { target: Theme; property: "foreground"; value: root.foreground }
  Binding { target: Theme; property: "urgent"; value: root.urgent }
  Binding { target: Theme; property: "fontFamily"; value: root.fontFamily }

  readonly property string glyphDrive: String.fromCodePoint(0xF02B6)
  readonly property string glyphICloud: String.fromCodePoint(0xF0038)
  readonly property string glyphPhotos: String.fromCodePoint(0xF02F9)
  readonly property string glyphDropbox: String.fromCodePoint(0xF01E5)

  // ------------------------------------------------------------------ state
  property string tab: "overview"
  readonly property var tabFiles: ({ overview: "OverviewTab", drive: "DriveTab", icloud: "ICloudTab", photos: "PhotosTab", dropbox: "DropboxTab" })
  readonly property var tabOrder: ["overview", "drive", "icloud", "photos", "dropbox"]
  property var st: null
  property string busy: ""          // service whose action is running
  property string message: ""
  property string icDir: ""
  property var icListing: null

  // Ask the cloud agent (local model). It reads and searches by itself; downloads and mounts wait for Apply.
  readonly property color dim: Qt.alpha(foreground, 0.6)
  property string askReply: ""
  property var askApplied: []
  property var askProps: []
  property var askDropped: []
  property bool asking: false
  property string askNote: ""
  property var models: []
  property string modelName: ""
  property string modelPinned: ""
  property string modelNote: ""
  property bool showModels: false
  property var inv: null
  property var doc: null
  property bool docLoading: false
  property string docNote: ""
  property bool invLoading: false
  // What is open, so "esta carpeta" means something: <service>:<folder>
  readonly property string viewHint: tab === "icloud" ? "icloud:" + icDir : tab === "drive" ? "drive:" : tab === "dropbox" ? "dropbox:" : tab

  // Google Drive
  readonly property var gd: st ? st.gdrive : null
  readonly property var gdCache: gd ? (gd.cache || {}) : {}
  readonly property bool gdMounted: !!gd && !!gd.mounted
  readonly property int gdPending: (gdCache.uploadsInProgress || 0) + (gdCache.uploadsQueued || 0)
  readonly property bool gdSyncing: gdPending > 0 || (!!gd && (gd.transfers || []).length > 0)
  readonly property bool gdFailing: !!gd && ((gdCache.erroredFiles || 0) > 0 || gd.service === "failed" || !!gd.error || !!gd.needsAuth)
  // iCloud
  readonly property var ic: st ? st.icloud : null
  readonly property var icCache: ic ? (ic.cache || {}) : {}
  readonly property bool icConfigured: !!ic && !!ic.configured
  readonly property bool icMounted: !!ic && !!ic.mounted
  readonly property int icPending: (icCache.uploadsInProgress || 0) + (icCache.uploadsQueued || 0)
  readonly property bool icSyncing: icPending > 0 || (!!ic && (ic.transfers || []).length > 0)
  readonly property var icDaysLeft: ic && ic.auth ? ic.auth.daysLeft : null
  readonly property bool icAuthExpired: !!ic && ((ic.authError || "") !== "" || (icDaysLeft !== null && icDaysLeft <= 0))
  readonly property bool icAuthSoon: icDaysLeft !== null && icDaysLeft <= 3
  readonly property bool icFailing: !!ic && ((icCache.erroredFiles || 0) > 0 || ic.service === "failed" || icAuthExpired || !!ic.error)
  // Google Photos
  readonly property var gp: st ? st.gphotos : null
  readonly property string gpState: gp ? (gp.running ? "running" : (gp.state || "idle")) : ""
  readonly property bool gpRunning: gpState === "running"
  readonly property bool gpPaused: !!gp && !!gp.paused
  readonly property bool gpNeedsSetup: gpState === "setup" || gpState === "auth" || gpState === "missing"
  readonly property bool gpFailing: gpState === "auth" || gpState === "error"
  readonly property int gpPending: gp ? (gpRunning ? Math.max(0, (gp.filesTotal || 0) - (gp.filesDone || 0)) : (gp.pendingTotal || 0)) : 0
  // Dropbox
  readonly property var db: st ? st.dropbox : null
  readonly property bool dbRunning: !!db && !!db.running

  readonly property int uploads: gdPending + icPending + (gpPaused || gpNeedsSetup ? 0 : gpPending)
  readonly property bool syncing: gdSyncing || icSyncing || gpRunning || (!!db && !!db.syncing)
  readonly property bool failing: gdFailing || icFailing || gpFailing
  readonly property var issues: {
    var out = []
    if (!st) return out
    if (gdFailing) out.push({ tab: "drive", level: "crit", text: "Google Drive: " + ((gdCache.erroredFiles || 0) > 0 ? gdCache.erroredFiles + " file(s) failed to upload" : gd.needsAuth ? "sign in again (Reconnect in the Drive tab)" : gd.service === "failed" ? "the mount service failed" : gd.error) })
    if (icAuthExpired) out.push({ tab: "icloud", level: "crit", text: "iCloud: Apple's sign-in expired. Renew it (2FA code)." })
    else if (icAuthSoon) out.push({ tab: "icloud", level: "warn", text: "iCloud: Apple's sign-in expires in " + Math.max(0, Math.floor(icDaysLeft)) + " day(s)." })
    else if (icFailing) out.push({ tab: "icloud", level: "crit", text: "iCloud: " + ((icCache.erroredFiles || 0) > 0 ? icCache.erroredFiles + " file(s) failed to upload" : "the mount service failed") })
    if (gpState === "auth") out.push({ tab: "photos", level: "crit", text: "Google Photos: Google withdrew the permission. Reconnect." })
    else if (gpState === "error") out.push({ tab: "photos", level: "crit", text: "Google Photos: " + (gp.error || "the last run failed") })
    else if (gpState === "setup") out.push({ tab: "photos", level: "info", text: "Google Photos is not connected yet (gphotos-setup)." })
    if (db && db.installed && !db.running) out.push({ tab: "dropbox", level: "info", text: "Dropbox is paused." })
    return out
  }

  readonly property var tabs: [
    { id: "overview", label: "Overview", badge: uploads > 0 ? "↑" + uploads : "", hot: failing },
    { id: "drive", label: "Drive", badge: gdPending > 0 ? "↑" + gdPending : gdFailing ? "!" : "", hot: gdFailing },
    { id: "icloud", label: "iCloud", badge: icPending > 0 ? "↑" + icPending : (icFailing || icAuthSoon) ? "!" : "", hot: icFailing || icAuthSoon },
    { id: "photos", label: "Photos", badge: gpNeedsSetup ? "!" : gpPending > 0 && !gpPaused ? "↑" + gpPending : "", hot: gpFailing },
    { id: "dropbox", label: "Dropbox", badge: db && db.syncing ? "↻" : "", hot: false }
  ]

  // ------------------------------------------------------------------ actions
  function refresh() { if (!statusProc.running) statusProc.running = true }
  function act(service, args) {
    if (actionProc.running) return
    busy = service
    message = ""
    var cmd = service === "gdrive" ? [ctl, "gdrive"].concat(args)
      : service === "icloud" ? [ctl, "icloud"].concat(args)
      : service === "gphotos" ? [gphotosSync].concat(args)
      : ["dropbox-cli"].concat(args)
    actionProc.command = cmd
    actionProc.running = true
  }
  // ready-made questions for the screen you are on (from the backend: one source, tested)
  property var suggestions: []
  function loadSuggestions() {
    if (suggestProc.running) { suggestAgain = true; return }
    suggestAgain = false
    suggestProc.command = [ctl, "suggest", "--view", viewHint]
    suggestProc.running = true
  }
  property bool suggestAgain: false
  onViewHintChanged: if (opened) loadSuggestions()
  function ask(q) {
    q = String(q || "").trim()
    if (q === "" || askProc.running) return
    asking = true
    askNote = ""
    askProc.command = [ctl, "ask", q, "--view", viewHint]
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
  function checkAccounts(deep) {
    if (docProc.running) return
    docLoading = true
    docNote = ""
    docProc.command = [root.ctl, "doctor"].concat(deep ? ["--deep"] : [])
    docProc.running = true
  }
  function runFix(id, type) {
    if (fixProc.running) return
    docNote = ""
    fixProc.command = [root.ctl, "fix", id, type]
    fixProc.running = true
  }
  function audit() {
    if (invProc.running || askProc.running) return
    invLoading = true
    askNote = ""
    invProc.running = true
  }
  function pickModel(name) {
    if (modelProc.running) return
    showModels = false
    modelProc.command = [ctl, "model", name]
    modelProc.running = true
  }
  function icList(d) {
    if (d !== undefined) icDir = d
    if (lsProc.running) return
    lsProc.command = [ctl, "icloud", "ls", icDir]
    lsProc.running = true
  }
  function icUp() { icList(icDir.indexOf("/") < 0 ? "" : icDir.substring(0, icDir.lastIndexOf("/"))) }
  function photosSyncNow() {
    root.bar.run("systemctl --user start --no-block gphotos-sync.service")
    Qt.callLater(root.refresh)
  }
  function terminal(title, args) {
    root.bar.run("uwsm-app -- xdg-terminal-exec --title=" + title + " " + args)
    root.close()
  }
  function openPath(p) { root.bar.run("xdg-open " + Util.shellQuote(p)); root.close() }
  function openUrl(u) { root.bar.run("xdg-open " + u); root.close() }
  function setTab(id) { if (tabFiles[id]) tab = id }
  function stepTab(d) {
    var i = tabOrder.indexOf(tab)
    setTab(tabOrder[(i + d + tabOrder.length) % tabOrder.length])
  }
  function refreshTab() {
    if (tab === "drive" && gdMounted) act("gdrive", ["refresh"])
    else if (tab === "icloud" && icMounted) act("icloud", ["refresh"])
    else if (tab === "photos" && !gpNeedsSetup) photosSyncNow()
    else refresh()
  }
  function openTabFolder() {
    if (tab === "drive" && gdMounted) openPath(gd.mountpoint)
    else if (tab === "icloud" && icMounted) openPath(ic.mountpoint + (icDir ? "/" + icDir : ""))
    else if (tab === "photos") openPath(Quickshell.env("HOME") + "/GoogleFotos")
    else if (tab === "dropbox" && db && db.accountPath) openPath(db.accountPath)
  }

  onOpenedChanged: {
    if (opened) {
      refresh()
      loadSuggestions()
      if (models.length === 0 && !askStateProc.running) askStateProc.running = true
      if (tab === "icloud" && icMounted) icList()
      Qt.callLater(function() { keyCatcher.forceActiveFocus() })
    } else message = ""
  }
  onTabChanged: {
    message = ""
    if (tab === "icloud" && icMounted) icList()
    loadTab()
  }
  onIcMountedChanged: if (icMounted && opened && tab === "icloud") icList()

  // Fast while something moves or the panel is open, slow otherwise.
  Timer {
    interval: root.opened || root.syncing ? 2000 : 15000
    running: true
    repeat: true
    triggeredOnStart: true
    onTriggered: root.refresh()
  }
  Timer {
    interval: 4000
    running: root.opened && root.tab === "icloud" && root.icMounted
    repeat: true
    onTriggered: root.icList()
  }

  Process {
    id: statusProc
    command: [root.ctl, "status"]
    stdout: StdioCollector {
      waitForEnd: true
      onStreamFinished: { try { root.st = JSON.parse(text) } catch (e) {} }
    }
  }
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
          if ((r.applied || []).length > 0) { root.refresh(); if (root.tab === "icloud") root.icList() }
        } catch (e) { root.askNote = "The agent did not answer" }
      }
    }
  }
  Process {
    id: docProc
    stdout: StdioCollector {
      waitForEnd: true
      onStreamFinished: {
        root.docLoading = false
        try { root.doc = JSON.parse(text) } catch (e) { root.docNote = "The check did not finish" }
      }
    }
  }
  Process {
    id: fixProc
    stdout: StdioCollector {
      waitForEnd: true
      onStreamFinished: {
        var r = {}
        try { r = JSON.parse(text) } catch (e) {}
        root.docNote = r.ok ? "Done: opening it / starting it. Checking again…" : ("Not done: " + (r.error || "unknown error"))
        root.checkAccounts(false)
      }
    }
  }
  Process {
    id: invProc
    command: [root.ctl, "inventory"]
    stdout: StdioCollector {
      waitForEnd: true
      onStreamFinished: {
        root.invLoading = false
        try { root.inv = JSON.parse(text) } catch (e) { root.askNote = "The inventory did not finish"; return }
        root.ask("Haz un inventario de lo que tengo guardado por tipo, dime si hay algo sospechoso o malicioso y si estoy optimizando bien el espacio")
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
    id: askApplyProc
    stdout: StdioCollector {
      waitForEnd: true
      onStreamFinished: {
        try {
          var r = JSON.parse(text)
          root.askNote = r.ok ? ("Done: " + (r.applied || []).join(", ")) : (r.error || "Could not apply")
        } catch (e) { root.askNote = "Could not apply" }
        askStateProc.running = true
        root.refresh()
        if (root.tab === "icloud") root.icList()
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
          if (root.askReply === "" && h.length > 0) root.askReply = h[h.length - 1].agent
        } catch (e) {}
      }
    }
  }
  Process {
    id: lsProc
    stdout: StdioCollector {
      waitForEnd: true
      onStreamFinished: { try { root.icListing = JSON.parse(text) } catch (e) {} }
    }
  }
  Process {
    id: actionProc
    stdout: StdioCollector {
      waitForEnd: true
      onStreamFinished: {
        try {
          var r = JSON.parse(text)
          if (r && r.ok === false) root.message = root.busy + ": " + (r.error || "failed")
        } catch (e) {}
        root.busy = ""
        root.refresh()
        if (root.tab === "icloud") root.icList()
      }
    }
  }

  IpcHandler {
    target: root.ipcTarget
    function open(): void { root.open() }
    function close(): void { root.close() }
    function toggle(): void { root.toggle() }
    function refresh(): string { root.refresh(); return "ok" }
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
    text: "󰅟" + (root.uploads > 0 ? " ↑" + root.uploads : root.syncing ? " ↻" : "")
    active: root.failing || root.icAuthSoon
    tooltipText: !root.st ? "Cloud"
      : "Drive: " + (!root.gdMounted ? "not mounted" : root.gdPending > 0 ? "↑" + root.gdPending : "up to date")
        + "\niCloud: " + (!root.icConfigured ? "not connected" : root.icAuthExpired ? "sign in again" : !root.icMounted ? "not mounted"
                         : root.icPending > 0 ? "↑" + root.icPending : "up to date" + (root.icDaysLeft !== null ? " · sign-in " + Math.floor(root.icDaysLeft) + " d" : ""))
        + "\nPhotos: " + (root.gpNeedsSetup ? "not connected" : root.gpPaused ? "paused" : root.gpRunning ? "uploading" : root.gpPending > 0 ? root.gpPending + " pending" : "up to date")
        + "\nDropbox: " + (root.db && root.db.installed ? (root.db.statusText || "") : "not installed")
    onPressed: function(code) {
      if (code === Qt.RightButton) { if (root.gdMounted) root.openPath(root.gd.mountpoint) }
      else root.toggle()
    }
  }

  // ------------------------------------------------------------------ panel
  function loadTab() {
    flick.contentY = 0
    loader.setSource(Qt.resolvedUrl("tabs/" + tabFiles[tab] + ".qml"), { cloud: root })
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
    contentHeight: panel.fittedContentHeight(header.implicitHeight + Style.space(10) + (loader.item ? loader.item.implicitHeight : 0), Style.space(1000))

    PanelKeyCatcher {
      id: keyCatcher
      anchors.fill: parent
      onMoveRequested: function(dx, dy) {
        if (dx !== 0) root.stepTab(dx)
        if (dy !== 0) flick.contentY = Math.max(0, Math.min(flick.contentHeight - flick.height, flick.contentY + dy * Style.space(56)))
      }
      onCloseRequested: (root.tab === "icloud" && root.icDir !== "") ? root.icUp() : root.close()
      onTabRequested: function(direction) { root.switchPanel(direction) }
      onTextKey: function(t) {
        if (t === "r" || t === "R") root.refreshTab()
        else if (t === "o" || t === "O") root.openTabFolder()
        else if (t >= "1" && t <= "5") root.setTab(root.tabOrder[Number(t) - 1])
      }

      Column {
        id: header
        anchors.left: parent.left
        anchors.right: parent.right
        anchors.top: parent.top
        spacing: Style.space(10)

        PanelHero {
          width: parent.width
          title: "Cloud"
          meta: !root.st ? "Checking…"
            : root.busy !== "" ? "Working…"
            : root.uploads > 0 ? root.uploads + " file(s) waiting to upload"
            : root.syncing ? "Syncing…"
            : root.failing ? "Needs attention" : "Everything up to date"
          foreground: root.foreground
          fontFamily: root.fontFamily
          iconComponent: Component {
            Text { text: "󰅟"; color: root.failing ? root.urgent : root.foreground; font.family: root.fontFamily; font.pixelSize: Style.font.display }
          }
          trailingControl: Component {
            PanelActionButton {
              iconText: "󰑐"
              tooltipText: "Re-read this service (r) · o = open its folder"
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

        Notice { visible: root.message !== ""; text: root.message; level: "crit" }

        // ------------------------------------------------ ask the cloud agent (every tab)
        RowLayout {
          width: parent.width
          spacing: Style.space(6)
          TextField {
            id: askField
            Layout.fillWidth: true
            foreground: root.foreground
            placeholderText: "✦ Ask anything: «¿cuánto pago de arriendo?», «¿qué dice mi contrato?», «busca mi recibo de luz»"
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
          visible: true
          width: parent.width
          spacing: Style.space(4)
          Chip { label: root.invLoading ? "󰑐 Scanning… (up to 25 s)" : "󰒃 Inventory & security"; onClicked: root.audit() }
          Chip { label: root.docLoading ? "󰑐 Checking…" : "󰌾 Accounts"; on: !!root.doc; onClicked: root.checkAccounts(false) }
          Chip { visible: !!root.doc; label: "Deep check"; onClicked: root.checkAccounts(true) }
        }
        Column {
          // the verdict is computed by code; the buttons run fixed commands that are checked again before acting
          visible: !!root.doc
          width: parent.width
          spacing: Style.space(3)
          Repeater {
            model: root.doc ? root.doc.checks : []
            Column {
              required property var modelData
              width: parent.width
              spacing: Style.space(1)
              Text {
                width: parent.width
                textFormat: Text.PlainText
                text: (modelData.state === "ok" ? "✔ " : modelData.state === "off" ? "○ " : modelData.state === "warn" ? "⚠ " : "✖ ") + modelData.label + (modelData.state === "ok" ? "" : " — " + modelData.evidence)
                color: modelData.state === "bad" ? root.urgent : modelData.state === "ok" ? root.dim : root.foreground
                font.family: root.fontFamily
                font.pixelSize: Style.font.caption
                wrapMode: Text.WordWrap
              }
              Text {
                visible: modelData.state !== "ok" && !!modelData.next && modelData.next.length > 0
                width: parent.width
                textFormat: Text.PlainText
                text: modelData.next && modelData.next.length > 0 ? "→ " + modelData.next[0] : ""
                color: root.dim
                font.family: root.fontFamily
                font.pixelSize: Style.font.caption
                wrapMode: Text.WordWrap
              }
              Chip {
                visible: !!modelData.fix
                label: modelData.fix ? (modelData.fix.type === "restart" ? "↻ " : "󰌾 ") + modelData.fix.label : ""
                onClicked: root.runFix(modelData.id, modelData.fix.type)
              }
            }
          }
          Text {
            visible: root.docNote !== ""
            width: parent.width
            textFormat: Text.PlainText
            text: root.docNote
            color: root.dim
            font.family: root.fontFamily
            font.pixelSize: Style.font.caption
            wrapMode: Text.WordWrap
          }
          Text {
            visible: !!root.doc && !root.doc.online
            width: parent.width
            textFormat: Text.PlainText
            text: "No provider answers: it is the connection (or the VPN), not your accounts"
            color: root.urgent
            font.family: root.fontFamily
            font.pixelSize: Style.font.caption
            wrapMode: Text.WordWrap
          }
        }
        Column {
          // findings come from code, not from the model: they are shown as they are
          visible: !!root.inv && (root.inv.findings || []).length > 0
          width: parent.width
          spacing: Style.space(2)
          Repeater {
            model: root.inv ? (root.inv.findings || []).slice(0, 6) : []
            Text {
              required property var modelData
              width: parent.width
              textFormat: Text.PlainText
              text: (modelData.level === "critical" ? "⛔ " : modelData.level === "high" ? "⚠ " : "• ") + modelData.kind + " · " + modelData.root + (modelData.rel ? "/" + modelData.rel : "") + (modelData.detail ? " — " + modelData.detail : "")
              color: modelData.level === "critical" || modelData.level === "high" ? root.urgent : root.foreground
              font.family: root.fontFamily
              font.pixelSize: Style.font.caption
              wrapMode: Text.WordWrap
            }
          }
          Text {
            visible: !!root.inv && (root.inv.findings || []).length > 6
            textFormat: Text.PlainText
            text: "… and " + (root.inv ? (root.inv.findings || []).length - 6 : 0) + " more (names, sizes and dates only: this is not an antivirus)"
            color: root.dim
            font.family: root.fontFamily
            font.pixelSize: Style.font.caption
          }
        }
        Text {
          visible: !!root.inv && (root.inv.findings || []).length === 0
          width: parent.width
          textFormat: Text.PlainText
          text: "No security findings (names, sizes and dates only: this is not an antivirus)"
          color: root.dim
          font.family: root.fontFamily
          font.pixelSize: Style.font.caption
          wrapMode: Text.WordWrap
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
            text: "Thinking… (local model)"
            color: root.dim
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
          Text {
            visible: root.askApplied.length > 0 && !root.asking
            width: parent.width
            textFormat: Text.PlainText
            text: "Done: " + root.askApplied.join(" · ")
            color: root.dim
            font.family: root.fontFamily
            font.pixelSize: Style.font.caption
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

  component Chip: Rectangle {
    id: chip
    property string label: ""
    property bool on: false
    signal clicked()
    radius: Style.space(4)
    color: on ? Qt.alpha(root.foreground, 0.28) : chipMouse.containsMouse ? Qt.alpha(root.foreground, 0.18) : Qt.alpha(root.foreground, 0.08)
    implicitWidth: chipText.implicitWidth + Style.space(14)
    implicitHeight: chipText.implicitHeight + Style.space(6)
    Text {
      id: chipText
      anchors.centerIn: parent
      text: chip.label
      color: root.foreground
      font.family: root.fontFamily
      font.pixelSize: Style.font.caption
    }
    MouseArea { id: chipMouse; anchors.fill: parent; hoverEnabled: true; cursorShape: Qt.PointingHandCursor; onClicked: chip.clicked() }
  }
}

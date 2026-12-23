import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import Quickshell
import Quickshell.Io
import qs.Commons
import qs.Ui
import "ui"

// Memory guard: the face of omarchy-memguard. Everything comes from
// `omarchy-memguard ui` (JSON) and every change goes through its validated
// set/add/remove/reset commands; the daemon reloads the settings live.
// Tabs: tabs/<Name>Tab.qml, each gets this object as `mg`.
Panel {
  id: root
  moduleName: "juansebas7ian.memguard"
  ipcTarget: "juansebas7ian.memguard"
  manageIpc: false

  readonly property string bin: Quickshell.env("HOME") + "/.local/bin/omarchy-memguard"
  readonly property string ctl: Quickshell.env("HOME") + "/.local/bin/omarchy-mem"
  readonly property color foreground: bar ? bar.foreground : Color.foreground
  readonly property color urgent: bar ? bar.urgent : Color.urgent
  readonly property string fontFamily: bar ? bar.fontFamily : Style.font.family

  Binding { target: Theme; property: "foreground"; value: root.foreground }
  Binding { target: Theme; property: "urgent"; value: root.urgent }
  Binding { target: Theme; property: "fontFamily"; value: root.fontFamily }

  property string tab: "overview"
  readonly property var tabFiles: ({ overview: "OverviewTab", apps: "AppsTab", activity: "ActivityTab", settings: "SettingsTab" })
  readonly property var tabOrder: ["overview", "apps", "activity", "settings"]

  property var ui: null            // last `omarchy-memguard ui` answer
  property string message: ""
  property bool messageBad: false
  property string busy: ""         // what an action is changing right now
  property var smoke: []           // self-check lines

  readonly property var st: ui && ui.status ? ui.status : null
  readonly property bool running: !!ui && ui.service === "active"
  readonly property bool enabled: !st || st.enabled !== false
  readonly property int level: st ? (st.level || 0) : 0
  readonly property int vlevel: st ? (st.vramLevel || 0) : 0
  readonly property var ram: st ? st.ram : null
  readonly property var vram: st ? st.vram : null
  readonly property var cfg: ui && ui.config ? ui.config.effective : null
  readonly property bool acting: !!st && ((st.frozen || []).length > 0 || (st.throttled || []).length > 0)
  readonly property bool alarm: !running || level >= 2 || vlevel >= 2

  readonly property var tabs: [
    { id: "overview", label: "Overview", badge: level > 0 ? String(level) : "", hot: alarm },
    { id: "apps", label: "Apps", badge: "", hot: false },
    { id: "activity", label: "Activity", badge: "", hot: false },
    { id: "settings", label: "Settings", badge: enabled ? "" : "off", hot: false }
  ]

  // ---- the agent (omarchy-mem): it explains and proposes; only a click changes a setting
  property string askReply: ""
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
  property var insights: []
  function loadSuggestions() {
    if (suggestProc.running) { suggestAgain = true; return }
    suggestAgain = false
    suggestProc.command = [ctl, "suggest", "--view", tab]
    suggestProc.running = true
  }
  function loadInsights() { if (!insightsProc.running) insightsProc.running = true }
  function applyInsight(key) {
    if (insightApplyProc.running) return
    insightApplyProc.command = [ctl, "insight-apply", key]
    insightApplyProc.running = true
  }
  function ask(q) {
    q = String(q || "").trim()
    if (q === "" || askProc.running) return
    asking = true
    askNote = ""
    askAt = Date.now()
    askProc.command = [ctl, "ask", q, "--view", tab]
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

  function setTab(id) { if (tabFiles[id]) tab = id }
  function stepTab(d) {
    var i = tabOrder.indexOf(tab)
    setTab(tabOrder[(i + d + tabOrder.length) % tabOrder.length])
  }
  function refresh() {
    if (poll.running) return
    poll.command = opened ? [bin, "ui"] : [bin, "ui", "--brief"]
    poll.running = true
  }
  // op: set | add | remove | reset
  function change(op, key, value, what) {
    if (action.running) return
    busy = what || key || op
    var cmd = [bin, op]
    if (key !== undefined && key !== null) cmd.push(String(key))
    if (value !== undefined && value !== null) cmd.push(String(value))
    action.command = cmd
    action.running = true
  }
  function setValue(key, value) { change("set", key, value, key) }
  function protect(name) { change("add", "protect", name, name) }
  function makeOrdinary(name) { change("add", "ordinary", name, name) }
  function forget(list, name) { change("remove", list, name, name) }
  function selfCheck() { if (!check.running) { smoke = []; check.running = true } }
  function startService() { if (bar) bar.run("systemctl --user restart omarchy-memguard.service"); message = "Starting…"; messageBad = false }
  function openLog() { if (bar) bar.run("xdg-open " + Util.shellQuote(Quickshell.env("HOME") + "/.local/state/omarchy-memguard/events.log")); close() }
  function bytes(n) { return Theme.bytes(n || 0) }
  function kindLabel(k) {
    return k === "desktop" ? "Desktop" : k === "ai" ? "AI" : k === "dev" ? "Work" : k === "user" ? "Yours" : ""
  }

  onOpenedChanged: {
    if (opened) {
      refresh()
      loadSuggestions()
      loadInsights()
      // proposals live 15 minutes: never show an old answer or an old Apply button
      if (askAt > 0 && Date.now() - askAt > 15 * 60 * 1000) { askReply = ""; askProps = []; askDropped = [] }
      if (!askStateProc.running) askStateProc.running = true
      Qt.callLater(function() { keyCatcher.forceActiveFocus() })
    } else {
      message = ""
      smoke = []
    }
  }
  onTabChanged: { message = ""; loadTab(); if (opened) loadSuggestions() }
  Timer {
    interval: 60000
    running: root.askProps.length > 0
    repeat: true
    onTriggered: if (root.askAt > 0 && Date.now() - root.askAt > 15 * 60 * 1000) { root.askProps = []; root.askReply = "" }
  }

  Timer {
    interval: root.opened ? 2000 : 10000
    running: true
    repeat: true
    triggeredOnStart: true
    onTriggered: root.refresh()
  }

  Process {
    id: poll
    stdout: StdioCollector {
      waitForEnd: true
      onStreamFinished: {
        try {
          var d = JSON.parse(text)
          // the brief answer carries no apps/config: keep the last full ones
          if (root.ui && d.apps === undefined) d = Object.assign({}, root.ui, { status: d.status, service: d.service, age: d.age })
          root.ui = d
        } catch (e) {}
      }
    }
  }
  Process {
    id: action
    stdout: StdioCollector {
      waitForEnd: true
      onStreamFinished: {
        var r = null
        try { r = JSON.parse(text) } catch (e) {}
        root.messageBad = !r || r.ok !== true
        root.message = !r ? "No answer from omarchy-memguard" : r.ok ? "Saved: the guard uses it from now on." : r.error
        root.busy = ""
        poll.running = false
        root.refresh()
      }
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
    id: insightsProc
    command: [root.ctl, "insights"]
    stdout: StdioCollector {
      waitForEnd: true
      onStreamFinished: { try { var r = JSON.parse(text); root.insights = r.ok ? (r.insights || []) : [] } catch (e) {} }
    }
  }
  Process {
    id: insightApplyProc
    stdout: StdioCollector {
      waitForEnd: true
      onStreamFinished: {
        try {
          var r = JSON.parse(text)
          root.messageBad = !r.ok
          root.message = r.ok ? ("Saved: " + (r.applied || []).join(", ")) : (r.error || "Could not apply")
        } catch (e) { root.messageBad = true; root.message = "Could not apply" }
        root.refresh()
        root.loadInsights()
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
          root.askProps = r.proposals || []
          root.askDropped = r.dropped || []
        } catch (e) { root.askNote = "The agent did not answer" }
      }
    }
  }
  Process {
    id: askStateProc
    command: [root.ctl, "ask-state"]
    stdout: StdioCollector {
      waitForEnd: true
      onStreamFinished: {
        try { var r = JSON.parse(text); root.askProps = r.proposals || []; root.applyAgentState(r) } catch (e) {}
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
          root.askNote = r.ok ? ("Saved: " + (r.applied || []).join(", ")) : (r.error || "Could not apply")
        } catch (e) { root.askNote = "Could not apply" }
        askStateProc.running = true
        root.refresh()
        root.loadInsights()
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
    id: check
    command: [root.bin, "smoke"]
    stdout: StdioCollector {
      waitForEnd: true
      onStreamFinished: {
        root.smoke = text.split("\n").filter(function(l) { return l.trim() !== "" }).map(function(l) {
          var i = l.indexOf(" ")
          return { status: l.slice(0, i), text: l.slice(i + 1) }
        })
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
    // Text-bearing icon: grow with the painted text (BarIconButton is one icon wide).
    fixedWidth: vertical ? -1 : Math.max(slotSize, Math.ceil(glyphPaintedWidth) + Style.space(10))
    text: "󰘚" + (!root.enabled ? " off" : root.level > 0 ? " " + root.level : "")
    active: root.alarm
    tooltipText: !root.ui ? "Memory guard"
      : !root.running ? "Memory guard is not running"
      : "RAM " + Theme.gb(root.ram ? root.ram.used : 0) + "/" + Theme.gb(root.ram ? root.ram.total : 0) + " GB"
        + " · work waits " + (root.ram ? root.ram.psiSome : 0) + "%"
        + (root.vram ? " · VRAM " + Theme.gb(root.vram.used) + "/" + Theme.gb(root.vram.total) + " GB" : "")
        + (!root.enabled ? "\nWatching only (switched off)" : root.level > 0 ? "\nLevel " + root.level + ": " + (root.st.reasons || []).join("; ") : "")
        + (root.acting ? "\nActing: " + (root.st.frozen || []).concat(root.st.throttled || []).join(", ") : "")
        + (root.st && root.st.dictation ? "\nDictation: " + root.st.dictation : "")
    onPressed: function(code) {
      if (code === Qt.RightButton) root.setValue("enabled", root.enabled ? 0 : 1)
      else root.toggle()
    }
  }

  // ------------------------------------------------------------------ panel
  function loadTab() {
    flick.contentY = 0
    loader.setSource(Qt.resolvedUrl("tabs/" + tabFiles[tab] + ".qml"), { mg: root })
  }
  Component.onCompleted: loadTab()

  KeyboardPanel {
    id: panel
    anchorItem: button
    owner: root
    bar: root.bar
    open: root.opened
    focusTarget: keyCatcher
    contentWidth: panel.fittedContentWidth(Style.space(470))
    contentHeight: panel.fittedContentHeight(header.implicitHeight + Style.space(10) + (loader.item ? loader.item.implicitHeight : 0), Style.space(1000))

    PanelKeyCatcher {
      id: keyCatcher
      anchors.fill: parent
      onMoveRequested: function(dx, dy) {
        if (dx !== 0) root.stepTab(dx)
        if (dy !== 0) flick.contentY = Math.max(0, Math.min(flick.contentHeight - flick.height, flick.contentY + dy * Style.space(56)))
      }
      onCloseRequested: root.close()
      onTabRequested: function(direction) { root.switchPanel(direction) }
      onTextKey: function(t) {
        if (t === "r" || t === "R") { poll.running = false; root.refresh() }
        else if (t >= "1" && t <= "4") root.setTab(root.tabOrder[Number(t) - 1])
      }

      Column {
        id: header
        anchors.left: parent.left
        anchors.right: parent.right
        anchors.top: parent.top
        spacing: Style.space(10)

        PanelHero {
          width: parent.width
          title: "Memory guard"
          meta: !root.ui ? "Reading…"
            : !root.running ? "Not running"
            : !root.enabled ? "Watching only · switched off"
            : root.level === 0 && root.vlevel === 0 ? "All calm · RAM " + Theme.gb(root.ram ? root.ram.used : 0) + " GB"
              + (root.vram ? " · VRAM " + Theme.gb(root.vram.used) + " GB" : "")
            : "Level " + root.level + (root.acting ? " · acting" : "") + (root.vlevel > 0 ? " · GPU memory low" : "")
          foreground: root.foreground
          fontFamily: root.fontFamily
          iconComponent: Component {
            Text { text: "󰘚"; color: root.alarm ? root.urgent : root.foreground; font.family: root.fontFamily; font.pixelSize: Style.font.display }
          }
          trailingControl: Component {
            PanelActionButton {
              iconText: "󰑐"
              tooltipText: "Refresh (r)"
              foreground: root.foreground
              fontFamily: root.fontFamily
              onClicked: { poll.running = false; root.refresh() }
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
          level: root.messageBad ? "crit" : "info"
        }

        // ------------------------------------------------ ask the Memory guard agent (every tab)
        RowLayout {
          width: parent.width
          spacing: Style.space(6)
          TextField {
            id: askField
            Layout.fillWidth: true
            foreground: root.foreground
            placeholderText: "✦ Ask: «¿está bien mi memoria?», «¿quién usa la VRAM?», «avisa más tarde»"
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
            text: "Thinking… (local model)"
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
        // what the code itself notices (not the model), with a one-click change when there is a safe one
        Column {
          visible: root.tab === "overview" && root.insights.length > 0
          width: parent.width
          spacing: Style.space(4)
          Repeater {
            model: root.insights
            RowLayout {
              required property var modelData
              width: parent.width
              spacing: Style.space(6)
              Text {
                Layout.fillWidth: true
                textFormat: Text.PlainText
                text: (modelData.level === "warn" || modelData.level === "crit" ? "⚠ " : "• ") + modelData.title
                color: modelData.level === "warn" || modelData.level === "crit" ? root.urgent : root.foreground
                font.family: root.fontFamily
                font.pixelSize: Style.font.caption
                wrapMode: Text.WordWrap
              }
              Chip {
                visible: !!modelData.action
                label: modelData.action ? modelData.action.label : ""
                onClicked: root.applyInsight(modelData.key)
              }
            }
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
          // Constant scrollbar gutter: a width that depends on flick.interactive is a layout loop (2026-10-08).
          width: flick.width - Style.space(12)
          onLoaded: item.width = Qt.binding(function() { return loader.width })
        }
      }
    }
  }
}

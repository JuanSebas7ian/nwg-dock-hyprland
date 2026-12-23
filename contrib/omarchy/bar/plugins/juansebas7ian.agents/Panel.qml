import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import Quickshell
import Quickshell.Io
import qs.Commons
import qs.Ui
import "ui"

// Agents assistant: companion of Omarchy's Agents panel (which is left as it is). Everything comes from
// `omarchy-agentsai ui` (the usage records Omarchy's collectors write, plus what the code notices) and the only
// changes are the default agent and a refresh, both validated by the backend. Tabs: tabs/<Name>Tab.qml, each gets
// this object as `ag`.
Panel {
  id: root
  moduleName: "juansebas7ian.agents"
  ipcTarget: "juansebas7ian.agents"
  manageIpc: false

  readonly property string ctl: Quickshell.env("HOME") + "/.local/bin/omarchy-agentsai"
  readonly property color foreground: bar ? bar.foreground : Color.foreground
  readonly property color urgent: bar ? bar.urgent : Color.urgent
  readonly property string fontFamily: bar ? bar.fontFamily : Style.font.family

  Binding { target: Theme; property: "foreground"; value: root.foreground }
  Binding { target: Theme; property: "urgent"; value: root.urgent }
  Binding { target: Theme; property: "fontFamily"; value: root.fontFamily }

  property string tab: "overview"
  readonly property var tabFiles: ({ overview: "OverviewTab", limits: "LimitsTab", usage: "UsageTab", setup: "SetupTab" })
  readonly property var tabOrder: ["overview", "limits", "usage", "setup"]

  property var ui: null            // last `omarchy-agentsai ui` answer
  property string error: ""
  property string message: ""
  property bool messageBad: false
  property string busy: ""

  readonly property var providers: ui && ui.providers ? ui.providers : []
  readonly property var insights: ui && ui.insights ? ui.insights : []
  readonly property string defaultAgent: ui ? (ui.default || "") : ""
  // the fullest real quota (local agents have no quota: their meters are resources)
  readonly property real worst: {
    var m = 0
    for (var i = 0; i < providers.length; i++) {
      var p = providers[i]
      if (p.noQuota || !p.ready) continue
      for (var j = 0; j < p.limits.length; j++) m = Math.max(m, p.limits[j].percent)
    }
    return m
  }
  readonly property bool alarm: worst >= 0.95
  readonly property int warnings: { var n = 0; for (var i = 0; i < insights.length; i++) if (insights[i].level !== "info") n++; return n }

  readonly property var tabs: [
    { id: "overview", label: "Overview", badge: warnings > 0 ? String(warnings) : "", hot: alarm },
    { id: "limits", label: "Limits", badge: "", hot: false },
    { id: "usage", label: "Usage", badge: "", hot: false },
    { id: "setup", label: "Setup", badge: defaultAgent === "" ? "!" : "", hot: false }
  ]

  // ---- the agent: it explains and proposes; only a click changes the default agent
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

  function loadSuggestions() {
    if (suggestProc.running) { suggestAgain = true; return }
    suggestAgain = false
    suggestProc.command = [ctl, "suggest", "--view", tab]
    suggestProc.running = true
  }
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
  function setDefault(agent) {
    if (actionProc.running) return
    busy = agent
    message = ""
    actionProc.command = [ctl, "set-default", agent]
    actionProc.running = true
  }
  function refreshData() {
    if (actionProc.running) return
    busy = "refresh"
    message = ""
    actionProc.command = [ctl, "refresh"]
    actionProc.running = true
  }

  function setTab(id) { if (tabFiles[id]) tab = id }
  function stepTab(d) {
    var i = tabOrder.indexOf(tab)
    setTab(tabOrder[(i + d + tabOrder.length) % tabOrder.length])
  }
  function refresh() {
    if (poll.running) return
    poll.running = true
  }

  // ---- helpers the tabs share
  function pct(f) { return Math.round(f * 100) + "%" }
  function tokens(n) {
    n = n || 0
    return n >= 1e9 ? (n / 1e9).toFixed(1) + "G" : n >= 1e6 ? (n / 1e6).toFixed(1) + "M" : n >= 1e3 ? (n / 1e3).toFixed(1) + "k" : String(n)
  }
  // time until a reset ("3d", "5h", "20m"); "" when the record has none
  function resetIn(resetsAt) {
    var t = Date.parse(resetsAt || "")
    if (isNaN(t)) return ""
    var ms = t - Date.now()
    if (ms <= 0) return "now"
    var h = ms / 3600000
    return h >= 48 ? Math.floor(h / 24) + "d" : h >= 1 ? Math.floor(h) + "h" : Math.max(1, Math.floor(ms / 60000)) + "m"
  }
  function peak(p) {
    var m = 0
    for (var i = 0; i < p.limits.length; i++) m = Math.max(m, p.limits[i].percent)
    return m
  }

  onOpenedChanged: {
    if (opened) {
      refresh()
      loadSuggestions()
      // proposals live 15 minutes: never show an old answer or an old Apply button
      if (askAt > 0 && Date.now() - askAt > 15 * 60 * 1000) { askReply = ""; askProps = []; askDropped = [] }
      if (!askStateProc.running) askStateProc.running = true
      Qt.callLater(function() { keyCatcher.forceActiveFocus() })
    } else {
      message = ""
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
    interval: root.opened ? 5000 : 30000
    running: true
    repeat: true
    triggeredOnStart: true
    onTriggered: root.refresh()
  }

  Process {
    id: poll
    command: [root.ctl, "ui"]
    stdout: StdioCollector {
      waitForEnd: true
      onStreamFinished: {
        try {
          var d = JSON.parse(text)
          if (d.ok === false) { root.error = d.error || "No usage records"; return }
          root.error = ""
          root.ui = d
        } catch (e) { root.error = "No answer from omarchy-agentsai" }
      }
    }
  }
  Process {
    id: actionProc
    stdout: StdioCollector {
      waitForEnd: true
      onStreamFinished: {
        var r = null
        try { r = JSON.parse(text) } catch (e) {}
        root.messageBad = !r || r.ok !== true
        root.message = !r ? "No answer from omarchy-agentsai" : r.ok ? (root.busy === "refresh" ? "Usage data refreshed." : "Saved: that is now the default agent.") : r.error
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
    id: insightApplyProc
    stdout: StdioCollector {
      waitForEnd: true
      onStreamFinished: {
        try {
          var r = JSON.parse(text)
          root.messageBad = !r.ok
          root.message = r.ok ? ("Done: " + (r.applied || []).join(", ")) : (r.error || "Could not apply")
        } catch (e) { root.messageBad = true; root.message = "Could not apply" }
        poll.running = false
        root.refresh()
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
          poll.running = false
          root.refresh()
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
          root.askNote = r.ok ? ("Done: " + (r.applied || []).join(", ")) : (r.error || "Could not apply")
        } catch (e) { root.askNote = "Could not apply" }
        askStateProc.running = true
        poll.running = false
        root.refresh()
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
    text: "󰚩" + (root.worst >= 0.8 ? " " + root.pct(root.worst) : "")
    active: root.alarm
    tooltipText: !root.ui ? "Agents assistant"
      : "Fullest quota: " + root.pct(root.worst)
        + "\nDefault agent: " + (root.defaultAgent || "none")
        + (root.warnings > 0 ? "\n" + root.warnings + " thing" + (root.warnings > 1 ? "s" : "") + " to look at" : "")
        + "\nRight click: refresh the data"
    onPressed: function(code) {
      if (code === Qt.RightButton) root.refreshData()
      else root.toggle()
    }
  }

  // ------------------------------------------------------------------ panel
  function loadTab() {
    flick.contentY = 0
    loader.setSource(Qt.resolvedUrl("tabs/" + tabFiles[tab] + ".qml"), { ag: root })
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
        if (t === "r" || t === "R") root.refreshData()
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
          title: "Agents assistant"
          meta: root.error !== "" ? root.error
            : !root.ui ? "Reading…"
            : "Fullest quota " + root.pct(root.worst) + " · default: " + (root.defaultAgent || "none")
          foreground: root.foreground
          fontFamily: root.fontFamily
          iconComponent: Component {
            Text { text: "󰚩"; color: root.alarm ? root.urgent : root.foreground; font.family: root.fontFamily; font.pixelSize: Style.font.display }
          }
          trailingControl: Component {
            PanelActionButton {
              iconText: "󰑐"
              tooltipText: "Refresh the usage data (r)"
              foreground: root.foreground
              fontFamily: root.fontFamily
              onClicked: root.refreshData()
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
        Notice {
          visible: root.busy === "refresh"
          text: "Refreshing the usage data… (it can take a few seconds)"
          level: "info"
        }

        // ------------------------------------------------ ask the agent (every tab)
        RowLayout {
          width: parent.width
          spacing: Style.space(6)
          TextField {
            id: askField
            Layout.fillWidth: true
            foreground: root.foreground
            placeholderText: "✦ Ask: «¿cómo voy de límites?», «¿qué agente uso ahora?», «pon Codex de predeterminado»"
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

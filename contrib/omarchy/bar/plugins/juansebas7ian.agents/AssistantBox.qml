import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import Quickshell
import Quickshell.Io
import qs.Commons
import qs.Ui
import "ui"

// The assistant inside the Agents panel: ask in plain words about limits, pace and usage, plus a few notices computed by
// code. Everything goes through `omarchy-agentsai` (it reads the same usage records the panel shows). The only things it
// can change are the default agent and a data refresh, both validated by the backend and only after a click.
Column {
  id: box
  property bool opened: false
  property color foreground: "white"
  property color urgent: "red"
  property string fontFamily: Style.font.family
  property string view: "overview"
  signal releaseFocus()
  signal changed()
  spacing: Style.space(8)

  readonly property string ctl: Quickshell.env("HOME") + "/.local/bin/omarchy-agentsai"
  property var ui: null
  property string message: ""
  property bool messageBad: false
  readonly property var insights: ui && ui.insights ? ui.insights : []

  // ---- what the section tabs read (same shape the old companion panel had)
  property string error: ""
  property string busy: ""
  readonly property var providers: ui && ui.providers ? ui.providers : []
  readonly property string defaultAgent: ui ? (ui.default || "") : ""
  readonly property real worst: {
    var m = 0
    for (var i = 0; i < providers.length; i++) {
      var p = providers[i]
      if (p.noQuota || !p.ready) continue
      for (var j = 0; j < p.limits.length; j++) m = Math.max(m, p.limits[j].percent)
    }
    return m
  }
  readonly property int warnings: { var n = 0; for (var i = 0; i < insights.length; i++) if (insights[i].level !== "info") n++; return n }
  readonly property var tabFiles: ({ overview: "OverviewTab", limits: "LimitsTab", usage: "UsageTab", setup: "SetupTab" })
  readonly property var tabs: [
    { id: "overview", label: "Overview", badge: warnings > 0 ? String(warnings) : "", hot: worst >= 0.95 },
    { id: "limits", label: "Limits", badge: "", hot: false },
    { id: "usage", label: "Usage", badge: "", hot: false },
    { id: "setup", label: "Setup", badge: defaultAgent === "" ? "!" : "", hot: false }
  ]
  function pct(f) { return Math.round(f * 100) + "%" }
  function tokens(n) {
    n = n || 0
    return n >= 1e9 ? (n / 1e9).toFixed(1) + "G" : n >= 1e6 ? (n / 1e6).toFixed(1) + "M" : n >= 1e3 ? (n / 1e3).toFixed(1) + "k" : String(n)
  }
  function resetIn(resetsAt) {
    var t = Date.parse(resetsAt || "")
    if (isNaN(t)) return ""
    var ms = t - Date.now()
    if (ms <= 0) return "now"
    var h = ms / 3600000
    return h >= 48 ? Math.floor(h / 24) + "d" : h >= 1 ? Math.floor(h) + "h" : Math.max(1, Math.floor(ms / 60000)) + "m"
  }
  function setDefault(agent) {
    if (actionProc.running) return
    busy = agent
    message = ""
    actionProc.command = [ctl, "set-default", agent]
    actionProc.running = true
  }
  function loadBody() {
    if (!tabFiles[view]) return
    body.setSource(Qt.resolvedUrl("tabs/" + tabFiles[view] + ".qml"), { ag: box })
  }
  Binding { target: Theme; property: "foreground"; value: box.foreground }
  Binding { target: Theme; property: "urgent"; value: box.urgent }
  Binding { target: Theme; property: "fontFamily"; value: box.fontFamily }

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

  function load() {
    if (!poll.running) poll.running = true
    if (!suggestProc.running) { suggestProc.command = [ctl, "suggest", "--view", view]; suggestProc.running = true }
  }
  function ask(q) {
    q = String(q || "").trim()
    if (q === "" || askProc.running) return
    asking = true
    askNote = ""
    askAt = Date.now()
    askProc.command = [ctl, "ask", q, "--view", view]
    askProc.running = true
  }
  function askApply(id) {
    if (askApplyProc.running) return
    askApplyProc.command = [ctl, "ask-apply", id]
    askApplyProc.running = true
  }
  function applyInsight(key) {
    if (insightProc.running) return
    insightProc.command = [ctl, "insight-apply", key]
    insightProc.running = true
  }
  function pickModel(name) {
    if (modelProc.running) return
    showModels = false
    modelProc.command = [ctl, "model", name]
    modelProc.running = true
  }
  function applyAgentState(r) {
    models = r.models || []
    modelName = r.model || ""
    modelPinned = r.pinned || ""
    modelNote = r.modelNote || ""
  }
  function afterChange() {
    poll.running = false
    load()
    changed()
  }

  onViewChanged: { loadBody(); if (opened) load() }
  Component.onCompleted: loadBody()
  onOpenedChanged: {
    if (opened) {
      load()
      // proposals live 15 minutes: never show an old answer or an old Apply button
      if (askAt > 0 && Date.now() - askAt > 15 * 60 * 1000) { askReply = ""; askProps = []; askDropped = [] }
      if (!askStateProc.running) askStateProc.running = true
    } else {
      message = ""
    }
  }
  Timer {
    interval: 30000
    running: box.opened
    repeat: true
    onTriggered: box.load()
  }
  Timer {
    interval: 60000
    running: box.askProps.length > 0
    repeat: true
    onTriggered: if (box.askAt > 0 && Date.now() - box.askAt > 15 * 60 * 1000) { box.askProps = []; box.askReply = "" }
  }

  Process {
    id: poll
    command: [box.ctl, "ui"]
    stdout: StdioCollector {
      waitForEnd: true
      onStreamFinished: { try { var d = JSON.parse(text); if (d.ok !== false) box.ui = d } catch (e) {} }
    }
  }
  Process {
    id: actionProc
    stdout: StdioCollector {
      waitForEnd: true
      onStreamFinished: {
        box.busy = ""
        try {
          var r = JSON.parse(text)
          box.messageBad = !r.ok
          box.message = r.ok ? ("Done: " + (r.applied || r.note || "ok")) : (r.error || "Could not do that")
        } catch (e) { box.messageBad = true; box.message = "Could not do that" }
        box.afterChange()
      }
    }
  }
  Process {
    id: suggestProc
    stdout: StdioCollector {
      waitForEnd: true
      onStreamFinished: { try { var r = JSON.parse(text); box.suggestions = r.ok ? (r.suggestions || []) : [] } catch (e) { box.suggestions = [] } }
    }
  }
  Process {
    id: insightProc
    stdout: StdioCollector {
      waitForEnd: true
      onStreamFinished: {
        try {
          var r = JSON.parse(text)
          box.messageBad = !r.ok
          box.message = r.ok ? ("Done: " + (r.applied || []).join(", ")) : (r.error || "Could not apply")
        } catch (e) { box.messageBad = true; box.message = "Could not apply" }
        box.afterChange()
      }
    }
  }
  Process {
    id: askProc
    stdout: StdioCollector {
      waitForEnd: true
      onStreamFinished: {
        box.asking = false
        try {
          var r = JSON.parse(text)
          if (r.model) { box.modelName = r.model; box.modelNote = r.modelNote || "" }
          if (!r.ok) { box.askNote = r.error || "The agent did not answer"; return }
          box.askReply = r.reply || ""
          box.askProps = r.proposals || []
          box.askDropped = r.dropped || []
          box.afterChange()
        } catch (e) { box.askNote = "The agent did not answer" }
      }
    }
  }
  Process {
    id: askStateProc
    command: [box.ctl, "ask-state"]
    stdout: StdioCollector {
      waitForEnd: true
      onStreamFinished: { try { var r = JSON.parse(text); box.askProps = r.proposals || []; box.applyAgentState(r) } catch (e) {} }
    }
  }
  Process {
    id: askApplyProc
    stdout: StdioCollector {
      waitForEnd: true
      onStreamFinished: {
        try {
          var r = JSON.parse(text)
          box.askNote = r.ok ? ("Done: " + (r.applied || []).join(", ")) : (r.error || "Could not apply")
        } catch (e) { box.askNote = "Could not apply" }
        askStateProc.running = true
        box.afterChange()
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
          if (r.ok === false) box.askNote = r.error || "Could not change the model"
          else box.applyAgentState(r)
        } catch (e) { box.askNote = "Could not change the model" }
      }
    }
  }

  // ---------------------------------------------------------------- ask
  RowLayout {
    width: parent.width
    spacing: Style.space(6)
    TextField {
      id: askField
      Layout.fillWidth: true
      foreground: box.foreground
      placeholderText: "✦ Ask: «¿cómo voy de límites?», «¿qué agente uso ahora?»"
      enabled: !box.asking
      onAccepted: { box.ask(text); text = "" }
      Keys.onEscapePressed: box.releaseFocus()
      onActiveFocusChanged: if (activeFocus && box.models.length === 0 && !askStateProc.running) askStateProc.running = true
    }
    PanelActionButton {
      iconText: box.asking ? "󰑐" : "󰒊"
      tooltipText: "Ask (local model)"
      foreground: box.foreground
      fontFamily: box.fontFamily
      onClicked: { box.ask(askField.text); askField.text = "" }
    }
  }
  TabBar {
    tabs: box.tabs
    current: box.view
    onPicked: function(id) { box.view = id }
  }
  Notice {
    visible: box.message !== ""
    width: parent.width
    text: box.message
    level: box.messageBad ? "crit" : "info"
  }
  Flow {
    visible: box.suggestions.length > 0 && !box.asking
    width: parent.width
    spacing: Style.space(4)
    Repeater {
      model: box.suggestions
      AssistantChip { required property var modelData; foreground: box.foreground; fontFamily: box.fontFamily; label: "✦ " + modelData.label; onClicked: box.ask(modelData.ask) }
    }
  }
  Flow {
    visible: box.models.length > 0 || box.modelName !== ""
    width: parent.width
    spacing: Style.space(4)
    AssistantChip { foreground: box.foreground; fontFamily: box.fontFamily; label: "󰧑 " + (box.modelName || "model") + (box.modelPinned === "" ? "" : " 󰐃"); on: box.showModels; onClicked: box.showModels = !box.showModels }
    Repeater {
      model: box.showModels ? box.models : []
      AssistantChip { required property var modelData; foreground: box.foreground; fontFamily: box.fontFamily; label: modelData; on: modelData === box.modelName; onClicked: box.pickModel(modelData) }
    }
    AssistantChip { visible: box.showModels && box.modelPinned !== ""; foreground: box.foreground; fontFamily: box.fontFamily; label: "Shared default"; onClicked: box.pickModel("default") }
  }
  Text {
    visible: box.modelNote !== ""
    width: parent.width
    textFormat: Text.PlainText
    text: "⚠ " + box.modelNote
    color: box.urgent
    font.family: box.fontFamily
    font.pixelSize: Style.font.caption
    wrapMode: Text.WordWrap
  }

  // ---------------------------------------------------------------- answer and proposals
  Column {
    visible: box.asking || box.askReply !== "" || box.askNote !== "" || box.askProps.length > 0
    width: parent.width
    spacing: Style.space(4)
    Text {
      visible: box.asking
      width: parent.width
      text: "Thinking… (local model)"
      color: box.foreground
      opacity: 0.6
      font.family: box.fontFamily
      font.pixelSize: Style.font.caption
    }
    Text {
      visible: box.askReply !== "" && !box.asking
      width: parent.width
      textFormat: Text.PlainText
      text: "✦ " + box.askReply
      color: box.foreground
      font.family: box.fontFamily
      font.pixelSize: Style.font.bodySmall
      wrapMode: Text.WordWrap
    }
    Repeater {
      model: box.askProps
      RowLayout {
        required property var modelData
        width: parent.width
        spacing: Style.space(6)
        Text {
          Layout.fillWidth: true
          textFormat: Text.PlainText
          text: modelData.action.label
          color: box.foreground
          font.family: box.fontFamily
          font.pixelSize: Style.font.caption
          wrapMode: Text.WordWrap
        }
        AssistantChip { foreground: box.foreground; fontFamily: box.fontFamily; label: "Apply"; onClicked: box.askApply(modelData.id) }
      }
    }
    Flow {
      visible: box.askProps.length > 0
      width: parent.width
      spacing: Style.space(4)
      AssistantChip { visible: box.askProps.length > 1; foreground: box.foreground; fontFamily: box.fontFamily; label: "Apply all"; onClicked: box.askApply("all") }
      AssistantChip { foreground: box.foreground; fontFamily: box.fontFamily; label: "Discard"; onClicked: { box.askProps = []; Quickshell.execDetached([box.ctl, "ask-discard"]) } }
    }
    Text {
      visible: box.askDropped.length > 0 && !box.asking
      width: parent.width
      textFormat: Text.PlainText
      text: "Not done: " + box.askDropped.join(" · ")
      color: box.urgent
      font.family: box.fontFamily
      font.pixelSize: Style.font.caption
      wrapMode: Text.WordWrap
    }
    Text {
      visible: box.askNote !== ""
      width: parent.width
      textFormat: Text.PlainText
      text: box.askNote
      color: box.urgent
      font.family: box.fontFamily
      font.pixelSize: Style.font.caption
      wrapMode: Text.WordWrap
    }
  }

  // ---------------------------------------------------------------- what the code itself notices (not the model)
  Text {
    visible: box.message !== ""
    width: parent.width
    textFormat: Text.PlainText
    text: box.message
    color: box.messageBad ? box.urgent : box.foreground
    font.family: box.fontFamily
    font.pixelSize: Style.font.caption
    wrapMode: Text.WordWrap
  }
  Column {
    visible: box.insights.length > 0
    width: parent.width
    spacing: Style.space(4)
    Repeater {
      model: box.insights
      Column {
        required property var modelData
        width: parent.width
        spacing: Style.space(3)
        Text {
          width: parent.width
          textFormat: Text.PlainText
          text: (modelData.level === "warn" || modelData.level === "crit" ? "⚠ " : "• ") + modelData.title
          color: modelData.level === "warn" || modelData.level === "crit" ? box.urgent : box.foreground
          font.family: box.fontFamily
          font.pixelSize: Style.font.caption
          wrapMode: Text.WordWrap
        }
        AssistantChip {
          visible: !!modelData.action
          foreground: box.foreground
          fontFamily: box.fontFamily
          label: modelData.action ? modelData.action.label : ""
          onClicked: box.applyInsight(modelData.key)
        }
      }
    }
  }
  Loader {
    id: body
    width: parent.width
  }
}

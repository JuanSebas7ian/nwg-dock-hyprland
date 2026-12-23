import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import Quickshell
import Quickshell.Io
import qs.Commons
import qs.Ui

// The VPN assistant: ask in plain words where the traffic goes, about leaks and which location fits, plus a few notices
// computed by code. Everything goes through `omarchy-vpnai`. It can only PROPOSE three things (connect to a location,
// disconnect, run the leak test); each one waits for a click and is validated again against the live state.
Column {
  id: box
  property bool opened: false
  property color foreground: "white"
  property color urgent: "red"
  property string fontFamily: Style.font.family
  property string view: "home"
  signal releaseFocus()
  signal changed()
  spacing: Style.space(8)

  readonly property string ctl: Quickshell.env("HOME") + "/.local/bin/omarchy-vpnai"
  property var ui: null
  property string message: ""
  property bool messageBad: false
  readonly property var insights: ui && ui.insights ? ui.insights : []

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

  onViewChanged: if (opened) load()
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
    command: [box.ctl, "insights"]
    stdout: StdioCollector {
      waitForEnd: true
      onStreamFinished: { try { var d = JSON.parse(text); if (d.ok !== false) box.ui = d } catch (e) {} }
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
      placeholderText: "✦ Ask: «¿estoy protegido?», «conéctame a Colombia», «prueba de fugas»"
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
  Flow {
    visible: box.suggestions.length > 0 && !box.asking
    width: parent.width
    spacing: Style.space(4)
    Repeater {
      model: box.suggestions
      AskChip { required property var modelData; foreground: box.foreground; fontFamily: box.fontFamily; label: "✦ " + modelData.label; onClicked: box.ask(modelData.ask) }
    }
  }
  Flow {
    visible: box.models.length > 0 || box.modelName !== ""
    width: parent.width
    spacing: Style.space(4)
    AskChip { foreground: box.foreground; fontFamily: box.fontFamily; label: "󰧑 " + (box.modelName || "model") + (box.modelPinned === "" ? "" : " 󰐃"); on: box.showModels; onClicked: box.showModels = !box.showModels }
    Repeater {
      model: box.showModels ? box.models : []
      AskChip { required property var modelData; foreground: box.foreground; fontFamily: box.fontFamily; label: modelData; on: modelData === box.modelName; onClicked: box.pickModel(modelData) }
    }
    AskChip { visible: box.showModels && box.modelPinned !== ""; foreground: box.foreground; fontFamily: box.fontFamily; label: "Shared default"; onClicked: box.pickModel("default") }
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
        AskChip { foreground: box.foreground; fontFamily: box.fontFamily; label: "Apply"; onClicked: box.askApply(modelData.id) }
      }
    }
    Flow {
      visible: box.askProps.length > 0
      width: parent.width
      spacing: Style.space(4)
      AskChip { visible: box.askProps.length > 1; foreground: box.foreground; fontFamily: box.fontFamily; label: "Apply all"; onClicked: box.askApply("all") }
      AskChip { foreground: box.foreground; fontFamily: box.fontFamily; label: "Discard"; onClicked: { box.askProps = []; Quickshell.execDetached([box.ctl, "ask-discard"]) } }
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
    visible: box.insights.length > 0 && !(box.view === "home" && box.insights.length === 1 && box.insights[0].key === "not-connected")
    width: parent.width
    spacing: Style.space(4)
    Repeater {
      model: box.insights
      Column {
        required property var modelData
        // the Home screen already shows the state and its Connect button
        visible: !(box.view === "home" && modelData.key === "not-connected")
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
        AskChip {
          visible: !!modelData.action
          foreground: box.foreground
          fontFamily: box.fontFamily
          label: modelData.action ? modelData.action.label : ""
          onClicked: box.applyInsight(modelData.key)
        }
      }
    }
  }
}

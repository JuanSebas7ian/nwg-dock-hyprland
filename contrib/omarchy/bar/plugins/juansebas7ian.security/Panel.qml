import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import Quickshell
import Quickshell.Io
import qs.Commons
import qs.Ui
import "ui"

// Security: the face of the local security agent. Everything comes from `omarchy-secai json` (schema 1); the icon only
// watches report.json. The model explains; it cannot change anything. Fixes (a closed list, previewed, reversible where
// possible) and "accept this risk" are clicks.
Panel {
  id: root
  moduleName: "juansebas7ian.security"
  ipcTarget: "juansebas7ian.security"
  manageIpc: false

  readonly property string ctl: Quickshell.env("HOME") + "/.local/bin/omarchy-secai"
  readonly property color foreground: bar ? bar.foreground : Color.foreground
  readonly property color urgent: bar ? bar.urgent : Color.urgent
  readonly property string fontFamily: bar ? bar.fontFamily : Style.font.family

  Binding { target: Theme; property: "foreground"; value: root.foreground }
  Binding { target: Theme; property: "urgent"; value: root.urgent }
  Binding { target: Theme; property: "fontFamily"; value: root.fontFamily }

  property string tab: "summary"
  readonly property var tabOrder: ["summary", "findings", "threats", "accounts"]
  property var info: null          // last `omarchy-secai json`
  property var report: null        // report.json, for the icon
  property string note: ""
  property bool busy: false
  property string reply: ""
  property bool asking: false
  property string expanded: ""

  readonly property var current: info ? info.report : report
  readonly property var findings: current && current.findings ? current.findings.filter(function(f) { return !f.accepted && f.level !== "info" }) : []
  readonly property var threats: current && current.findings ? current.findings.filter(function(f) { return f.area === "amenazas" }) : []
  readonly property string verdict: current ? current.verdict : ""
  readonly property bool alarm: verdict === "risk"
  readonly property int serious: findings.filter(function(f) { return f.level === "critical" || f.level === "high" }).length
  readonly property int due: info && info.accounts ? info.accounts.filter(function(a) { return a.due }).length : 0
  readonly property var tabs: [
    { id: "summary", label: "Summary" },
    { id: "findings", label: "Findings", badge: findings.length ? String(findings.length) : "", hot: serious > 0 },
    { id: "threats", label: "Threats", badge: threats.length ? String(threats.length) : "" },
    { id: "accounts", label: "Accounts", badge: due ? String(due) : "" }
  ]

  function count(level) { return findings.filter(function(f) { return f.level === level }).length }
  function levelName(l) { return l === "critical" ? "Critical" : l === "high" ? "High" : l === "medium" ? "Medium" : l === "low" ? "Low" : "Info" }
  function levelColor(l) { return l === "critical" || l === "high" ? urgent : l === "medium" ? foreground : Theme.dim }
  function load(refreshFeeds) {
    if (loader.running) return
    busy = true
    note = refreshFeeds ? "Downloading the threat lists…" : ""
    loader.command = refreshFeeds ? [ctl, "json", "--refresh"] : [ctl, "json"]
    loader.running = true
  }
  function act(args) {
    if (action.running) return
    action.command = [ctl].concat(args)
    action.running = true
  }
  function ask(q) {
    q = String(q || "").trim()
    if (q === "" || asker.running) return
    asking = true
    reply = ""
    asker.command = [ctl, "ask", "--json", q]
    asker.running = true
  }
  function web(url) { if (String(url).indexOf("https://") === 0) Quickshell.execDetached(["xdg-open", url]) }

  onOpenedChanged: {
    if (opened) { load(false); Qt.callLater(function() { keys.forceActiveFocus() }) }
    else { note = ""; expanded = "" }
  }
  onTabChanged: { flick.contentY = 0; expanded = "" }

  FileView {
    path: Quickshell.env("HOME") + "/.local/state/omarchy-agents/security/report.json"
    watchChanges: true
    onFileChanged: reload()
    onLoaded: { try { root.report = JSON.parse(text()) } catch (e) {} }
    printErrors: false
  }
  Process {
    id: loader
    stdout: StdioCollector {
      waitForEnd: true
      onStreamFinished: {
        root.busy = false
        try { var r = JSON.parse(text); if (r.ok) { root.info = r; if (root.note.indexOf("Downloading") === 0) root.note = "" } } catch (e) { root.note = "No answer from omarchy-secai" }
      }
    }
  }
  Process {
    id: action
    stdout: StdioCollector {
      waitForEnd: true
      onStreamFinished: { var t = text.trim(); loader.running = false; root.load(false); root.note = t }
    }
  }
  Process {
    id: asker
    stdout: StdioCollector {
      waitForEnd: true
      onStreamFinished: {
        root.asking = false
        try { var r = JSON.parse(text); root.reply = r.ok ? r.reply : (r.error || "The agent did not answer") }
        catch (e) { root.reply = "The agent did not answer" }
      }
    }
  }

  ShellIpc {
    target: root.ipcTarget
    function open(): void { root.open() }
    function close(): void { root.close() }
    function toggle(): void { root.toggle() }
    function tab(name: string): void { if (root.tabOrder.indexOf(name) >= 0) root.tab = name; root.open() }
  }

  implicitWidth: button.implicitWidth
  implicitHeight: button.implicitHeight

  BarIconButton {
    id: button
    anchors.fill: parent
    bar: root.bar
    text: "󰒃"
    active: root.alarm
    tooltipText: !root.current ? "Security"
      : root.alarm ? "Security: " + root.serious + " high risks"
      : root.verdict === "attention" ? "Security: " + root.findings.length + " things to look at"
      : "Security: nothing important"
    onPressed: function(code) {
      if (code === Qt.RightButton) root.load(true)
      else root.toggle()
    }
  }

  KeyboardPanel {
    id: panel
    anchorItem: button
    owner: root
    bar: root.bar
    open: root.opened
    focusTarget: keys
    contentWidth: panel.fittedContentWidth(Style.space(500))
    contentHeight: panel.fittedContentHeight(header.implicitHeight + Style.space(10) + body.implicitHeight, Style.space(820))

    PanelKeyCatcher {
      id: keys
      anchors.fill: parent
      onMoveRequested: function(dx, dy) {
        if (dx !== 0) root.tab = root.tabOrder[(root.tabOrder.indexOf(root.tab) + dx + 4) % 4]
        if (dy !== 0) flick.contentY = Math.max(0, Math.min(Math.max(0, flick.contentHeight - flick.height), flick.contentY + dy * Style.space(56)))
      }
      onCloseRequested: root.close()
      onTabRequested: function(direction) { root.switchPanel(direction) }
      onTextKey: function(t) {
        if (t === "r" || t === "R") root.load(true)
        else if (t >= "1" && t <= "4") root.tab = root.tabOrder[Number(t) - 1]
      }

      Column {
        id: header
        anchors.left: parent.left
        anchors.right: parent.right
        anchors.top: parent.top
        spacing: Style.space(10)

        PanelHero {
          width: parent.width
          title: "Security"
          meta: !root.current ? "Reading…"
            : root.alarm ? "At risk · " + root.serious + " high"
            : root.verdict === "attention" ? "Needs attention · " + root.findings.length
            : "All clear"
          foreground: root.foreground
          fontFamily: root.fontFamily
          iconComponent: Component {
            Text { text: "󰒃"; color: root.alarm ? root.urgent : root.foreground; font.family: root.fontFamily; font.pixelSize: Style.font.display }
          }
          trailingControl: Component {
            PanelActionButton {
              iconText: root.busy ? "󰔟" : "󰑐"
              tooltipText: "Download the threat lists and check again (r)"
              foreground: root.foreground
              fontFamily: root.fontFamily
              onClicked: root.load(true)
            }
          }
        }
        TabBar { tabs: root.tabs; current: root.tab; onPicked: function(id) { root.tab = id } }
        Text {
          visible: root.note !== ""
          width: parent.width
          textFormat: Text.PlainText
          text: root.note
          color: root.foreground
          font.family: root.fontFamily
          font.pixelSize: Style.font.caption
          wrapMode: Text.WordWrap
        }
        RowLayout {
          width: parent.width
          spacing: Style.space(6)
          TextField {
            id: askField
            Layout.fillWidth: true
            foreground: root.foreground
            placeholderText: "✦ Ask: «¿qué arreglo primero?», «¿me afecta algún ataque?»"
            enabled: !root.asking
            onAccepted: { root.ask(text); text = "" }
            Keys.onEscapePressed: keys.forceActiveFocus()
          }
          PanelActionButton {
            iconText: root.asking ? "󰔟" : "󰒊"
            tooltipText: "Ask (local model)"
            foreground: root.foreground
            fontFamily: root.fontFamily
            onClicked: { root.ask(askField.text); askField.text = "" }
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
        contentHeight: body.implicitHeight
        clip: true
        boundsBehavior: Flickable.StopAtBounds

        Column {
          id: body
          width: flick.width - Style.space(8)
          spacing: Style.space(6)

          // ---------------------------------------- answer
          Text {
            visible: root.asking || root.reply !== ""
            width: parent.width
            textFormat: Text.PlainText
            text: root.asking ? "Thinking… (local model, about half a minute)" : "✦ " + root.reply
            color: root.foreground
            opacity: root.asking ? 0.6 : 1
            font.family: root.fontFamily
            font.pixelSize: Style.font.bodySmall
            wrapMode: Text.WordWrap
          }
          Chip { visible: root.reply !== "" && !root.asking; label: "Clear answer"; onClicked: root.reply = "" }

          // ---------------------------------------- summary
          Column {
            visible: root.tab === "summary"
            width: parent.width
            spacing: Style.space(8)
            RowLayout {
              width: parent.width
              spacing: Style.space(6)
              Repeater {
                model: ["critical", "high", "medium", "low"]
                Rectangle {
                  required property string modelData
                  Layout.fillWidth: true
                  implicitHeight: tile.implicitHeight + Style.space(12)
                  radius: Style.space(6)
                  color: Qt.alpha(root.levelColor(modelData), root.count(modelData) > 0 ? 0.16 : 0.05)
                  Column {
                    id: tile
                    anchors.centerIn: parent
                    Text { anchors.horizontalCenter: parent.horizontalCenter; text: root.count(modelData); color: root.levelColor(modelData); font.family: root.fontFamily; font.pixelSize: Style.font.display }
                    Text { anchors.horizontalCenter: parent.horizontalCenter; text: root.levelName(modelData); color: Theme.dim; font.family: root.fontFamily; font.pixelSize: Style.font.caption }
                  }
                }
              }
            }
            Flow {
              width: parent.width
              spacing: Style.space(4)
              Repeater {
                model: root.info ? root.info.suggestions : []
                Chip { required property var modelData; label: "✦ " + modelData.label; onClicked: root.ask(modelData.ask) }
              }
            }
            Text { text: "Start here"; color: Theme.dim; font.family: root.fontFamily; font.pixelSize: Style.font.caption }
            Repeater {
              model: root.findings.slice(0, 3)
              Text {
                required property var modelData
                width: parent.width
                textFormat: Text.PlainText
                text: "• " + modelData.title
                color: root.levelColor(modelData.level)
                font.family: root.fontFamily
                font.pixelSize: Style.font.bodySmall
                wrapMode: Text.WordWrap
              }
            }
            Text {
              width: parent.width
              text: "󰧑 " + (root.info ? root.info.model : "local model") + " · checked " + (root.current ? Theme.ago(root.current.at) : "")
              color: Theme.dim
              font.family: root.fontFamily
              font.pixelSize: Style.font.caption
            }
          }

          // ---------------------------------------- findings and threats share the row
          Repeater {
            model: root.tab === "findings" ? root.findings : root.tab === "threats" ? root.threats : []
            Rectangle {
              id: card
              required property var modelData
              readonly property bool isOpen: root.expanded === modelData.key
              width: body.width
              implicitHeight: inner.implicitHeight + Style.space(12)
              radius: Style.space(6)
              color: Qt.alpha(root.foreground, isOpen ? 0.10 : 0.05)
              MouseArea { anchors.fill: parent; cursorShape: Qt.PointingHandCursor; onClicked: root.expanded = card.isOpen ? "" : card.modelData.key }
              Rectangle { width: Style.space(3); radius: width; anchors.left: parent.left; anchors.top: parent.top; anchors.bottom: parent.bottom; color: root.levelColor(card.modelData.level) }
              Column {
                id: inner
                anchors.left: parent.left
                anchors.right: parent.right
                anchors.verticalCenter: parent.verticalCenter
                anchors.leftMargin: Style.space(10)
                anchors.rightMargin: Style.space(8)
                spacing: Style.space(4)
                Text { width: parent.width; textFormat: Text.PlainText; text: card.modelData.title; color: root.foreground; font.family: root.fontFamily; font.pixelSize: Style.font.bodySmall; wrapMode: Text.WordWrap }
                Text { width: parent.width; textFormat: Text.PlainText; text: root.levelName(card.modelData.level) + " · " + card.modelData.area + (card.isOpen ? "" : card.modelData.action ? "   ·   Fix ▸ " + card.modelData.action.label : card.modelData.guide ? "   ·   Manual steps ▸" : ""); color: root.levelColor(card.modelData.level); font.family: root.fontFamily; font.pixelSize: Style.font.caption }
                Text { visible: card.isOpen; width: parent.width; textFormat: Text.PlainText; text: card.modelData.evidence; color: Theme.dim; font.family: root.fontFamily; font.pixelSize: Style.font.caption; wrapMode: Text.WrapAnywhere }
                Text { visible: card.isOpen; width: parent.width; textFormat: Text.PlainText; text: "→ " + card.modelData.fix; color: root.foreground; font.family: root.fontFamily; font.pixelSize: Style.font.caption; wrapMode: Text.WordWrap }
                Repeater {
                  model: card.isOpen && card.modelData.guide ? card.modelData.guide : []
                  Text { required property string modelData; width: inner.width; textFormat: Text.PlainText; text: "• " + modelData; color: root.foreground; font.family: root.fontFamily; font.pixelSize: Style.font.caption; wrapMode: Text.WordWrap }
                }
                // what the button will do, before it is pressed
                Text { visible: card.isOpen && !!card.modelData.action; width: parent.width; textFormat: Text.PlainText; text: card.modelData.action ? "Fix: " + card.modelData.action.preview : ""; color: root.foreground; opacity: 0.8; font.family: root.fontFamily; font.pixelSize: Style.font.caption; wrapMode: Text.WordWrap }
                Flow {
                  visible: card.isOpen
                  width: parent.width
                  spacing: Style.space(4)
                  Chip { visible: !!card.modelData.action; on: true; label: card.modelData.action ? card.modelData.action.label : ""; onClicked: root.act(["fix", card.modelData.key]) }
                  Chip { visible: card.modelData.key === "accounts-due"; on: true; label: "Go to Accounts"; onClicked: root.tab = "accounts" }
                  Chip { visible: !!card.modelData.url; label: "Read more"; onClicked: root.web(card.modelData.url) }
                  Chip { label: "✦ Explain"; onClicked: root.ask("Explica este hallazgo y cómo arreglarlo: " + card.modelData.title) }
                  Chip { visible: card.modelData.level !== "critical"; label: "Accept risk"; onClicked: root.act(["accept", card.modelData.key]) }
                }
              }
            }
          }
          // ---------------------------------------- changes made, each with its way back
          Column {
            visible: root.tab === "findings" && !!root.info && !!root.info.done && root.info.done.length > 0
            width: parent.width
            spacing: Style.space(4)
            Text { text: "Done by the agent"; color: Theme.dim; font.family: root.fontFamily; font.pixelSize: Style.font.caption }
            Repeater {
              model: root.info && root.info.done ? root.info.done : []
              RowLayout {
                required property var modelData
                width: body.width
                spacing: Style.space(6)
                Text { Layout.fillWidth: true; textFormat: Text.PlainText; text: "󰄬 " + modelData.label; color: root.foreground; font.family: root.fontFamily; font.pixelSize: Style.font.caption; wrapMode: Text.WrapAnywhere }
                Chip { label: "Undo"; onClicked: root.act(["undo", modelData.key]) }
              }
            }
          }
          Text {
            visible: root.tab === "threats" && root.threats.length === 0
            width: parent.width
            text: "Nothing published matches what is installed."
            color: root.foreground
            font.family: root.fontFamily
            font.pixelSize: Style.font.bodySmall
          }
          Column {
            visible: root.tab === "threats"
            width: parent.width
            spacing: Style.space(3)
            Text { text: "Where it looks (every 6 h)"; color: Theme.dim; font.family: root.fontFamily; font.pixelSize: Style.font.caption }
            Repeater {
              model: root.info ? root.info.sources : []
              Chip { required property var modelData; label: (modelData.ok ? "󰄬 " : "󰅖 ") + modelData.name + " · " + Theme.ago(modelData.fetched); onClicked: root.web(modelData.url) }
            }
          }

          // ---------------------------------------- accounts
          Repeater {
            model: root.tab === "accounts" && root.info ? root.info.accounts : []
            RowLayout {
              required property var modelData
              width: body.width
              spacing: Style.space(6)
              Column {
                Layout.fillWidth: true
                Text { width: parent.width; textFormat: Text.PlainText; text: (modelData.due ? "○ " : "󰄬 ") + modelData.name + (modelData.reviewed ? " · " + Theme.ago(modelData.reviewed) : ""); color: root.foreground; font.family: root.fontFamily; font.pixelSize: Style.font.bodySmall }
                Text { width: parent.width; textFormat: Text.PlainText; text: modelData.check; color: Theme.dim; font.family: root.fontFamily; font.pixelSize: Style.font.caption; wrapMode: Text.WordWrap }
              }
              Chip { label: "Open"; onClicked: root.web(modelData.url) }
              Chip { label: modelData.due ? "Done" : "Undo"; onClicked: root.act(["accounts", modelData.due ? "done" : "undo", modelData.id]) }
            }
          }
        }
      }
    }
  }
}

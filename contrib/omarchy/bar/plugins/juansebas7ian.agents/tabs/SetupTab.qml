import QtQuick
import QtQuick.Layouts
import qs.Commons
import qs.Ui
import "../ui"

// The default agent. The backend decides who may be the default (ready, installed, with room); this only shows it and
// clicks. Signing in, switching accounts and installing stay manual: this panel never does them.
Column {
  id: tab
  property var ag: null
  spacing: Style.space(6)

  readonly property var agents: (ag ? ag.providers : []).filter(function(p) { return p.agent !== "" && !p.dormant })
  readonly property var can: agents.filter(function(p) { return p.canDefault })
  readonly property var cannot: agents.filter(function(p) { return !p.canDefault && p.agent !== (ag ? ag.defaultAgent : "") })

  Pair {
    width: parent.width
    label: "Default agent"
    value: tab.ag && tab.ag.defaultAgent !== "" ? tab.ag.defaultAgent : "none set"
    strong: true
    hot: !!tab.ag && tab.ag.defaultAgent === ""
  }

  Section { visible: tab.can.length > 0; title: "CLICK TO MAKE IT THE DEFAULT" }
  Repeater {
    model: tab.can
    ActionRow {
      required property var modelData
      icon: tab.ag && tab.ag.busy === modelData.agent ? "󰑐" : "󰓎"
      label: modelData.name
      hint: modelData.agent + (modelData.tier !== "" ? " · " + modelData.tier : "")
      onActivated: tab.ag.setDefault(modelData.agent)
    }
  }

  Section { visible: tab.cannot.length > 0; title: "NOT AVAILABLE AS DEFAULT" }
  Repeater {
    model: tab.cannot
    Pair {
      required property var modelData
      width: tab.width
      label: modelData.name
      value: modelData.whyNot
      hot: true
      small: true
    }
  }

  Text {
    width: parent.width
    textFormat: Text.PlainText
    text: "Signing in (for example `codex login`), switching accounts and installing agents are done by hand: this panel never does them."
    color: Theme.dim
    font.family: Theme.fontFamily
    font.pixelSize: Style.font.caption
    wrapMode: Text.WordWrap
  }
}

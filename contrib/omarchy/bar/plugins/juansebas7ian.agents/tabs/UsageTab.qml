import QtQuick
import QtQuick.Layouts
import qs.Commons
import qs.Ui
import "../ui"

// Where the work goes: today, the biggest models, and the history of each agent. Today's tokens include the cache.
Column {
  id: tab
  property var ag: null
  spacing: Style.space(6)

  readonly property var all: ag ? ag.providers : []
  readonly property var today: all.filter(function(p) { return p.todayPrompts > 0 || p.todayTokens > 0 })
  readonly property var withModels: all.filter(function(p) { return p.models.length > 0 })
  readonly property var history: all.filter(function(p) { return p.totalPrompts > 0 })

  Section { title: "TODAY" }
  Repeater {
    model: tab.today
    Pair {
      required property var modelData
      width: tab.width
      label: modelData.name
      value: modelData.todayPrompts + " prompts · " + tab.ag.tokens(modelData.todayTokens) + " tokens"
    }
  }
  Caption {
    visible: tab.today.length === 0
    width: parent.width
    text: "Nothing yet today."
  }
  Text {
    visible: tab.today.length > 0
    width: parent.width
    textFormat: Text.PlainText
    text: "Today's tokens include the cache, so a few prompts can add up to millions."
    color: Theme.dim
    font.family: Theme.fontFamily
    font.pixelSize: Style.font.caption
    wrapMode: Text.WordWrap
  }

  Section { visible: tab.withModels.length > 0; title: "BIGGEST MODELS · input + output" }
  Repeater {
    model: tab.withModels
    Column {
      required property var modelData
      width: tab.width
      spacing: Style.space(2)
      Pair { width: tab.width; label: modelData.name; value: tab.ag.tokens(modelData.totalTokens) + " in all"; strong: true }
      Repeater {
        model: modelData.models
        Pair { required property var modelData; width: tab.width; label: "   " + modelData.name; value: tab.ag.tokens(modelData.tokens); small: true }
      }
    }
  }

  Section { visible: tab.history.length > 0; title: "ALL TIME" }
  Repeater {
    model: tab.history
    Pair {
      required property var modelData
      width: tab.width
      label: modelData.name
      value: modelData.totalPrompts + " prompts · " + modelData.totalSessions + " sessions · " + modelData.activeDays + " days"
      small: true
    }
  }
}

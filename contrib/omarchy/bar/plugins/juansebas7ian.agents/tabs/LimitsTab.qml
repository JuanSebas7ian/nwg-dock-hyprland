import QtQuick
import QtQuick.Layouts
import qs.Commons
import qs.Ui
import "../ui"

// Every meter of every agent with its reset time. Subscriptions first; local agents show resources, not quota.
Column {
  id: tab
  property var ag: null
  spacing: Style.space(6)

  readonly property var all: ag ? ag.providers : []
  readonly property var quota: all.filter(function(p) { return p.ready && !p.noQuota && p.limits.length > 0 })
  readonly property var locals: all.filter(function(p) { return p.noQuota && p.limits.length > 0 && p.ready })

  Repeater {
    model: tab.quota
    Column {
      required property var modelData
      width: tab.width
      spacing: Style.space(4)
      Section { title: modelData.name.toUpperCase() + (modelData.tier !== "" ? " · " + modelData.tier : "") + (modelData.limitsStale ? " · NOT CURRENT" : "") }
      Repeater {
        model: modelData.limits
        Gauge {
          required property var modelData
          width: tab.width
          label: modelData.label
          value: tab.ag.pct(modelData.percent) + (tab.ag.resetIn(modelData.resetsAt) !== "" ? " · resets in " + tab.ag.resetIn(modelData.resetsAt) : "")
          fraction: modelData.percent
          hot: modelData.percent >= 0.8
        }
      }
    }
  }

  Section { visible: tab.locals.length > 0; title: "LOCAL AGENTS · resources, not quota" }
  Repeater {
    model: tab.locals
    Column {
      required property var modelData
      width: tab.width
      spacing: Style.space(4)
      Repeater {
        model: modelData.limits
        Gauge {
          required property var modelData
          width: tab.width
          label: modelData.label
          value: tab.ag.pct(modelData.percent)
          fraction: modelData.percent
          hot: false
        }
      }
    }
  }

  Caption {
    visible: tab.quota.length === 0 && tab.locals.length === 0
    width: parent.width
    text: "No agent is reporting limits right now."
  }
}

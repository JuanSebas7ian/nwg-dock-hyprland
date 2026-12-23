import QtQuick
import QtQuick.Layouts
import qs.Commons
import qs.Ui
import "../ui"

// The state at a glance: how full each subscription is, the local agents (no quota), who needs to sign in.
Column {
  id: tab
  property var ag: null
  spacing: Style.space(8)

  readonly property var all: ag ? ag.providers : []
  readonly property var quota: all.filter(function(p) { return p.ready && !p.noQuota && p.limits.length > 0 })
  readonly property var locals: all.filter(function(p) { return p.ready && p.noQuota && !p.dormant && p.totalPrompts > 0 })
  readonly property var signin: all.filter(function(p) { return !p.ready && !p.dormant && !p.noQuota })
  readonly property int idle: all.filter(function(p) { return p.dormant }).length

  // the fullest meter of an agent: it is the one that decides how much room is left
  function worst(p) {
    var w = p.limits[0]
    for (var i = 1; i < p.limits.length; i++) if (p.limits[i].percent > w.percent) w = p.limits[i]
    return w
  }

  Notice {
    visible: !!tab.ag && tab.ag.error !== ""
    width: parent.width
    level: "crit"
    text: tab.ag ? tab.ag.error : ""
  }

  Section { visible: tab.quota.length > 0; title: "SUBSCRIPTIONS · fullest meter" }
  Repeater {
    model: tab.quota
    Gauge {
      required property var modelData
      width: tab.width
      readonly property var w: tab.worst(modelData)
      label: modelData.name + (modelData.tier !== "" ? " · " + modelData.tier : "")
      value: tab.ag.pct(w.percent) + " " + w.label.split(" (")[0] + (tab.ag.resetIn(w.resetsAt) !== "" ? " · " + tab.ag.resetIn(w.resetsAt) : "")
      fraction: w.percent
      hot: w.percent >= 0.8
    }
  }

  Section { visible: tab.locals.length > 0; title: "LOCAL AGENTS · no quota" }
  Repeater {
    model: tab.locals
    Pair {
      required property var modelData
      width: tab.width
      label: modelData.name
      value: modelData.totalPrompts + " prompts · " + modelData.activeDays + " active days"
      small: true
    }
  }

  Section { visible: tab.signin.length > 0; title: "NEEDS SIGN-IN" }
  Repeater {
    model: tab.signin
    Pair {
      required property var modelData
      width: tab.width
      label: modelData.name
      value: modelData.status !== "" ? modelData.status : "signed out"
      hot: true
      small: true
    }
  }

  Caption {
    visible: tab.idle > 0
    width: parent.width
    text: tab.idle + " more agents are listed by Omarchy but were never set up or used."
  }
}

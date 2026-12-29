import QtQuick
import qs.Commons
import "ui"

// Small clickable pill (suggestions, model choice, Apply, scan and update buttons). Colors come from Theme.
Rectangle {
  id: chip
  property string label: ""
  property bool on: false
  signal clicked()
  radius: Style.space(4)
  color: on ? Qt.alpha(Theme.foreground, 0.28) : chipMouse.containsMouse ? Qt.alpha(Theme.foreground, 0.18) : Qt.alpha(Theme.foreground, 0.08)
  implicitWidth: chipText.implicitWidth + Style.space(14)
  implicitHeight: chipText.implicitHeight + Style.space(6)
  Text {
    id: chipText
    anchors.centerIn: parent
    text: chip.label
    textFormat: Text.PlainText
    color: Theme.foreground
    font.family: Theme.fontFamily
    font.pixelSize: Style.font.caption
  }
  MouseArea { id: chipMouse; anchors.fill: parent; hoverEnabled: true; cursorShape: Qt.PointingHandCursor; onClicked: chip.clicked() }
}

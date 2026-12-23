import QtQuick
import qs.Commons

// Small clickable pill for the assistant (suggestions, model choice, Apply). Colors come from the panel.
Rectangle {
  id: chip
  property string label: ""
  property bool on: false
  property color foreground: "white"
  property string fontFamily: Style.font.family
  signal clicked()
  radius: Style.space(4)
  color: on ? Qt.alpha(foreground, 0.28) : chipMouse.containsMouse ? Qt.alpha(foreground, 0.18) : Qt.alpha(foreground, 0.08)
  implicitWidth: chipText.implicitWidth + Style.space(14)
  implicitHeight: chipText.implicitHeight + Style.space(6)
  Text {
    id: chipText
    anchors.centerIn: parent
    text: chip.label
    textFormat: Text.PlainText
    color: chip.foreground
    font.family: chip.fontFamily
    font.pixelSize: Style.font.caption
  }
  MouseArea { id: chipMouse; anchors.fill: parent; hoverEnabled: true; cursorShape: Qt.PointingHandCursor; onClicked: chip.clicked() }
}

import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import Quickshell
import Quickshell.Io
import Quickshell.Services.Mpris
import qs.Commons
import qs.Ui

// Spotify without the Spotify window. Playback is spotifyd (this PC's Spotify
// Connect device "Omarchy"): controls go through MPRIS, and starting a list or
// a song, search, queue, likes and playlists go through the Go backend
// (omarchy-spotify, Web API with your own Spotify app). When spotifyd loses a
// song's key the backend restarts it and resumes where it was.
Panel {
  id: root
  moduleName: "juansebas7ian.spotify"
  ipcTarget: "juansebas7ian.spotify"
  manageIpc: false

  readonly property string backend: Quickshell.env("HOME") + "/.local/bin/omarchy-spotify"
  readonly property color foreground: bar ? bar.foreground : Color.foreground
  readonly property color urgent: bar ? bar.urgent : Color.urgent
  readonly property color dim: Qt.darker(foreground, 1.55)
  readonly property string fontFamily: bar ? bar.fontFamily : Style.font.family

  property var lib: null
  property var devs: []
  property var setup: null
  property string tab: "recent"
  property string message: ""
  property bool messageOk: false
  property bool busy: false
  // drill-down into a playlist/album, and search
  property var openList: null      // entry whose songs are shown
  property var listTracks: []
  property string listError: ""
  property bool listLoading: false
  property var found: null         // search results
  property bool searching: false
  property string pickFor: ""      // song being added to a playlist
  // ✦ DJ: the local model proposes, the backend validates. Playback is done at once; likes and playlists wait for a click.
  property string askReply: ""
  property var askApplied: []
  property var askProps: []
  property var askDropped: []
  property bool asking: false
  property string askNote: ""
  property int asksLeft: -1
  property var models: []
  property string modelName: ""
  property string modelPinned: ""
  property string modelNote: ""
  property bool showModels: false
  property var taste: null
  property bool tasteLoading: false
  readonly property string viewHint: openList ? ("playlist/album " + openList.name) : tab
  readonly property var myPlaylists: lib ? (lib.playlists || []).filter(function(p) { return p.mine }) : []

  // spotifyd first (it is ours), else the Spotify app if it is open.
  readonly property var player: {
    var list = Mpris.players ? Mpris.players.values : []
    var app = null
    for (var i = 0; i < list.length; i++) {
      var p = list[i]
      var n = String((p.identity || "") + " " + (p.desktopEntry || "") + " " + (p.dbusName || "")).toLowerCase()
      if (n.indexOf("spotifyd") >= 0) return p
      if (n.indexOf("spotify") >= 0 && n.indexOf("spotify_player") < 0) app = p
    }
    return app
  }
  readonly property bool playing: !!player && player.isPlaying
  readonly property string title: player ? (player.trackTitle || "") : ""
  readonly property string artist: player ? (player.trackArtist || "") : ""
  readonly property string trackKey: player && player.metadata
    ? String(player.metadata["mpris:trackid"] || player.metadata["xesam:url"] || "") : ""
  onTrackKeyChanged: if (trackKey !== "") Quickshell.execDetached([backend, "remember", trackKey])

  readonly property var listModel: openList ? listTracks
    : tab === "search" ? (found ? [].concat(found.tracks || [], found.playlists || [], found.albums || [], found.artists || []) : [])
    : tab === "taste" ? []
    : !lib ? [] : tab === "recent" ? (lib.recent || []) : tab === "albums" ? (lib.albums || [])
    : tab === "top" ? (lib.top || []) : tab === "liked" ? (lib.liked || []) : (lib.playlists || [])

  function fmt(sec) {
    var s = Math.max(0, Math.floor(Number(sec || 0)))
    return Math.floor(s / 60) + ":" + ("0" + (s % 60)).slice(-2)
  }
  function run(args, okText) {
    if (actionProc.running) return
    busy = true
    message = ""
    actionProc.okText = okText || ""
    actionProc.command = [backend].concat(args)
    actionProc.running = true
  }
  // A player with a loaded track is controlled directly; otherwise start this PC.
  function toggle() {
    if (player && player.canTogglePlaying && trackKey !== "") player.togglePlaying()
    else run(["local-play"])
  }
  function next() { if (player && player.canGoNext && trackKey !== "") player.next(); else run(["local-play"]) }
  function previous() { if (player && player.canGoPrevious && trackKey !== "") player.previous(); else run(["local-play"]) }
  function playUri(uri) { run(["play-uri", uri]) }
  // A song plays inside the list it was shown in, so next/previous keep going.
  function playEntry(e) {
    if (!e || !e.uri) return
    if (e.kind === "track") run(["play", e.context || "-", e.uri])
    else run(["play-uri", e.uri])
  }
  function openEntry(e) {
    if (!e || (e.kind !== "playlist" && e.kind !== "album")) { playEntry(e); return }
    openList = e
    listTracks = []
    listError = ""
    listLoading = true
    tracksProc.command = [backend, "tracks", e.uri]
    tracksProc.running = true
  }
  function closeList() { openList = null; listTracks = []; listError = ""; pickFor = "" }
  function runSearch(q) {
    q = String(q || "").trim()
    if (q === "" || searchProc.running) return
    tab = "search"
    closeList()
    searching = true
    searchProc.command = [backend, "search", q]
    searchProc.running = true
  }
  function addTo(playlistUri, name) {
    var song = pickFor
    pickFor = ""
    if (song !== "") run(["playlist-add", playlistUri, song], "Added to " + name)
  }
  // ready-made questions for the screen you are on (from the backend: one source, tested)
  property var suggestions: []
  property bool suggestAgain: false
  function loadSuggestions() {
    if (suggestProc.running) { suggestAgain = true; return }
    suggestAgain = false
    suggestProc.command = [backend, "suggest", "--view", viewHint]
    suggestProc.running = true
  }
  onViewHintChanged: if (opened) loadSuggestions()
  function ask(q) {
    q = String(q || "").trim()
    if (q === "" || askProc.running) return
    asking = true
    askNote = ""
    askProc.command = [backend, "ask", q, "--view", viewHint]
    askProc.running = true
  }
  function askApply(id) {
    if (askApplyProc.running) return
    askApplyProc.command = [backend, "ask-apply", id]
    askApplyProc.running = true
  }
  function applyAgentState(r) {
    root.models = r.models || []
    root.modelName = r.model || ""
    root.modelPinned = r.pinned || ""
    root.modelNote = r.modelNote || ""
  }
  function pickModel(name) {
    if (modelProc.running) return
    showModels = false
    modelProc.command = [backend, "model", name]
    modelProc.running = true
  }
  function loadTaste(force) {
    if (tasteProc.running) return
    tasteLoading = true
    tasteProc.command = [backend, "taste"].concat(force ? ["--force"] : [])
    tasteProc.running = true
  }
  function connectAccount() {
    root.bar.run("omarchy-launch-floating-terminal-with-presentation spotify-bar-setup")
    root.close()
  }
  function loadLists(force) {
    if (libProc.running) return
    libProc.command = [backend, "library"].concat(force ? ["--force"] : [])
    libProc.running = true
  }

  implicitWidth: button.implicitWidth
  implicitHeight: button.implicitHeight

  onOpenedChanged: if (opened) {
    loadSuggestions()
    setupProc.running = true
    loadLists(false)
    if (!devProc.running) devProc.running = true
    askStateProc.running = true
    Qt.callLater(function() { keyCatcher.forceActiveFocus() })
  }

  Process {
    id: actionProc
    property string okText: ""
    stdout: StdioCollector {
      waitForEnd: true
      onStreamFinished: {
        root.busy = false
        try {
          var r = JSON.parse(text)
          root.messageOk = !!r.ok
          if (!r.ok) root.message = r.error || "Spotify did not accept that"
          else if (actionProc.okText !== "") { root.message = actionProc.okText; if (actionProc.okText.indexOf("playlist") >= 0 || actionProc.okText.indexOf("Added") >= 0 || actionProc.okText.indexOf("Liked") >= 0) root.loadLists(true) }
        } catch (e) { root.messageOk = false; root.message = "Spotify backend did not answer" }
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
    id: askProc
    stdout: StdioCollector {
      waitForEnd: true
      onStreamFinished: {
        root.asking = false
        try {
          var r = JSON.parse(text)
          root.asksLeft = r.asksLeft === undefined ? root.asksLeft : r.asksLeft
          if (r.model) { root.modelName = r.model; root.modelNote = r.modelNote || "" }
          if (!r.ok) { root.askNote = r.error || "The DJ did not answer"; return }
          root.askReply = r.reply || ""
          root.askApplied = r.applied || []
          root.askProps = r.proposals || []
          root.askDropped = r.dropped || []
          if ((r.applied || []).length > 0) { root.loadLists(true); if (!devProc.running) devProc.running = true }
        } catch (e) { root.askNote = "The DJ did not answer" }
      }
    }
  }
  Process {
    id: tasteProc
    stdout: StdioCollector {
      waitForEnd: true
      onStreamFinished: {
        root.tasteLoading = false
        try { root.taste = JSON.parse(text) } catch (e) {}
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
        root.loadLists(true)
      }
    }
  }
  Process {
    id: askStateProc
    command: [root.backend, "ask-state"]
    stdout: StdioCollector {
      waitForEnd: true
      onStreamFinished: {
        try {
          var r = JSON.parse(text)
          root.askProps = r.proposals || []
          root.asksLeft = r.asksLeft
          root.applyAgentState(r)
          var h = r.history || []
          if (root.askReply === "" && h.length > 0) root.askReply = h[h.length - 1].agent
        } catch (e) {}
      }
    }
  }
  Process {
    id: tracksProc
    stdout: StdioCollector {
      waitForEnd: true
      onStreamFinished: {
        root.listLoading = false
        try {
          var r = JSON.parse(text)
          root.listTracks = r.tracks || []
          root.listError = r.ok ? "" : (r.error || "")
        } catch (e) { root.listError = "Could not load the songs" }
      }
    }
  }
  Process {
    id: searchProc
    stdout: StdioCollector {
      waitForEnd: true
      onStreamFinished: {
        root.searching = false
        try {
          var r = JSON.parse(text)
          if (r.ok) root.found = r.results
          else { root.messageOk = false; root.message = r.error || "Search failed" }
        } catch (e) {}
      }
    }
  }
  Process {
    id: libProc
    stdout: StdioCollector { waitForEnd: true; onStreamFinished: { try { root.lib = JSON.parse(text) } catch (e) {} } }
  }
  Process {
    id: devProc
    command: [root.backend, "devices"]
    stdout: StdioCollector { waitForEnd: true; onStreamFinished: { try { root.devs = JSON.parse(text).devices || [] } catch (e) {} } }
  }
  Process {
    id: setupProc
    command: [root.backend, "setup-state"]
    stdout: StdioCollector { waitForEnd: true; onStreamFinished: { try { root.setup = JSON.parse(text) } catch (e) {} } }
  }
  // MPRIS position does not tick by itself.
  Timer {
    interval: 1000
    running: root.opened && root.playing
    repeat: true
    onTriggered: if (root.player) root.player.positionChanged()
  }

  IpcHandler {
    target: root.ipcTarget
    function open(): void { root.open() }
    function close(): void { root.close() }
    function toggle(): void { root.toggle() }
    function playpause(): void { root.toggle() }
    function next(): void { root.next() }
    function previous(): void { root.previous() }
  }

  BarIconButton {
    id: button
    anchors.fill: parent
    bar: root.bar
    text: ""
    dimmed: !root.playing
    tooltipText: root.title !== "" ? (root.playing ? "▶ " : "⏸ ") + root.title + " — " + root.artist
      : "Spotify: click for the panel, middle-click to play on this PC"
    onPressed: function(code) {
      if (code === Qt.MiddleButton) root.toggle()
      else if (code === Qt.RightButton) root.next()
      else root.opened ? root.close() : root.open()
    }
    onWheelMoved: function(delta) { if (delta > 0) root.previous(); else root.next() }
  }

  KeyboardPanel {
    id: panel
    anchorItem: button
    owner: root
    bar: root.bar
    open: root.opened
    focusTarget: keyCatcher
    contentWidth: panel.fittedContentWidth(Style.space(430))
    contentHeight: panel.fittedContentHeight(column.implicitHeight, Style.space(780))

    PanelKeyCatcher {
      id: keyCatcher
      anchors.fill: parent
      onCloseRequested: root.close()
      onTabRequested: function(direction) { root.switchPanel(direction) }
      onActivateRequested: root.toggle()
      onTextKey: function(t) {
        if (t === " " || t === "p") root.toggle()
        else if (t === "l" || t === "n") root.next()
        else if (t === "h" || t === "b") root.previous()
        else if (t === "r") root.loadLists(true)
      }

      Flickable {
        id: flick
        anchors.fill: parent
        contentWidth: width
        contentHeight: column.implicitHeight
        clip: true
        boundsBehavior: Flickable.StopAtBounds
        interactive: contentHeight > height
        ScrollBar.vertical: ScrollBar { policy: ScrollBar.AsNeeded }

        Column {
          id: column
          width: flick.width
          spacing: Style.space(10)

          // ------------------------------------------------ now playing
          RowLayout {
            width: parent.width
            spacing: Style.space(12)
            Rectangle {
              Layout.preferredWidth: Style.space(84)
              Layout.preferredHeight: Style.space(84)
              radius: Style.space(6)
              color: Qt.alpha(root.foreground, 0.1)
              clip: true
              Image {
                anchors.fill: parent
                source: root.player ? (root.player.trackArtUrl || "") : ""
                fillMode: Image.PreserveAspectCrop
                asynchronous: true
              }
              Text {
                anchors.centerIn: parent
                visible: !root.player || !root.player.trackArtUrl
                text: ""
                color: root.dim
                font.family: root.fontFamily
                font.pixelSize: Style.font.display
              }
            }
            ColumnLayout {
              Layout.fillWidth: true
              spacing: Style.space(2)
              Text {
                Layout.fillWidth: true
                text: root.title !== "" ? root.title : "Nothing playing"
                color: root.foreground
                font.family: root.fontFamily
                font.pixelSize: Style.font.heading
                font.bold: true
                elide: Text.ElideRight
              }
              Text {
                Layout.fillWidth: true
                text: root.title !== "" ? root.artist : "Press play: it starts on this PC, no Spotify window needed"
                color: root.title !== "" ? root.foreground : root.dim
                font.family: root.fontFamily
                font.pixelSize: root.title !== "" ? Style.font.body : Style.font.caption
                wrapMode: Text.WordWrap
                maximumLineCount: 2
                elide: Text.ElideRight
              }
              Text {
                Layout.fillWidth: true
                visible: !!root.player && root.title !== ""
                text: root.player ? (root.player.trackAlbum || "") + "  ·  󰓃 "
                  + (String(root.player.dbusName).indexOf("spotifyd") >= 0 ? "This PC (Omarchy)" : "Spotify app") : ""
                color: root.dim
                font.family: root.fontFamily
                font.pixelSize: Style.font.caption
                elide: Text.ElideRight
              }
            }
          }

          // progress (click to seek)
          Column {
            visible: !!root.player && root.player.lengthSupported && root.player.length > 0
            width: parent.width
            spacing: Style.space(3)
            Item {
              width: parent.width
              height: Style.space(6)
              Rectangle { anchors.fill: parent; radius: height / 2; color: Qt.alpha(root.foreground, 0.15) }
              Rectangle {
                height: parent.height
                radius: height / 2
                color: root.foreground
                width: root.player && root.player.length > 0 ? parent.width * Math.min(1, root.player.position / root.player.length) : 0
              }
              MouseArea {
                anchors.fill: parent
                anchors.margins: -Style.space(4)
                cursorShape: Qt.PointingHandCursor
                enabled: !!root.player && root.player.canSeek
                onClicked: function(m) { root.player.position = root.player.length * Math.max(0, Math.min(1, m.x / width)) }
              }
            }
            Item {
              width: parent.width
              implicitHeight: elapsed.implicitHeight
              Text { id: elapsed; text: root.player ? root.fmt(root.player.position) : ""; color: root.dim; font.family: root.fontFamily; font.pixelSize: Style.font.caption }
              Text { anchors.right: parent.right; text: root.player ? root.fmt(root.player.length) : ""; color: root.dim; font.family: root.fontFamily; font.pixelSize: Style.font.caption }
            }
          }

          // transport
          RowLayout {
            width: parent.width
            spacing: Style.space(4)
            Item { Layout.fillWidth: true }
            Ctl {
              icon: "󰒝"
              tip: "Shuffle"
              visible: !!root.player && root.player.shuffleSupported
              on: !!root.player && root.player.shuffle
              onClicked: root.player.shuffle = !root.player.shuffle
            }
            Ctl { icon: "󰒮"; tip: "Previous (h)"; onClicked: root.previous() }
            Ctl { icon: root.busy ? "󰑐" : (root.playing ? "󰏤" : "󰐊"); tip: "Play / pause (space)"; big: true; onClicked: root.toggle() }
            Ctl { icon: "󰒭"; tip: "Next (l)"; onClicked: root.next() }
            Ctl {
              icon: root.player && root.player.loopState === MprisLoopState.Track ? "󰑘" : "󰑖"
              tip: "Repeat"
              visible: !!root.player && root.player.loopSupported
              on: !!root.player && root.player.loopState !== MprisLoopState.None
              onClicked: root.player.loopState = root.player.loopState === MprisLoopState.None ? MprisLoopState.Playlist
                : root.player.loopState === MprisLoopState.Playlist ? MprisLoopState.Track : MprisLoopState.None
            }
            Item { Layout.fillWidth: true }
          }

          RowLayout {
            visible: !!root.player && root.player.volumeSupported
            width: parent.width
            spacing: Style.space(8)
            Text { text: "󰕾"; color: root.foreground; font.family: root.fontFamily; font.pixelSize: Style.font.icon }
            PanelSlider {
              Layout.fillWidth: true
              bar: root.bar
              value: root.player ? root.player.volume : 0
              onReleased: function(v) { if (root.player) root.player.volume = v }
            }
          }

          Text {
            visible: root.message !== ""
            width: parent.width
            text: root.message
            color: root.messageOk ? Color.accent : root.urgent
            font.family: root.fontFamily
            font.pixelSize: Style.font.caption
            wrapMode: Text.WordWrap
          }

          // ------------------------------------------------ devices
          Flow {
            visible: root.devs.length > 0
            width: parent.width
            spacing: Style.space(4)
            Repeater {
              model: root.devs
              Chip {
                required property var modelData
                label: (modelData.type === "Smartphone" ? "󰄜 " : modelData.type === "Computer" ? "󰍹 " : "󰓃 ") + modelData.name
                on: !!modelData.active
                onClicked: modelData.name === "Omarchy" ? root.run(["local-play"]) : root.run(["device", modelData.id || modelData.name])
              }
            }
          }

          // ------------------------------------------------ connect account
          CursorSurface {
            visible: !!root.setup && (!root.setup.ownClientId || !root.setup.authenticated || (!!root.lib && !!root.lib.error && (root.lib.playlists || []).length === 0))
            width: parent.width
            foreground: root.foreground
            hasCursor: connectMouse.containsMouse
            implicitHeight: connectCol.implicitHeight + Style.space(12)
            MouseArea { id: connectMouse; anchors.fill: parent; hoverEnabled: true; cursorShape: Qt.PointingHandCursor; onClicked: root.connectAccount() }
            Column {
              id: connectCol
              anchors.left: parent.left
              anchors.right: parent.right
              anchors.verticalCenter: parent.verticalCenter
              anchors.margins: Style.space(8)
              spacing: Style.space(2)
              Text {
                width: parent.width
                text: "󰌆  Connect your Spotify app"
                color: root.foreground
                font.family: root.fontFamily
                font.pixelSize: Style.font.body
                font.bold: true
              }
              Text {
                width: parent.width
                text: root.lib && root.lib.error ? root.lib.error + " Click to set up your own Spotify app (2 min)."
                  : "Your lists load through Spotify's shared app, which is often rate limited. Click to use your own (2 min)."
                color: root.dim
                font.family: root.fontFamily
                font.pixelSize: Style.font.caption
                wrapMode: Text.WordWrap
              }
            }
          }

          // ------------------------------------------------ ask the DJ
          RowLayout {
            width: parent.width
            spacing: Style.space(6)
            TextField {
              id: askField
              Layout.fillWidth: true
              foreground: root.foreground
              placeholderText: "✦ Ask the DJ: «algo tranquilo para estudiar», «agrega esta a Gym»"
              enabled: !root.asking
              onAccepted: { root.ask(text); text = "" }
              Keys.onEscapePressed: keyCatcher.forceActiveFocus()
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
              color: root.dim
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
            Text {
              visible: root.askApplied.length > 0 && !root.asking
              width: parent.width
              textFormat: Text.PlainText
              text: "Done: " + root.askApplied.join(" · ")
              color: root.dim
              font.family: root.fontFamily
              font.pixelSize: Style.font.caption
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
              Chip { label: "Discard"; onClicked: { root.askProps = []; Quickshell.execDetached([root.backend, "ask-discard"]) } }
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

          // ------------------------------------------------ lists
          Flow {
            visible: !root.openList
            width: parent.width
            spacing: Style.space(4)
            Chip { label: "Recent"; on: root.tab === "recent"; onClicked: root.tab = "recent" }
            Chip { label: "Playlists"; on: root.tab === "playlists"; onClicked: root.tab = "playlists" }
            Chip { label: "Albums"; on: root.tab === "albums"; onClicked: root.tab = "albums" }
            Chip { label: "Liked"; on: root.tab === "liked"; onClicked: root.tab = "liked" }
            Chip { label: "Top"; on: root.tab === "top"; onClicked: root.tab = "top" }
            Chip { label: "Taste"; on: root.tab === "taste"; onClicked: { root.tab = "taste"; if (!root.taste) root.loadTaste(false) } }
            Chip { label: "Search"; on: root.tab === "search"; onClicked: { root.tab = "search"; Qt.callLater(function() { searchField.forceActiveFocus() }) } }
            Chip { label: "󰑐"; onClicked: root.loadLists(true) }
          }
          RowLayout {
            visible: root.tab === "search" && !root.openList
            width: parent.width
            spacing: Style.space(6)
            TextField {
              id: searchField
              Layout.fillWidth: true
              foreground: root.foreground
              placeholderText: "Songs, artists, albums, playlists"
              onAccepted: root.runSearch(text)
              Keys.onEscapePressed: keyCatcher.forceActiveFocus()
            }
            PanelActionButton {
              iconText: root.searching ? "󰑐" : "\uf002"
              tooltipText: "Search Spotify"
              foreground: root.foreground
              fontFamily: root.fontFamily
              onClicked: root.runSearch(searchField.text)
            }
          }
          // header of an opened playlist/album
          RowLayout {
            visible: !!root.openList
            width: parent.width
            spacing: Style.space(6)
            PanelActionButton { iconText: "󰁍"; tooltipText: "Back"; foreground: root.foreground; fontFamily: root.fontFamily; onClicked: root.closeList() }
            Text {
              Layout.fillWidth: true
              text: root.openList ? root.openList.name : ""
              color: root.foreground
              font.family: root.fontFamily
              font.pixelSize: Style.font.body
              font.bold: true
              elide: Text.ElideRight
            }
            PanelActionButton { iconText: "󰐊"; tooltipText: "Play all"; foreground: root.foreground; fontFamily: root.fontFamily; onClicked: root.playUri(root.openList.uri) }
            PanelActionButton { iconText: "󰋑"; tooltipText: "Save to your library"; foreground: root.foreground; fontFamily: root.fontFamily; onClicked: root.run(["like", root.openList.uri], "Liked " + root.openList.name) }
          }
          // "add to playlist" picker
          Column {
            visible: root.pickFor !== ""
            width: parent.width
            spacing: Style.space(2)
            Text { text: "Add to which playlist?"; color: root.dim; font.family: root.fontFamily; font.pixelSize: Style.font.caption }
            Flow {
              width: parent.width
              spacing: Style.space(4)
              Repeater {
                model: root.myPlaylists
                Chip { required property var modelData; label: modelData.name; onClicked: root.addTo(modelData.uri, modelData.name) }
              }
              Chip { label: "Cancel"; onClicked: root.pickFor = "" }
            }
            RowLayout {
              width: parent.width
              spacing: Style.space(6)
              TextField { id: newListField; Layout.fillWidth: true; foreground: root.foreground; placeholderText: "…or a new playlist name"
                onAccepted: if (text.trim() !== "") { root.run(["playlist-create", text.trim()], "New playlist " + text.trim()); text = "" } }
            }
          }
          Column {
            visible: root.tab === "taste" && !root.openList
            width: parent.width
            spacing: Style.space(3)
            Text {
              width: parent.width
              textFormat: Text.PlainText
              text: root.tasteLoading ? "Reading what you listen to… (the first time the local model classifies your artists, ~2 min)"
                : !root.taste ? "…" : root.taste.error ? root.taste.error
                : !root.taste.genresKnown ? "Not enough data to tell your genres yet."
                : "What you listen to most (estimate):"
              color: root.dim
              font.family: root.fontFamily
              font.pixelSize: Style.font.caption
              wrapMode: Text.WordWrap
            }
            Repeater {
              model: root.taste && root.taste.genresKnown ? root.taste.families : []
              RowLayout {
                required property var modelData
                width: parent.width
                spacing: Style.space(6)
                Text { Layout.preferredWidth: Style.space(130); textFormat: Text.PlainText; text: modelData.name; color: root.foreground; font.family: root.fontFamily; font.pixelSize: Style.font.caption; elide: Text.ElideRight }
                Rectangle {
                  Layout.fillWidth: true
                  Layout.preferredHeight: Style.space(8)
                  radius: Style.space(2)
                  color: Qt.alpha(root.foreground, 0.08)
                  Rectangle { width: parent.width * Math.min(100, modelData.pct) / 100; height: parent.height; radius: parent.radius; color: Color.accent }
                }
                Text { Layout.preferredWidth: Style.space(32); text: modelData.pct + "%"; color: root.dim; font.family: root.fontFamily; font.pixelSize: Style.font.caption; horizontalAlignment: Text.AlignRight }
              }
            }
            Text {
              visible: !!root.taste && (root.taste.rising || []).length > 0
              width: parent.width
              textFormat: Text.PlainText
              text: "Rising lately: " + (root.taste ? (root.taste.rising || []).join(", ") : "")
              color: root.foreground
              font.family: root.fontFamily
              font.pixelSize: Style.font.caption
              wrapMode: Text.WordWrap
            }
            Text {
              visible: !!root.taste && !!root.taste.artists && (root.taste.artists.short || []).length > 0
              width: parent.width
              textFormat: Text.PlainText
              text: "Lately: " + (root.taste && root.taste.artists && root.taste.artists.short ? root.taste.artists.short.slice(0, 6).join(", ") : "")
              color: root.dim
              font.family: root.fontFamily
              font.pixelSize: Style.font.caption
              wrapMode: Text.WordWrap
            }
            Flow {
              width: parent.width
              spacing: Style.space(4)
              Chip { label: "Recommend me something"; onClicked: { askField.text = "Recomiéndame música nueva según lo que más escucho"; askField.forceActiveFocus() } }
              Chip { label: "Recalculate"; onClicked: root.loadTaste(true) }
            }
          }
          Text {
            visible: root.listModel.length === 0 && root.tab !== "taste"
            width: parent.width
            text: root.openList ? (root.listLoading ? "Loading songs…" : root.listError !== "" ? root.listError : "No songs.")
              : root.tab === "search" ? (root.searching ? "Searching…" : "Type and press Enter.")
              : !root.lib ? "Loading your library…" : root.lib.error ? "Lists unavailable right now." : "Nothing here yet."
            color: root.dim
            font.family: root.fontFamily
            font.pixelSize: Style.font.bodySmall
            wrapMode: Text.WordWrap
          }
          Column {
            width: parent.width
            spacing: Style.space(2)
            Repeater {
              model: root.listModel
              ListRow {
                required property var modelData
                entry: modelData
                onPicked: root.openEntry(modelData)
              }
            }
          }
        }
      }
    }
  }

  // ---------------------------------------------------------------- parts

  component Ctl: PanelActionButton {
    property string icon: ""
    property string tip: ""
    property bool on: false
    property bool big: false
    iconText: icon
    tooltipText: tip
    fontSize: big ? Style.font.display : Style.font.heading
    foreground: on ? Color.accent : root.foreground
    fontFamily: root.fontFamily
  }

  component Chip: Rectangle {
    id: chip
    property string label: ""
    property bool on: false
    signal clicked()
    radius: Style.space(4)
    color: on ? Qt.alpha(root.foreground, 0.28) : chipMouse.containsMouse ? Qt.alpha(root.foreground, 0.18) : Qt.alpha(root.foreground, 0.08)
    implicitWidth: chipText.implicitWidth + Style.space(14)
    implicitHeight: chipText.implicitHeight + Style.space(6)
    Text {
      id: chipText
      anchors.centerIn: parent
      text: chip.label
      color: root.foreground
      font.family: root.fontFamily
      font.pixelSize: Style.font.caption
    }
    MouseArea { id: chipMouse; anchors.fill: parent; hoverEnabled: true; cursorShape: Qt.PointingHandCursor; onClicked: chip.clicked() }
  }

  component ListRow: CursorSurface {
    id: row
    property var entry: ({})
    signal picked()
    width: parent ? parent.width : 0
    foreground: root.foreground
    hasCursor: rowMouse.containsMouse
    implicitHeight: Style.space(44)
    MouseArea { id: rowMouse; anchors.fill: parent; hoverEnabled: true; cursorShape: Qt.PointingHandCursor; onClicked: row.picked() }
    RowLayout {
      anchors.fill: parent
      anchors.leftMargin: Style.space(6)
      anchors.rightMargin: Style.space(6)
      spacing: Style.space(8)
      Rectangle {
        Layout.preferredWidth: Style.space(34)
        Layout.preferredHeight: Style.space(34)
        radius: Style.space(3)
        color: Qt.alpha(root.foreground, 0.1)
        clip: true
        Image { anchors.fill: parent; source: row.entry.image || ""; fillMode: Image.PreserveAspectCrop; asynchronous: true }
      }
      ColumnLayout {
        Layout.fillWidth: true
        spacing: 0
        Text { Layout.fillWidth: true; text: row.entry.name || ""; color: root.foreground; font.family: root.fontFamily; font.pixelSize: Style.font.bodySmall; elide: Text.ElideRight }
        Text { Layout.fillWidth: true; text: row.entry.sub || ""; color: root.dim; font.family: root.fontFamily; font.pixelSize: Style.font.caption; elide: Text.ElideRight }
      }
      Row {
        visible: rowMouse.containsMouse || rowHover.hovered
        spacing: Style.space(2)
        HoverHandler { id: rowHover }
        RowAction { icon: "󰐊"; tip: row.entry.kind === "track" ? "Play" : "Play all"; onClicked: root.playEntry(row.entry) }
        RowAction { visible: row.entry.kind === "track"; icon: "󰐕"; tip: "Add to queue"; onClicked: root.run(["queue", row.entry.uri], "Queued " + row.entry.name) }
        RowAction { visible: row.entry.kind === "track"; icon: "󰋑"; tip: "Like"; onClicked: root.run(["like", row.entry.uri], "Liked " + row.entry.name) }
        RowAction { visible: row.entry.kind === "track"; icon: "󰲸"; tip: "Add to playlist"; onClicked: root.pickFor = row.entry.uri }
        RowAction { visible: row.entry.kind === "track" && !!root.openList && !!root.openList.mine; icon: "󰆴"; tip: "Remove from this playlist"
          onClicked: root.run(["playlist-remove", root.openList.uri, row.entry.uri], "Removed " + row.entry.name) }
      }
    }
  }

  component RowAction: Text {
    id: ra
    property string icon: ""
    property string tip: ""
    signal clicked()
    text: icon
    color: raMouse.containsMouse ? Color.accent : root.dim
    font.family: root.fontFamily
    font.pixelSize: Style.font.icon
    MouseArea { id: raMouse; anchors.fill: parent; anchors.margins: -Style.space(3); hoverEnabled: true; cursorShape: Qt.PointingHandCursor; onClicked: ra.clicked() }
  }
}

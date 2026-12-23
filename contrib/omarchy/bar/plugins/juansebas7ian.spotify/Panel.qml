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
  readonly property color accent: (Color.accent !== undefined && Color.accent !== null) ? Color.accent : foreground
  readonly property color dim: Qt.darker(foreground, 1.55)
  readonly property string fontFamily: bar ? bar.fontFamily : Style.font.family

  property var lib: null
  property int cursor: -1          // keyboard cursor in the song list (Up/Down, Enter)
  onListModelChanged: cursor = -1
  // id of the song that is playing now ("/com/spotify/track/<id>" in MPRIS), to mark its row
  readonly property string playingId: trackKey !== "" ? trackKey.split("/").pop().split(":").pop() : ""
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

  readonly property var listModel: openList ? listTracks
    : tab === "search" ? (found ? [].concat(found.tracks || [], found.playlists || [], found.albums || [], found.artists || []) : [])
    : tab === "taste" || tab === "lyrics" ? []
    : !lib ? [] : tab === "recent" ? (lib.recent || []) : tab === "albums" ? (lib.albums || [])
    : tab === "top" ? (lib.top || []) : tab === "liked" ? (lib.liked || []) : (lib.playlists || [])

  // ---- lyrics (off until you turn them on: asking for one tells lrclib.net which song plays)
  property bool lyricsOn: false
  property var lyrics: null
  property string lyricsFor: ""        // trackKey the loaded lyrics belong to
  property bool lyricsLoading: false
  property string lyricsError: ""
  readonly property var lyricLines: lyrics && lyrics.lines ? lyrics.lines : []
  readonly property bool lyricsSynced: !!lyrics && !!lyrics.synced
  // index of the line being sung (synced lyrics only), from the playback position
  readonly property int curLine: {
    if (!lyricsSynced || !player) return -1
    var ms = Math.round(Number(player.position || 0) * 1000) + 250
    var idx = -1
    for (var i = 0; i < lyricLines.length; i++) { if (lyricLines[i].t <= ms) idx = i; else break }
    return idx
  }
  function firstArtist() { return String(artist || "").split(",")[0].trim() }
  function loadLyrics() {
    if (!lyricsOn || title === "" || trackKey === "" || lyricsProc.running) return
    if (lyricsFor === trackKey) return
    lyricsLoading = true; lyricsError = ""
    lyricsFor = trackKey
    var album = player && player.metadata ? String(player.metadata["xesam:album"] || "") : ""
    var secs = player && player.length > 0 ? Math.round(player.length) : 0
    lyricsProc.command = [backend, "lyrics", "--title", title, "--artist", firstArtist(), "--album", album, "--seconds", String(secs)]
    lyricsProc.running = true
  }
  function setLyrics(on) {
    lyricsEnableProc.command = [backend, "lyrics-enable", on ? "on" : "off"]
    lyricsEnableProc.running = true
  }
  onTrackKeyChanged: {
    if (trackKey !== "") Quickshell.execDetached([backend, "remember", trackKey])
    lyrics = null; lyricsFor = ""
    if (opened && tab === "lyrics") loadLyrics()
  }

  function fmt(sec) {
    var s = Math.max(0, Math.floor(Number(sec || 0)))
    return Math.floor(s / 60) + ":" + ("0" + (s % 60)).slice(-2)
  }
  // Every click is kept: a second click while the first is still starting no longer vanishes. Plays are the exception:
  // only the LAST song you asked for matters, older queued plays are dropped (the one already running finishes first).
  property var jobs: []
  property string pendingUri: ""   // the song/list you asked for and that is still starting: its row shows a spinner
  function isPlayJob(args) { return args[0] === "play" || args[0] === "play-uri" || args[0] === "local-play" }
  function run(args, okText, uri) {
    var job = { args: args, okText: okText || "", play: isPlayJob(args), uri: uri || "" }
    if (job.play) {
      jobs = jobs.filter(function(j) { return !j.play })
      pendingUri = job.uri
    }
    jobs = jobs.concat([job])
    pump()
  }
  function pump() {
    if (actionProc.running || jobs.length === 0) return
    var job = jobs[0]
    jobs = jobs.slice(1)
    busy = true
    message = ""
    actionProc.okText = job.okText
    actionProc.command = [backend].concat(job.args)
    actionProc.running = true
  }
  // A player with a loaded track is controlled directly; otherwise start this PC.
  function toggle() {
    if (player && player.canTogglePlaying && trackKey !== "") player.togglePlaying()
    else run(["local-play"])
  }
  function next() { if (player && player.canGoNext && trackKey !== "") player.next(); else run(["local-play"]) }
  function previous() { if (player && player.canGoPrevious && trackKey !== "") player.previous(); else run(["local-play"]) }
  function playUri(uri) { run(["play-uri", uri], "", uri) }
  // A song plays inside the list it was shown in, so next/previous keep going.
  function playEntry(e) {
    if (!e || !e.uri) return
    if (e.kind === "track") run(["play", e.context || "-", e.uri], "", e.uri)
    else run(["play-uri", e.uri], "", e.uri)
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
    lyricsStateProc.running = true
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
        try {
          var r = JSON.parse(text)
          root.messageOk = !!r.ok
          if (!r.ok) root.message = r.error || "Spotify did not accept that"
          else if (actionProc.okText !== "") { root.message = actionProc.okText; if (actionProc.okText.indexOf("playlist") >= 0 || actionProc.okText.indexOf("Added") >= 0 || actionProc.okText.indexOf("Liked") >= 0) root.loadLists(true) }
        } catch (e) { root.messageOk = false; root.message = "Spotify backend did not answer" }
      }
    }
    onExited: {
      root.busy = root.jobs.length > 0
      if (root.jobs.length === 0) root.pendingUri = ""
      Qt.callLater(root.pump)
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
    id: lyricsProc
    stdout: StdioCollector { waitForEnd: true; onStreamFinished: {
      root.lyricsLoading = false
      Qt.callLater(function() { if (root.opened && root.tab === "lyrics" && root.lyricsFor !== root.trackKey) root.loadLyrics() })
      try {
        var r = JSON.parse(text)
        if (r.ok) root.lyrics = r.lyrics
        else { root.lyrics = null; root.lyricsError = r.error || "Lyrics are unavailable right now."; root.lyricsFor = "" }
      } catch (e) { root.lyrics = null; root.lyricsFor = ""; root.lyricsError = "The lyrics service did not answer" }
    } }
  }
  Process {
    id: lyricsEnableProc
    stdout: StdioCollector { waitForEnd: true; onStreamFinished: {
      try { root.lyricsOn = !!JSON.parse(text).enabled } catch (e) {}
      root.lyrics = null; root.lyricsFor = ""
      if (root.lyricsOn) root.loadLyrics()
    } }
  }
  Process {
    id: lyricsStateProc
    command: [root.backend, "lyrics-status"]
    stdout: StdioCollector { waitForEnd: true; onStreamFinished: { try { root.lyricsOn = !!JSON.parse(text).enabled } catch (e) {}
      if (root.opened && root.tab === "lyrics") root.loadLyrics() } }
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
    // for screenshots and scripts: show a tab of the browser (recent, playlists, albums, liked, top, taste, search)
    function tab(name: string): void {
      if (["recent", "playlists", "albums", "liked", "top", "taste", "search", "lyrics"].indexOf(name) < 0) return
      root.closeList(); root.tab = name; root.open(); if (name === "lyrics") root.loadLyrics()
    }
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
    contentHeight: panel.fittedContentHeight(Style.space(780), Style.space(780))

    PanelKeyCatcher {
      id: keyCatcher
      anchors.fill: parent
      onCloseRequested: {
        if (root.pickFor !== "") root.pickFor = ""
        else if (root.openList) root.closeList()
        else root.close()
      }
      onTabRequested: function(direction) { root.switchPanel(direction) }
      onMoveRequested: function(dx, dy) {
        var n = root.listModel.length
        if (dy !== 0 && n > 0) root.cursor = Math.max(0, Math.min(n - 1, (root.cursor < 0 ? (dy > 0 ? 0 : n - 1) : root.cursor + dy)))
        else if (dx < 0 && root.openList) root.closeList()
        else if (dx > 0 && root.cursor >= 0) root.openEntry(root.listModel[root.cursor])
      }
      onActivateRequested: {
        if (root.cursor >= 0 && root.cursor < root.listModel.length) root.openEntry(root.listModel[root.cursor])
        else root.toggle()
      }
      onTextKey: function(t) {
        if (t === " " || t === "p") root.toggle()
        else if (t === "l" || t === "n") root.next()
        else if (t === "h" || t === "b") root.previous()
        else if (t === "r") root.loadLists(true)
      }

      Flickable {
        id: flick
        anchors.left: parent.left
        anchors.right: parent.right
        anchors.top: parent.top
        anchors.bottom: browser.top
        anchors.bottomMargin: Style.space(6)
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

        }
      }

      // The song browser has a FIXED size and its own scrolling list. Nothing above it can push the rows around while
      // you aim at one (a message, the DJ's answer or the device chips used to), and Up/Down/Enter work on it.
      Item {
        id: browser
        anchors.left: parent.left
        anchors.right: parent.right
        anchors.bottom: parent.bottom
        height: Style.space(340)

        Column {
          id: head
          anchors.left: parent.left
          anchors.right: parent.right
          anchors.top: parent.top
          spacing: Style.space(6)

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
            Chip { label: "Lyrics"; on: root.tab === "lyrics"; onClicked: { root.tab = "lyrics"; root.loadLyrics() } }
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
          // status line: its space is always reserved, so showing a message never moves the rows
          Item {
            width: parent.width
            height: Style.space(16)
            Text {
              anchors.fill: parent
              visible: root.message !== ""
              text: root.message
              color: root.messageOk ? root.accent : root.urgent
              font.family: root.fontFamily
              font.pixelSize: Style.font.caption
              elide: Text.ElideRight
              verticalAlignment: Text.AlignVCenter
            }
          }
        }

        // lyrics: synced lines follow the song (click a line to jump there); plain lyrics just scroll
        Item {
          id: lyricsView
          visible: root.tab === "lyrics" && !root.openList
          anchors.left: parent.left
          anchors.right: parent.right
          anchors.top: head.bottom
          anchors.bottom: parent.bottom

          Column {
            visible: !root.lyricsOn
            anchors.left: parent.left
            anchors.right: parent.right
            spacing: Style.space(8)
            Text {
              width: parent.width
              wrapMode: Text.WordWrap
              text: "Lyrics are off. When on, each song's title, artist, album and length are sent to lrclib.net (a free lyrics service) to find its lyrics. Nothing else is sent, and nothing is asked while this is off."
              color: root.dim
              font.family: root.fontFamily
              font.pixelSize: Style.font.bodySmall
            }
            Chip { label: "Turn on lyrics"; onClicked: root.setLyrics(true) }
          }

          Text {
            visible: root.lyricsOn && root.lyricLines.length === 0
            anchors.left: parent.left
            anchors.right: parent.right
            wrapMode: Text.WordWrap
            text: root.title === "" ? "Play a song to see its lyrics."
              : root.lyricsLoading ? "Looking for the lyrics…"
              : root.lyricsError !== "" ? root.lyricsError
              : root.lyrics && root.lyrics.instrumental ? "This song is instrumental."
              : "No lyrics found for this song."
            color: root.dim
            font.family: root.fontFamily
            font.pixelSize: Style.font.bodySmall
          }

          ListView {
            id: lyricList
            visible: root.lyricsOn && root.lyricLines.length > 0
            anchors.left: parent.left
            anchors.right: parent.right
            anchors.top: parent.top
            anchors.bottom: lyricFoot.top
            clip: true
            model: root.lyricLines
            boundsBehavior: Flickable.StopAtBounds
            ScrollBar.vertical: ScrollBar { policy: ScrollBar.AsNeeded }
            property bool followSong: true
            onMovementStarted: followSong = false
            delegate: Item {
              required property var modelData
              required property int index
              width: lyricList.width - Style.space(10)
              height: lineText.implicitHeight + Style.space(6)
              readonly property bool current: root.lyricsSynced && index === root.curLine
              Text {
                id: lineText
                width: parent.width
                anchors.verticalCenter: parent.verticalCenter
                text: modelData.text === "" ? "♪" : modelData.text
                wrapMode: Text.WordWrap
                color: parent.current ? root.accent : root.lyricsSynced && index < root.curLine ? root.dim : root.foreground
                font.family: root.fontFamily
                font.pixelSize: parent.current ? Style.font.body : Style.font.bodySmall
                font.bold: parent.current
              }
              MouseArea {
                anchors.fill: parent
                enabled: root.lyricsSynced
                cursorShape: Qt.PointingHandCursor
                onClicked: { lyricList.followSong = true; if (root.player) root.player.position = modelData.t / 1000 }
              }
            }
            Connections {
              target: root
              function onCurLineChanged() {
                if (lyricList.followSong && root.curLine >= 0) lyricList.positionViewAtIndex(root.curLine, ListView.Center)
              }
            }
          }
          Row {
            id: lyricFoot
            visible: root.lyricsOn
            anchors.left: parent.left
            anchors.right: parent.right
            anchors.bottom: parent.bottom
            height: visible ? Style.space(26) : 0
            spacing: Style.space(6)
            Text {
              anchors.verticalCenter: parent.verticalCenter
              text: (root.lyricsSynced ? "Synced · " : "") + "lrclib.net"
              color: root.dim
              font.family: root.fontFamily
              font.pixelSize: Style.font.caption
            }
            Chip { visible: root.lyricsSynced && !lyricList.followSong; label: "Follow the song"; onClicked: { lyricList.followSong = true; if (root.curLine >= 0) lyricList.positionViewAtIndex(root.curLine, ListView.Center) } }
            Chip { label: "Turn off"; onClicked: root.setLyrics(false) }
          }
        }

        Flickable {
          id: tasteFlick
          visible: root.tab === "taste" && !root.openList
          anchors.left: parent.left
          anchors.right: parent.right
          anchors.top: head.bottom
          anchors.bottom: parent.bottom
          contentWidth: width
          contentHeight: tasteCol.implicitHeight
          clip: true
          boundsBehavior: Flickable.StopAtBounds
          ScrollBar.vertical: ScrollBar { policy: ScrollBar.AsNeeded }
          Item {
            id: tasteCol
            width: tasteFlick.width
            implicitHeight: tasteInner.implicitHeight
            Column {
              id: tasteInner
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
                    Rectangle { width: parent.width * Math.min(100, modelData.pct) / 100; height: parent.height; radius: parent.radius; color: root.accent }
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
          }
        }

        Text {
          visible: root.listModel.length === 0 && root.tab !== "taste" && root.tab !== "lyrics"
          anchors.left: parent.left
          anchors.right: parent.right
          anchors.top: head.bottom
          text: root.openList ? (root.listLoading ? "Loading songs…" : root.listError !== "" ? root.listError : "No songs.")
            : root.tab === "search" ? (root.searching ? "Searching…" : "Type and press Enter.")
            : !root.lib ? "Loading your library…" : root.lib.error ? "Lists unavailable right now." : "Nothing here yet."
          color: root.dim
          font.family: root.fontFamily
          font.pixelSize: Style.font.bodySmall
          wrapMode: Text.WordWrap
        }

        ListView {
          id: list
          visible: root.listModel.length > 0
          anchors.left: parent.left
          anchors.right: parent.right
          anchors.top: head.bottom
          anchors.bottom: parent.bottom
          clip: true
          spacing: Style.space(2)
          model: root.listModel
          boundsBehavior: Flickable.StopAtBounds
          ScrollBar.vertical: ScrollBar { policy: ScrollBar.AsNeeded }
          delegate: ListRow {
            required property var modelData
            required property int index
            entry: modelData
            rowIndex: index
            width: list.width - Style.space(10)
            onPicked: root.openEntry(modelData)
          }
          Connections {
            target: root
            function onCursorChanged() { if (root.cursor >= 0) list.positionViewAtIndex(root.cursor, ListView.Contain) }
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
    foreground: on ? root.accent : root.foreground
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
    property int rowIndex: -1
    signal picked()
    readonly property bool isPlaying: !!entry && entry.kind === "track" && root.playingId !== "" && String(entry.uri || "").split(":").pop() === root.playingId
    readonly property bool isPending: !!entry && root.pendingUri !== "" && entry.uri === root.pendingUri
    readonly property bool hot: rowHover.hovered || row.rowIndex === root.cursor
    foreground: root.foreground
    hasCursor: hot
    implicitHeight: Style.space(46)
    height: implicitHeight
    HoverHandler { id: rowHover }
    // clicking anywhere on the row does the main thing (plays a song, opens a list)
    MouseArea { id: rowMouse; anchors.fill: parent; cursorShape: Qt.PointingHandCursor; onClicked: { root.cursor = row.rowIndex; row.picked() } }
    RowLayout {
      anchors.fill: parent
      anchors.leftMargin: Style.space(6)
      anchors.rightMargin: Style.space(6)
      spacing: Style.space(8)
      Rectangle {
        Layout.preferredWidth: Style.space(36)
        Layout.preferredHeight: Style.space(36)
        radius: Style.space(3)
        color: Qt.alpha(root.foreground, 0.1)
        clip: true
        Image { anchors.fill: parent; source: row.entry.image || ""; fillMode: Image.PreserveAspectCrop; asynchronous: true; opacity: row.isPending ? 0.4 : 1 }
        Text { anchors.centerIn: parent; visible: row.isPending || row.isPlaying; text: row.isPending ? "󰑐" : "󰎆"; color: root.accent; font.family: root.fontFamily; font.pixelSize: Style.font.heading }
      }
      ColumnLayout {
        Layout.fillWidth: true
        spacing: 0
        Text { Layout.fillWidth: true; text: row.entry.name || ""; color: (row.isPlaying || row.isPending) ? root.accent : root.foreground; font.bold: row.isPlaying; font.family: root.fontFamily; font.pixelSize: Style.font.bodySmall; elide: Text.ElideRight }
        Text { Layout.fillWidth: true; text: row.isPending ? "starting…" : (row.entry.sub || ""); color: root.dim; font.family: root.fontFamily; font.pixelSize: Style.font.caption; elide: Text.ElideRight }
      }
      Row {
        visible: row.hot
        spacing: Style.space(4)
        RowAction { icon: "󰐊"; tip: row.entry.kind === "track" ? "Play" : "Play all"; onClicked: root.playEntry(row.entry) }
        RowAction { visible: row.entry.kind === "track"; icon: "󰐕"; tip: "Add to queue"; onClicked: root.run(["queue", row.entry.uri], "Queued " + row.entry.name) }
        RowAction { visible: row.entry.kind === "track"; icon: "󰋑"; tip: "Like"; onClicked: root.run(["like", row.entry.uri], "Liked " + row.entry.name) }
        RowAction { visible: row.entry.kind === "track"; icon: "󰲸"; tip: "Add to playlist"; onClicked: root.pickFor = row.entry.uri }
        RowAction { visible: row.entry.kind === "track" && !!root.openList && !!root.openList.mine; icon: "󰆴"; tip: "Remove from this playlist"
          onClicked: root.run(["playlist-remove", root.openList.uri, row.entry.uri], "Removed " + row.entry.name) }
      }
    }
  }

  component RowAction: Item {
    id: ra
    property string icon: ""
    property string tip: ""
    signal clicked()
    width: Style.space(28)
    height: Style.space(28)
    Rectangle { anchors.fill: parent; radius: Style.space(4); color: raMouse.containsMouse ? Qt.alpha(root.foreground, 0.16) : "transparent" }
    Text {
      anchors.centerIn: parent
      text: ra.icon
      color: raMouse.containsMouse ? root.accent : root.foreground
      font.family: root.fontFamily
      font.pixelSize: Style.font.icon
    }
    MouseArea { id: raMouse; anchors.fill: parent; hoverEnabled: true; cursorShape: Qt.PointingHandCursor; onClicked: ra.clicked() }
    ToolTip.visible: raMouse.containsMouse
    ToolTip.text: ra.tip
    ToolTip.delay: 400
  }
}

package session

import (
	"encoding/binary"
	"testing"
)

func TestWebappURL(t *testing.T) {
	cases := map[string]string{
		"chrome-web.whatsapp.com__-Default":           "https://web.whatsapp.com/",
		"chrome-app.hey.com__calendar_week-Profile_2": "https://app.hey.com/calendar/week/",
		"brave-x.com__-Default":                       "https://x.com/",
		"firefox":                                     "",
	}
	for in, want := range cases {
		if got := WebappURL(in); got != want {
			t.Errorf("%q -> %q, want %q", in, got, want)
		}
	}
}

func TestShellJoinLikeShlex(t *testing.T) {
	if got := ShellJoin([]string{"foot", "--working-directory", "/home/u/My Docs", "it's", ""}); got != `foot --working-directory '/home/u/My Docs' 'it'"'"'s' ''` {
		t.Fatal(got)
	}
}

func TestLaunchCommand(t *testing.T) {
	cases := []struct {
		l    *Launch
		want string
	}{
		{&Launch{Kind: "terminal", Terminal: "foot", Cwd: "/src", Run: []string{"nvim", "x.go"}}, "foot --working-directory /src -e bash -ic 'nvim x.go; exec bash'"},
		{&Launch{Kind: "terminal", Terminal: "kitty"}, "kitty --directory /home/u"},
		{&Launch{Kind: "terminal", Terminal: "ghostty", Cwd: "/a"}, "ghostty --working-directory=/a"},
		{&Launch{Kind: "terminal", Terminal: "alacritty", Cwd: "/a"}, "alacritty --working-directory /a"},
		{&Launch{Kind: "webapp", URL: "https://x.com/"}, "omarchy-launch-webapp https://x.com/"},
		{&Launch{Kind: "desktop", ID: "obsidian.desktop"}, "obsidian.desktop"},
		{&Launch{Kind: "cmd", Argv: []string{"/opt/app/app", "--flag"}}, "/opt/app/app --flag"},
		{nil, ""},
	}
	for _, c := range cases {
		if got := LaunchCommand(c.l, "/home/u"); got != c.want {
			t.Errorf("%+v -> %q, want %q", c.l, got, c.want)
		}
	}
}

func TestDesktopParsingAndMatching(t *testing.T) {
	e, ok := ParseDesktop("[Desktop Entry]\nName=Obsidian\nExec=obsidian %U\nStartupWMClass=obsidian\n[Desktop Action new]\nExec=other\n")
	if !ok || e.WMClass != "obsidian" || e.Exec != "obsidian %U" {
		t.Fatalf("%+v %v", e, ok)
	}
	if _, ok := ParseDesktop("[Desktop Entry]\nNoDisplay=true\nExec=x\n"); ok {
		t.Fatal("hidden entry without a class accepted")
	}
	entries := map[string]DesktopEntry{"md.obsidian.Obsidian.desktop": {WMClass: "obsidian"}, "org.gnome.Nautilus.desktop": {}, "foot.desktop": {}}
	if DesktopFor("Obsidian", entries) != "md.obsidian.Obsidian.desktop" || DesktopFor("nautilus", entries) != "org.gnome.Nautilus.desktop" || DesktopFor("zzz", entries) != "" {
		t.Fatal("DesktopFor")
	}
}

func TestLuaStr(t *testing.T) {
	if LuaStr(`a"b\c`) != `"a\"b\\c"` {
		t.Fatal("LuaStr")
	}
}

func TestSaver(t *testing.T) {
	// a single change is saved 3 s later
	s := &Saver{WindowsNow: 5}
	s.Event("movewindow", 0)
	if ok, _ := s.Due(2); ok {
		t.Fatal("debounce")
	}
	if ok, _ := s.Due(3); !ok {
		t.Fatal("not saved after 3 s")
	}
	if ok, _ := s.Due(10); ok {
		t.Fatal("saved twice")
	}
	// shutdown closes everything: the saved session is kept
	s = &Saver{WindowsNow: 4}
	for i := 0; i < 4; i++ {
		s.Event("closewindow", float64(i)*0.2)
	}
	ok, froze := s.Due(1)
	if !froze || ok {
		t.Fatal("mass close must freeze saving")
	}
	if ok, _ := s.Due(20); ok {
		t.Fatal("saved during the freeze")
	}
	// a deliberate close after the freeze is saved
	s.Event("closewindow", 40)
	if ok, _ := s.Due(44); !ok {
		t.Fatal("deliberate close not saved after the freeze")
	}
	// ignore unrelated events
	s = &Saver{}
	s.Event("activewindow", 0)
	if ok, _ := s.Due(10); ok {
		t.Fatal("unrelated event saved")
	}
}

func TestBuildTree(t *testing.T) {
	// workspace with two on the left (stacked) and two on the right
	rects := []Rect{{12, 38, 1261, 688}, {12, 740, 1261, 688}, {1287, 740, 1261, 688}, {1287, 38, 1261, 688}}
	n := BuildTree(rects)
	if n == nil || !n.Vertical || n.First() != 0 || n.B.First() != 3 || n.A.Vertical || n.A.B.First() != 1 {
		t.Fatalf("%+v", n)
	}
	if n.A.Extent(rects, true) != 1261 || n.A.Extent(rects, false) != 1390 {
		t.Fatal("Extent")
	}
	// a pinwheel cannot be cut
	if BuildTree([]Rect{{0, 0, 20, 10}, {20, 0, 10, 20}, {10, 20, 20, 10}, {0, 10, 10, 20}, {10, 10, 10, 10}}) != nil {
		t.Fatal("pinwheel accepted")
	}
}

func snss(commands ...[]byte) []byte {
	out := []byte{'S', 'N', 'S', 'S', 3, 0, 0, 0}
	for _, c := range commands {
		out = binary.LittleEndian.AppendUint16(out, uint16(len(c)))
		out = append(out, c...)
	}
	return out
}

func cmd(id byte, ints ...int32) []byte {
	b := []byte{id}
	for _, v := range ints {
		b = binary.LittleEndian.AppendUint32(b, uint32(v))
	}
	return b
}

func nav(tab, index int32, url, title string) []byte {
	b := cmd(6, 0, tab, index, int32(len(url)))
	b = append(b, url...)
	for (len(b)-1)%4 != 0 {
		b = append(b, 0)
	}
	b = binary.LittleEndian.AppendUint32(b, uint32(len(title)))
	for _, r := range title {
		b = binary.LittleEndian.AppendUint16(b, uint16(r))
	}
	for (len(b)-1)%4 != 0 {
		b = append(b, 0)
	}
	return b
}

func TestParseSNSSAndMatch(t *testing.T) {
	data := snss(
		cmd(0, 1, 10), cmd(2, 10, 0), nav(10, 0, "https://a/", "A"),
		cmd(0, 1, 11), cmd(2, 11, 1), nav(11, 0, "https://old/", "Old"), nav(11, 1, "https://b/", "Bee"), cmd(7, 11, 1), cmd(8, 1, 1),
		cmd(0, 2, 20), nav(20, 0, "https://c/", "C"),
		cmd(0, 3, 30), nav(30, 0, "https://closed/", "X"), cmd(17, 3, 0, 0),
		cmd(0, 1, 12), nav(12, 0, "https://closedtab/", "Y"), cmd(16, 12, 0, 0),
	)
	data = append(data, 200, 0, 6) // half written command
	wins, err := ParseSNSS(data)
	if err != nil || len(wins) != 2 || len(wins[0].Tabs) != 2 || wins[0].Active != 1 || wins[0].Tabs[1].URL != "https://b/" {
		t.Fatalf("%v %+v", err, wins)
	}
	got := MatchBrowser([]string{"C - Google Chrome", "Bee - Google Chrome"}, wins)
	if got[0] == nil || got[0].Tabs[0].URL != "https://c/" || got[1] == nil || got[1].Tabs[0].URL != "https://a/" {
		t.Fatalf("%+v", got)
	}
	if _, err := ParseSNSS([]byte("nope....")); err == nil {
		t.Fatal("not SNSS")
	}
}

func TestSaverBurstAmongManyWindows(t *testing.T) {
	s := &Saver{WindowsNow: 20}
	for i := 0; i < 3; i++ {
		s.Event("closewindow", float64(i)*0.3)
	}
	if ok, froze := s.Due(1); ok || !froze {
		t.Fatal("a burst of closes must freeze saving")
	}
}

func TestTabKeys(t *testing.T) {
	if TabKeys(0, 1) != nil || TabKeys(2, 5)[0][1] != "3" || len(TabKeys(9, 12)) != 3 {
		t.Fatal("TabKeys")
	}
}

func TestKeepTiles(t *testing.T) {
	prev := []Window{{Address: "1", Workspace: "3", Fullscreen: 0.0, At: []int{1275, 12}, Size: []int{1249, 1366}}}
	now := []Window{{Address: "1", Workspace: "3", Fullscreen: 2.0, At: []int{0, 0}, Size: []int{2560, 1440}}}
	KeepTiles(now, prev)
	again := append([]Window{}, now...)
	again[0].Tile = nil
	KeepTiles(again, now) // still fullscreen on the next save
	if r, ok := again[0].TileRect(); !ok || r != (Rect{1275, 12, 1249, 1366}) {
		t.Fatal(r, ok)
	}
}

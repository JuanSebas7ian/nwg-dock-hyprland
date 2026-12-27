package news

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const body = "A patch with fixes.\r\n\r\nInstall:\r\n- Download: [x](https://x)\r\n## Fixes\r\n- Keep `Wi-Fi` on by @someone in #1\r\n- second\r\n## Apps\r\n- See [the docs](https://y) <b>now</b>\r\n"

func TestParse(t *testing.T) {
	s, h := parse(body)
	want := []string{"Fixes: Keep Wi-Fi on", "Apps: See the docs <b>now</b>"}
	if s != "A patch with fixes." || !reflect.DeepEqual(h, want) {
		t.Fatalf("%q %q", s, h)
	}
	if _, h := parse("## A\n- " + strings.Repeat("é", 500)); len([]rune(h[0])) != 3+150 {
		t.Fatal("highlight not capped")
	}
}

func TestPick(t *testing.T) {
	all := []raw{{Tag: "v4.10.0"}, {Tag: "v4.9.9", Prerelease: true}, {Tag: "bad/../tag"}, {Tag: "v4.6.3"}, {Tag: "v4.6.2"}, {Tag: "v4.6.1"}}
	got := pick(all, "4.6.2")
	var v []string
	for _, r := range got {
		v = append(v, r.Version)
	}
	if !reflect.DeepEqual(v, []string{"4.10.0", "4.6.3", "4.6.2"}) || !got[0].New || got[2].New {
		t.Fatalf("%v", v)
	}
	if got := pick(all, ""); len(got) != 1 || got[0].New {
		t.Fatal("unknown installed version must not claim updates")
	}
}

func TestLoadKeepsCacheWhenOffline(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[{"tag_name":"v1.0"}]`))
	}))
	cache := filepath.Join(t.TempDir(), "n.json")
	if _, err := load(cache, srv.URL, false); err != nil {
		t.Fatal(err)
	}
	srv.Close()
	if all, err := load(cache, srv.URL, true); err != nil || len(all) != 1 {
		t.Fatal("cache not used", err)
	}
	if _, err := load(filepath.Join(t.TempDir(), "none"), srv.URL, false); err == nil {
		t.Fatal("no cache and offline must fail")
	}
}

package ext

import (
	"strings"
	"testing"

	"azml-go/helper/telegram"
)

func TestSearchStart(t *testing.T) {
	telegram.InitCommands()
	h := "3180e68a4ec7c6f181cdba8cb37b2d3ac8e50ae2"
	tok := NewSearchSession(-1001234567890, 55, []SearchHit{{Hash: h, Name: "Big Buck Bunny"}})
	link := SearchStartLink("Bot", tok, 0)
	r := SearchStart("/start " + strings.TrimPrefix(link, "https://t.me/Bot?start="))
	if !r.Found || r.Expired || r.ChatID != -1001234567890 || r.MsgID != 55 ||
		!strings.HasPrefix(r.Magnet, "magnet:?xt=urn:btih:"+h+"&dn=Big+Buck+Bunny&tr=") {
		t.Fatalf("got %+v", r)
	}
	if r := SearchStart("/start tor_" + tok + "_5"); !r.Expired {
		t.Fatalf("index out of range: %+v", r)
	}
	if r := SearchStart("/start tor_deadbeef_0"); !r.Expired {
		t.Fatalf("unknown token: %+v", r)
	}
	if r := SearchStart("/start tor_" + h); !r.Found || r.ChatID != 0 || !strings.Contains(r.Magnet, h) {
		t.Fatalf("hash link: %+v", r)
	}
	for _, s := range []string{"/start", "/start hello", "/leech tor_" + h} {
		if SearchStart(s).Found {
			t.Errorf("%q found", s)
		}
	}
}

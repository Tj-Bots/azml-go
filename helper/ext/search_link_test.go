package ext

import (
	"strings"
	"testing"

	"azml-go/helper/telegram"
)

func TestSearchStartMagnet(t *testing.T) {
	telegram.InitCommands()
	h := "3180e68a4ec7c6f181cdba8cb37b2d3ac8e50ae2"
	if m := SearchStartMagnet("/start tor_" + strings.ToUpper(h)); !strings.HasPrefix(m, "magnet:?xt=urn:btih:"+h+"&tr=") {
		t.Fatalf("got %q", m)
	}
	for _, s := range []string{"/start", "/start hello", "/start tor_123", "/leech tor_" + h} {
		if SearchStartMagnet(s) != "" {
			t.Errorf("%q gave a magnet", s)
		}
	}
}

package ext

import "testing"

func TestMixdropMatch(t *testing.T) {
	for _, l := range []string{"https://mixdrop.top/f/dkk9q11wtrvdmv", "https://mxdrop.click/e/abc123", "https://m1xdrop.net/f/x9"} {
		if !mixdropRe.MatchString(l) {
			t.Errorf("no match: %s", l)
		}
	}
	js, ok := unpackJS(`}('0.1="//2.3/4";',5,5,'MDCore|wurl|a|b|c'.split('|'),0,{}))`)
	if !ok || js != `MDCore.wurl="//a.b/c";` {
		t.Errorf("unpack: %q %v", js, ok)
	}
}

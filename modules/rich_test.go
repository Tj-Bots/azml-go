package modules

import (
	"strings"
	"testing"
)

func TestRichStatus(t *testing.T) {
	plain := "<blockquote><b>╭</b> <b>Name:</b> <code>a</code>\n<b>┊</b> x\n<b>╰</b> /cancel2_abc123</blockquote>\n\n<blockquote><b>╭</b> b\n<b>╰</b> /cancel_zz9</blockquote>\n\n⌬ <b><i>Bot Stats</i></b>"
	r := richStatus(plain)
	if !strings.Contains(r, `data="status cancel abc123"`) || !strings.Contains(r, `data="status cancel zz9"`) {
		t.Fatalf("buttons missing: %s", r)
	}
	if strings.Contains(r, "/cancel") || strings.Count(r, "<hr/>") != 2 || strings.Contains(r, "\n") || strings.Contains(r, "Bot Stats") {
		t.Fatalf("bad rich: %s", r)
	}
}

func TestRichStatusWithCancelLabel(t *testing.T) {
	plain := "<blockquote><b>╭</b> <b>Name:</b> <code>a</code>\n<b>╰</b> <b>Cancel:</b> /c2_fc4434</blockquote>\n\n⌬ <b><i>Bot Stats</i></b>"
	r := richStatus(plain)
	if strings.Contains(r, "/c2_") || strings.Contains(r, "Cancel:") {
		t.Fatalf("the cancel line was not turned into a button: %s", r)
	}
}

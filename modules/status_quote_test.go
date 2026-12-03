package modules

import (
	"strings"
	"testing"
)

func TestRichStatusQuote(t *testing.T) {
	for _, q := range []bool{true, false} {
		o, c := "", ""
		if q {
			o, c = "<blockquote>", "</blockquote>"
		}
		txt := o + "<b>╭</b> <b>Name:</b> a\n<b>╰</b> /cancel_g1" + c + "\n\n" + o + "<b>╭</b> <b>Name:</b> b\n<b>╰</b> /cancel_g2" + c + "\n\n<blockquote>stats</blockquote>"
		m := cancelLineRe.FindAllStringSubmatch(txt, -1)
		if len(m) != 2 || m[0][1] != "g1" || m[1][1] != "g2" || (m[0][2] != "") == !q {
			t.Fatalf("quote=%v: %q", q, m)
		}
		if strings.Count(cancelLineRe.ReplaceAllString(txt, "X$2"), "</blockquote>") != map[bool]int{true: 3, false: 1}[q] {
			t.Fatalf("quote=%v", q)
		}
	}
}

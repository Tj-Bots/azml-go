package ext

import "testing"

func TestParseMetaString(t *testing.T) {
	kv := ParseMetaString(`title={basename}| artist = @Ch |bad|comment=a\|b`)
	if len(kv) != 3 || kv[1] != [2]string{"artist", "@Ch"} || kv[2][1] != "a|b" {
		t.Fatalf("got %q", kv)
	}
	m := mergeMeta(kv, ParseMetaString("Artist=X|year=2020"))
	if len(m) != 4 || m[1][1] != "X" {
		t.Fatalf("merge %q", m)
	}
}

func TestFillMetaVars(t *testing.T) {
	v := map[string]string{"audiolang": "", "basename": "Movie"}
	if got := fillMetaVars("{audiolang} - @Ch", v); got != "@Ch" {
		t.Fatalf("got %q", got)
	}
	if got := fillMetaVars("{basename} {unknown}", v); got != "Movie {unknown}" {
		t.Fatalf("got %q", got)
	}
}

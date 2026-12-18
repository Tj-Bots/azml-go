package downloader

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCleanDirectName(t *testing.T) {
	d := t.TempDir()
	f := filepath.Join(d, "generic_video_#？expires=1&srcIp=2&sig=x.webm")
	_ = os.WriteFile(f, []byte("x"), 0o644)
	got := cleanDirectName(f, "https://vd363.okcdn.ru/?expires=1&srcIp=2&sig=x")
	if !strings.HasPrefix(filepath.Base(got), "okcdn_") || !strings.HasSuffix(got, ".webm") {
		t.Fatal(got)
	}
	if _, err := os.Stat(got); err != nil {
		t.Fatal("not renamed")
	}
	g := filepath.Join(d, "x.mp4")
	_ = os.WriteFile(g, []byte("x"), 0o644)
	if cleanDirectName(g, "https://a.com/v/My%20Film.mp4?token=1") != g {
		t.Fatal("a normal name stays")
	}
	h := filepath.Join(d, "generic_video_#？a=1&b=2.mp4")
	_ = os.WriteFile(h, []byte("x"), 0o644)
	if filepath.Base(cleanDirectName(h, "https://cdn.x.com/files/My%20Film.mp4?token=1&a=2")) != "My Film.mp4" {
		t.Fatal("path name")
	}
}

func TestSniffExt(t *testing.T) {
	d := t.TempDir()
	p := d + "/a.webm"
	os.WriteFile(p, append([]byte{0, 0, 0, 24}, []byte("ftypisom0000")...), 0o644)
	if got := sniffExt(p, ".webm"); got != ".mp4" {
		t.Fatal(got)
	}
}

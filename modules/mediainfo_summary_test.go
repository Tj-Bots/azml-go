package modules

import (
	"strings"
	"testing"
)

func TestMediaSummary(t *testing.T) {
	out := `General
Complete name                            : /tmp/a/sample_media.mkv
Format                                   : Matroska
File size                                : 5.00 MiB
Duration                                 : 23 min 40 s

Video
ID                                       : 1
Format                                   : HEVC
Width                                    : 1 920 pixels
Height                                   : 1 080 pixels
Frame rate                               : 23.976 (24000/1001) FPS
Bit depth                                : 10 bits
HDR format                               : SMPTE ST 2086, HDR10 compatible

Audio #1
Format                                   : AAC LC
Channel(s)                               : 2 channels
Language                                 : Hindi

Audio #2
Format                                   : E-AC-3
Channel(s)                               : 6 channels
Language                                 : Japanese

Text #1
Format                                   : UTF-8
Language                                 : English
`
	msg := mediaInfoMessage("a.mkv", 5<<20, out)
	for _, w := range []string{
		"<b>Name :</b> <code>a.mkv</code>", "<b>Size :</b> 5.00 MB", "<b>Duration :</b> 23 min 40 s", "<b>Format :</b> Matroska",
		"<b>Resolution :</b> 1920x1080", "<b>Codec :</b> HEVC", "<b>Bit Depth :</b> 10bit", "<b>HDR :</b> HDR10",
		"<b>Frame Rate :</b> 23.976 fps", "<blockquote expandable>⌬ <b>Audio 1</b>", "<b>Channels :</b> 2",
		"⌬ <b>Audio 2</b>", "<b>Language :</b> Japanese", "⌬ <b>Subtitle 1</b>",
	} {
		if !strings.Contains(msg, w) {
			t.Fatalf("missing %q in:\n%s", w, msg)
		}
	}
	if strings.Count(msg, "<blockquote") != strings.Count(msg, "</blockquote>") {
		t.Fatal("quotes not balanced")
	}
	ff := mediaInfoMessage("a.mkv", 0, "Input #0, matroska, from 'x':\n  Duration: 00:23:40.00, start: 0.0\n")
	if strings.Contains(ff, "expandable") || !strings.Contains(ff, "Name") {
		t.Fatalf("ffprobe text: %s", ff)
	}
	t.Log("\n" + msg)
}

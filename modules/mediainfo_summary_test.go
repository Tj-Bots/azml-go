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
	var got []string
	for _, r := range mediaSummary(out) {
		got = append(got, r[0]+"="+r[1])
	}
	want := "Duration=23 min 40 s|Format=Matroska|Video=HEVC, 1920x1080, 23.976 fps, 10bit, HDR|Audio=AAC LC 2ch ×2 (Hindi, Japanese)|Subtitles=English"
	if strings.Join(got, "|") != want {
		t.Fatalf("got %s", strings.Join(got, "|"))
	}
	if rows := mediaSummary("Input #0, matroska, from 'x':\n  Duration: 00:23:40.00, start: 0.0\n"); len(rows) != 0 {
		t.Fatalf("ffprobe text: %v", rows)
	}
}

package modules

import (
	"strings"
	"testing"
)

func TestStripMetaArgs(t *testing.T) {
	var pic probeStream
	pic.Index, pic.CodecType, pic.CodecName = 2, "video", "mjpeg"
	pic.Disposition.AttachedPic = 1
	streams := []probeStream{
		{Index: 0, CodecType: "video", CodecName: "h264", Tags: map[string]string{"ARTIST": "x"}},
		{Index: 1, CodecType: "audio", CodecName: "aac", Tags: map[string]string{"language": "hin", "title": "x"}},
		pic,
		{Index: 3, CodecType: "attachment", CodecName: "ttf", Tags: map[string]string{"mimetype": "font/ttf"}},
		{Index: 4, CodecType: "attachment", Tags: map[string]string{"MIMETYPE": "image/jpeg"}},
	}
	got := strings.Join(stripMetaArgs("a.mkv", streams), " ")
	want := "-i a.mkv -map 0:0 -map 0:1 -map 0:3 -map_metadata -1 -map_metadata:s:0 -1 -map_metadata:s:1 -1 -metadata:s:1 language=hin -c copy"
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

package modules

import (
	"strings"
	"testing"
)

func TestYtOpt(t *testing.T) {
	text := `/ytdlleech@bot https://x.com/v?id=1 -opt {"format": "bv*+ba/b", "writethumbnail": True, "writesubtitles": True, "writeautomaticsub": True, "subtitleslangs": ["en"], "postprocessors": [{"key": "FFmpegMetadata", "add_metadata": True}, {"key": "EmbedThumbnail"}]} -doc`
	rest, js := splitYtOpt(text)
	if strings.Contains(rest, "{") || !strings.Contains(rest, "-doc") || !strings.Contains(rest, "https://x.com") {
		t.Fatalf("rest: %q", rest)
	}
	f, args, err := ytOptArgs(js)
	if err != nil || f != "bv*+ba/b" {
		t.Fatal(f, err)
	}
	got := strings.Join(args, " ")
	for _, w := range []string{"--write-thumbnail", "--write-subs", "--write-auto-subs", "--sub-langs en", "--embed-metadata", "--embed-thumbnail"} {
		if !strings.Contains(got, w) {
			t.Errorf("missing %s in %s", w, got)
		}
	}
	if r, j := splitYtOpt("/ytdl https://a.b -opt 720"); j != "" || r == "" {
		t.Error("plain -opt must stay")
	}
}

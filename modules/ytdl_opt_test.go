package modules

import (
	"azml-go/helper/ext"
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

func TestPosterInfoText(t *testing.T) {
	ti := ext.TMDBTitle{ID: 1, MediaType: "tv", Name: "Show <1>", Year: "2008"}
	out := posterInfoText(ti, &ext.TMDBInfo{Score: 89, Status: "Ended", Seasons: 5, Episodes: 62, Runtime: 47, Language: "English", Genres: []string{"Drama", "Crime"}, Overview: "A story."}, "Poster · 1/2", 1000)
	for _, w := range []string{"⌬ <b><u>Show &lt;1&gt; (2008)", "Score:</b> <code>89%", "Seasons:</b>", "5 (62 episodes)", "Drama, Crime", "<blockquote expandable>A story.", "tmdb.org/tv/1"} {
		if !strings.Contains(out, w) {
			t.Errorf("missing %q in %s", w, out)
		}
	}
	if o := posterInfoText(ti, nil, "x", 1000); strings.Contains(o, "Score") || strings.Contains(o, "Synopsis") {
		t.Error(o)
	}
}

func TestPosterInfoTextLongOverview(t *testing.T) {
	ti := ext.TMDBTitle{ID: 1, MediaType: "movie", Name: "X", Year: "2020"}
	long := strings.Repeat("word ", 400)
	if o := posterInfoText(ti, &ext.TMDBInfo{Overview: long}, "Poster", 3500); strings.Count(o, "word") != 400 {
		t.Error("the whole synopsis must be kept in a message")
	}
	if o := posterInfoText(ti, &ext.TMDBInfo{Overview: long}, "Poster", 1000); len(o) > 1000 || !strings.Contains(o, "…") {
		t.Errorf("caption too long: %d", len(o))
	}
}

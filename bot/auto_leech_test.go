package bot

import "testing"

func TestCaptionName(t *testing.T) {
	cases := [][3]string{
		{"Gotham S01E01 1080p\n@channel join", "x.mkv", "Gotham S01E01 1080p.mkv"},
		{"My: Movie?.mkv", "a.mkv", "My Movie.mkv"},
		{"   ", "a.mkv", ""},
		{"Clip", "", "Clip"},
		{".mkv", "a.mp4", ".mkv.mp4"},
		{"בדיקה אינדקס.mkv", "video.mp4", "בדיקה אינדקס.mkv"},
		{"Movie Vol. 1.5", "a.mkv", "Movie Vol. 1.5.mkv"},
		{"Mr. Robot", "a.mp4", "Mr. Robot.mp4"},
	}
	for _, c := range cases {
		if got := captionName(c[0], c[1]); got != c[2] {
			t.Errorf("captionName(%q, %q) = %q, want %q", c[0], c[1], got, c[2])
		}
	}
}

func TestAutoLeechYtdl(t *testing.T) {
	for l, want := range map[string]bool{
		"https://www.youtube.com/watch?v=x": true, "https://youtu.be/x": true, "https://m.facebook.com/v": true,
		"https://example.com/youtube.com.mkv": false, "https://box.com/f.mkv": false, "magnet:?xt=1": false,
	} {
		if isYtdlSite(l) != want {
			t.Errorf("isYtdlSite(%q) != %v", l, want)
		}
	}
	if got := ytdlFlags("-vt -d -ss 6 -meta x -sp 1GB"); got != "-d -ss 6" {
		t.Errorf("ytdlFlags = %q", got)
	}
}

func TestMessageFlags(t *testing.T) {
	for in, want := range map[string]string{
		"https://gdflix.dev/file/x -e":       "-e",
		"-z -ss 3 https://a.com/f":           "-z -ss 3",
		"https://a.com/f":                    "",
		"check this https://a.com/f movie":   "",
		"-e":                                 "-e",
		"My Movie 2024":                      "",
		"- x":                                "",
		"https://a.com/1 https://a.com/2 -e": "-e",
	} {
		if got := messageFlags(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

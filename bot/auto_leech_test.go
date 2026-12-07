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

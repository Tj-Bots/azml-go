package bot

import "testing"

func TestCaptionName(t *testing.T) {
	cases := [][3]string{
		{"Gotham S01E01 1080p\n@channel join", "x.mkv", "Gotham S01E01 1080p.mkv"},
		{"My: Movie?.mkv", "a.mkv", "My Movie.mkv"},
		{"   ", "a.mkv", ""},
		{"Clip", "", "Clip"},
	}
	for _, c := range cases {
		if got := captionName(c[0], c[1]); got != c[2] {
			t.Errorf("captionName(%q, %q) = %q, want %q", c[0], c[1], got, c[2])
		}
	}
}

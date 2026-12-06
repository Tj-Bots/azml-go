package downloader

import "testing"

func TestYtETA(t *testing.T) {
	for in, want := range map[string]string{"94:04": "1h 34m 4s", "00:05": "5s", "01:02:03": "1h 2m 3s", "Unknown": "-", "NA": "-"} {
		if got := ytETA(in); got != want {
			t.Errorf("%s: %s want %s", in, got, want)
		}
	}
}

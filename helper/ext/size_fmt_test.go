package ext

import "testing"

func TestReadableSize1000(t *testing.T) {
	for in, want := range map[int64]string{
		1061662310:  "0.99 GB",
		500 << 20:   "500.00 MB",
		1000 * 1024: "0.98 MB",
		999 * 1024:  "999.00 KB",
		5 << 30:     "5.00 GB",
		1023:        "1023 B",
	} {
		if got := GetReadableFileSize(in); got != want {
			t.Errorf("%d: %s, want %s", in, got, want)
		}
	}
}

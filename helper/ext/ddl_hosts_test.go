package ext

import "testing"

func TestIsHostDDL(t *testing.T) {
	for l, want := range map[string]bool{
		"https://gdflix.vip/file/kqYgiIqnnUxzgwK":         true,
		"https://new10.gdflix.io/file/kqYgiIqnnUxzgwK":    true,
		"https://hubcloud.mov/drive/uvv4zezzundszu1":      true,
		"https://www.hubcloud.one/video/abc123":           true,
		"https://hubdrive.blog/file/1875825699":           true,
		"https://driveseed.org/file/XM2JaeoRjssaM44Hiwt4": true,
		"https://driveleech.net/file/abc":                 true,
		"https://example.com/file/abc":                    false,
		"https://gdflix.vip/login":                        false,
	} {
		if got := IsHostDDL(l); got != want {
			t.Errorf("%s: got %v", l, got)
		}
	}
}

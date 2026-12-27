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
		"https://hubcloud.mov/box/opddtws4xce5lt4":        true,
		"https://gdflix.vip/login":                        false,
	} {
		if got := IsHostDDL(l); got != want {
			t.Errorf("%s: got %v", l, got)
		}
	}
}

func TestGDFlixR2(t *testing.T) {
	page := `<!-- <a href="https://fastcdn-dl.pages.dev/?url=https%3A%2F%2Fpub-abc.r2.dev%2Ffile1%3Ftoken%3D1" target="_blank" -->
<a href="https://pub-abc.r2.dev/file1?token=1" target="_blank" class="btn"><b> CLOUD DOWNLOAD [R2]</b></a>
<a href="/cloud/1/kYU">FAST CLOUD</a>`
	if got := gdflixR2(page, "https://new12.gdflix.io/file/kYU"); got != "https://pub-abc.r2.dev/file1?token=1" {
		t.Fatal(got)
	}
	only := `<a href="https://fastcdn-dl.pages.dev/?url=https%3A%2F%2Fpub-abc.r2.dev%2Ffile1%3Ftoken%3D1">x</a>`
	if got := gdflixR2(only, "https://new12.gdflix.io/file/kYU"); got != "https://pub-abc.r2.dev/file1?token=1" {
		t.Fatal(got)
	}
	if got := gdflixR2(`<a href="/cloud/1/kYU">FAST CLOUD</a>`, "https://new12.gdflix.io/file/kYU"); got != "" {
		t.Fatal(got)
	}
}

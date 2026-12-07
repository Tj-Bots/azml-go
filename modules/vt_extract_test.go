package modules

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestExtractSingleFile(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}
	dir := t.TempDir()
	srt := filepath.Join(dir, "s.srt")
	_ = os.WriteFile(srt, []byte("1\n00:00:00,000 --> 00:00:01,000\nhi\n"), 0o644)
	v := filepath.Join(dir, "Show.S01E01.mkv")
	if out, err := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc=duration=1:size=64x64:rate=5",
		"-f", "lavfi", "-i", "sine=duration=1", "-i", srt, "-map", "0", "-map", "1", "-map", "2", "-c:v", "libx264", "-c:a", "aac",
		"-metadata:s:a:0", "language=fas", v).CombinedOutput(); err != nil {
		t.Skipf("ffmpeg: %s", out)
	}
	got := vtExtractStreams(v, "all")
	if got != filepath.Join(dir, "Show.S01E01") {
		t.Fatalf("path %s", got)
	}
	if _, err := os.Stat(v); err == nil {
		t.Fatal("the video is still there")
	}
	files, _ := os.ReadDir(got)
	if len(files) != 3 {
		var n []string
		for _, f := range files {
			n = append(n, f.Name())
		}
		t.Fatalf("files %v", n)
	}
}

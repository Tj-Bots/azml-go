package ext

import (
	"context"
	"log"
	"os/exec"
	"strings"
	"time"
)

// yt-dlp (tjdl) must be the newest: YouTube changes often and an old one stops downloading
// ("Requested format is not available", "Sign in to confirm"...). The Docker image has the
// newest of its build day; this updates it in place at start and then every 6 hours.

// StartYtdlpUpdater runs the update now and every 6 hours, in the background.
func StartYtdlpUpdater() {
	go func() {
		for {
			UpdateYtdlp()
			time.Sleep(6 * time.Hour)
		}
	}()
}

// UpdateYtdlp: tjdl -U (yt-dlp's own update to its latest release).
func UpdateYtdlp() {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, YtdlBin(), "-U").CombinedOutput()
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	last := strings.TrimSpace(lines[len(lines)-1])
	if err != nil {
		log.Printf("[tjdl] Update failed: %v %s", err, last)
		return
	}
	log.Printf("[tjdl] %s", last)
}

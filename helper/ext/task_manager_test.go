package ext

import (
	"strings"
	"testing"

	"azml-go/types"
)

func TestBuildStatusMessageUsesLeechStatusLayout(t *testing.T) {
	task := NewUnifiedTask("8861026839_ccb0ca", "Resident.Evil.2026.1080p.AMZN.WEB-DL.Hindi-English.DDP5.1.H.264-KyoGo-4kHdHub.mkv", 10*1024*1024*1024, -100123, 8861026839, 1, nil)
	task.SetStatusDisplay("xyzasa44", "User", "#leech")
	task.SetProgress(3*1024*1024*1024, 10*1024*1024*1024, 69.7*1024*1024, "30s")
	taskManager := &TaskManager{tasks: map[string]types.DownloadTask{task.GID(): task}}

	message, buttons := taskManager.BuildStatusMessage(1)
	for _, expected := range []string{
		"<b>╭</b> <b>Name:</b> <code>Resident.Evil",
		"[⬤⬤⬤◔○○○○○○○○]",
		"Status:</b> <i>Downloading</i>",
		"Processed:</b> 3.00 GB of 10.00 GB",
		"ETA:</b> 30s",
		"Engine:</b> Aria2c",
		"User:</b> <code>@xyzasa44</code>",
		"Mode:</b> #leech",
		"/c_8861026839_ccb0ca",
		"⌬ <b><i>Bot Stats</i></b>\n<blockquote><b>╭</b> <b>Active Tasks:</b> 1",
		"<b>Ram:</b>",
		"<b>Cpu:</b>",
		"<b>Uptime:</b>",
		"<b>DL:</b>",
		"<b>Ul:</b>",
		"</blockquote>",
	} {
		if !strings.Contains(message, expected) {
			t.Errorf("status message does not contain %q:\n%s", expected, message)
		}
	}
	if buttons == nil {
		t.Fatal("expected a refresh button")
	}
}

func TestBuildStatusMessageEscapesTaskName(t *testing.T) {
	task := NewUnifiedTask("safe-name", "video<&>.mkv", 1024, -100123, 12, 1, nil)
	task.SetStatusDisplay("", "User & Name", "#leech")
	taskManager := &TaskManager{tasks: map[string]types.DownloadTask{task.GID(): task}}

	message, _ := taskManager.BuildStatusMessage(1)
	if !strings.Contains(message, "video-&amp;-.mkv") {
		t.Fatalf("expected escaped task name in status message, got:\n%s", message)
	}
	if !strings.Contains(message, "User &amp; Name") {
		t.Fatalf("expected escaped sender name in status message, got:\n%s", message)
	}
}

func TestNewTaskGIDShort(t *testing.T) {
	g := NewTaskGID()
	if len(g) != 6 || strings.Contains(g, "_") {
		t.Fatalf("expected 6 hex chars without user id, got %q", g)
	}
}

func TestCommandMessageLink(t *testing.T) {
	u := NewUnifiedTask("abc123", "f.mkv", 1, -1001234567890, 5, 1, nil)
	u.SetCommandMessage(-1001234567890, 42)
	if got := u.StatusCommandLink(); got != "https://t.me/c/1234567890/42" {
		t.Fatalf("link: %q", got)
	}
	p := NewUnifiedTask("p1", "f.mkv", 1, 123456, 5, 1, nil)
	p.SetCommandMessage(123456, 42)
	if p.StatusCommandLink() != "" {
		t.Fatal("a private chat has no link")
	}
}

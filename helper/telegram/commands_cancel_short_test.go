package telegram

import "testing"

func TestShortCancelCommand(t *testing.T) {
	old := BotCommands.Cancel
	defer func() { BotCommands.Cancel = old }()
	BotCommands.Cancel = []string{"cancel", "c", "del"}
	for text, want := range map[string]string{
		"/c_8877b9":      "8877b9",
		"/cancel_8877b9": "8877b9",
	} {
		ok, gid := MatchCancelCommand(text)
		if !ok || gid != want {
			t.Errorf("%s: got %v %q", text, ok, gid)
		}
	}
}

package telegram

import (
	"testing"

	"azml-go/config"
)

func TestButtonText(t *testing.T) {
	cfg := config.Get()
	sc, ic := cfg.SmallCapsButtons, cfg.ButtonIcons
	defer func() { cfg.SmallCapsButtons, cfg.ButtonIcons = sc, ic }()
	cfg.SmallCapsButtons, cfg.ButtonIcons = false, false
	if buttonText("View in Bot PM") != "View in Bot PM" || buttonText("Back") != "Back" {
		t.Fatal("normal")
	}
	cfg.ButtonIcons = true
	if buttonText("Back") != "◀️" || buttonText("Close") != "❌" || buttonText("Cancel") != "Cancel" {
		t.Fatal("icons")
	}
	cfg.SmallCapsButtons, cfg.ButtonIcons = true, false
	if buttonText("Back") != ToSmallCaps("Back") {
		t.Fatal("small caps")
	}
}

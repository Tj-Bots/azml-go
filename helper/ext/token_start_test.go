package ext

import (
	"encoding/base64"
	"strings"
	"testing"

	"azml-go/config"
	"azml-go/types"
)

func TestTokenStart(t *testing.T) {
	cfg := config.Get()
	old := cfg.TokenTimeout
	cfg.TokenTimeout = 3600
	defer func() { cfg.TokenTimeout = old }()
	oldDB := DB
	DB = &DatabaseManager{localFile: t.TempDir() + "/users.json"}
	defer func() { DB = oldDB }()
	um := types.NewSafeUserMap()
	u := um.GetOrCreate(5)
	u.Token = "abc"
	link := base64.RawURLEncoding.EncodeToString([]byte("abc&&5"))
	if ok, text, tok := TokenStart(link, 6, um); !ok || tok != "" || !strings.Contains(text, "not yours") {
		t.Fatalf("other user: %v %q", ok, text)
	}
	ok, text, tok := TokenStart(link, 5, um)
	if !ok || tok != "abc" || !strings.Contains(text, "Generated Temporary Login Token") {
		t.Fatalf("own: %v %q %q", ok, text, tok)
	}
	if !ActivateToken("abc", 5, um) || ActivateToken("abc", 5, um) {
		t.Fatal("activate twice")
	}
	if ok, text, _ := TokenStart(link, 5, um); !ok || !strings.Contains(text, "already used") {
		t.Fatalf("used: %q", text)
	}
	if ok, _, _ := TokenStart("pm", 5, um); ok {
		t.Fatal("pm is not a token")
	}
}

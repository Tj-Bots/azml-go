package web

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"testing"
	"time"

	"azml-go/config"
)

func signInit(token string, vals url.Values) string {
	var parts []string
	for k, v := range vals {
		parts = append(parts, k+"="+v[0])
	}
	sort.Strings(parts)
	m := hmac.New(sha256.New, []byte("WebAppData"))
	m.Write([]byte(token))
	m2 := hmac.New(sha256.New, m.Sum(nil))
	m2.Write([]byte(strings.Join(parts, "\n")))
	vals.Set("hash", hex.EncodeToString(m2.Sum(nil)))
	return vals.Encode()
}

func TestValidInitData(t *testing.T) {
	cfg := config.Get()
	oldTok, oldOwner := cfg.BotToken, cfg.OwnerID
	defer func() { cfg.BotToken, cfg.OwnerID = oldTok, oldOwner }()
	cfg.BotToken, cfg.OwnerID = "123:ABC", 777
	now := fmt.Sprint(time.Now().Unix())
	mk := func(uid int, auth string) string {
		return signInit("123:ABC", url.Values{"auth_date": {auth}, "user": {fmt.Sprintf(`{"id":%d}`, uid)}})
	}
	if !validInitData(mk(777, now)) {
		t.Fatal("the owner must pass")
	}
	if validInitData(mk(778, now)) {
		t.Fatal("another user must fail")
	}
	if validInitData(mk(777, fmt.Sprint(time.Now().Add(-7*time.Hour).Unix()))) {
		t.Fatal("old initData must fail")
	}
	if validInitData(mk(777, now) + "x") {
		t.Fatal("a changed hash must fail")
	}
	if validInitData("") || validInitData("user=%7B%22id%22%3A777%7D") {
		t.Fatal("unsigned must fail")
	}
	cfg.BotToken = "123:OTHER"
	if validInitData(mk(777, now)) {
		t.Fatal("another bot token must fail")
	}
}

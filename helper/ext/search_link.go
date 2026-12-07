package ext

import (
	"crypto/rand"
	"encoding/hex"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"azml-go/helper/telegram"
)

// SearchMagnet: the magnet of a result, with its name and public trackers.
func SearchMagnet(hash, name string) string {
	m := "magnet:?xt=urn:btih:" + hash
	if name != "" {
		m += "&dn=" + url.QueryEscape(name)
	}
	for _, tr := range []string{
		"udp://tracker.opentrackr.org:1337/announce", "udp://open.stealth.si:80/announce",
		"udp://tracker.torrent.eu.org:451/announce", "udp://exodus.desync.com:6969/announce",
	} {
		m += "&tr=" + url.QueryEscape(tr)
	}
	return m
}

// SearchHit: one result of /search, as the "Leech with Bot" link of the page starts it.
type SearchHit struct{ Hash, Name string }

type searchSession struct {
	chatID int64 // where /search was sent: the leech starts there (a group too, not the PM)
	msgID  int   // the /search message: the leech answers it
	hits   []SearchHit
	at     time.Time
}

var (
	searchMu       sync.Mutex
	searchSessions = map[string]*searchSession{}
)

const searchTTL = 24 * time.Hour

// NewSearchSession keeps the results of a /search (24 hours, in memory) and gives its token.
func NewSearchSession(chatID int64, msgID int, hits []SearchHit) string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	token := hex.EncodeToString(b)
	searchMu.Lock()
	defer searchMu.Unlock()
	for k, s := range searchSessions {
		if time.Since(s.at) > searchTTL {
			delete(searchSessions, k)
		}
	}
	searchSessions[token] = &searchSession{chatID: chatID, msgID: msgID, hits: hits, at: time.Now()}
	return token
}

// SearchStartLink: the "Leech with Bot" link of result idx.
func SearchStartLink(bot, token string, idx int) string {
	return "https://t.me/" + bot + "?start=tor_" + token + "_" + strconv.Itoa(idx)
}

// SearchStartResult: what "/start tor_..." asks for.
type SearchStartResult struct {
	Found   bool   // a /search link
	Expired bool   // its search is gone (24 hours, or a restart)
	ChatID  int64  // 0: the PM of whoever tapped it (the old links of the hash)
	MsgID   int    // the /search message
	Magnet  string // what to leech
}

var (
	searchStartRe     = regexp.MustCompile(`(?i)^tor_([0-9a-f]{8})_(\d{1,3})$`)
	searchStartHashRe = regexp.MustCompile(`(?i)^tor_([0-9a-f]{40})$`)
)

// SearchStart: "/start tor_<token>_<n>" (the "Leech with Bot" link of /search) → the result.
func SearchStart(text string) SearchStartResult {
	f := strings.Fields(text)
	if len(f) != 2 || !telegram.MatchCommand(f[0], telegram.BotCommands.Start) {
		return SearchStartResult{}
	}
	if m := searchStartHashRe.FindStringSubmatch(f[1]); m != nil { // the first pages: only the hash
		return SearchStartResult{Found: true, Magnet: SearchMagnet(strings.ToLower(m[1]), "")}
	}
	m := searchStartRe.FindStringSubmatch(f[1])
	if m == nil {
		return SearchStartResult{}
	}
	idx, _ := strconv.Atoi(m[2])
	searchMu.Lock()
	s := searchSessions[strings.ToLower(m[1])]
	searchMu.Unlock()
	if s == nil || time.Since(s.at) > searchTTL || idx < 0 || idx >= len(s.hits) {
		return SearchStartResult{Found: true, Expired: true}
	}
	h := s.hits[idx]
	return SearchStartResult{Found: true, ChatID: s.chatID, MsgID: s.msgID, Magnet: SearchMagnet(h.Hash, h.Name)}
}

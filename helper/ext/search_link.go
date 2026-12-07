package ext

import (
	"net/url"
	"regexp"
	"strings"

	"azml-go/helper/telegram"
)

// SearchMagnet: the magnet of a result, with public trackers (TorBox / aria2 find the name by itself).
func SearchMagnet(hash string) string {
	m := "magnet:?xt=urn:btih:" + hash
	for _, tr := range []string{
		"udp://tracker.opentrackr.org:1337/announce", "udp://open.stealth.si:80/announce",
		"udp://tracker.torrent.eu.org:451/announce", "udp://exodus.desync.com:6969/announce",
	} {
		m += "&tr=" + url.QueryEscape(tr)
	}
	return m
}

var searchStartRe = regexp.MustCompile(`(?i)^tor_([0-9a-f]{40})$`)

// SearchStartMagnet: "/start tor_<hash>" (the "Leech with Bot" link of /search) → its magnet.
func SearchStartMagnet(text string) string {
	f := strings.Fields(text)
	if len(f) != 2 || !telegram.MatchCommand(f[0], telegram.BotCommands.Start) {
		return ""
	}
	if m := searchStartRe.FindStringSubmatch(f[1]); m != nil {
		return SearchMagnet(strings.ToLower(m[1]))
	}
	return ""
}

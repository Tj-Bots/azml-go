package ext

import (
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

var (
	mixdropRe   = regexp.MustCompile(`(?i)^https?://(?:www\.)?(?:mixdrop|mxdrop|m1xdrop|mixdrp)[a-z0-9]*\.[a-z.]+/(?:f|e)/([a-z0-9]+)`)
	packedRe    = regexp.MustCompile(`}\('(.*)',(\d+),(\d+),'([^']*)'\.split\('\|'\)`)
	wordRe      = regexp.MustCompile(`\b\w+\b`)
	mdWurlRe    = regexp.MustCompile(`MDCore\.wurl\s*=\s*"([^"]+)"`)
	mdNotFoundT = "/imgs/illustration-notfound.png"
)

// unpackJS: Dean Edwards' P.A.C.K.E.R. (eval(function(p,a,c,k,e,d)...)).
func unpackJS(page string) (string, bool) {
	m := packedRe.FindStringSubmatch(page)
	if m == nil {
		return "", false
	}
	p := strings.ReplaceAll(m[1], `\'`, `'`)
	base, _ := strconv.Atoi(m[2])
	words := strings.Split(m[4], "|")
	const digits = "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"
	val := func(w string) int {
		n := 0
		for _, ch := range w {
			i := strings.IndexRune(digits, ch)
			if i < 0 || i >= base {
				return -1
			}
			n = n*base + i
		}
		return n
	}
	return wordRe.ReplaceAllStringFunc(p, func(w string) string {
		if i := val(w); i >= 0 && i < len(words) && words[i] != "" {
			return words[i]
		}
		return w
	}), true
}

// extractMixdrop: mixdrop.*/f/<id> → its embed page → the packed MDCore.wurl (the file itself).
func extractMixdrop(link string) (string, error) {
	m := mixdropRe.FindStringSubmatch(link)
	if m == nil {
		return link, nil
	}
	resp, page, err := hostGet(strings.Replace(link, "/e/", "/f/", 1), "", true)
	if err != nil {
		return "", fmt.Errorf("mixdrop: %v", err)
	}
	if strings.Contains(page, mdNotFoundT) || resp.StatusCode == 404 {
		return "", fmt.Errorf("mixdrop: the file was not found (deleted?)")
	}
	host := resp.Request.URL.Scheme + "://" + resp.Request.URL.Host
	embed := host + "/e/" + m[1]
	_, epage, err := hostGet(embed, resp.Request.URL.String(), true)
	if err != nil {
		return "", fmt.Errorf("mixdrop: %v", err)
	}
	js, ok := unpackJS(epage)
	w := mdWurlRe.FindStringSubmatch(js)
	if !ok || w == nil {
		return "", fmt.Errorf("mixdrop: the file link was not found on the page")
	}
	direct := w[1]
	if strings.HasPrefix(direct, "//") {
		direct = "https:" + direct
	}
	if _, err := url.Parse(direct); err != nil {
		return "", fmt.Errorf("mixdrop: bad link")
	}
	return direct, nil
}

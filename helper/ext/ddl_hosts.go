package ext

import (
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// GDFlix (gdflix.*/file/...), HubCloud (hubcloud.*/drive/..., /video/... or /box/...) and HubDrive
// (hubdrive.*/file/...), DriveSeed / DriveLeech (*/file/...), any domain or subdomain

const hostUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0 Safari/537.36"

var (
	gdflixLinkRe   = regexp.MustCompile(`(?i)^https?://(?:[a-z0-9-]+\.)*gdflix\.[a-z.]+/file/[a-z0-9]+`)
	hubcloudLinkRe = regexp.MustCompile(`(?i)^https?://(?:[a-z0-9-]+\.)*hubcloud\.[a-z.]+/(?:drive|video|box)/[a-z0-9]+`)
	driveseedRe    = regexp.MustCompile(`(?i)^(https?://(?:[a-z0-9-]+\.)*(?:driveseed|driveleech)\.[a-z.]+)/(?:file|zfile|wfile)/([a-z0-9]+)`)
	hubdriveLinkRe = regexp.MustCompile(`(?i)^https?://(?:[a-z0-9-]+\.)*hubdrive\.[a-z.]+/file/[a-z0-9]+`)
	hrefRe         = regexp.MustCompile(`(?i)href\s*=\s*["']([^"']+)["']`)
	hubVarURLRe    = regexp.MustCompile(`var\s+url\s*=\s*'([^']+)'`)
)

// IsHostDDL says if the link is from a host whose download link the bot finds by itself
func IsHostDDL(link string) bool {
	return gdflixLinkRe.MatchString(link) || hubcloudLinkRe.MatchString(link) || hubdriveLinkRe.MatchString(link) ||
		driveseedRe.MatchString(link) || mixdropRe.MatchString(link)
}

func hostGet(link, referer string, follow bool) (*http.Response, string, error) {
	c := &http.Client{Timeout: 25 * time.Second}
	if !follow {
		c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	}
	req, err := http.NewRequest("GET", link, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", hostUA)
	if referer != "" {
		req.Header.Set("Referer", referer)
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	return resp, string(b), nil
}

// pageLinks gives the href links of a page (absolute, unescaped)
func pageLinks(page, base string) []string {
	bu, _ := url.Parse(base)
	var out []string
	for _, m := range hrefRe.FindAllStringSubmatch(page, -1) {
		l := html.UnescapeString(m[1])
		if bu != nil {
			if u, err := bu.Parse(l); err == nil {
				l = u.String()
			}
		}
		out = append(out, l)
	}
	return out
}

// queryParam gives a query value of a link, "" if none
func queryParam(link, key string) string {
	u, err := url.Parse(link)
	if err != nil {
		return ""
	}
	return u.Query().Get(key)
}

// redirectTo gives where a link redirects to (one step), "" if it does not
func redirectTo(link, referer string) string {
	resp, _, err := hostGet(link, referer, false)
	if err != nil || resp.StatusCode < 300 || resp.StatusCode >= 400 {
		return ""
	}
	loc := resp.Header.Get("Location")
	if u, err := resp.Request.URL.Parse(loc); err == nil {
		return u.String()
	}
	return loc
}

// gdflixR2: the "CLOUD DOWNLOAD [R2]" link of a GDFlix page: a pub-*.r2.dev link, or the same
// link inside a "...pages.dev/?url=" wrapper. "" if the page has none.
func gdflixR2(page, base string) string {
	isR2 := func(l string) bool {
		u, err := url.Parse(l)
		return err == nil && (u.Scheme == "https" || u.Scheme == "http") && strings.HasSuffix(strings.ToLower(u.Hostname()), ".r2.dev")
	}
	wrapped := ""
	for _, l := range pageLinks(page, base) {
		if isR2(l) {
			return l
		}
		if in := queryParam(l, "url"); wrapped == "" && isR2(in) {
			wrapped = in
		}
	}
	return wrapped
}

// extractGDFlix: the R2 link, else FAST CLOUD (supports parts), else the "Instant DL" button (a Google download link)
func extractGDFlix(link string) (string, error) {
	resp, page, err := hostGet(link, "", true)
	if err != nil {
		return "", err
	}
	base := resp.Request.URL.String()
	// CLOUD DOWNLOAD [R2] first: a direct Cloudflare R2 link on the page itself (supports parts)
	if d := gdflixR2(page, base); d != "" {
		return d, nil
	}
	// FAST CLOUD: a page with a direct link that supports parts (fast with aria2), not on every file
	for _, l := range pageLinks(page, base) {
		if !strings.Contains(l, "/cloud/") {
			continue
		}
		cresp, cpage, err := hostGet(l, base, true)
		if err != nil {
			continue
		}
		cbase := cresp.Request.URL.String()
		for _, d := range pageLinks(cpage, cbase) {
			if u, err := url.Parse(d); err == nil && u.Host != "" && u.Host != cresp.Request.URL.Host &&
				strings.Contains(u.RawQuery, "bytes=") {
				return d, nil
			}
		}
	}
	// Instant DL: a Google link, one connection only
	for _, l := range pageLinks(page, base) {
		if !strings.Contains(l, "instadl") && !strings.Contains(l, "busycdn") {
			continue
		}
		loc := redirectTo(l, base)
		if g := queryParam(loc, "url"); strings.HasPrefix(g, "http") {
			return g, nil
		}
		if loc != "" && !strings.Contains(loc, ".pages.dev") {
			return loc, nil
		}
	}
	return "", fmt.Errorf("GDFlix: no free download server for this file (R2 / Fast Cloud / Instant DL)")
}

// extractHubCloud: the FSL Server (Cloudflare R2, fast, supports parts), else the Google server
// (gpdl), else PixelDrain
func extractHubCloud(link string) (string, error) {
	resp, page, err := hostGet(link, "", true)
	if err != nil {
		return "", err
	}
	base := resp.Request.URL.String()
	gen := ""
	if m := hubVarURLRe.FindStringSubmatch(page); m != nil {
		gen = html.UnescapeString(m[1])
	} else {
		for _, l := range pageLinks(page, base) {
			if strings.Contains(l, "hubcloud.php") {
				gen = l
				break
			}
		}
		if gen == "" { // /box/ pages: the same link with a token (?t=...)
			for _, l := range pageLinks(page, base) {
				if u, err := url.Parse(l); err == nil && u.Query().Get("t") != "" && u.Path == resp.Request.URL.Path {
					gen = l
					break
				}
			}
		}
	}
	if gen == "" {
		return "", fmt.Errorf("HubCloud: no download page for this file")
	}
	resp2, page2, err := hostGet(gen, base, true)
	if err != nil {
		return "", err
	}
	links := pageLinks(page2, resp2.Request.URL.String())
	for _, l := range links { // FSL
		if strings.Contains(l, ".r2.cloudflarestorage.com/") || strings.Contains(l, ".r2.dev/") {
			return l, nil
		}
	}
	for _, l := range links { // Google server: gpdl -> workers -> ?link=<google>
		if !strings.Contains(l, "gpdl.") {
			continue
		}
		cur := l
		for i := 0; i < 4 && cur != ""; i++ {
			if g := queryParam(cur, "link"); strings.HasPrefix(g, "http") {
				return g, nil
			}
			if strings.Contains(cur, "googleusercontent.com") {
				return cur, nil
			}
			cur = redirectTo(cur, base)
		}
	}
	for _, l := range links { // PixelDrain
		if m := pixelDrainReg.FindStringSubmatch(l); len(m) == 3 {
			return fmt.Sprintf("https://pixeldrain.com/api/file/%s?download", m[2]), nil
		}
	}
	return "", fmt.Errorf("HubCloud: no download server works for this file")
}

// extractHubDrive: its own Direct needs a login, so through its HubCloud Server
func extractHubDrive(link string) (string, error) {
	resp, page, err := hostGet(link, "", true)
	if err != nil {
		return "", err
	}
	for _, l := range pageLinks(page, resp.Request.URL.String()) {
		if hubcloudLinkRe.MatchString(l) {
			return extractHubCloud(l)
		}
	}
	return "", fmt.Errorf("HubDrive: no HubCloud Server for this file")
}

// extractDriveSeed: the "Resume Worker Bot" server (/wfile/<id>?type=1, then type=2): a workers.dev
// link that supports parts. No login needed. Each request gives another worker and some of them are
// dead (Google Drive quota per minute, error 1101), so each one is checked and it tries again.
func extractDriveSeed(link string) (string, error) {
	m := driveseedRe.FindStringSubmatch(link)
	if m == nil {
		return "", fmt.Errorf("DriveSeed: bad link")
	}
	base, id := m[1], m[2]
	for try := 0; try < 10; try++ {
		if try > 0 {
			time.Sleep(2 * time.Second) // a dead worker is Google Drive's quota per minute
		}
		t := "1"
		if try%4 == 3 {
			t = "2"
		}
		resp, page, err := hostGet(base+"/wfile/"+id+"?type="+t, base+"/file/"+id, true)
		if err != nil {
			continue
		}
		for _, l := range pageLinks(page, resp.Request.URL.String()) {
			if u, err := url.Parse(l); err == nil && strings.HasSuffix(u.Hostname(), ".workers.dev") {
				if fileLinkWorks(l) {
					return l, nil
				}
				break
			}
		}
	}
	return "", fmt.Errorf("DriveSeed: no working Worker server for this file, try again later")
}

// fileLinkWorks: the link gives the file (200/206, not a page or an error)
func fileLinkWorks(link string) bool {
	c := &http.Client{Timeout: 20 * time.Second}
	req, err := http.NewRequest("GET", link, nil)
	if err != nil {
		return false
	}
	req.Header.Set("User-Agent", hostUA)
	req.Header.Set("Range", "bytes=0-0")
	resp, err := c.Do(req)
	if err != nil {
		return false
	}
	resp.Body.Close()
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	return (resp.StatusCode == 200 || resp.StatusCode == 206) && !strings.HasPrefix(ct, "text/") &&
		!strings.Contains(ct, "json")
}

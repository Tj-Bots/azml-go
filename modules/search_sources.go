package modules

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"azml-go/helper/ext"
)

// More public search sources (JSON, no key): Torrents-CSV, Knaben (an aggregator of many sites),
// SolidTorrents; and NZB through TorBox's Usenet search (needs a TorBox key).

type searchSource struct {
	Key, Name string
	Fn        func(context.Context, string) []torResult
}

var torrentSources = []searchSource{
	{"tpb", "PirateBay", searchPirateBay},
	{"nyaa", "Nyaa", searchNyaa},
	{"lime", "LimeTorrents", searchLime},
	{"csv", "Torrents-CSV", searchTorrentsCSV},
	{"knaben", "Knaben", searchKnaben},
	{"solid", "SolidTorrents", searchSolid},
}

func searchTorrentsCSV(ctx context.Context, q string) []torResult {
	body, err := searchGet(ctx, "https://torrents-csv.com/service/search?size=50&q="+url.QueryEscape(q))
	if err != nil {
		return nil
	}
	var r struct {
		Torrents []struct {
			Hash     string `json:"infohash"`
			Name     string `json:"name"`
			Size     int64  `json:"size_bytes"`
			Seeders  int    `json:"seeders"`
			Leechers int    `json:"leechers"`
		} `json:"torrents"`
	}
	if json.Unmarshal(body, &r) != nil {
		return nil
	}
	var out []torResult
	for _, t := range r.Torrents {
		if len(t.Hash) == 40 && t.Name != "" {
			out = append(out, torResult{Name: t.Name, Size: ext.GetReadableFileSize(t.Size), Hash: strings.ToLower(t.Hash),
				InfoURL: "https://torrents-csv.com/search/" + url.PathEscape(t.Name), Source: "Torrents-CSV", Seeders: t.Seeders, Leechers: t.Leechers})
		}
	}
	return out
}

func searchKnaben(ctx context.Context, q string) []torResult {
	payload, _ := json.Marshal(map[string]interface{}{"query": q, "size": 50, "from": 0,
		"order_by": "seeders", "order_direction": "desc", "hide_unsafe": true})
	req, err := http.NewRequestWithContext(ctx, "POST", "https://api.knaben.org/v1", bytes.NewReader(payload))
	if err != nil {
		return nil
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := searchClient.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	var r struct {
		Hits []struct {
			Hash    string `json:"hash"`
			Title   string `json:"title"`
			Bytes   int64  `json:"bytes"`
			Seeders int    `json:"seeders"`
			Peers   int    `json:"peers"`
			Details string `json:"details"`
			Tracker string `json:"tracker"`
		} `json:"hits"`
	}
	if resp.StatusCode != 200 || json.NewDecoder(resp.Body).Decode(&r) != nil {
		return nil
	}
	var out []torResult
	for _, h := range r.Hits {
		if len(h.Hash) != 40 || h.Title == "" {
			continue
		}
		info := h.Details
		if !strings.HasPrefix(info, "http") {
			info = "https://knaben.org/search/" + url.PathEscape(q) + "/0/1/seeders"
		}
		src := "Knaben"
		if h.Tracker != "" {
			src += " (" + h.Tracker + ")"
		}
		out = append(out, torResult{Name: h.Title, Size: ext.GetReadableFileSize(h.Bytes), Hash: strings.ToLower(h.Hash),
			InfoURL: info, Source: src, Seeders: h.Seeders, Leechers: h.Peers})
	}
	return out
}

func searchSolid(ctx context.Context, q string) []torResult {
	body, err := searchGet(ctx, "https://solidtorrents.to/api/v1/search?sort=seeders&q="+url.QueryEscape(q))
	if err != nil {
		return nil
	}
	var r struct {
		Results []struct {
			Hash     string `json:"infohash"`
			Title    string `json:"title"`
			Size     int64  `json:"size"`
			Seeders  int    `json:"seeders"`
			Leechers int    `json:"leechers"`
		} `json:"results"`
	}
	if json.Unmarshal(body, &r) != nil {
		return nil
	}
	var out []torResult
	for _, t := range r.Results {
		if len(t.Hash) == 40 && t.Title != "" {
			out = append(out, torResult{Name: t.Title, Size: ext.GetReadableFileSize(t.Size), Hash: strings.ToLower(t.Hash),
				InfoURL: "https://solidtorrents.to/search?q=" + url.QueryEscape(t.Title), Source: "SolidTorrents", Seeders: t.Seeders, Leechers: t.Leechers})
		}
	}
	return out
}

// newznabClient: NZB downloads are small; a longer wait than a search.
const nzbMaxBytes = 8 << 20

type newznabAttr struct {
	Name  string `xml:"name,attr"`
	Value string `xml:"value,attr"`
}

// searchNZB: an NZB indexer with the Newznab API (NEWZNAB_URL + NEWZNAB_API). Every result keeps
// the link of its .nzb file, which holds the API key, so it is never shown, only downloaded by the bot.
func searchNZB(ctx context.Context, base, key, q string) ([]torResult, error) {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if !strings.HasPrefix(base, "http") {
		base = "https://" + base
	}
	u := base + "/api?t=search&limit=50&extended=1&q=" + url.QueryEscape(q) + "&apikey=" + url.QueryEscape(key)
	body, err := searchGet(ctx, u)
	if err != nil {
		// searchGet hides the body: the status is enough, never the URL with the key
		msg := strings.ReplaceAll(strings.ReplaceAll(err.Error(), key, "***"), url.QueryEscape(key), "***")
		return nil, fmt.Errorf("NZB indexer: %s", msg)
	}
	var e struct {
		XMLName     xml.Name `xml:"error"`
		Code        string   `xml:"code,attr"`
		Description string   `xml:"description,attr"`
	}
	if xml.Unmarshal(body, &e) == nil && e.XMLName.Local == "error" {
		return nil, fmt.Errorf("NZB indexer: %s (%s)", e.Description, e.Code)
	}
	var rss struct {
		Items []struct {
			Title     string `xml:"title"`
			PubDate   string `xml:"pubDate"`
			Enclosure struct {
				URL    string `xml:"url,attr"`
				Length int64  `xml:"length,attr"`
			} `xml:"enclosure"`
			Attrs []newznabAttr `xml:"http://www.newznab.com/DTD/2010/feeds/attributes/ attr"`
		} `xml:"channel>item"`
	}
	if err := xml.Unmarshal(body, &rss); err != nil {
		return nil, fmt.Errorf("NZB indexer: bad answer")
	}
	var out []torResult
	for _, it := range rss.Items {
		if it.Title == "" || !strings.HasPrefix(it.Enclosure.URL, "http") {
			continue
		}
		size := it.Enclosure.Length
		grabs := 0
		for _, a := range it.Attrs {
			switch a.Name {
			case "size":
				if n, err := strconv.ParseInt(a.Value, 10, 64); err == nil && n > 0 {
					size = n
				}
			case "grabs":
				grabs, _ = strconv.Atoi(a.Value)
			}
		}
		age := ""
		if t, err := time.Parse(time.RFC1123Z, it.PubDate); err == nil {
			age = strconv.Itoa(int(time.Since(t).Hours() / 24))
		}
		out = append(out, torResult{Name: it.Title, Size: ext.GetReadableFileSize(size), NZB: it.Enclosure.URL, Age: age,
			Source: "NZB", Seeders: grabs})
	}
	return out, nil
}

// fetchNZB: the .nzb file of a result (the link holds the API key: only the bot opens it).
func fetchNZB(ctx context.Context, link string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", link, nil)
	if err != nil {
		return nil, fmt.Errorf("bad link")
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	resp, err := searchClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("the NZB indexer did not answer")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("the NZB indexer answered HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, nzbMaxBytes))
	if err != nil || !bytes.Contains(b[:min(len(b), 2048)], []byte("<nzb")) && !bytes.Contains(b[:min(len(b), 2048)], []byte("<?xml")) {
		return nil, fmt.Errorf("that is not an NZB file (the indexer limit may be reached)")
	}
	return b, nil
}

// searchFrom: the torrent sources of key ("all" = every one) at once; one result per hash, the
// most seeded first.
func searchFrom(ctx context.Context, q, key string) []torResult {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var mu sync.Mutex
	var wg sync.WaitGroup
	var all []torResult
	for _, s := range torrentSources {
		if key != "all" && key != s.Key {
			continue
		}
		wg.Add(1)
		go func(f func(context.Context, string) []torResult) {
			defer wg.Done()
			r := f(ctx, q)
			mu.Lock()
			all = append(all, r...)
			mu.Unlock()
		}(s.Fn)
	}
	wg.Wait()
	return dedupeResults(all)
}

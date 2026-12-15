package modules

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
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

var nzbSearchBase = "https://search-api.torbox.app" // a var for the tests

// searchNZB: TorBox's Usenet search (its indexers). The answer is read loosely: the first list
// of objects in "data", each with a title, a size and the link of its .nzb file.
func searchNZB(ctx context.Context, q, key string) ([]torResult, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", nzbSearchBase+"/usenet/"+url.PathEscape(q), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Accept", "application/json")
	resp, err := searchClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var r struct {
		Success *bool           `json:"success"`
		Detail  string          `json:"detail"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		return nil, fmt.Errorf("TorBox search: bad answer (HTTP %d)", resp.StatusCode)
	}
	if resp.StatusCode != 200 || (r.Success != nil && !*r.Success) {
		d := strings.TrimSpace(r.Detail)
		if resp.StatusCode == 429 {
			d = "TorBox does not give Usenet search to this plan (HTTP 429)"
		}
		if d == "" {
			d = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		return nil, fmt.Errorf("TorBox search: %s", d)
	}
	return parseNZBResults(r.Data), nil
}

func parseNZBResults(data json.RawMessage) []torResult {
	var items []map[string]interface{}
	if json.Unmarshal(data, &items) != nil {
		var obj map[string]json.RawMessage
		if json.Unmarshal(data, &obj) != nil {
			return nil
		}
		for _, v := range obj {
			var l []map[string]interface{}
			if json.Unmarshal(v, &l) == nil && len(l) > 0 {
				items = l
				break
			}
		}
	}
	pick := func(m map[string]interface{}, keys ...string) string {
		for _, k := range keys {
			switch v := m[k].(type) {
			case string:
				if v != "" {
					return v
				}
			case float64:
				return strconv.FormatInt(int64(v), 10)
			}
		}
		return ""
	}
	var out []torResult
	for _, m := range items {
		name := pick(m, "title", "raw_title", "name")
		link := pick(m, "nzb", "link", "url", "download")
		if name == "" || !strings.HasPrefix(link, "http") {
			continue
		}
		var size int64
		if n, err := strconv.ParseInt(pick(m, "size", "bytes"), 10, 64); err == nil {
			size = n
		}
		src := "NZB"
		if t := pick(m, "tracker", "indexer", "source"); t != "" {
			src += " (" + t + ")"
		}
		out = append(out, torResult{Name: name, Size: ext.GetReadableFileSize(size), NZB: link, InfoURL: link,
			Age: pick(m, "age"), Source: src})
	}
	return out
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

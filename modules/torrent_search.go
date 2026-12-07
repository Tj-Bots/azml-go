package modules

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"azml-go/config"
	"azml-go/helper/ext"
	"azml-go/helper/telegram"
	"azml-go/types"

	"github.com/gotd/td/tg"
)

// SearchModule: /search — torrents of PirateBay, Nyaa and LimeTorrents on a Telegraph page; every
// result has a "Leech with Bot" link (t.me/bot?start=tor_<token>_<n>) that starts the leech in the
// chat of the search (the group too), as if its user sent /leech there.
type SearchModule struct {
	sender  *telegram.MessageSender
	userMap *types.SafeUserMap
}

func NewSearchModule(sender *telegram.MessageSender, userMap *types.SafeUserMap) *SearchModule {
	return &SearchModule{sender: sender, userMap: userMap}
}

type torResult struct {
	Name, Size, Hash, InfoURL, Source string
	Seeders, Leechers                 int
}

var searchClient = &http.Client{Timeout: 20 * time.Second}

func searchGet(ctx context.Context, u string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64)")
	resp, err := searchClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 4<<20))
}

func searchPirateBay(ctx context.Context, q string) []torResult {
	body, err := searchGet(ctx, "https://apibay.org/q.php?q="+url.QueryEscape(q))
	if err != nil {
		return nil
	}
	var items []struct {
		ID, Name, InfoHash, Seeders, Leechers, Size string
	}
	var raw []map[string]string
	if json.Unmarshal(body, &raw) != nil {
		return nil
	}
	for _, r := range raw {
		items = append(items, struct{ ID, Name, InfoHash, Seeders, Leechers, Size string }{
			r["id"], r["name"], r["info_hash"], r["seeders"], r["leechers"], r["size"]})
	}
	var out []torResult
	for _, it := range items {
		if it.ID == "0" || it.Name == "" || len(it.InfoHash) != 40 {
			continue // "No results returned"
		}
		size, _ := strconv.ParseInt(it.Size, 10, 64)
		s, _ := strconv.Atoi(it.Seeders)
		l, _ := strconv.Atoi(it.Leechers)
		out = append(out, torResult{Name: it.Name, Size: ext.GetReadableFileSize(size), Hash: strings.ToLower(it.InfoHash),
			InfoURL: "https://thepiratebay.org/description.php?id=" + it.ID, Source: "PirateBay", Seeders: s, Leechers: l})
	}
	return out
}

func searchNyaa(ctx context.Context, q string) []torResult {
	body, err := searchGet(ctx, "https://nyaa.si/?page=rss&s=seeders&o=desc&q="+url.QueryEscape(q))
	if err != nil {
		return nil
	}
	var rss struct {
		Items []struct {
			Title    string `xml:"title"`
			GUID     string `xml:"guid"`
			Seeders  int    `xml:"https://nyaa.si/xmlns/nyaa seeders"`
			Leechers int    `xml:"https://nyaa.si/xmlns/nyaa leechers"`
			Hash     string `xml:"https://nyaa.si/xmlns/nyaa infoHash"`
			Size     string `xml:"https://nyaa.si/xmlns/nyaa size"`
		} `xml:"channel>item"`
	}
	if xml.Unmarshal(body, &rss) != nil {
		return nil
	}
	var out []torResult
	for _, it := range rss.Items {
		if it.Title == "" || len(it.Hash) != 40 {
			continue
		}
		out = append(out, torResult{Name: it.Title, Size: it.Size, Hash: strings.ToLower(it.Hash), InfoURL: it.GUID,
			Source: "Nyaa", Seeders: it.Seeders, Leechers: it.Leechers})
	}
	return out
}

var limeSeedsRe = regexp.MustCompile(`Seeds:\s*(\d+)\s*,\s*Leechers\s*(\d+)`)
var limeHashRe = regexp.MustCompile(`(?i)/torrent/([0-9a-f]{40})\.torrent`)

func searchLime(ctx context.Context, q string) []torResult {
	body, err := searchGet(ctx, "https://www.limetorrents.info/searchrss/"+url.PathEscape(q)+"/")
	if err != nil {
		return nil
	}
	var rss struct {
		Items []struct {
			Title string `xml:"title"`
			Link  string `xml:"link"`
			Size  int64  `xml:"size"`
			Desc  string `xml:"description"`
			Encl  struct {
				URL string `xml:"url,attr"`
			} `xml:"enclosure"`
		} `xml:"channel>item"`
	}
	if xml.Unmarshal(body, &rss) != nil {
		return nil
	}
	var out []torResult
	for _, it := range rss.Items {
		h := limeHashRe.FindStringSubmatch(it.Encl.URL)
		if it.Title == "" || h == nil {
			continue
		}
		r := torResult{Name: it.Title, Size: ext.GetReadableFileSize(it.Size), Hash: strings.ToLower(h[1]),
			InfoURL: it.Link, Source: "LimeTorrents"}
		if m := limeSeedsRe.FindStringSubmatch(it.Desc); m != nil {
			r.Seeders, _ = strconv.Atoi(m[1])
			r.Leechers, _ = strconv.Atoi(m[2])
		}
		out = append(out, r)
	}
	return out
}

// searchTorrents: all the sources at once; one result per hash, the most seeded first.
func searchTorrents(ctx context.Context, q string) []torResult {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var mu sync.Mutex
	var wg sync.WaitGroup
	var all []torResult
	for _, f := range []func(context.Context, string) []torResult{searchPirateBay, searchNyaa, searchLime} {
		wg.Add(1)
		go func(f func(context.Context, string) []torResult) {
			defer wg.Done()
			r := f(ctx, q)
			mu.Lock()
			all = append(all, r...)
			mu.Unlock()
		}(f)
	}
	wg.Wait()
	sort.SliceStable(all, func(i, j int) bool { return all[i].Seeders > all[j].Seeders })
	seen := map[string]bool{}
	var out []torResult
	for _, r := range all {
		if !seen[r.Hash] {
			seen[r.Hash] = true
			out = append(out, r)
		}
	}
	return out
}

type tgNode struct {
	Tag      string            `json:"tag"`
	Attrs    map[string]string `json:"attrs,omitempty"`
	Children []interface{}     `json:"children,omitempty"`
}

func tgLink(href, text string) tgNode {
	return tgNode{Tag: "a", Attrs: map[string]string{"href": href}, Children: []interface{}{text}}
}

func searchPage(q string, res []torResult, bot, token string) string {
	nodes := []interface{}{tgNode{Tag: "h4", Children: []interface{}{"🔍 Results for: " + q}}, tgNode{Tag: "hr"}}
	for i, r := range res {
		name := r.Name
		if len([]rune(name)) > 120 {
			name = string([]rune(name)[:120]) + "..."
		}
		links := []interface{}{}
		if bot != "" {
			links = append(links, tgLink(ext.SearchStartLink(bot, token, i), "⬇️ Leech with Bot"), " | ")
		}
		links = append(links, tgLink("https://t.me/share/url?url="+url.QueryEscape(ext.SearchMagnet(r.Hash, r.Name)), "📤 Share Magnet"))
		nodes = append(nodes,
			tgNode{Tag: "p", Children: []interface{}{tgNode{Tag: "b", Children: []interface{}{
				fmt.Sprintf("%d. ", i+1), tgLink(r.InfoURL, name)}}}},
			tgNode{Tag: "blockquote", Children: append([]interface{}{
				"📦 Size: " + r.Size, tgNode{Tag: "br"},
				fmt.Sprintf("🟢 Seeds: %d | 🔴 Leech: %d", r.Seeders, r.Leechers), tgNode{Tag: "br"},
				"🌐 Source: " + r.Source, tgNode{Tag: "br"}}, links...)},
		)
	}
	b, _ := json.Marshal(nodes)
	return string(b)
}

func (m *SearchModule) HandleSearch(ctx context.Context, peer tg.InputPeerClass, msg *types.MessageContext) {
	q := ""
	if f := strings.SplitN(strings.TrimSpace(msg.Text), " ", 2); len(f) == 2 {
		q = strings.TrimSpace(f[1])
	}
	if q == "" && msg.IsReply {
		q = strings.TrimSpace(msg.ReplyText)
	}
	if q == "" {
		_, _ = m.sender.SendMessage(ctx, peer, fmt.Sprintf("Send <code>/%s name</code> to search torrents.", telegram.BotCommands.Search[0]), msg.MessageID, nil)
		return
	}
	cfg := config.Get()
	if cfg.DisableTorrents && !ext.TorBoxFor("torrents", msg.UserID, telegram.IsSudo(msg.UserID, m.userMap) || telegram.IsOwner(msg.UserID), telegram.IsPremium(msg.UserID, m.userMap)) {
		_, _ = m.sender.SendMessage(ctx, peer, torrentsDisabledMsg, msg.MessageID, nil)
		return
	}
	waitID, _ := m.sender.SendMessage(ctx, peer, "<i>Searching for <code>"+telegram.EscapeHTML(q)+"</code>...</i>", msg.MessageID, nil)
	go func() {
		bg := context.Background()
		res := searchTorrents(bg, q)
		if len(res) == 0 {
			_ = m.sender.EditMessage(bg, peer, waitID, "× <b>No results found for:</b> <code>"+telegram.EscapeHTML(q)+"</code>", telegram.CloseMarkup(msg.UserID))
			return
		}
		count := map[string]int{}
		for _, r := range res {
			count[r.Source]++
		}
		var src []string
		for _, s := range []string{"PirateBay", "Nyaa", "LimeTorrents"} {
			if count[s] > 0 {
				src = append(src, fmt.Sprintf("%s %d", s, count[s]))
			}
		}
		if len(res) > 80 {
			res = res[:80]
		}
		bot := strings.TrimPrefix(telegram.CurrentBotUsername, "@")
		hits := make([]ext.SearchHit, len(res))
		for i, r := range res {
			hits[i] = ext.SearchHit{Hash: r.Hash, Name: r.Name}
		}
		token := ext.NewSearchSession(msg.ChatID, msg.MessageID, hits)
		var link string
		var err error
		for n := len(res); n > 0; n /= 2 { // too big for one Telegraph page: fewer results
			if link, err = createTelegraphPage("Results for: "+q, searchPage(q, res[:n], bot, token)); err == nil {
				break
			}
		}
		if err != nil {
			_ = m.sender.EditMessage(bg, peer, waitID, "× <b>Search:</b> the results page was not created: <code>"+telegram.EscapeHTML(err.Error())+"</code>", telegram.CloseMarkup(msg.UserID))
			return
		}
		text := "㊂ <b><u>Torrent Search :</u></b>\n\n" +
			"<blockquote><b>╭</b> <b>Query :</b> <code>" + telegram.EscapeHTML(q) + "</code>\n" +
			fmt.Sprintf("┠ <b>Results :</b> %d\n", len(res)) +
			"<b>╰</b> <b>Sources :</b> " + strings.Join(src, " | ") + "</blockquote>\n\n" +
			"<i>⬇️ Leech with Bot on the page starts the leech here.</i>"
		btn := telegram.NewButtonMaker()
		btn.UButtonStyled("🔍 View Results", link, "primary")
		btn.Row()
		_ = m.sender.EditMessageWithButtons(bg, peer, waitID, text, btn, 1)
	}()
}

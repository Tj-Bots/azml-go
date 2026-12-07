package bot

import (
	"context"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/gotd/td/tg"

	"azml-go/helper/ext"
	"azml-go/helper/telegram"
)

// autoLeech: /us → Leech → Auto Leech. A message of a user who turned it on, with links or a
// file, becomes "/leech<suffix> <link> <his Auto Flags>" (one task per link), as if he sent the command.
// Only his own messages: the others in the group are not touched.
func (b *BotApp) autoLeech(ctx context.Context, m *tg.Message, entities tg.Entities, senderID, chatID int64, text string) bool {
	u := b.userMap.Get(senderID)
	if u == nil || !u.AutoLeech || telegram.IsBlacklisted(senderID, b.userMap) ||
		!telegram.IsAuthorized(chatID, senderID, b.userMap) {
		return false
	}
	flags := strings.TrimSpace(u.AutoFlags)
	var cmds []string
	_, isDoc := m.Media.(*tg.MessageMediaDocument) // files and videos (not photos)
	if isDoc {
		cmd := "/" + telegram.BotCommands.Leech[0] + " " + flags
		if u.AutoCapName {
			if name := captionName(text, mediaFileName(m.Media)); name != "" {
				cmd += ` -n "` + name + `"`
			}
		}
		cmds = append(cmds, cmd)
	} else {
		for _, w := range strings.Fields(text) {
			switch {
			case isYtdlSite(w): // YouTube, Instagram ...: yt-dlp (its quality buttons), not a direct download
				cmds = append(cmds, "/"+telegram.BotCommands.Ytdl[0]+" "+w+" "+ytdlFlags(flags))
			case strings.HasPrefix(w, "http://") || strings.HasPrefix(w, "https://") || strings.HasPrefix(w, "magnet:"):
				cmds = append(cmds, "/"+telegram.BotCommands.Leech[0]+" "+w+" "+flags)
			}
		}
	}
	if len(cmds) == 0 {
		return false
	}
	for _, c := range cmds {
		mm := *m
		mm.Message = strings.TrimSpace(c)
		if !isDoc {
			mm.Media = nil
		}
		go b.routeMessage(context.WithoutCancel(ctx), &mm, entities)
	}
	return true
}

// ytdlSites: the sites of video pages (not files): a link of them goes to /ytdl.
var ytdlSites = []string{
	"youtube.com", "youtu.be", "instagram.com", "tiktok.com", "twitter.com", "x.com", "facebook.com",
	"fb.watch", "vimeo.com", "dailymotion.com", "reddit.com", "twitch.tv", "soundcloud.com", "pinterest.com",
	"bilibili.com", "rumble.com", "threads.net", "snapchat.com",
}

func isYtdlSite(link string) bool {
	u, err := url.Parse(link)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	for _, s := range ytdlSites {
		if host == s || strings.HasSuffix(host, "."+s) {
			return true
		}
	}
	return false
}

// ytdlFlags: of the Auto Flags, the ones /ytdl has too (-d, -med, -z, -ss N, -t link, -up host).
func ytdlFlags(flags string) string {
	toks := strings.Fields(flags)
	var out []string
	for i := 0; i < len(toks); i++ {
		switch toks[i] {
		case "-d", "-doc", "-med", "-media", "-z", "-zip":
			out = append(out, toks[i])
		case "-ss", "-t", "-up":
			if i+1 < len(toks) {
				out = append(out, toks[i], toks[i+1])
				i++
			}
		}
	}
	return strings.Join(out, " ")
}

// captionName: the first line of the caption as a file name, with the file's extension if it has none.
func captionName(caption, fileName string) string {
	line := strings.TrimSpace(strings.SplitN(caption, "\n", 2)[0])
	line = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`/\:*?"<>|`, r) {
			return -1
		}
		return r
	}, line)
	line = strings.Join(strings.Fields(line), " ")
	if len([]rune(line)) > 200 {
		line = string([]rune(line)[:200])
	}
	if line == "" {
		return ""
	}
	// the caption's own extension wins ("Test.mkv" stays .mkv); without one, the file's is added
	if ext := filepath.Ext(fileName); ext != "" && !hasFileExt(line) {
		line += ext
	}
	return line
}

func mediaFileName(media tg.MessageMediaClass) string {
	if dm, ok := media.(*tg.MessageMediaDocument); ok {
		if doc, ok := dm.Document.(*tg.Document); ok {
			for _, a := range doc.Attributes {
				if fa, ok := a.(*tg.DocumentAttributeFilename); ok {
					return fa.FileName
				}
			}
			if strings.HasPrefix(doc.MimeType, "video/") {
				return "video.mp4"
			}
		}
	}
	return ""
}

// hasFileExt: the name ends with an extension (".mkv", ".mp4", ".srt"), not "Vol. 1.5" or "Mr. X".
func hasFileExt(name string) bool {
	e := strings.TrimPrefix(filepath.Ext(name), ".")
	if len(e) < 2 || len(e) > 4 || len(name) < len(e)+2 || name[len(name)-len(e)-2] == ' ' {
		return false
	}
	letter := false
	for _, r := range e {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z':
			letter = true
		case r >= '0' && r <= '9':
		default:
			return false
		}
	}
	return letter
}

// searchStart: "/start tor_<token>_<n>", the "Leech with Bot" link of a /search page. The leech
// starts in the chat of the search (as if he sent /leech <magnet> there, answering the /search),
// so it works in a group of a bot that does not work in PM too.
func (b *BotApp) searchStart(ctx context.Context, m *tg.Message, entities tg.Entities, peer tg.InputPeerClass, senderID int64, text string) bool {
	r := ext.SearchStart(text)
	if !r.Found {
		return false
	}
	if r.Expired {
		_, _ = b.sender.SendMessage(ctx, peer, "× <b>This search has expired.</b> Search again.", m.ID, nil)
		return true
	}
	mm := *m
	mm.Message = "/" + telegram.BotCommands.Leech[0] + " " + r.Magnet
	mm.Media = nil
	mm.ReplyTo = nil
	if r.ChatID != 0 {
		mm.ID = r.MsgID           // it answers the /search
		if r.ChatID != senderID { // a search in a group: the leech goes there
			mm.PeerID = peerOfChatID(r.ChatID)
			mm.FromID = &tg.PeerUser{UserID: senderID}
			_, _ = b.sender.SendMessage(ctx, peer, "✓ <b>Leech started</b> in the chat of your search.", m.ID, nil)
		}
	}
	go b.routeMessage(context.WithoutCancel(ctx), &mm, entities)
	return true
}

func peerOfChatID(id int64) tg.PeerClass {
	switch {
	case id > 0:
		return &tg.PeerUser{UserID: id}
	case id <= -1000000000000:
		return &tg.PeerChannel{ChannelID: -id - 1000000000000}
	default:
		return &tg.PeerChat{ChatID: -id}
	}
}

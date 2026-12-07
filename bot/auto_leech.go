package bot

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/gotd/td/tg"

	"azml-go/helper/telegram"
)

// autoLeech: /us → Leech → Auto Leech. A message of a user who turned it on, with links or a
// file, becomes "/leech <link> <his Auto Flags>" (one task per link), as if he sent the command.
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
		cmd := "/leech " + flags
		if u.AutoCapName {
			if name := captionName(text, mediaFileName(m.Media)); name != "" {
				cmd += ` -n "` + name + `"`
			}
		}
		cmds = append(cmds, cmd)
	} else {
		for _, w := range strings.Fields(text) {
			if strings.HasPrefix(w, "http://") || strings.HasPrefix(w, "https://") || strings.HasPrefix(w, "magnet:") {
				cmds = append(cmds, "/leech "+w+" "+flags)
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
	if ext := filepath.Ext(fileName); ext != "" && !strings.EqualFold(filepath.Ext(line), ext) {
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

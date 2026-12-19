package modules

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/gotd/td/tg"

	"azml-go/helper/downloader"
	"azml-go/helper/ext"
	"azml-go/helper/telegram"
	"azml-go/types"
)

// GDriveToolsModule: /count (a Drive link: size, folders, files) and /list (search the Drive by name),
// like WZML-X. With User Tokens on, the user's own token.pickle.
type GDriveToolsModule struct {
	sender  *telegram.MessageSender
	userMap *types.SafeUserMap
}

func NewGDriveToolsModule(sender *telegram.MessageSender, userMap *types.SafeUserMap) *GDriveToolsModule {
	return &GDriveToolsModule{sender: sender, userMap: userMap}
}

// driveClientOf: the user's token.pickle when User Tokens is on, else the bot's.
func driveClientOf(u *types.UserSettings) (*downloader.GDriveClient, bool, error) {
	if u == nil || !u.UserTokens || len(u.TokenPickle) == 0 {
		return downloader.GetGDriveClient(), false, nil
	}
	userGDMu.Lock()
	defer userGDMu.Unlock()
	c, ok := userGDClients[u.UserID]
	if !ok || c.data != string(u.TokenPickle) {
		cl, err := downloader.NewGDriveClientFromBytes(u.TokenPickle)
		if err != nil {
			return nil, true, fmt.Errorf("your token.pickle: %v", err)
		}
		c.data, c.client = string(u.TokenPickle), cl
		userGDClients[u.UserID] = c
	}
	return c.client, true, nil
}

var gdLinkRe = regexp.MustCompile(`https?://(?:drive|docs)\.google\.com/\S+`)

func cmdArg(msg *types.MessageContext) string {
	if f := strings.SplitN(strings.TrimSpace(msg.Text), " ", 2); len(f) == 2 {
		return strings.TrimSpace(f[1])
	}
	return ""
}

func (m *GDriveToolsModule) HandleCount(ctx context.Context, peer tg.InputPeerClass, msg *types.MessageContext) {
	link := gdLinkRe.FindString(cmdArg(msg))
	if link == "" && msg.IsReply {
		link = gdLinkRe.FindString(msg.ReplyText)
	}
	id := downloader.ExtractGDriveID(link)
	if id == "" {
		_, _ = m.sender.SendMessage(ctx, peer, fmt.Sprintf("Send <code>/%s</code> with a Google Drive link, or reply to one.", telegram.BotCommands.Count[0]), msg.MessageID, nil)
		return
	}
	waitID, _ := m.sender.SendMessage(ctx, peer, "<i>Counting: <code>"+telegram.EscapeHTML(link)+"</code></i>", msg.MessageID, nil)
	go func() {
		bg := context.Background()
		fail := func(err error) {
			_ = m.sender.EditMessage(bg, peer, waitID, "× <b>Count:</b> <code>"+telegram.EscapeHTML(err.Error())+"</code>", telegram.CloseMarkup(msg.UserID))
		}
		gc, _, err := driveClientOf(m.userMap.Get(msg.UserID))
		if err != nil {
			fail(err)
			return
		}
		info, err := gc.GetFileInfo(id)
		if err != nil {
			fail(err)
			return
		}
		size, folders, files, kind := info.Size, 0, 1, info.MimeType
		if info.IsDir {
			kind, files = "Folder", 0
			list, err := gc.GetFolderFiles(id, "")
			if err != nil && len(list) == 0 {
				fail(err)
				return
			}
			for _, f := range list {
				if f.IsDir {
					folders++
				} else {
					files++
					size += f.Size
				}
			}
		}
		text := "㊂ <b><u>GDrive Count :</u></b>\n\n" +
			"<blockquote><b>╭</b> <b>Name :</b> <code>" + telegram.EscapeHTML(info.Name) + "</code>\n" +
			"<b>┊</b> <b>Size :</b> " + ext.GetReadableFileSize(size) + "\n" +
			"<b>┊</b> <b>Type :</b> " + telegram.EscapeHTML(kind) + "\n"
		if info.IsDir {
			text += fmt.Sprintf("<b>┊</b> <b>SubFolders :</b> %d\n", folders)
		}
		text += fmt.Sprintf("<b>┊</b> <b>Files :</b> %d\n", files) +
			"<b>╰</b> <b>cc :</b> " + userTag(msg) + "</blockquote>"
		_ = m.sender.EditMessage(bg, peer, waitID, text, telegram.CloseMarkup(msg.UserID))
	}()
}

// the /list queries waiting for Files / Folders / Both, by the id of the buttons' message.
var (
	gdListMu   sync.Mutex
	gdListPend = map[int]string{}
)

func (m *GDriveToolsModule) HandleList(ctx context.Context, peer tg.InputPeerClass, msg *types.MessageContext) {
	q := cmdArg(msg)
	if q == "" && msg.IsReply {
		q = strings.TrimSpace(msg.ReplyText)
	}
	if q == "" {
		_, _ = m.sender.SendMessage(ctx, peer, fmt.Sprintf("Send <code>/%s name</code> to search your Google Drive.", telegram.BotCommands.List[0]), msg.MessageID, nil)
		return
	}
	if r := []rune(q); len(r) > 100 {
		q = string(r[:100])
	}
	btn := telegram.NewButtonMaker()
	for _, k := range [][2]string{{"Files", "f"}, {"Folders", "d"}, {"Both", "b"}} {
		btn.IButton(k[0], fmt.Sprintf("gdl %d %s", msg.UserID, k[1]))
	}
	btn.IButtonStyled("Cancel", fmt.Sprintf("gdl %d c", msg.UserID), "danger")
	text := "㊂ <b><u>GDrive Search :</u></b>\n\n<blockquote><b>➲ Query :</b> <code>" + telegram.EscapeHTML(q) + "</code></blockquote>\n<i>Choose what to search for:</i>"
	id, err := m.sender.SendMessageWithButtons(ctx, peer, text, msg.MessageID, btn, 3)
	if err != nil || id == 0 {
		return
	}
	gdListMu.Lock()
	gdListPend[id] = q
	gdListMu.Unlock()
	time.AfterFunc(10*time.Minute, func() {
		gdListMu.Lock()
		delete(gdListPend, id)
		gdListMu.Unlock()
	})
}

func (m *GDriveToolsModule) HandleListCallback(ctx context.Context, peer tg.InputPeerClass, queryID int64, msgID int, data string, fromUID int64) {
	parts := strings.Fields(data)
	if len(parts) < 3 || parts[1] != fmt.Sprintf("%d", fromUID) {
		_ = m.sender.AnswerCallback(ctx, queryID, "𝙏𝙝𝙖𝙩'𝙨 𝙉𝙤𝙩 𝙔𝙤𝙪𝙧𝙨...😤", true)
		return
	}
	gdListMu.Lock()
	q, ok := gdListPend[msgID]
	delete(gdListPend, msgID)
	gdListMu.Unlock()
	if !ok || parts[2] == "c" {
		_ = m.sender.AnswerCallback(ctx, queryID, "", false)
		_ = m.sender.DeleteMessage(ctx, peer, []int{msgID})
		return
	}
	kind := parts[2]
	_ = m.sender.AnswerCallback(ctx, queryID, "Searching...", false)
	_ = m.sender.EditMessage(ctx, peer, msgID, "<i>Searching for <code>"+telegram.EscapeHTML(q)+"</code>...</i>", nil)
	go func() {
		bg := context.Background()
		fail := func(t string) {
			_ = m.sender.EditMessage(bg, peer, msgID, t, telegram.CloseMarkup(fromUID))
		}
		gc, _, err := driveClientOf(m.userMap.Get(fromUID))
		if err != nil {
			fail("× <b>Search:</b> <code>" + telegram.EscapeHTML(err.Error()) + "</code>")
			return
		}
		res, err := downloader.SearchGDrive(bg, gc, q, kind, 200)
		if err != nil && len(res) == 0 {
			fail("× <b>Search:</b> <code>" + telegram.EscapeHTML(err.Error()) + "</code>")
			return
		}
		if len(res) == 0 {
			fail("× <b>No results found for:</b> <code>" + telegram.EscapeHTML(q) + "</code>")
			return
		}
		link, err := telegraphPaged("GDrive: "+q, len(res), func(lo, hi, page, pages int, prev, next string) string {
			return gdListPage(q, res[lo:hi], lo+1, page, pages, prev, next)
		})
		if err != nil {
			fail("× <b>Search:</b> the results page was not created: <code>" + telegram.EscapeHTML(err.Error()) + "</code>")
			return
		}
		what := map[string]string{"f": "Files", "d": "Folders", "b": "Both"}[kind]
		text := "㊂ <b><u>GDrive Search :</u></b>\n\n" +
			"<blockquote><b>╭</b> <b>Query :</b> <code>" + telegram.EscapeHTML(q) + "</code>\n" +
			"<b>┊</b> <b>Type :</b> " + what + "\n" +
			fmt.Sprintf("<b>╰</b> <b>Results :</b> %d</blockquote>", len(res))
		btn := telegram.NewButtonMaker()
		btn.UButtonStyled("🔍 View Results", link, "primary")
		btn.IButtonStyled("Close", fmt.Sprintf("start_close %d", fromUID), "danger")
		_ = m.sender.EditMessageWithButtons(bg, peer, msgID, text, btn, 2)
	}()
}

func gdListPage(q string, res []downloader.GDriveFile, from, page, pages int, prev, next string) string {
	title := "🔍 GDrive: " + q
	if pages > 1 {
		title += fmt.Sprintf(" (Page %d/%d)", page, pages)
	}
	nodes := []interface{}{tgNode{Tag: "h4", Children: []interface{}{title}}, tgNode{Tag: "hr"}}
	for i, f := range res {
		icon, link, info := "📄", "https://drive.google.com/file/d/"+f.ID+"/view", "📦 Size: "+ext.GetReadableFileSize(f.Size)
		if f.IsDir {
			icon, link, info = "📁", "https://drive.google.com/drive/folders/"+f.ID, "📁 Folder"
		}
		nodes = append(nodes,
			tgNode{Tag: "p", Children: []interface{}{tgNode{Tag: "b", Children: []interface{}{
				fmt.Sprintf("%d. %s ", from+i, icon), tgLink(link, f.Name)}}}},
			tgNode{Tag: "blockquote", Children: []interface{}{info}})
	}
	nodes = append(nodes, pageNav(page, pages, prev, next)...)
	return marshalNodes(nodes)
}

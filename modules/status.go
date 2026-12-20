package modules

import (
	"context"
	"fmt"
	"log"
	"regexp"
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

type StatusReplyInfo struct {
	ChatID      int64
	MessageID   int
	Peer        tg.InputPeerClass
	CurrentPage int
	LastEdit    time.Time
	CreatedAt   time.Time
}

type StatusModule struct {
	sender         *telegram.MessageSender
	taskMgr        *ext.TaskManager
	statusReplies  map[int64]*StatusReplyInfo
	chatPages      map[int64]int
	chatPeers      map[int64]tg.InputPeerClass
	reservingSlots map[int64]time.Time
	mu             sync.RWMutex
	updMu          sync.Mutex // UpdateAllMessages one at a time
	stopTicker     chan struct{}
	userMap        *types.SafeUserMap // sudo users may answer the cancel question of any task
}

// SetUserMap: lets sudo users confirm /c on tasks of other users (set by the cancel module)
func (m *StatusModule) SetUserMap(u *types.SafeUserMap) { m.userMap = u }

// notTaskOwner: true if the presser is neither the task's user, the owner nor a sudo user
func (m *StatusModule) notTaskOwner(fromUID int64, task types.DownloadTask) bool {
	if fromUID == 0 || task.UserID() == 0 || task.UserID() == fromUID || telegram.IsOwner(fromUID) {
		return false
	}
	return m.userMap == nil || !telegram.IsSudo(fromUID, m.userMap)
}

func NewStatusModule(sender *telegram.MessageSender) *StatusModule {
	mod := &StatusModule{
		sender:         sender,
		taskMgr:        ext.GetTaskManager(),
		statusReplies:  make(map[int64]*StatusReplyInfo),
		chatPages:      make(map[int64]int),
		chatPeers:      make(map[int64]tg.InputPeerClass),
		reservingSlots: make(map[int64]time.Time),
		stopTicker:     make(chan struct{}),
	}
	mod.startPeriodicUpdateLoop()
	return mod
}

func (m *StatusModule) startPeriodicUpdateLoop() {
	go func() {
		cfg := config.Get()
		interval := cfg.StatusUpdateInterval
		if interval <= 0 {
			interval = 10
		}
		ticker := time.NewTicker(time.Duration(interval) * time.Second)
		defer ticker.Stop()

		for {
			select {
			case <-ticker.C:
				m.UpdateAllMessages(context.Background(), false)
			case <-m.stopTicker:
				return
			}
		}
	}()
}

func (m *StatusModule) getChatPage(chatID int64) int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if p, ok := m.chatPages[chatID]; ok && p > 0 {
		return p
	}
	return 1
}

func (m *StatusModule) HandleStatus(ctx context.Context, peer tg.InputPeerClass, msg *types.MessageContext) {
	m.mu.Lock()
	oldInfo, hasOld := m.statusReplies[msg.ChatID]
	if hasOld && oldInfo != nil && oldInfo.MessageID > 0 {
		oldPeer := oldInfo.Peer
		oldID := oldInfo.MessageID
		delete(m.statusReplies, msg.ChatID)
		go func() {
			delCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = m.sender.DeleteMessage(delCtx, oldPeer, []int{oldID})
		}()
	}
	m.mu.Unlock()

	// no active tasks: a short stats message, deleted with the command after 3 seconds
	if m.taskMgr.Count() == 0 {
		text, _ := m.taskMgr.BuildStatusMessage(1)
		sentID, err := m.sender.SendMessage(ctx, peer, text, msg.MessageID, nil)
		if err == nil && sentID > 0 {
			m.sender.AutoDeleteMessage(peer, sentID, 3)
		}
		m.sender.AutoDeleteMessage(peer, msg.MessageID, 3)
		return
	}

	page := m.getChatPage(msg.ChatID)
	totalPages := m.taskMgr.GetTotalPages()
	if totalPages > 0 && page > totalPages {
		page = totalPages
	}
	if page < 1 {
		page = 1
	}

	text, btn := m.taskMgr.BuildStatusMessage(page)
	sentID, err := m.sendStatus(ctx, peer, text, msg.MessageID, btn)
	if err != nil || sentID <= 0 {
		return
	}

	m.mu.Lock()
	m.statusReplies[msg.ChatID] = &StatusReplyInfo{
		ChatID:      msg.ChatID,
		MessageID:   sentID,
		Peer:        peer,
		CurrentPage: page,
		LastEdit:    time.Now(),
	}
	m.chatPages[msg.ChatID] = page
	m.chatPeers[msg.ChatID] = peer
	m.mu.Unlock()
	// like the Python bot (mirror_status): the /status command goes, only the status stays
	go func() {
		dctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = m.sender.DeleteMessage(dctx, peer, []int{msg.MessageID})
	}()
}

func (m *StatusModule) HasStatusMessage(chatID int64) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	info, ok := m.statusReplies[chatID]
	return ok && info != nil && info.MessageID > 0
}

func (m *StatusModule) GetStatusMessageID(chatID int64) int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if info, ok := m.statusReplies[chatID]; ok && info != nil {
		return info.MessageID
	}
	return 0
}

// ReserveStatusSlot atomically reserves status message creation for a chat,
// preventing concurrent commands from colliding and deleting each other's status messages.
func (m *StatusModule) ReserveStatusSlot(chatID int64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if info, ok := m.statusReplies[chatID]; ok && info != nil && info.MessageID > 0 {
		return false
	}
	if t, ok := m.reservingSlots[chatID]; ok && time.Since(t) < 5*time.Second {
		return false
	}
	if m.reservingSlots == nil {
		m.reservingSlots = make(map[int64]time.Time)
	}
	m.reservingSlots[chatID] = time.Now()
	return true
}

func (m *StatusModule) SetStatusMessage(chatID int64, msgID int, peer tg.InputPeerClass) {
	if msgID <= 0 {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	// If a status message already exists and is active for this chat,
	// do NOT delete the existing one! Auto-delete the duplicate msgID after 3s to keep chat clean.
	if old, exists := m.statusReplies[chatID]; exists && old != nil && old.MessageID > 0 && old.MessageID != msgID {
		go func(p tg.InputPeerClass, id int) {
			m.sender.AutoDeleteMessage(p, id, 3)
		}(peer, msgID)
		return
	}

	m.chatPeers[chatID] = peer
	m.statusReplies[chatID] = &StatusReplyInfo{
		ChatID:      chatID,
		MessageID:   msgID,
		Peer:        peer,
		CurrentPage: 1,
		LastEdit:    time.Time{},
		CreatedAt:   time.Now(),
	}
	if m.taskMgr.Count() > 0 {
		go m.UpdateAllMessages(context.Background(), true)
	}
}

// TakeOverStatus makes msgID (the answer to the newest command) the status message of the chat
// and deletes the old one, so the status is always at the bottom – like the Python bot.
func (m *StatusModule) TakeOverStatus(chatID int64, msgID int, peer tg.InputPeerClass) {
	if msgID <= 0 {
		return
	}
	m.mu.Lock()
	old := m.statusReplies[chatID]
	m.chatPeers[chatID] = peer
	m.statusReplies[chatID] = &StatusReplyInfo{
		ChatID:      chatID,
		MessageID:   msgID,
		Peer:        peer,
		CurrentPage: 1,
		CreatedAt:   time.Now(),
	}
	m.mu.Unlock()
	if old != nil && old.MessageID > 0 && old.MessageID != msgID {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			_ = m.sender.DeleteMessage(ctx, old.Peer, []int{old.MessageID})
		}()
	}
	if m.taskMgr.Count() > 0 {
		go m.UpdateAllMessages(context.Background(), true)
	}
}

func (m *StatusModule) RemoveStatusMessage(chatID int64) {
	m.mu.Lock()
	delete(m.statusReplies, chatID)
	m.mu.Unlock()
}

// DeleteAllMessages deletes all active status messages and clears tracked replies
func (m *StatusModule) DeleteAllMessages(ctx context.Context) {
	m.mu.Lock()
	if len(m.statusReplies) == 0 {
		m.mu.Unlock()
		return
	}
	// Protect status messages of newly starting tasks from being prematurely wiped
	for _, r := range m.statusReplies {
		if r != nil && time.Since(r.CreatedAt) < 15*time.Second {
			m.mu.Unlock()
			return
		}
	}
	replies := make([]*StatusReplyInfo, 0, len(m.statusReplies))
	for _, r := range m.statusReplies {
		replies = append(replies, r)
	}
	m.statusReplies = make(map[int64]*StatusReplyInfo)
	m.mu.Unlock()

	for _, r := range replies {
		if r != nil && r.MessageID > 0 {
			_ = m.sender.DeleteMessage(ctx, r.Peer, []int{r.MessageID})
		}
	}
}

func (m *StatusModule) HandleCallback(ctx context.Context, peer tg.InputPeerClass, queryID int64, msgID int, data string, fromUID int64) {
	parts := strings.Fields(data)
	if len(parts) < 2 {
		_ = m.sender.AnswerCallback(ctx, queryID, "", false)
		return
	}

	// Lookup chatID by msgID
	var chatID int64
	m.mu.RLock()
	for cID, info := range m.statusReplies {
		if info.MessageID == msgID {
			chatID = cID
			break
		}
	}
	m.mu.RUnlock()

	// Refresh / pages: one press per 2 seconds on a status message, more presses only made
	// Telegram slow the bot down (flood wait) and then the edits came all at once
	switch parts[1] {
	case "ref", "page", "nex", "pre", "ov", "ovback":
		// an old status (from before a restart, a second one, or after the tasks ended): the
		// press removes it and the bot forgets it
		if chatID == 0 || m.taskMgr.Count() == 0 {
			_ = m.sender.AnswerCallback(ctx, queryID, "This status is old, removed.", false)
			m.sender.DeleteWithCommand(ctx, peer, msgID)
			return
		}
		if parts[1] == "ref" { // only the refresh waits; turning pages is free
			if left := statusPressWait(peer, msgID); left > 0 {
				_ = m.sender.AnswerCallback(ctx, queryID, fmt.Sprintf("Don't spam! Wait %.1fs", left.Seconds()), false)
				return
			}
		}
	}

	switch parts[1] {
	case "ov": // the overview: shown until the next status refresh, or Back
		_ = m.sender.AnswerCallback(ctx, queryID, "", false)
		text, btn := m.taskMgr.BuildOverview()
		_ = m.editStatusID(ctx, peer, msgID, text, btn)
		return

	case "ovback":
		_ = m.sender.AnswerCallback(ctx, queryID, "", false)
		text, btn := m.taskMgr.BuildStatusMessage(m.getChatPage(chatID))
		_ = m.editStatusID(ctx, peer, msgID, text, btn)
		return

	case "cancel":
		if len(parts) >= 3 {
			gid := parts[2]
			task := m.taskMgr.GetTask(gid)
			if task != nil {
				if m.notTaskOwner(fromUID, task) {
					_ = m.sender.AnswerCallback(ctx, queryID, "𝙏𝙝𝙖𝙩'𝙨 𝙉𝙤𝙩 𝙔𝙤𝙪𝙧𝙨...😤", true)
					return
				}
				m.AskCancel(ctx, peer, 0, task)
				_ = m.sender.AnswerCallback(ctx, queryID, "", false)
				return
			}
			_ = m.sender.AnswerCallback(ctx, queryID, "Task already finished or not found!", true)
			return
		}

	case "ncancel":
		if len(parts) >= 3 {
			if t := m.taskMgr.GetTask(parts[2]); t != nil && m.notTaskOwner(fromUID, t) {
				_ = m.sender.AnswerCallback(ctx, queryID, "𝙏𝙝𝙖𝙩'𝙨 𝙉𝙤𝙩 𝙔𝙤𝙪𝙧𝙨...😤", true)
				return
			}
		}
		_ = m.sender.AnswerCallback(ctx, queryID, "The task goes on.", false)
		m.sender.DeleteWithCommand(ctx, peer, msgID)
		return

	case "ycancel":
		if len(parts) >= 3 {
			gid := parts[2]
			task := m.taskMgr.GetTask(gid)
			if task != nil {
				if m.notTaskOwner(fromUID, task) {
					_ = m.sender.AnswerCallback(ctx, queryID, "𝙏𝙝𝙖𝙩'𝙨 𝙉𝙤𝙩 𝙔𝙤𝙪𝙧𝙨...😤", true)
					return
				}
				m.sender.DeleteWithCommand(ctx, peer, msgID)
				_ = task.Cancel()
				m.taskMgr.RemoveTask(gid)
				_ = m.sender.AnswerCallback(ctx, queryID, "× Task Cancelled!", false)
				if m.taskMgr.Count() == 0 {
					m.DeleteAllMessages(context.Background())
				} else {
					go m.UpdateAllMessages(context.Background(), true)
				}
				return
			}
			m.sender.DeleteWithCommand(ctx, peer, msgID)
			_ = m.sender.AnswerCallback(ctx, queryID, "Task already finished or not found!", true)
			return
		}

	case "close":
		_ = m.sender.AnswerCallback(ctx, queryID, "Status closed", false)
		m.sender.DeleteWithCommand(ctx, peer, msgID)
		m.mu.Lock()
		if chatID != 0 {
			delete(m.statusReplies, chatID)
		}
		m.mu.Unlock()
		return

	case "ref":
		page := 1
		if len(parts) >= 3 {
			page, _ = strconv.Atoi(parts[2])
		} else if chatID != 0 {
			page = m.getChatPage(chatID)
		}

		totalPages := m.taskMgr.GetTotalPages()
		if totalPages > 0 && page > totalPages {
			page = totalPages
		}
		if page < 1 {
			page = 1
		}

		// Update tracked page for this chat so subsequent edits stay on this page
		if chatID != 0 {
			m.mu.Lock()
			m.chatPages[chatID] = page
			if info, ok := m.statusReplies[chatID]; ok {
				info.CurrentPage = page
				info.LastEdit = time.Now()
			}
			m.mu.Unlock()
		}

		_ = m.sender.AnswerCallback(ctx, queryID, "Status Refreshed!", false)
		text, btn := m.taskMgr.BuildStatusMessage(page)
		_ = m.editStatusID(ctx, peer, msgID, text, btn)

	case "page", "nex", "pre":
		page := 1
		totalPages := m.taskMgr.GetTotalPages()
		curr := m.getChatPage(chatID)

		if len(parts) >= 3 {
			page, _ = strconv.Atoi(parts[2])
		} else if parts[1] == "nex" {
			page = curr + 1
			if totalPages > 0 && page > totalPages {
				page = 1
			}
		} else if parts[1] == "pre" {
			page = curr - 1
			if page < 1 {
				page = totalPages
			}
		}

		if totalPages > 0 && page > totalPages {
			page = totalPages
		}
		if page < 1 {
			page = 1
		}

		// Update tracked page for this chat so subsequent edits stay on this page
		if chatID != 0 {
			m.mu.Lock()
			m.chatPages[chatID] = page
			if info, ok := m.statusReplies[chatID]; ok {
				info.CurrentPage = page
				info.LastEdit = time.Now()
			}
			m.mu.Unlock()
		}

		_ = m.sender.AnswerCallback(ctx, queryID, "", false)
		text, btn := m.taskMgr.BuildStatusMessage(page)
		_ = m.editStatusID(ctx, peer, msgID, text, btn)
	}
}

var (
	pressMu   sync.Mutex
	lastPress = map[string]time.Time{}
)

const statusPressGap = 2 * time.Second

// statusPressWait returns how long to wait before this status message may be pressed again (0 = now).
func statusPressWait(peer tg.InputPeerClass, msgID int) time.Duration {
	key := fmt.Sprintf("%d:%d", telegram.PeerToChatID(peer), msgID)
	pressMu.Lock()
	defer pressMu.Unlock()
	if t, ok := lastPress[key]; ok {
		if d := statusPressGap - time.Since(t); d > 0 {
			return d
		}
	}
	lastPress[key] = time.Now()
	if len(lastPress) > 500 {
		for k, t := range lastPress {
			if time.Since(t) > time.Minute {
				delete(lastPress, k)
			}
		}
	}
	return 0
}

// UpdateAllMessages periodically refreshes active status messages on their current active page
func (m *StatusModule) UpdateAllMessages(ctx context.Context, force bool) {
	// one update at a time: two at once each saw "no status in this chat" and both sent one
	if !m.updMu.TryLock() {
		if !force {
			return
		}
		m.updMu.Lock()
	}
	defer m.updMu.Unlock()
	// If no tasks are running, check if any status reply was created very recently (within 15s)
	// Brand new tasks being initiated should never have their status messages wiped!
	if m.taskMgr.Count() == 0 {
		m.mu.Lock()
		hasRecent := false
		for _, r := range m.statusReplies {
			if r != nil && time.Since(r.CreatedAt) < 15*time.Second {
				hasRecent = true
				break
			}
		}
		m.mu.Unlock()
		if !hasRecent {
			m.DeleteAllMessages(ctx)
		}
		return
	}

	// Auto-heal: If tasks are actively running in a chat, but no status message is currently tracked,
	// automatically recreate the status message using the known peer for that chat.
	activeChatTasks := make(map[int64]bool)
	for _, t := range m.taskMgr.GetAllTasks() {
		if cID := t.ChatID(); cID != 0 {
			activeChatTasks[cID] = true
		}
	}

	for cID := range activeChatTasks {
		m.mu.RLock()
		info, hasStatus := m.statusReplies[cID]
		peer, hasPeer := m.chatPeers[cID]
		m.mu.RUnlock()

		if (!hasStatus || info == nil || info.MessageID <= 0) && hasPeer && peer != nil {
			page := m.getChatPage(cID)
			text, btn := m.taskMgr.BuildStatusMessage(page)
			sentID, err := m.sendStatus(ctx, peer, text, 0, btn)
			if err == nil && sentID > 0 {
				m.mu.Lock()
				m.statusReplies[cID] = &StatusReplyInfo{
					ChatID:      cID,
					MessageID:   sentID,
					Peer:        peer,
					CurrentPage: page,
					LastEdit:    time.Now(),
					CreatedAt:   time.Now(),
				}
				m.mu.Unlock()
			}
		}
	}

	m.mu.Lock()
	if len(m.statusReplies) == 0 {
		m.mu.Unlock()
		return
	}
	replies := make([]*StatusReplyInfo, 0, len(m.statusReplies))
	for _, r := range m.statusReplies {
		replies = append(replies, r)
	}
	m.mu.Unlock()

	totalPages := m.taskMgr.GetTotalPages()

	for _, r := range replies {
		if r.MessageID == 0 {
			continue
		}
		minInterval := 3 * time.Second
		if force {
			minInterval = 2500 * time.Millisecond
		}
		if time.Since(r.LastEdit) < minInterval {
			continue
		}

		targetPage := r.CurrentPage
		if targetPage < 1 {
			targetPage = 1
		}
		if totalPages > 0 && targetPage > totalPages {
			targetPage = totalPages
			m.mu.Lock()
			r.CurrentPage = targetPage
			m.chatPages[r.ChatID] = targetPage
			m.mu.Unlock()
		}

		text, btn := m.taskMgr.BuildStatusMessage(targetPage)
		err := m.editStatus(ctx, r, text, btn)
		if err != nil {
			errStr := strings.ToUpper(err.Error())
			// MESSAGE_NOT_MODIFIED is normal Telegram behavior when text hasn't changed.
			// NEVER delete active status tracking on MESSAGE_NOT_MODIFIED!
			if strings.Contains(errStr, "MESSAGE_NOT_MODIFIED") {
				m.mu.Lock()
				r.LastEdit = time.Now()
				m.mu.Unlock()
				continue
			}
			// Rate limits / FloodWait / Too Many Requests: back off without dropping status tracking
			if strings.Contains(errStr, "TOO MANY REQUESTS") || strings.Contains(errStr, "RETRY AFTER") || strings.Contains(errStr, "FLOOD") {
				backoffSec := 4
				lower := strings.ToLower(errStr)
				if idx := strings.Index(lower, "retry after "); idx != -1 {
					fields := strings.Fields(lower[idx+len("retry after "):])
					if len(fields) > 0 {
						if n, pErr := strconv.Atoi(strings.Trim(fields[0], ",.")); pErr == nil && n > 0 {
							backoffSec = n
						}
					}
				}
				m.mu.Lock()
				r.LastEdit = time.Now().Add(time.Duration(backoffSec+1) * time.Second)
				m.mu.Unlock()
				continue
			}
			// Only drop tracking if the message or peer was actually deleted/invalid
			if strings.Contains(errStr, "MESSAGE_ID_INVALID") ||
				strings.Contains(errStr, "MESSAGE TO EDIT NOT FOUND") ||
				strings.Contains(errStr, "MESSAGE_EMPTY") ||
				strings.Contains(errStr, "CHAT_ADMIN_REQUIRED") ||
				strings.Contains(errStr, "PEER_ID_INVALID") ||
				strings.Contains(errStr, "MESSAGE_DELETE_FORBIDDEN") {
				m.mu.Lock()
				if curr, ok := m.statusReplies[r.ChatID]; ok && curr.MessageID == r.MessageID {
					delete(m.statusReplies, r.ChatID)
				}
				m.mu.Unlock()

				// Auto-heal immediately: If tasks are actively running in this chat,
				// send a fresh status message so the progress bar never disappears!
				if m.taskMgr.Count() > 0 {
					go func(cID int64, p tg.InputPeerClass, pg int) {
						time.Sleep(500 * time.Millisecond)
						m.mu.RLock()
						_, alreadyTracked := m.statusReplies[cID]
						m.mu.RUnlock()
						if !alreadyTracked && m.taskMgr.Count() > 0 {
							newText, newBtn := m.taskMgr.BuildStatusMessage(pg)
							sentID, sErr := m.sendStatus(context.Background(), p, newText, 0, newBtn)
							if sErr == nil && sentID > 0 {
								m.mu.Lock()
								m.statusReplies[cID] = &StatusReplyInfo{
									ChatID:      cID,
									MessageID:   sentID,
									Peer:        p,
									CurrentPage: pg,
									LastEdit:    time.Now(),
									CreatedAt:   time.Now(),
								}
								m.mu.Unlock()
							}
						}
					}(r.ChatID, r.Peer, targetPage)
				}
				continue
			}
		} else {
			m.mu.Lock()
			r.LastEdit = time.Now()
			m.mu.Unlock()
		}
	}
}

// sendStatus sends a status message (rich when RICH_MESSAGES is on, plain if that fails).
func (m *StatusModule) sendStatus(ctx context.Context, peer tg.InputPeerClass, text string, replyTo int, btn *telegram.ButtonMaker) (int, error) {
	if config.Get().RichMessages {
		if id, err := m.sender.SendRich(ctx, peer, richStatus(text), replyTo, btn); err == nil {
			return id, nil
		} else {
			log.Printf("[Status] rich message failed (%v), sending plain text", err)
		}
	}
	return m.sender.SendMessageWithButtons(ctx, peer, text, replyTo, btn, 3)
}

// editStatus edits the status; a plain message can't become rich, so then a new rich one replaces it.
func (m *StatusModule) editStatus(ctx context.Context, r *StatusReplyInfo, text string, btn *telegram.ButtonMaker) error {
	if !config.Get().RichMessages {
		return m.sender.EditMessageWithButtons(ctx, r.Peer, r.MessageID, text, btn, 3)
	}
	err := m.sender.EditRich(ctx, r.Peer, r.MessageID, richStatus(text), btn)
	if err == nil {
		m.mu.Lock()
		r.LastEdit = time.Now()
		m.mu.Unlock()
		return nil
	}
	if !richUnsupported(err) {
		return err // flood wait, not modified, network: keep the rich message, try next time
	}
	newID, sErr := m.sender.SendRich(ctx, r.Peer, richStatus(text), 0, btn)
	if sErr != nil {
		log.Printf("[Status] rich status failed (%v), using plain text", sErr)
		return m.sender.EditMessageWithButtons(ctx, r.Peer, r.MessageID, text, btn, 3)
	}
	old := r.MessageID
	m.mu.Lock()
	r.MessageID = newID
	r.LastEdit = time.Now()
	m.mu.Unlock()
	_ = m.sender.DeleteMessage(ctx, r.Peer, []int{old})
	return nil
}

// richUnsupported: the edit failed because of the rich format itself (then plain text is used);
// any other error (too many requests, not modified, timeout) must not turn the status plain.
func richUnsupported(err error) bool {
	e := strings.ToLower(err.Error())
	for _, k := range []string{"too many requests", "retry after", "flood", "not modified", "timeout", "deadline", "context", "connection", "eof"} {
		if strings.Contains(e, k) {
			return false
		}
	}
	return true
}

var cancelLineRe = regexp.MustCompile(`<b>╰</b> (?:<b>Cancel:</b> )?/c(?:ancel)?[^_\s]*_([^\s<]+)(</blockquote>)?\n*`)

// richStatus: the plain status with a Cancel button inside every task and a line between tasks.
func richStatus(text string) string {
	quoted := false
	text = cancelLineRe.ReplaceAllStringFunc(text, func(line string) string {
		sm := cancelLineRe.FindStringSubmatch(line)
		if sm[2] == "" { // STATUS_QUOTE off: an empty line and a line after every task
			return "<b>╰</b> " + telegram.RichButton("Cancel Task", "status cancel "+sm[1], "danger") + "\n<hr/>\n"
		}
		quoted = true
		return "<b>╰</b> " + telegram.RichButton("Cancel Task", "status cancel "+sm[1], "danger") + sm[2] + "<hr/>\n"
	})
	// a line only between tasks, none after the last one (above Bot Stats); without quotes
	// an empty line parts the last task from Bot Stats instead
	if i := strings.LastIndex(text, "<hr/>"); i >= 0 {
		if quoted {
			text = text[:i] + text[i+len("<hr/>"):]
		} else {
			text = text[:i] + text[i+len("<hr/>"):]
		}
	}
	// STATUS_HEADER on top: a line between it and the first task
	if h := strings.TrimSpace(config.Get().StatusHeader); h != "" && strings.HasPrefix(text, h+"\n\n") {
		text = h + "\n<hr/>\n" + text[len(h)+2:]
	}
	return telegram.ToRichHTML(text)
}

// editStatusID edits a status message by id (rich when RICH_MESSAGES is on).
func (m *StatusModule) editStatusID(ctx context.Context, peer tg.InputPeerClass, msgID int, text string, btn *telegram.ButtonMaker) error {
	if config.Get().RichMessages {
		err := m.sender.EditRich(ctx, peer, msgID, richStatus(text), btn)
		if err == nil || !richUnsupported(err) {
			return err // flood wait etc.: the next update edits it again, still rich
		}
	}
	return m.sender.EditMessageWithButtons(ctx, peer, msgID, text, btn, 3)
}

// taskUserTag: @username of the task's user, else his name as a mention.
// AskCancel: "Cancel this task?" with Yes / No, for the Cancel Task button and the /c command.
// A normal message (an ephemeral one could not be deleted): only the task's user (or owner/sudo)
// can press it. cmdMsgID is the user's /c command: the question replies to it and both go away
// together (after the answer or 30 seconds). From the button cmdMsgID is 0: the question replies
// to nothing, so deleting it can never take the status message with it.
func (m *StatusModule) AskCancel(ctx context.Context, peer tg.InputPeerClass, cmdMsgID int, task types.DownloadTask) {
	gid := task.GID()
	q := telegram.NewButtonMaker()
	q.IButtonStyled("✓ Yes, Cancel", "status ycancel "+gid, "danger")
	q.IButtonStyled("✘ No", "status ncancel "+gid, "primary")
	q.Row()
	text := fmt.Sprintf("%s\n<b>Cancel this task?</b>\n<code>%s</code>", taskUserTag(task), telegram.EscapeHTML(task.Name()))
	id, err := m.sender.SendMessageWithButtons(ctx, peer, text, cmdMsgID, q, 2)
	if err != nil || id <= 0 {
		return
	}
	if cmdMsgID <= 0 {
		m.sender.AutoDeleteMessage(peer, id, 30)
		return
	}
	go func() {
		time.Sleep(30 * time.Second)
		c, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = m.sender.DeleteMessage(c, peer, []int{id})
		_ = m.sender.DeleteMessage(c, peer, []int{cmdMsgID})
	}()
}

func taskUserTag(t interface {
	UserID() int64
}) string {
	if d, ok := t.(interface {
		StatusUsername() string
		StatusSenderName() string
	}); ok {
		if u := strings.TrimPrefix(strings.TrimSpace(d.StatusUsername()), "@"); u != "" {
			return "@" + u
		}
		if n := strings.TrimSpace(d.StatusSenderName()); n != "" {
			return fmt.Sprintf("<a href=\"tg://user?id=%d\">%s</a>", t.UserID(), telegram.EscapeHTML(n))
		}
	}
	return fmt.Sprintf("<a href=\"tg://user?id=%d\">User</a>", t.UserID())
}

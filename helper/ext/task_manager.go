package ext

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"azml-go/config"
	"azml-go/helper/telegram"
	"azml-go/types"
)

var (
	BotStartTime = time.Now()
)

func SetBotStartTime(t time.Time) {
	BotStartTime = t
}

type TaskManager struct {
	tasks map[string]types.DownloadTask
	mu    sync.RWMutex
}

var (
	GlobalTaskManager *TaskManager
	taskOnce          sync.Once

	queuedDL      = make(map[string]chan struct{})
	queuedUP      = make(map[string]chan struct{})
	queuedDLOrder []string
	queuedUPOrder []string
	nonQueuedDL   = make(map[string]struct{})
	nonQueuedUP   = make(map[string]struct{})
	queueLock     sync.Mutex
)

func popNextQueuedDL() (string, chan struct{}, bool) {
	for len(queuedDLOrder) > 0 {
		uid := queuedDLOrder[0]
		queuedDLOrder = queuedDLOrder[1:]
		if ch, ok := queuedDL[uid]; ok {
			delete(queuedDL, uid)
			return uid, ch, true
		}
	}
	for uid, ch := range queuedDL {
		delete(queuedDL, uid)
		return uid, ch, true
	}
	return "", nil, false
}

func popNextQueuedUP() (string, chan struct{}, bool) {
	for len(queuedUPOrder) > 0 {
		uid := queuedUPOrder[0]
		queuedUPOrder = queuedUPOrder[1:]
		if ch, ok := queuedUP[uid]; ok {
			delete(queuedUP, uid)
			return uid, ch, true
		}
	}
	for uid, ch := range queuedUP {
		delete(queuedUP, uid)
		return uid, ch, true
	}
	return "", nil, false
}

func GetTaskManager() *TaskManager {
	taskOnce.Do(func() {
		GlobalTaskManager = &TaskManager{
			tasks: make(map[string]types.DownloadTask),
		}
	})
	return GlobalTaskManager
}

func (m *TaskManager) AddTask(t types.DownloadTask) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.tasks[t.GID()] = t
}

func (m *TaskManager) RemoveTask(gid string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.tasks, gid)
}

// NewTaskGID: a short task id for /c<suffix>_<id> (and /cancel<suffix>_<id>), 6 hex chars,
// drawn again if a running task already has it
func NewTaskGID() string {
	for i := 0; i < 20; i++ {
		g := RandomHex(3)
		if GetTaskManager().GetTask(g) == nil {
			return g
		}
	}
	return RandomHex(5)
}

func (m *TaskManager) GetTask(gid string) types.DownloadTask {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.tasks[gid]
}

func (m *TaskManager) GetAllTasks() []types.DownloadTask {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var list []types.DownloadTask
	for _, t := range m.tasks {
		list = append(list, t)
	}
	return list
}

func (m *TaskManager) Count() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.tasks)
}

func (m *TaskManager) CountUserTasks(userID int64) int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	count := 0
	for _, t := range m.tasks {
		if t.UserID() == userID {
			count++
		}
	}
	return count
}

func (m *TaskManager) GetTotalPages() int {
	m.mu.RLock()
	defer m.mu.RUnlock()

	totalTasks := len(m.tasks)
	if totalTasks == 0 {
		return 0
	}
	cfg := config.Get()
	limit := cfg.StatusLimit
	if limit <= 0 {
		limit = 4
	}
	return (totalTasks + limit - 1) / limit
}

func (m *TaskManager) CancelAll(statusFilter string) int {
	m.mu.Lock()
	defer m.mu.Unlock()

	cancelled := 0
	for gid, t := range m.tasks {
		if statusFilter == "all" || strings.EqualFold(string(t.Status()), statusFilter) {
			_ = t.Cancel()
			delete(m.tasks, gid)
			cancelled++
		}
	}
	return cancelled
}

func (m *TaskManager) BuildStatusMessage(page int) (string, *telegram.ButtonMaker) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	tasks := make([]types.DownloadTask, 0, len(m.tasks))
	for _, t := range m.tasks {
		tasks = append(tasks, t)
	}

	totalTasks := len(tasks)
	if totalTasks == 0 {
		mem := GetMemoryStats()
		uptime := TimeSinceFormatted(BotStartTime)
		noTaskMsg := fmt.Sprintf("<i>%s</i>\n\n"+
			"⌬ <b><i>%s</i></b>\n"+
			"<blockquote><b>╭</b> <b>Active Tasks:</b> 0\n"+
			"<b>┊</b> <b>Ram:</b> %.1f%% | <b>Cpu:</b> %.1f%%\n"+
			"<b>┊</b> <b>Uptime:</b> %s\n"+
			"<b>╰</b> <b>Free:</b> %s</blockquote>",
			telegram.ToSmallCaps("No Active Tasks Running!"),
			"Bot Stats",
			mem.OSPercent, GetCPUPercent(), uptime, diskFreeText())
		btn := telegram.NewButtonMaker()
		btn.IButtonStyled("♻️", "status ref 1", "primary")
		btn.Row()
		return noTaskMsg, btn
	}

	// Deterministic sort by task start time so pages stay stable across edits
	sort.Slice(tasks, func(i, j int) bool {
		return tasks[i].StartTime().Before(tasks[j].StartTime())
	})

	cfg := config.Get()
	limit := cfg.StatusLimit
	if limit <= 0 {
		limit = 4
	}

	totalPages := (totalTasks + limit - 1) / limit
	if page < 1 {
		page = 1
	}
	if page > totalPages {
		page = totalPages
	}

	start := (page - 1) * limit
	end := start + limit
	if end > totalTasks {
		end = totalTasks
	}

	var totalDL float64
	var totalUL float64
	for _, t := range tasks {
		spd := t.Speed()
		switch t.Status() {
		case types.StatusUploading:
			totalUL += spd
		case types.StatusDownloading:
			totalDL += spd // processing steps (zip, split, FFmpeg) are not network speed
		}
	}

	var sb strings.Builder
	// the STATUS_HEADER text exactly as set (HTML if it has tags), then an empty line
	if h := strings.TrimSpace(config.Get().StatusHeader); h != "" {
		sb.WriteString(h + "\n\n")
	}

	for i := start; i < end; i++ {
		t := tasks[i]
		pct := t.Progress()
		bar := makeProgressBar(pct)
		elapsed := TimeSinceFormatted(t.StartTime())
		user := fmt.Sprintf("User %d", t.UserID())
		inMode := "#Leech | #Aria2"
		if displayTask, ok := t.(interface {
			StatusUsername() string
			StatusSenderName() string
			StatusInputMode() string
		}); ok {
			if username := strings.TrimSpace(displayTask.StatusUsername()); username != "" {
				user = "@" + strings.TrimPrefix(username, "@")
			} else if name := strings.TrimSpace(displayTask.StatusSenderName()); name != "" {
				user = name
			}
			if mode := strings.TrimSpace(displayTask.StatusInputMode()); mode != "" {
				inMode = mode
			}
		} else if strings.HasPrefix(t.GID(), "yt_") {
			inMode = "#Leech | #ytdlp"
		}
		engine := strings.SplitN(t.Engine(), " [", 2)[0]

		qOpen, qClose := "<blockquote>", "</blockquote>" // STATUS_QUOTE: the task in a quote
		if !config.Get().StatusQuote {
			qOpen, qClose = "", ""
		}
		sb.WriteString(fmt.Sprintf("%s<b>╭</b> <b>Name:</b> <code>%s</code>\n", qOpen, telegram.EscapeHTML(SanitizeFilename(t.Name()))))
		sb.WriteString(fmt.Sprintf("<b>┊</b> [%s] <i>%.1f%%</i>\n", bar, pct))
		statusText := string(t.Status())
		if t.Status() == types.StatusProcessing {
			statusText = engine // the step itself: Screenshots, Thumbnail, MediaInfo...
		}
		if p, n := QueuePosition(t.GID(), t.Status()); p > 0 { // its place in the queue
			statusText += fmt.Sprintf(" (#%d of %d)", p, n)
		}
		statusHTML := telegram.EscapeHTML(statusText)
		// with DELETE_LINKS off the command stays: the status word links to it (like WZML-X)
		if !config.Get().DeleteLinks {
			if lt, ok := t.(interface{ StatusCommandLink() string }); ok {
				if link := lt.StatusCommandLink(); link != "" {
					statusHTML = fmt.Sprintf("<a href=\"%s\">%s</a>", link, statusHTML)
				}
			}
		}
		sb.WriteString(fmt.Sprintf("<b>┊</b> <b>Status:</b> <i>%s</i>\n", statusHTML))
		sb.WriteString(fmt.Sprintf("<b>┊</b> <b>Processed:</b> %s of %s\n", GetReadableFileSize(t.DownloadedBytes()), GetReadableFileSize(t.Size())))
		sb.WriteString(fmt.Sprintf("<b>┊</b> <b>Speed:</b> %s/s\n", GetReadableFileSize(int64(t.Speed()))))
		sb.WriteString(fmt.Sprintf("<b>┊</b> <b>ETA:</b> %s | <b>Elapsed:</b> %s\n", telegram.EscapeHTML(t.ETA()), telegram.EscapeHTML(elapsed)))
		if ut, ok := t.(interface{ Peers() (int, int, bool) }); ok {
			if se, le, isT := ut.Peers(); isT && t.Status() == types.StatusDownloading {
				sb.WriteString(fmt.Sprintf("<b>┊</b> <b>Seeders:</b> %d | <b>Leechers:</b> %d\n", se, le))
			}
		}
		sb.WriteString(fmt.Sprintf("<b>┊</b> <b>Engine:</b> %s\n", telegram.EscapeHTML(engine)))
		sb.WriteString(fmt.Sprintf("<b>┊</b> <b>Mode:</b> %s\n", telegram.EscapeHTML(inMode))) // like the Python bot: #Leech | #Aria2
		sb.WriteString(fmt.Sprintf("<b>┊</b> <b>User:</b> <code>%s</code>\n", telegram.EscapeHTML(user)))
		sb.WriteString(fmt.Sprintf("<b>╰</b> <b>Cancel:</b> /c%s_%s%s\n\n", telegram.EscapeHTML(telegram.Suffix()), telegram.EscapeHTML(t.GID()), qClose))
	}

	mem := GetMemoryStats()
	uptime := TimeSinceFormatted(BotStartTime)

	sb.WriteString("⌬ <b><i>Bot Stats</i></b>\n")
	sb.WriteString(fmt.Sprintf("<blockquote><b>╭</b> <b>Active Tasks:</b> %d\n", totalTasks))
	sb.WriteString(fmt.Sprintf("<b>┊</b> <b>Ram:</b> %.1f%% | <b>Cpu:</b> %.1f%%\n", mem.OSPercent, GetCPUPercent()))
	sb.WriteString(fmt.Sprintf("<b>┊</b> <b>Uptime:</b> %s\n", uptime))
	sb.WriteString(fmt.Sprintf("<b>┊</b> <b>Free:</b> %s\n", diskFreeText()))
	sb.WriteString(fmt.Sprintf("<b>╰</b> <b>DL:</b> %s/s | <b>Ul:</b> %s/s</blockquote>", GetReadableFileSize(int64(totalDL)), GetReadableFileSize(int64(totalUL))))

	btn := telegram.NewButtonMaker()

	// Bottom action bar: Refresh only (or Pagination: Prev, Refresh/Pages, Next) with color buttons
	if totalPages > 1 {
		prevPage := page - 1
		if prevPage < 1 {
			prevPage = totalPages
		}
		nextPage := page + 1
		if nextPage > totalPages {
			nextPage = 1
		}

		btn.IButtonStyled("⫷", fmt.Sprintf("status page %d", prevPage), "primary")
		btn.IButtonStyled(fmt.Sprintf("⌬ %s %d/%d", telegram.ToSmallCaps("Pages"), page, totalPages), fmt.Sprintf("status ref %d", page), "primary")
		btn.IButtonStyled("⫸", fmt.Sprintf("status page %d", nextPage), "primary")
		btn.Row()
	} else {
		// one page: the overview and the refresh, like the Python bot
		btn.IButtonStyled("☲", "status ov", "primary")
		btn.IButtonStyled("♻️", fmt.Sprintf("status ref %d", page), "primary")
		btn.Row()
	}

	return sb.String(), btn
}

func makeProgressBar(pct float64) string {
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	const totalBlocks = 12
	cFull := int(pct * totalBlocks / 100)
	remainder := pct*totalBlocks/100 - float64(cFull)
	var sb strings.Builder
	for i := 0; i < cFull; i++ {
		sb.WriteString("⬤")
	}
	if cFull < totalBlocks && remainder >= 0.5 {
		sb.WriteString("◔")
		cFull++
	}
	for i := cFull; i < totalBlocks; i++ {
		sb.WriteString("○")
	}
	return sb.String()
}

// QueueTask implements types.DownloadTask for tasks in QueueDL or QueueUp states
type QueueTask struct {
	gid       string
	name      string
	size      int64
	status    types.TaskStatus
	cancelFn  context.CancelFunc
	startTime time.Time
	chatID    int64
	userID    int64
	msgID     int
	mu        sync.RWMutex
}

func NewQueueTask(gid, name string, size int64, status types.TaskStatus, chatID, userID int64, msgID int, cancelFn context.CancelFunc) *QueueTask {
	return &QueueTask{
		gid:       gid,
		name:      name,
		size:      size,
		status:    status,
		cancelFn:  cancelFn,
		startTime: time.Now(),
		chatID:    chatID,
		userID:    userID,
		msgID:     msgID,
	}
}

func (q *QueueTask) GID() string            { return q.gid }
func (q *QueueTask) Name() string           { return q.name }
func (q *QueueTask) Size() int64            { return q.size }
func (q *QueueTask) DownloadedBytes() int64 { return 0 }
func (q *QueueTask) Speed() float64         { return 0 }
func (q *QueueTask) ETA() string            { return "-" }
func (q *QueueTask) Progress() float64      { return 0 }
func (q *QueueTask) Status() types.TaskStatus {
	q.mu.RLock()
	defer q.mu.RUnlock()
	return q.status
}
func (q *QueueTask) Engine() string       { return "Sleep v0" }
func (q *QueueTask) StartTime() time.Time { return q.startTime }
func (q *QueueTask) MessageID() int       { return q.msgID }
func (q *QueueTask) ChatID() int64        { return q.chatID }
func (q *QueueTask) UserID() int64        { return q.userID }
func (q *QueueTask) Cancel() error {
	q.mu.Lock()
	cancel := q.cancelFn
	q.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	ReleaseFromQueue(q.gid)
	return nil
}

// UnifiedTask tracks the entire lifecycle of a leech task across all phases
type UnifiedTask struct {
	cmdLink    string // t.me link of the command message (supergroups), "" if none
	gid        string
	name       string
	username   string
	senderName string
	inputMode  string
	size       int64
	downloaded int64
	speed      float64
	eta        string
	progress   float64
	status     types.TaskStatus
	engine     string
	startTime  time.Time
	messageID  int
	chatID     int64
	userID     int64
	cancelFn   context.CancelFunc
	seeders    int
	leechers   int
	isTorrent  bool
	mu         sync.RWMutex

	// a batch (several files / parts): /status shows the whole task like the Python bot, not
	// one file after another. Each file reports its own progress; batchDone sums the ones done.
	batch      bool
	batchName  string // "" = keep the names the files set
	batchTotal int64
	batchDone  int64
	itemCur    int64
	itemTotal  int64
}

// BeginBatch: from now on the uploads of all the files count as one task of total bytes
// (name "" keeps the file names). EndBatch stops it.
func (u *UnifiedTask) BeginBatch(name string, total int64) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.batch, u.batchName, u.batchTotal, u.batchDone, u.itemCur, u.itemTotal = true, name, total, 0, 0, 0
	if name != "" {
		u.name = filepath.Base(name)
	}
	if total > 0 {
		u.size = total
	}
}

func (u *UnifiedTask) EndBatch() {
	u.mu.Lock()
	u.batch = false
	u.mu.Unlock()
}

// ClearPeers: no more seeders / leechers line (the torrent part is over).
func (t *UnifiedTask) ClearPeers() {
	t.mu.Lock()
	t.seeders, t.leechers, t.isTorrent = 0, 0, false
	t.mu.Unlock()
}

// SetPeers shows seeders / leechers of a torrent in the status.
func (t *UnifiedTask) SetPeers(seeders, leechers int) {
	t.mu.Lock()
	t.seeders, t.leechers, t.isTorrent = seeders, leechers, true
	t.mu.Unlock()
}

// Peers returns the torrent peers (ok=false when not a torrent).
func (t *UnifiedTask) Peers() (int, int, bool) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.seeders, t.leechers, t.isTorrent
}

func NewUnifiedTask(gid, name string, size int64, chatID, userID int64, msgID int, cancelFn context.CancelFunc) *UnifiedTask {
	cleanName := name
	if cleanName != "" {
		cleanName = filepath.Base(cleanName)
	}
	return &UnifiedTask{
		gid:       gid,
		name:      cleanName,
		size:      size,
		status:    types.StatusDownloading,
		engine:    "Aria2c [MaxSpeed 16c]",
		startTime: time.Now(),
		chatID:    chatID,
		userID:    userID,
		messageID: msgID,
		cancelFn:  cancelFn,
		eta:       "-",
	}
}

func (u *UnifiedTask) GID() string { return u.gid }
func (u *UnifiedTask) StatusUsername() string {
	u.mu.RLock()
	defer u.mu.RUnlock()
	return u.username
}
func (u *UnifiedTask) StatusSenderName() string {
	u.mu.RLock()
	defer u.mu.RUnlock()
	return u.senderName
}
func (u *UnifiedTask) StatusCommandLink() string {
	u.mu.RLock()
	defer u.mu.RUnlock()
	return u.cmdLink
}

// SetCommandMessage remembers the user's command message, for the link on the Status word
func (u *UnifiedTask) SetCommandMessage(chatID int64, msgID int) {
	const supergroupBase = -1000000000000
	if msgID <= 0 || chatID >= supergroupBase {
		return // a private chat or a small group has no t.me link
	}
	raw := -(chatID - supergroupBase)
	link := fmt.Sprintf("https://t.me/c/%d/%d", raw, msgID)
	if name := telegram.ChannelUsername(raw); name != "" { // a public group: its public link
		link = fmt.Sprintf("https://t.me/%s/%d", name, msgID)
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	u.cmdLink = link
}

func (u *UnifiedTask) StatusInputMode() string {
	u.mu.RLock()
	defer u.mu.RUnlock()
	return u.inputMode
}
func (u *UnifiedTask) SetStatusDisplay(username, senderName, inputMode string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.username = username
	u.senderName = senderName
	u.inputMode = inputMode
}

// SetInputMode: the Mode line of /status (" #tjgd (Zip) | #Aria2"), set again when the source is known.
func (u *UnifiedTask) SetInputMode(mode string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.inputMode = mode
}
func (u *UnifiedTask) Name() string {
	u.mu.RLock()
	defer u.mu.RUnlock()
	return u.name
}
func (u *UnifiedTask) Size() int64 {
	u.mu.RLock()
	defer u.mu.RUnlock()
	return u.size
}
func (u *UnifiedTask) DownloadedBytes() int64 {
	u.mu.RLock()
	defer u.mu.RUnlock()
	return u.downloaded
}
func (u *UnifiedTask) Speed() float64 {
	u.mu.RLock()
	defer u.mu.RUnlock()
	return u.speed
}
func (u *UnifiedTask) ETA() string {
	u.mu.RLock()
	defer u.mu.RUnlock()
	return u.eta
}
func (u *UnifiedTask) Progress() float64 {
	u.mu.RLock()
	defer u.mu.RUnlock()
	return u.progress
}
func (u *UnifiedTask) Status() types.TaskStatus {
	u.mu.RLock()
	defer u.mu.RUnlock()
	return u.status
}
func (u *UnifiedTask) Engine() string {
	u.mu.RLock()
	defer u.mu.RUnlock()
	return u.engine
}
func (u *UnifiedTask) StartTime() time.Time { return u.startTime }
func (u *UnifiedTask) MessageID() int       { return u.messageID }
func (u *UnifiedTask) ChatID() int64        { return u.chatID }
func (u *UnifiedTask) UserID() int64        { return u.userID }

func (u *UnifiedTask) Cancel() error {
	u.mu.Lock()
	u.status = types.StatusPaused
	cancel := u.cancelFn
	u.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return nil
}

func (u *UnifiedTask) SetProgress(downloaded, size int64, speed float64, eta string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.batch && u.status == types.StatusUploading && u.batchTotal > 0 {
		// a new file / part starts again from 0: the one before is done
		if downloaded < u.itemCur {
			u.batchDone += u.itemTotal
		}
		u.itemCur = downloaded
		if size > 0 {
			u.itemTotal = size
		}
		done := u.batchDone + downloaded
		if done > u.batchTotal {
			done = u.batchTotal
		}
		u.downloaded, u.size, u.speed = done, u.batchTotal, speed
		u.eta = eta
		if speed > 0 {
			u.eta = GetReadableTime(int64(float64(u.batchTotal-done) / speed))
		}
		u.progress = float64(done) / float64(u.batchTotal) * 100
		return
	}
	u.downloaded = downloaded
	if size > 0 {
		u.size = size
	}
	u.speed = speed
	u.eta = eta
	if u.size > 0 {
		p := (float64(u.downloaded) / float64(u.size)) * 100
		if p > 100 {
			p = 100
		}
		u.progress = p
	}
}

func (u *UnifiedTask) SetStatus(status types.TaskStatus, engine string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.status = status
	if engine != "" {
		u.engine = engine
	}
}

func (u *UnifiedTask) SetEngine(engine string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if engine != "" {
		u.engine = engine
	}
}

func (u *UnifiedTask) SetName(name string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.batch && u.batchName != "" {
		return // the batch keeps the task name
	}
	clean := filepath.Base(name)
	if clean != "" && clean != "." && clean != "/" {
		u.name = clean
	}
}

func (u *UnifiedTask) SetSize(size int64) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.batch && u.batchTotal > 0 && u.status == types.StatusUploading {
		return
	}
	if size > 0 {
		u.size = size
	}
}

// AcquireDownloadQueue checks whether a task needs to be queued for downloading.
// If limits require queuing, it registers a QueueTask (status QueueDL, engine Sleep v0)
// into GlobalTaskManager and blocks until released or context cancelled.
func AcquireDownloadQueue(ctx context.Context, uid, name string, size int64, chatID, userID int64, msgID int, cancelFn context.CancelFunc) (bool, error) {
	cfg := config.Get()
	allLimit := cfg.QueueAll
	dlLimit := cfg.QueueDownload

	var waitChan chan struct{}
	queued := false

	queueLock.Lock()
	dl := len(nonQueuedDL)
	up := len(nonQueuedUP)

	if (allLimit > 0 && dl+up >= allLimit && (dlLimit == 0 || dl >= dlLimit)) || (dlLimit > 0 && dl >= dlLimit) {
		queued = true
		waitChan = make(chan struct{})
		queuedDL[uid] = waitChan
		queuedDLOrder = append(queuedDLOrder, uid)
	} else {
		nonQueuedDL[uid] = struct{}{}
	}
	queueLock.Unlock()

	if queued {
		log.Printf("[Queue] Task added to QueueDL: %s (UID: %s)", name, uid)
		if existing := GetTaskManager().GetTask(uid); existing != nil {
			if u, ok := existing.(*UnifiedTask); ok {
				u.SetStatus(types.StatusQueuedDL, "Sleep v0")
			}
		} else {
			qTask := NewQueueTask(uid, name, size, types.StatusQueuedDL, chatID, userID, msgID, cancelFn)
			GetTaskManager().AddTask(qTask)
		}

		select {
		case <-waitChan:
			log.Printf("[Queue] Task woken up from QueueDL: %s (UID: %s)", name, uid)
			if existing := GetTaskManager().GetTask(uid); existing != nil {
				if u, ok := existing.(*UnifiedTask); ok {
					u.SetStatus(types.StatusDownloading, "Telegram MTProto")
				}
			}
			return true, nil
		case <-ctx.Done():
			queueLock.Lock()
			delete(queuedDL, uid)
			queueLock.Unlock()
			GetTaskManager().RemoveTask(uid)
			StartFromQueued()
			return true, ctx.Err()
		}
	}

	return false, nil
}

// QueuePosition: the place of a waiting task in its queue (download or upload) and how
// many wait there; 0 when it does not wait.
func QueuePosition(uid string, st types.TaskStatus) (int, int) {
	queueLock.Lock()
	defer queueLock.Unlock()
	order, waiting := queuedDLOrder, queuedDL
	if st == types.StatusQueuedUP {
		order, waiting = queuedUPOrder, queuedUP
	} else if st != types.StatusQueuedDL {
		return 0, 0
	}
	pos, n := 0, 0
	for _, u := range order {
		if _, ok := waiting[u]; !ok {
			continue // left the queue (cancelled / started)
		}
		n++
		if u == uid {
			pos = n
		}
	}
	return pos, n
}

// ReleaseDownload removes a task from nonQueuedDL and signals the next queued task.
func ReleaseDownload(uid string) {
	queueLock.Lock()
	delete(nonQueuedDL, uid)
	delete(queuedDL, uid)
	queueLock.Unlock()

	StartFromQueued()
}

// AcquireUploadQueue checks whether a task needs to be queued for uploading.
// If limits require queuing, it registers a QueueTask (status QueueUp, engine Sleep v0)
// and blocks until released or context cancelled.
func AcquireUploadQueue(ctx context.Context, uid, name string, size int64, chatID, userID int64, msgID int, cancelFn context.CancelFunc) (bool, error) {
	cfg := config.Get()
	allLimit := cfg.QueueAll
	upLimit := cfg.QueueUpload

	var waitChan chan struct{}
	queued := false

	queueLock.Lock()
	dl := len(nonQueuedDL)
	up := len(nonQueuedUP)

	if (allLimit > 0 && dl+up >= allLimit && (upLimit == 0 || up >= upLimit)) || (upLimit > 0 && up >= upLimit) {
		queued = true
		waitChan = make(chan struct{})
		queuedUP[uid] = waitChan
		queuedUPOrder = append(queuedUPOrder, uid)
	} else {
		nonQueuedUP[uid] = struct{}{}
	}
	queueLock.Unlock()

	if queued {
		log.Printf("[Queue] Task added to QueueUp: %s (UID: %s)", name, uid)
		if existing := GetTaskManager().GetTask(uid); existing != nil {
			if u, ok := existing.(*UnifiedTask); ok {
				u.SetStatus(types.StatusQueuedUP, "Sleep v0")
			}
		} else {
			qTask := NewQueueTask(uid, name, size, types.StatusQueuedUP, chatID, userID, msgID, cancelFn)
			GetTaskManager().AddTask(qTask)
		}

		select {
		case <-waitChan:
			log.Printf("[Queue] Task woken up from QueueUp: %s (UID: %s)", name, uid)
			if existing := GetTaskManager().GetTask(uid); existing != nil {
				if u, ok := existing.(*UnifiedTask); ok {
					u.SetStatus(types.StatusUploading, "MTProto")
				}
			}
			return true, nil
		case <-ctx.Done():
			queueLock.Lock()
			delete(queuedUP, uid)
			queueLock.Unlock()
			GetTaskManager().RemoveTask(uid)
			StartFromQueued()
			return true, ctx.Err()
		}
	}

	return false, nil
}

// ReleaseUpload removes a task from nonQueuedUP and signals the next queued task.
func ReleaseUpload(uid string) {
	queueLock.Lock()
	delete(nonQueuedUP, uid)
	delete(queuedUP, uid)
	queueLock.Unlock()

	StartFromQueued()
}

// ForceStart: a task waiting in a queue starts now, over the queue limits (like WZML-X /forcestart).
// false when it does not wait.
func ForceStart(uid string) bool {
	queueLock.Lock()
	defer queueLock.Unlock()
	if ch, ok := queuedDL[uid]; ok {
		delete(queuedDL, uid)
		nonQueuedDL[uid] = struct{}{}
		close(ch)
		return true
	}
	if ch, ok := queuedUP[uid]; ok {
		delete(queuedUP, uid)
		nonQueuedUP[uid] = struct{}{}
		close(ch)
		return true
	}
	return false
}

// ReleaseFromQueue releases a task if it was in either queue.
func ReleaseFromQueue(uid string) {
	queueLock.Lock()
	if ch, ok := queuedDL[uid]; ok {
		delete(queuedDL, uid)
		close(ch)
	}
	if ch, ok := queuedUP[uid]; ok {
		delete(queuedUP, uid)
		close(ch)
	}
	delete(nonQueuedDL, uid)
	delete(nonQueuedUP, uid)
	queueLock.Unlock()

	StartFromQueued()
}

// StartFromQueued inspects queue limits and awakens waiting tasks exactly like Python AZML.
func StartFromQueued() {
	queueLock.Lock()
	defer queueLock.Unlock()

	cfg := config.Get()
	allLimit := cfg.QueueAll
	dlLimit := cfg.QueueDownload
	upLimit := cfg.QueueUpload

	dl := len(nonQueuedDL)
	up := len(nonQueuedUP)

	if allLimit > 0 {
		all := dl + up
		if all < allLimit {
			fTasks := allLimit - all
			// Priority to uploads first (same as Python AZML)
			for len(queuedUP) > 0 && (upLimit == 0 || up < upLimit) && fTasks > 0 {
				uid, ch, ok := popNextQueuedUP()
				if !ok {
					break
				}
				nonQueuedUP[uid] = struct{}{}
				close(ch)
				up++
				fTasks--
			}
			// Then downloads
			for len(queuedDL) > 0 && (dlLimit == 0 || dl < dlLimit) && fTasks > 0 {
				uid, ch, ok := popNextQueuedDL()
				if !ok {
					break
				}
				nonQueuedDL[uid] = struct{}{}
				close(ch)
				dl++
				fTasks--
			}
		}
		return
	}

	// No allLimit: independent upload queue
	if upLimit > 0 {
		for len(queuedUP) > 0 && up < upLimit {
			uid, ch, ok := popNextQueuedUP()
			if !ok {
				break
			}
			nonQueuedUP[uid] = struct{}{}
			close(ch)
			up++
		}
	} else {
		for {
			uid, ch, ok := popNextQueuedUP()
			if !ok {
				break
			}
			nonQueuedUP[uid] = struct{}{}
			close(ch)
		}
	}

	// Independent download queue
	if dlLimit > 0 {
		for len(queuedDL) > 0 && dl < dlLimit {
			uid, ch, ok := popNextQueuedDL()
			if !ok {
				break
			}
			nonQueuedDL[uid] = struct{}{}
			close(ch)
			dl++
		}
	} else {
		for {
			uid, ch, ok := popNextQueuedDL()
			if !ok {
				break
			}
			nonQueuedDL[uid] = struct{}{}
			close(ch)
		}
	}
}

// diskFreeText: free space of the downloads disk, "12.3GB [45.0%]".
func diskFreeText() string {
	path := "/"
	if c := config.Get(); c.DownloadDir != "" {
		if _, err := os.Stat(c.DownloadDir); err == nil {
			path = c.DownloadDir
		}
	}
	total, _, free, _ := GetDiskUsage(path)
	pct := 0.0
	if total > 0 {
		pct = float64(free) / float64(total) * 100
	}
	return fmt.Sprintf("%s [%.1f%%]", GetReadableFileSize(int64(free)), pct)
}

// BuildOverview: the ☲ page of the status (like the Python bot): how many tasks are in every
// state and the total speeds. It stays until the next status refresh, or Back.
func (m *TaskManager) BuildOverview() (string, *telegram.ButtonMaker) {
	count := map[types.TaskStatus]int{}
	var dl, ul float64
	var sample, convert, vtools, other int // the processing steps, by what they do
	for _, t := range m.GetAllTasks() {
		st := t.Status()
		count[st]++
		switch st {
		case types.StatusDownloading:
			dl += t.Speed()
		case types.StatusUploading:
			ul += t.Speed()
		case types.StatusProcessing:
			step := t.Engine()
			switch {
			case strings.HasPrefix(step, "Sample Video"):
				sample++
			case strings.HasPrefix(step, "Convert"), strings.HasPrefix(step, "Extract"):
				convert++
			case strings.HasPrefix(step, "Video Tools"), strings.HasPrefix(step, "Translating"), strings.HasPrefix(step, "Waiting"):
				vtools++
			default:
				other++
			}
		}
	}
	c := func(s types.TaskStatus) int { return count[s] }
	text := fmt.Sprintf("㊂ <b><u>Tasks Overview :</u></b>\n\n"+
		"<blockquote><b>╭</b> <b>Download:</b> %d | <b>Upload:</b> %d\n"+
		"<b>┊</b> <b>Archive:</b> %d | <b>Extract:</b> %d\n"+
		"<b>┊</b> <b>Split:</b> %d | <b>FFmpeg:</b> %d\n"+
		"<b>┊</b> <b>QueueDL:</b> %d | <b>QueueUP:</b> %d\n"+
		"<b>┊</b> <b>Paused:</b> %d | <b>SamVideo:</b> %d\n"+
		"<b>┊</b> <b>Convert:</b> %d | <b>Video Tools:</b> %d\n"+
		"<b>╰</b> <b>Other Steps:</b> %d</blockquote>\n\n"+
		"<blockquote><b>╭</b> <b>Total Download Speed:</b> %s/s\n"+
		"<b>╰</b> <b>Total Upload Speed:</b> %s/s</blockquote>",
		c(types.StatusDownloading), c(types.StatusUploading),
		c(types.StatusArchiving), c(types.StatusExtracting),
		c(types.StatusSplitting), c(types.StatusFFmpeg),
		c(types.StatusQueuedDL), c(types.StatusQueuedUP),
		c(types.StatusPaused), sample,
		convert, vtools, other,
		GetReadableFileSize(int64(dl)), GetReadableFileSize(int64(ul)))
	btn := telegram.NewButtonMaker()
	btn.IButtonStyled("Back", "status ovback", "primary")
	btn.Row()
	return text, btn
}

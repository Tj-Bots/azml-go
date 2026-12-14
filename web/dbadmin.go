package web

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"math/big"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"azml-go/config"
	"azml-go/helper/ext"
)

// The DB manager: a Telegram mini app opened by /dbinfo. Every API call carries the initData that
// Telegram signs with the bot token; only the OWNER_ID passes. Deleting needs the typed name AND
// a one-time code the bot sends to the owner's chat.

//go:embed dbadmin.html
var dbAdminHTML string

var (
	// set by /dbinfo: where the code and the notices go (the owner's chat)
	hookMu      sync.Mutex
	ownerNotify func(text string)
	ownerFile   func(name string, data []byte, caption string)

	dbPendMu sync.Mutex
	dbPend   *dbPending
	dbLogMu  sync.Mutex
	dbLog    []dbLogEntry
)

type dbPending struct {
	db, col, code string
	exp           time.Time
	tries         int
}

type dbLogEntry struct {
	At     string `json:"at"`
	Action string `json:"action"`
	Target string `json:"target"`
}

// SetDBAdminHooks: the chat of /dbinfo receives the delete code, the notices and the exported files.
func SetDBAdminHooks(notify func(text string), file func(name string, data []byte, caption string)) {
	hookMu.Lock()
	ownerNotify, ownerFile = notify, file
	hookMu.Unlock()
}

// DBAdminURL: the address of the mini app ("" when BASE_URL is not an https address).
func DBAdminURL() string {
	b := strings.TrimRight(strings.TrimSpace(config.Get().BaseURL), "/")
	if b == "" {
		return ""
	}
	if !strings.Contains(b, "://") {
		b = "https://" + b
	}
	if !strings.HasPrefix(b, "https://") {
		return ""
	}
	return b + "/dbadmin"
}

func registerDBAdmin(mux *http.ServeMux) {
	mux.HandleFunc("/dbadmin", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte(dbAdminHTML))
	})
	mux.HandleFunc("/dbadmin/api/", handleDBAdminAPI)
}

// validInitData checks Telegram's signature (HMAC-SHA256 with the key derived from the bot token),
// that it is fresh and that it belongs to the owner.
func validInitData(raw string) bool {
	cfg := config.Get()
	if raw == "" || cfg.OwnerID == 0 || cfg.BotToken == "" {
		return false
	}
	vals, err := url.ParseQuery(raw)
	if err != nil {
		return false
	}
	hash := vals.Get("hash")
	if hash == "" {
		return false
	}
	var parts []string
	for k, v := range vals {
		if k == "hash" || len(v) == 0 {
			continue
		}
		parts = append(parts, k+"="+v[0])
	}
	sort.Strings(parts)
	mac := hmac.New(sha256.New, []byte("WebAppData"))
	mac.Write([]byte(cfg.BotToken))
	secret := mac.Sum(nil)
	mac2 := hmac.New(sha256.New, secret)
	mac2.Write([]byte(strings.Join(parts, "\n")))
	want := hex.EncodeToString(mac2.Sum(nil))
	if subtle.ConstantTimeCompare([]byte(want), []byte(hash)) != 1 {
		return false
	}
	if at, err := strconv.ParseInt(vals.Get("auth_date"), 10, 64); err != nil || time.Since(time.Unix(at, 0)) > 6*time.Hour {
		return false
	}
	var u struct {
		ID int64 `json:"id"`
	}
	if json.Unmarshal([]byte(vals.Get("user")), &u) != nil {
		return false
	}
	return u.ID == cfg.OwnerID
}

func dbJSON(w http.ResponseWriter, code int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func dbErr(w http.ResponseWriter, code int, msg string) {
	dbJSON(w, code, map[string]string{"error": msg})
}

func dbNotify(text string) {
	hookMu.Lock()
	f := ownerNotify
	hookMu.Unlock()
	if f != nil {
		f(text)
	}
}

func addDBLog(action, target string) {
	dbLogMu.Lock()
	defer dbLogMu.Unlock()
	dbLog = append([]dbLogEntry{{At: time.Now().UTC().Format("2006-01-02 15:04:05 UTC"), Action: action, Target: target}}, dbLog...)
	if len(dbLog) > 50 {
		dbLog = dbLog[:50]
	}
	log.Printf("[DBAdmin] %s %s", action, target)
}

func handleDBAdminAPI(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || !validInitData(r.Header.Get("X-Init-Data")) {
		dbErr(w, http.StatusForbidden, "Not allowed")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<16)
	var req struct {
		DB, Col, Typed, Code string
	}
	var raw map[string]string
	_ = json.NewDecoder(r.Body).Decode(&raw)
	req.DB, req.Col, req.Typed, req.Code = raw["db"], raw["col"], raw["typed"], raw["code"]
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	db := ext.GetDB()
	action := strings.TrimPrefix(r.URL.Path, "/dbadmin/api/")

	switch action {
	case "overview":
		items, total, err := db.DBOverview(ctx)
		if err != nil {
			dbErr(w, http.StatusBadGateway, err.Error())
			return
		}
		dbLogMu.Lock()
		logs := append([]dbLogEntry{}, dbLog...)
		dbLogMu.Unlock()
		dbJSON(w, 200, map[string]interface{}{"total": total, "limit": int64(512) << 20, "dbs": items, "log": logs})

	case "code": // step 1: the one-time code goes to the owner's chat
		if req.DB == "" || db.DBProtected(req.DB) {
			dbErr(w, http.StatusBadRequest, "This database is protected")
			return
		}
		n, _ := rand.Int(rand.Reader, big.NewInt(1000000))
		code := fmt.Sprintf("%06d", n.Int64())
		dbPendMu.Lock()
		dbPend = &dbPending{db: req.DB, col: req.Col, code: code, exp: time.Now().Add(2 * time.Minute)}
		dbPendMu.Unlock()
		target := req.DB
		if req.Col != "" {
			target += " / " + req.Col
		}
		dbNotify(fmt.Sprintf("㊂ <b>DB Delete Code</b>\n<blockquote><b>╭</b> <b>Target :</b> <code>%s</code>\n┠ <b>Code :</b> <code>%s</code>\n<b>╰</b> <b>Valid :</b> 2 minutes</blockquote>\n<i>If this was not you, ignore it.</i>", escapeHTMLText(target), code))
		dbJSON(w, 200, map[string]bool{"ok": true})

	case "delete": // step 2: typed name + the code
		dbPendMu.Lock()
		p := dbPend
		bad := p == nil || time.Now().After(p.exp) || p.db != req.DB || p.col != req.Col
		if !bad {
			p.tries++
			if p.tries > 5 {
				dbPend, bad = nil, true
			}
		}
		okCode := !bad && subtle.ConstantTimeCompare([]byte(p.code), []byte(strings.TrimSpace(req.Code))) == 1
		want := req.DB
		if req.Col != "" {
			want = req.Col
		}
		okName := req.Typed == want
		if okCode && okName {
			dbPend = nil
		}
		dbPendMu.Unlock()
		if bad {
			dbErr(w, http.StatusBadRequest, "The code expired. Ask for a new one.")
			return
		}
		if !okName {
			dbErr(w, http.StatusBadRequest, "The typed name does not match.")
			return
		}
		if !okCode {
			dbErr(w, http.StatusBadRequest, "Wrong code.")
			return
		}
		if err := db.DBDrop(ctx, req.DB, req.Col); err != nil {
			dbErr(w, http.StatusBadGateway, err.Error())
			return
		}
		target := req.DB
		kind := "Dropped database"
		if req.Col != "" {
			target += " / " + req.Col
			kind = "Dropped collection"
		}
		addDBLog(kind, target)
		dbNotify(fmt.Sprintf("✓ <b>%s</b> <code>%s</code>", kind, escapeHTMLText(target)))
		dbJSON(w, 200, map[string]bool{"ok": true})

	case "export": // a collection as a file, sent to the owner's chat
		if req.DB == "" || req.Col == "" {
			dbErr(w, http.StatusBadRequest, "Pick a collection")
			return
		}
		data, err := db.DBExport(ctx, req.DB, req.Col, 80<<20)
		if err != nil {
			dbErr(w, http.StatusBadGateway, err.Error())
			return
		}
		hookMu.Lock()
		f := ownerFile
		hookMu.Unlock()
		if f == nil {
			dbErr(w, http.StatusBadGateway, "Open /dbinfo in the bot first")
			return
		}
		f(req.DB+"__"+req.Col+".jsonl", data, "㊂ <b>Export</b> <code>"+escapeHTMLText(req.DB+" / "+req.Col)+"</code>")
		addDBLog("Exported collection", req.DB+" / "+req.Col)
		dbJSON(w, 200, map[string]bool{"ok": true})

	default:
		dbErr(w, http.StatusNotFound, "Unknown action")
	}
}

func escapeHTMLText(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}

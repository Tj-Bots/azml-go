package ext

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"azml-go/config"
	"azml-go/helper/telegram"
	"azml-go/types"

	"github.com/google/uuid"
)

var httpClient = &http.Client{
	Timeout: 4 * time.Second,
}

type ShortenerEntry struct {
	Domain string
	APIKey string
}

var (
	shortenersList   []ShortenerEntry
	shortenersLock   sync.RWMutex
	shortenersLoaded bool
)

// LoadShorteners parses shorteners.txt if it exists
func LoadShorteners() {
	shortenersLock.Lock()
	defer shortenersLock.Unlock()
	shortenersList = nil
	shortenersLoaded = true

	data, err := os.ReadFile("shorteners.txt")
	if err != nil {
		return
	}
	lines := strings.Split(string(data), "\n")
	for _, l := range lines {
		parts := strings.Fields(strings.TrimSpace(l))
		if len(parts) >= 2 {
			shortenersList = append(shortenersList, ShortenerEntry{
				Domain: parts[0],
				APIKey: parts[1],
			})
		}
	}
}

// GetShorteners returns a snapshot of active shorteners from shorteners.txt
func GetShorteners() []ShortenerEntry {
	shortenersLock.Lock()
	if !shortenersLoaded {
		shortenersLock.Unlock()
		LoadShorteners()
		shortenersLock.RLock()
		defer shortenersLock.RUnlock()
	} else {
		shortenersLock.Unlock()
		shortenersLock.RLock()
		defer shortenersLock.RUnlock()
	}
	res := make([]ShortenerEntry, len(shortenersList))
	copy(res, shortenersList)
	return res
}

func ShortURL(longURL string) string {
	cfg := config.Get()
	if !cfg.ShortenerEnabled {
		return longURL
	}

	shorteners := GetShorteners()
	var domain, apiKey string
	if len(shorteners) > 0 {
		idx := rand.Intn(len(shorteners))
		domain = shorteners[idx].Domain
		apiKey = shorteners[idx].APIKey
	} else if cfg.Shortener != "" && cfg.ShortenerAPI != "" {
		domain = cfg.Shortener
		apiKey = cfg.ShortenerAPI
	} else {
		return longURL
	}

	var apiURL string
	if strings.Contains(domain, "%s") {
		if strings.Count(domain, "%s") >= 2 {
			apiURL = fmt.Sprintf(domain, apiKey, url.QueryEscape(longURL))
		} else {
			apiURL = fmt.Sprintf(domain, url.QueryEscape(longURL))
		}
	} else if strings.Contains(domain, "{api}") || strings.Contains(domain, "{url}") {
		apiURL = strings.ReplaceAll(domain, "{api}", apiKey)
		apiURL = strings.ReplaceAll(apiURL, "{url}", url.QueryEscape(longURL))
	} else {
		cleanDomain := strings.TrimPrefix(domain, "https://")
		cleanDomain = strings.TrimPrefix(cleanDomain, "http://")
		cleanDomain = strings.TrimSuffix(cleanDomain, "/")

		switch {
		case strings.Contains(cleanDomain, "ouo.io"):
			apiURL = fmt.Sprintf("http://ouo.io/api/%s?s=%s", apiKey, url.QueryEscape(longURL))
		case strings.Contains(cleanDomain, "cutt.ly"):
			apiURL = fmt.Sprintf("https://cutt.ly/api/api.php?key=%s&short=%s", apiKey, url.QueryEscape(longURL))
		default:
			apiURL = fmt.Sprintf("https://%s/api?api=%s&url=%s", cleanDomain, apiKey, url.QueryEscape(longURL))
		}
	}

	resp, err := httpClient.Get(apiURL)
	if err == nil {
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)

		var data map[string]interface{}
		if json.Unmarshal(b, &data) == nil {
			for _, k := range []string{"shortenedUrl", "shorturl", "url", "short", "link"} {
				if val, ok := data[k].(string); ok && val != "" && strings.HasPrefix(val, "http") {
					return val
				}
			}
			if urlObj, ok := data["url"].(map[string]interface{}); ok {
				if sl, ok := urlObj["shortLink"].(string); ok && sl != "" {
					return sl
				}
			}
		}

		res := strings.TrimSpace(string(b))
		if res != "" && (strings.HasPrefix(res, "http://") || strings.HasPrefix(res, "https://")) {
			return res
		}
	}

	return longURL
}

func CheckingAccess(userID int64, isGroup bool, botUsername string, userCache *types.SafeUserMap) (string, *telegram.ButtonMaker) {
	cfg := config.Get()
	if !cfg.ShortenerEnabled || cfg.TokenTimeout <= 0 {
		return "", nil
	}
	if telegram.IsOwner(userID) || telegram.IsSudo(userID, userCache) || telegram.IsPremium(userID, userCache) {
		return "", nil
	}

	u := userCache.GetOrCreate(userID)
	now := time.Now().Unix()

	if cfg.LoginPass != "" && u.Token == cfg.LoginPass {
		return "", nil
	}

	isExpired := u.TokenTime == 0 || (now-u.TokenTime) > cfg.TokenTimeout
	if !isExpired {
		return "", nil
	}

	token := u.Token
	if token == "" || u.TokenTime > 0 {
		token = uuid.NewString()
		u.Token = token
		u.TokenTime = 0
		_ = DB.SaveUser(u)
	}

	btn := telegram.NewButtonMaker()
	validityStr := GetReadableTime(cfg.TokenTimeout)

	if cfg.TokenInPM && isGroup {
		btn.UButtonStyled("Get Token in PM", fmt.Sprintf("https://t.me/%s?start=req_%d", botUsername, userID), "success")
		msg := fmt.Sprintf("<i>Temporary Token has been expired,</i> Kindly get a New Temp Token in PM to start using bot Again.\n<b>Validity :</b> <code>%s</code>", validityStr)
		return msg, btn
	}

	rawPayload := fmt.Sprintf("%s&&%d", token, userID)
	encodedPayload := base64.RawURLEncoding.EncodeToString([]byte(rawPayload))
	botStartURL := fmt.Sprintf("https://t.me/%s?start=%s", botUsername, encodedPayload)
	shortenedURL := ShortURL(botStartURL)

	btn.UButtonStyled("Generate New Token", shortenedURL, "success") // like the Python bot (TJML-X)
	msg := fmt.Sprintf("<i>Temporary Token has been expired,</i> Kindly generate a New Temp Token to start using bot Again.\n<b>Validity :</b> <code>%s</code>", validityStr)
	return msg, btn
}

// TokenStart: "/start <token link>" like the Python bot (TJML-X): the token with an "Activate
// Temporary Token" button (activate = "" when there is nothing to activate). ok = false: not a token.
func TokenStart(payload string, senderID int64, userCache *types.SafeUserMap) (ok bool, text, activate string) {
	cfg := config.Get()
	if cfg.TokenTimeout <= 0 {
		return false, "", ""
	}
	raw, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		raw, err = base64.StdEncoding.DecodeString(payload)
	}
	if err != nil {
		return false, "", ""
	}
	parts := strings.Split(string(raw), "&&")
	if len(parts) != 2 {
		return false, "", ""
	}
	uid, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		return false, "", ""
	}
	if uid != senderID {
		return true, "<b>Temporary Token is not yours!</b>\n\n<i>Kindly generate your own.</i>", ""
	}
	u := userCache.GetOrCreate(senderID)
	if u.Token == "" || u.Token != parts[0] {
		return true, "<b>Temporary Token already used!</b>\n\n<i>Kindly generate a new one.</i>", ""
	}
	if cfg.LoginPass != "" && u.Token == cfg.LoginPass {
		return true, "<b>Bot Already Logged In via Password</b>\n\n<i>No Need to Accept Temp Tokens.</i>", ""
	}
	return true, fmt.Sprintf("<b><u>Generated Temporary Login Token!</u></b>\n<b>Temp Token:</b> <code>%s</code>\n<b>Validity:</b> %s",
		parts[0], GetReadableTime(cfg.TokenTimeout)), parts[0]
}

// ActivateToken: the "Activate Temporary Token" button; false when the token was used already.
func ActivateToken(token string, userID int64, userCache *types.SafeUserMap) bool {
	u := userCache.GetOrCreate(userID)
	if token == "" || u.Token != token {
		return false
	}
	u.Token = uuid.NewString()
	u.TokenTime = time.Now().Unix()
	_ = DB.SaveUser(u)
	return true
}

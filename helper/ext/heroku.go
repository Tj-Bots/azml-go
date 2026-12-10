package ext

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
)

// HerokuConfigAvailable: HEROKU_API_KEY and HEROKU_APP_NAME are set (as Heroku config vars).
func HerokuConfigAvailable() bool {
	return strings.TrimSpace(os.Getenv("HEROKU_API_KEY")) != "" && strings.TrimSpace(os.Getenv("HEROKU_APP_NAME")) != ""
}

// SetHerokuConfig sets (or, with val "", removes) a config var of this Heroku app. Heroku restarts
// the dyno after it, so the value comes back from the deploy variables. Used for secrets that must
// not be saved in the database (USER_SESSION_STRING).
func SetHerokuConfig(key, val string) error {
	if !HerokuConfigAvailable() {
		return fmt.Errorf("HEROKU_API_KEY / HEROKU_APP_NAME are not set")
	}
	var v interface{} = val
	if val == "" {
		v = nil // null removes the variable
	}
	body, _ := json.Marshal(map[string]interface{}{key: v})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	url := "https://api.heroku.com/apps/" + strings.TrimSpace(os.Getenv("HEROKU_APP_NAME")) + "/config-vars"
	req, err := http.NewRequestWithContext(ctx, http.MethodPatch, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.heroku+json; version=3")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(os.Getenv("HEROKU_API_KEY")))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("Heroku answered %s", resp.Status)
	}
	return nil
}

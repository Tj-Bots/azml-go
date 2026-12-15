package modules

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSearchNZB(t *testing.T) {
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"success":true,"data":{"nzbs":[{"title":"Show S01","size":1048576,"nzb":"https://x/a.nzb","age":"3"},{"title":"no link"}]}}`))
	}))
	defer srv.Close()
	old := nzbSearchBase
	nzbSearchBase = srv.URL
	defer func() { nzbSearchBase = old }()
	res, err := searchNZB(context.Background(), "show", "K")
	if err != nil || len(res) != 1 || res[0].NZB != "https://x/a.nzb" || res[0].Age != "3" || auth != "Bearer K" {
		t.Fatalf("%v %+v %q", err, res, auth)
	}
}

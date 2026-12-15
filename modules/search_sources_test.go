package modules

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSearchNZBNewznab(t *testing.T) {
	var gotKey string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.URL.Query().Get("apikey")
		if gotKey != "SECRET" {
			_, _ = w.Write([]byte(`<error code="100" description="Incorrect user credentials"/>`))
			return
		}
		_, _ = w.Write([]byte(`<?xml version="1.0"?><rss xmlns:newznab="http://www.newznab.com/DTD/2010/feeds/attributes/"><channel>
<item><title>Show S01 1080p</title><pubDate>Mon, 01 Jan 2024 10:00:00 +0000</pubDate>
<enclosure url="https://idx/getnzb/abc.nzb?apikey=SECRET" length="100" type="application/x-nzb"/>
<newznab:attr name="size" value="1048576"/><newznab:attr name="grabs" value="7"/></item>
<item><title>no link</title></item></channel></rss>`))
	}))
	defer srv.Close()
	res, err := searchNZB(context.Background(), srv.URL, "SECRET", "show")
	if err != nil || len(res) != 1 || res[0].Size != "1.00 MB" && res[0].Size != "1 MB" && !strings.Contains(res[0].Size, "MB") || res[0].Seeders != 7 || !strings.Contains(res[0].NZB, "abc.nzb") || res[0].Age == "" {
		t.Fatalf("%v %+v", err, res)
	}
	if _, err := searchNZB(context.Background(), srv.URL, "BAD", "show"); err == nil || strings.Contains(err.Error(), "BAD") {
		t.Fatalf("error: %v", err)
	}
}

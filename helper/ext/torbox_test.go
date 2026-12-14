package ext

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"azml-go/config"
)

func TestTorBoxFlow(t *testing.T) {
	polls, deleted := 0, ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer KEY" {
			fmt.Fprint(w, `{"success":false,"detail":"bad token"}`)
			return
		}
		switch r.URL.Path {
		case "/torrents/createtorrent":
			_ = r.ParseMultipartForm(1 << 20)
			if !strings.HasPrefix(r.FormValue("magnet"), "magnet:") || r.FormValue("seed") != "3" {
				fmt.Fprint(w, `{"success":false,"detail":"bad form"}`)
				return
			}
			fmt.Fprint(w, `{"success":true,"data":{"torrent_id":42,"hash":"abc"}}`)
		case "/torrents/mylist":
			polls++
			fin := polls > 1
			fmt.Fprintf(w, `{"success":true,"data":{"id":42,"name":"Show S01","size":300,"progress":0.5,"download_speed":10,"download_state":"downloading","download_finished":%v,"download_present":%v,
				"files":[{"id":0,"name":"Show S01/e1.mkv","short_name":"e1.mkv","size":100},{"id":1,"name":"Show S01/Subs/e1.srt","short_name":"e1.srt","size":200}]}}`, fin, fin)
		case "/torrents/requestdl":
			if r.URL.Query().Get("token") != "KEY" {
				fmt.Fprint(w, `{"success":false,"detail":"no token"}`)
				return
			}
			fmt.Fprintf(w, `{"success":true,"data":"https://cdn.example/%s"}`, r.URL.Query().Get("file_id"))
		case "/torrents/controltorrent":
			var b map[string]interface{}
			_ = json.NewDecoder(r.Body).Decode(&b)
			deleted = fmt.Sprint(b["operation"], " ", b["torrent_id"])
			fmt.Fprint(w, `{"success":true,"data":null}`)
		case "/webdl/hosters":
			fmt.Fprint(w, `{"success":true,"data":[{"name":"1fichier","domains":["1fichier.com"],"status":true}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	old := tbBase
	tbBase = srv.URL
	defer func() { tbBase = old }()
	cfg := config.Get()
	ok, om, oa := cfg.TorBoxAPI, cfg.TorBoxMode, cfg.TorBoxAccess
	cfg.TorBoxAPI, cfg.TorBoxMode, cfg.TorBoxAccess = "KEY", "torrents", "sudo"
	defer func() { cfg.TorBoxAPI, cfg.TorBoxMode, cfg.TorBoxAccess = ok, om, oa }()

	if TorBoxFor("links", 1, true, false) || !TorBoxFor("torrents", 1, true, false) || TorBoxFor("torrents", 2, false, true) {
		t.Fatal("mode / access")
	}
	var seen int64
	files, cleanup, name, err := TorBoxTorrent(context.Background(), "magnet:?xt=urn:btih:abc", func(p TBProgress) { seen = p.Done })
	if err != nil || name != "Show S01" || len(files) != 2 {
		t.Fatalf("%v %q %+v", err, name, files)
	}
	if files[0].Path != "" || files[1].Path != "Subs" || files[1].Link != "https://cdn.example/1" || seen != 300 {
		t.Fatalf("files %+v seen %d", files, seen)
	}
	cleanup()
	if deleted != "delete 42" {
		t.Fatalf("deleted %q", deleted)
	}
	if !IsDebridHost(context.Background(), "https://1fichier.com/?x") || IsDebridHost(context.Background(), "https://archive.org/a.zip") {
		t.Fatal("hosters")
	}
}

func TestTorBoxDeadTorrent(t *testing.T) {
	deleted := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/torrents/createtorrent":
			fmt.Fprint(w, `{"success":true,"data":{"torrent_id":7}}`)
		case "/torrents/mylist": // no seeds: stuck at 0
			fmt.Fprint(w, `{"success":true,"data":{"id":7,"name":"Dead","size":0,"progress":0,"download_state":"stalled (no seeds)"}}`)
		case "/torrents/controltorrent":
			deleted = "yes"
			fmt.Fprint(w, `{"success":true,"data":null}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	old := tbBase
	tbBase = srv.URL
	defer func() { tbBase = old }()
	cfg := config.Get()
	ok, ot := cfg.TorBoxAPI, cfg.TorrentTimeout
	cfg.TorBoxAPI, cfg.TorrentTimeout = "KEY", 1
	defer func() { cfg.TorBoxAPI, cfg.TorrentTimeout = ok, ot }()
	_, _, _, err := TorBoxTorrent(context.Background(), "magnet:?xt=urn:btih:abc", nil)
	if err == nil || !strings.Contains(err.Error(), "Dead Torrent") {
		t.Fatalf("want Dead Torrent, got %v", err)
	}
	if deleted == "" {
		t.Fatal("the dead torrent was not removed from TorBox")
	}
}

func TestTorBoxModes(t *testing.T) {
	cfg := config.Get()
	om := cfg.TorBoxMode
	defer func() { cfg.TorBoxMode = om }()
	cases := map[string][3]bool{ // torrents, mega, links
		"":              {true, true, false},
		"torrents mega": {true, true, false},
		"torrents,mega": {true, true, false},
		"all":           {true, true, true},
		"torrents":      {true, false, false},
		"links":         {false, true, true},
		"mega":          {false, true, false},
		"torrent+link":  {true, true, true},
	}
	for mode, want := range cases {
		cfg.TorBoxMode = mode
		got := [3]bool{TorBoxModeHas("torrents"), TorBoxModeHas("mega"), TorBoxModeHas("links")}
		if got != want {
			t.Errorf("%q: got %v want %v", mode, got, want)
		}
	}
}

func TestTorBoxWebFolder(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/webdl/createwebdownload":
			_ = r.ParseMultipartForm(1 << 20)
			if !strings.Contains(r.FormValue("link"), "mega.nz/folder/") {
				fmt.Fprint(w, `{"success":false,"detail":"bad form"}`)
				return
			}
			fmt.Fprint(w, `{"success":true,"data":{"webdownload_id":9}}`)
		case "/webdl/mylist":
			fmt.Fprint(w, `{"success":true,"data":{"id":9,"name":"My Folder","size":300,"progress":1,"download_state":"completed","download_finished":true,"download_present":true,
				"files":[{"id":0,"name":"My Folder/a.mkv","short_name":"a.mkv","size":100},{"id":1,"name":"My Folder/Sub/b.mkv","short_name":"b.mkv","size":200}]}}`)
		case "/webdl/requestdl":
			fmt.Fprintf(w, `{"success":true,"data":"https://cdn.example/%s"}`, r.URL.Query().Get("file_id"))
		case "/webdl/controlwebdownload":
			fmt.Fprint(w, `{"success":true,"data":null}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	old := tbBase
	tbBase = srv.URL
	defer func() { tbBase = old }()
	cfg := config.Get()
	ok := cfg.TorBoxAPI
	cfg.TorBoxAPI = "KEY"
	defer func() { cfg.TorBoxAPI = ok }()
	files, cleanup, name, err := TorBoxWeb(context.Background(), "https://mega.nz/folder/AbC#Key", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	if name != "My Folder" || len(files) != 2 || files[1].Path != "Sub" || files[1].Link != "https://cdn.example/1" {
		t.Fatalf("got %s %+v", name, files)
	}
}

func TestTorBoxCleanupAll(t *testing.T) {
	n := 0
	a := tbTrack(func() { n++ })
	tbTrack(func() { n++ })
	a() // the task ended: removed once
	TorBoxCleanupAll()
	a()
	TorBoxCleanupAll()
	if n != 2 {
		t.Fatalf("deleted %d times, want 2", n)
	}
}

func TestMagnetHashAndCached(t *testing.T) {
	hexH := "c12fe1c06bba254a9dc9f519b335aa7c1367a88a"
	if MagnetHash("magnet:?xt=urn:btih:"+strings.ToUpper(hexH)+"&dn=x") != hexH {
		t.Fatal("hex")
	}
	if MagnetHash("magnet:?xt=urn:btih:YEX6DQDLXISUVHOJ6UM3GNNKPQJWPKEK") != hexH {
		t.Fatal("base32")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/torrents/checkcached" && r.URL.Query().Get("hash") == hexH {
			fmt.Fprint(w, `{"success":true,"data":[{"name":"x","size":1,"hash":"`+hexH+`"}]}`)
			return
		}
		fmt.Fprint(w, `{"success":true,"data":[]}`)
	}))
	defer srv.Close()
	old := tbBase
	tbBase = srv.URL
	defer func() { tbBase = old }()
	cfg := config.Get()
	ok := cfg.TorBoxAPI
	cfg.TorBoxAPI = "KEY"
	defer func() { cfg.TorBoxAPI = ok }()
	if !TorBoxCached(context.Background(), "magnet:?xt=urn:btih:"+hexH) {
		t.Fatal("cached")
	}
	if TorBoxCached(context.Background(), "magnet:?xt=urn:btih:"+strings.Repeat("0", 40)) {
		t.Fatal("not cached")
	}
}

func TestTorBoxUsenet(t *testing.T) {
	deleted := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/usenet/createusenetdownload":
			_ = r.ParseMultipartForm(1 << 20)
			f, h, err := r.FormFile("file")
			if err != nil || !strings.HasSuffix(h.Filename, ".nzb") {
				fmt.Fprint(w, `{"success":false,"detail":"no nzb"}`)
				return
			}
			_ = f.Close()
			fmt.Fprint(w, `{"success":true,"data":{"usenetdownload_id":7,"hash":"h","auth_id":"a"}}`)
		case "/usenet/mylist":
			fmt.Fprint(w, `{"success":true,"data":{"id":7,"name":"Movie","size":100,"progress":1,"download_state":"cached","download_finished":true,"download_present":true,
				"files":[{"id":3,"name":"Movie/Movie.mkv","short_name":"Movie.mkv","size":100}]}}`)
		case "/usenet/requestdl":
			if r.URL.Query().Get("usenet_id") != "7" {
				fmt.Fprint(w, `{"success":false,"detail":"bad id"}`)
				return
			}
			fmt.Fprintf(w, `{"success":true,"data":"https://cdn.example/u%s"}`, r.URL.Query().Get("file_id"))
		case "/usenet/controlusenetdownload":
			var b map[string]interface{}
			_ = json.NewDecoder(r.Body).Decode(&b)
			deleted = fmt.Sprint(b["operation"], " ", b["usenet_id"])
			fmt.Fprint(w, `{"success":true,"data":null}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	old := tbBase
	tbBase = srv.URL
	defer func() { tbBase = old }()
	cfg := config.Get()
	ok := cfg.TorBoxAPI
	cfg.TorBoxAPI = "KEY"
	defer func() { cfg.TorBoxAPI = ok }()

	nzb := filepath.Join(t.TempDir(), "Movie.nzb")
	if err := os.WriteFile(nzb, []byte("<nzb/>"), 0o644); err != nil {
		t.Fatal(err)
	}
	files, cleanup, name, err := TorBoxUsenet(context.Background(), nzb, nil)
	if err != nil {
		t.Fatal(err)
	}
	if name != "Movie" || len(files) != 1 || files[0].Link != "https://cdn.example/u3" || files[0].Name != "Movie.mkv" {
		t.Fatalf("got %q %+v", name, files)
	}
	cleanup()
	if deleted != "delete 7" {
		t.Fatalf("deleted %q", deleted)
	}
}

func TestTorBoxUserKey(t *testing.T) {
	var auth, token string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		token = r.URL.Query().Get("token")
		_, _ = w.Write([]byte(`{"success":true,"data":"x"}`))
	}))
	defer srv.Close()
	old := tbBase
	tbBase = srv.URL
	defer func() { tbBase = old }()
	cfg := config.Get()
	ok := cfg.TorBoxAPI
	cfg.TorBoxAPI = "BOTKEY"
	defer func() { cfg.TorBoxAPI = ok }()

	_, _ = tbCall(context.Background(), "GET", "/x", nil, nil, "")
	if auth != "Bearer BOTKEY" {
		t.Fatalf("bot key: %q", auth)
	}
	ctx := WithTorBoxKey(context.Background(), " USERKEY ")
	_, _ = tbCall(ctx, "GET", "/x", nil, nil, "")
	if auth != "Bearer USERKEY" {
		t.Fatalf("user key: %q", auth)
	}
	var it tbItem
	_ = json.Unmarshal([]byte(`{"id":1,"files":[{"id":1,"name":"a"}]}`), &it)
	_, _ = tbFiles(ctx, "torrents", &it)
	if token != "USERKEY" {
		t.Fatalf("token %q", token)
	}
}

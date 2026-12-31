package router

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"

	"github.com/aether-music-player/aether-server/internal/model"
	"github.com/aether-music-player/aether-server/internal/store"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

// restDeletePlaylist sends a cross-site GET /rest/deletePlaylist (what an
// <img> on a page the operator visits fires) and returns the Subsonic error
// code, 0 for ok.
func restDeletePlaylist(t *testing.T, h http.Handler, id uint, auth url.Values) int {
	t.Helper()
	q := url.Values{"f": {"json"}, "id": {"pl-" + strconv.FormatUint(uint64(id), 10)}}
	for k, v := range auth {
		q[k] = v
	}
	req := httptest.NewRequest(http.MethodGet, "/rest/deletePlaylist.view?"+q.Encode(), nil)
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", w.Code, w.Body.String())
	}
	var env struct {
		Resp struct {
			Status string `json:"status"`
			Error  struct {
				Code int `json:"code"`
			} `json:"error"`
		} `json:"subsonic-response"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode: %v: %s", err, w.Body.String())
	}
	if env.Resp.Status == "ok" {
		return 0
	}
	if env.Resp.Error.Code == 0 {
		t.Fatalf("failed envelope with code 0: %s", w.Body.String())
	}
	return env.Resp.Error.Code
}

func countPlaylists(t *testing.T, db *gorm.DB) int64 {
	t.Helper()
	var n int64
	if err := db.Model(&model.Playlist{}).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	return n
}

// In auth none /rest takes no credential, so a cross-site write is refused.
func TestRestWriteGateAuthNone(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := model.Migrate(db); err != nil {
		t.Fatal(err)
	}
	s := store.New(db)
	pl, err := s.CreatePlaylist("Keep", "admin", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	h, err := New(Cfg{Store: s, DataDir: t.TempDir(), AuthMethod: "none"})
	if err != nil {
		t.Fatal(err)
	}

	if code := restDeletePlaylist(t, h, pl.ID, nil); code != 50 {
		t.Fatalf("code = %d, want 50", code)
	}
	if n := countPlaylists(t, db); n != 1 {
		t.Fatalf("playlists = %d, want 1: the refused write deleted", n)
	}
}

// In native mode the token in the request protects /rest, so the gate is off.
func TestRestWriteGateOffWithToken(t *testing.T) {
	h, db := newNativeAuthRouter(t)
	pl, err := store.New(db).CreatePlaylist("Gone", "alice", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, attach := doLogin(t, h, "alice", "secret")
	user, pw := mintUserToken(t, h, attach, "gate")

	if code := restDeletePlaylist(t, h, pl.ID, url.Values{"u": {user}, "p": {pw}}); code != 0 {
		t.Fatalf("code = %d, want ok", code)
	}
	if n := countPlaylists(t, db); n != 0 {
		t.Fatalf("playlists = %d, want 0", n)
	}
}

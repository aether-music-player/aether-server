package subsonic

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/aether-music-player/aether-server/internal/assetstore"
	"github.com/aether-music-player/aether-server/internal/imagecache"
	"github.com/aether-music-player/aether-server/internal/model"
	"github.com/aether-music-player/aether-server/internal/store"
	"github.com/gorilla/mux"
)

// gatedWrites are the /rest write endpoints WithSameSiteWrites gates.
var gatedWrites = []string{
	"updateArtist", "updateGenre", "updateAlbum",
	"createPlaylist", "updatePlaylist", "deletePlaylist",
	"savePlayQueue", "savePlayQueueByIndex",
	"star", "unstar", "scrobble", "setRating",
	"createInternetRadioStation", "updateInternetRadioStation", "deleteInternetRadioStation",
}

// writePrefixes name a /rest endpoint that changes state; the drift guard
// below fails when one is registered without the gate.
var writePrefixes = []string{"create", "update", "delete", "save", "star", "unstar", "set", "scrobble"}

func newCrossSiteRouter(t *testing.T, s *store.Store, opts ...Option) *mux.Router {
	t.Helper()
	r := mux.NewRouter()
	Register(r, s, assetstore.New(t.TempDir()), imagecache.New(t.TempDir()), nil, opts...)
	return r
}

type crossSiteEnvelope struct {
	Resp struct {
		Status string `json:"status"`
		Error  struct {
			Code int `json:"code"`
		} `json:"error"`
	} `json:"subsonic-response"`
}

func serveCrossSite(t *testing.T, r http.Handler, method, target, fetchSite string) crossSiteEnvelope {
	t.Helper()
	req := httptest.NewRequest(method, target, nil)
	if fetchSite != "" {
		req.Header.Set("Sec-Fetch-Site", fetchSite)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("%s %s: status = %d, want 200: %s", method, target, w.Code, w.Body.String())
	}
	var env crossSiteEnvelope
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("%s %s: decode: %v: %s", method, target, err, w.Body.String())
	}
	return env
}

// With WithSameSiteWrites (auth none) every write endpoint refuses a request a
// browser marks cross-site or same-site, with error 50, whatever the method.
func TestSameSiteWritesRefusesCrossSite(t *testing.T) {
	r := newCrossSiteRouter(t, testStore(t), WithSameSiteWrites())
	for _, name := range gatedWrites {
		for _, path := range []string{"/rest/" + name, "/rest/" + name + ".view"} {
			for _, site := range []string{"cross-site", "same-site"} {
				for _, method := range []string{http.MethodGet, http.MethodPost} {
					env := serveCrossSite(t, r, method, path+"?f=json", site)
					if env.Resp.Status != "failed" || env.Resp.Error.Code != 50 {
						t.Errorf("%s %s (%s): envelope = %+v, want failed with code 50", method, path, site, env.Resp)
					}
				}
			}
		}
	}
}

func TestSameSiteWritesKeepsState(t *testing.T) {
	s := testStore(t)
	pl, err := s.CreatePlaylist("Keep", "admin", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	album := model.Album{Name: "A", NameNorm: "a", AlbumArtistNorm: "x"}
	s.DB().Create(&album)
	r := newCrossSiteRouter(t, s, WithSameSiteWrites())

	serveCrossSite(t, r, http.MethodGet, "/rest/deletePlaylist.view?f=json&id="+encodePlaylistID(pl.ID), "cross-site")
	serveCrossSite(t, r, http.MethodGet, "/rest/star.view?f=json&albumId="+encodeAlbumID(album.ID), "cross-site")

	var playlists, stars int64
	s.DB().Model(&model.Playlist{}).Count(&playlists)
	s.DB().Model(&model.StarredItem{}).Count(&stars)
	if playlists != 1 {
		t.Errorf("playlists = %d, want 1: a refused deletePlaylist deleted", playlists)
	}
	if stars != 0 {
		t.Errorf("starred items = %d, want 0: a refused star starred", stars)
	}
}

// Requests without Sec-Fetch-Site (Subsonic apps, the desktop player's Rust
// transport), same-origin ones (the SPA) and typed-in ones (none) pass.
func TestSameSiteWritesPassesSameOrigin(t *testing.T) {
	for _, site := range []string{"", "same-origin", "none"} {
		t.Run("site="+site, func(t *testing.T) {
			s := testStore(t)
			pl, err := s.CreatePlaylist("Gone", "admin", false, nil)
			if err != nil {
				t.Fatal(err)
			}
			album := model.Album{Name: "A", NameNorm: "a", AlbumArtistNorm: "x"}
			s.DB().Create(&album)
			r := newCrossSiteRouter(t, s, WithSameSiteWrites())

			if env := serveCrossSite(t, r, http.MethodGet, "/rest/deletePlaylist.view?f=json&id="+encodePlaylistID(pl.ID), site); env.Resp.Status != "ok" {
				t.Fatalf("deletePlaylist: envelope = %+v, want ok", env.Resp)
			}
			if env := serveCrossSite(t, r, http.MethodGet, "/rest/star.view?f=json&albumId="+encodeAlbumID(album.ID), site); env.Resp.Status != "ok" {
				t.Fatalf("star: envelope = %+v, want ok", env.Resp)
			}
		})
	}
}

// Reads stay open cross-site: the desktop player loads covers and streams
// from another origin.
func TestSameSiteWritesLeavesReadsOpen(t *testing.T) {
	r := newCrossSiteRouter(t, testStore(t), WithSameSiteWrites())
	if env := serveCrossSite(t, r, http.MethodGet, "/rest/getPlaylists.view?f=json", "cross-site"); env.Resp.Status != "ok" {
		t.Fatalf("getPlaylists: envelope = %+v, want ok", env.Resp)
	}
}

// Without the option (the authenticated modes, where the token protects
// /rest) a cross-site write goes through.
func TestWithoutSameSiteWritesCrossSiteWritePasses(t *testing.T) {
	s := testStore(t)
	pl, err := s.CreatePlaylist("Gone", "admin", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	r := newCrossSiteRouter(t, s)
	if env := serveCrossSite(t, r, http.MethodGet, "/rest/deletePlaylist.view?f=json&id="+encodePlaylistID(pl.ID), "cross-site"); env.Resp.Status != "ok" {
		t.Fatalf("deletePlaylist: envelope = %+v, want ok", env.Resp)
	}
	var n int64
	s.DB().Model(&model.Playlist{}).Count(&n)
	if n != 0 {
		t.Fatalf("playlists = %d, want 0", n)
	}
}

// Drift guard: every registered /rest endpoint whose name says it writes
// (create…, update…, delete…, save…, star, unstar, set…, scrobble) refuses a
// cross-site request, so a new write endpoint registered with register instead
// of registerWrite fails here.
func TestEveryWriteEndpointIsGated(t *testing.T) {
	r := newCrossSiteRouter(t, testStore(t), WithSameSiteWrites())
	seen := 0
	err := r.Walk(func(route *mux.Route, _ *mux.Router, _ []*mux.Route) error {
		path, _ := route.GetPathTemplate() // "" for a route without a path: not an endpoint
		if !strings.HasPrefix(path, "/rest/") {
			return nil
		}
		name := strings.TrimSuffix(strings.TrimPrefix(path, "/rest/"), ".view")
		if !hasWritePrefix(name) {
			return nil
		}
		seen++
		env := serveCrossSite(t, r, http.MethodGet, path+"?f=json", "cross-site")
		if env.Resp.Error.Code != 50 {
			t.Errorf("%s is a write endpoint but is not gated: envelope = %+v; register it with registerWrite", path, env.Resp)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if seen != 2*len(gatedWrites) {
		t.Errorf("found %d write routes, want %d (each name plus .view): update gatedWrites", seen, 2*len(gatedWrites))
	}
}

func hasWritePrefix(name string) bool {
	for _, p := range writePrefixes {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

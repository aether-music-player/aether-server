package subsonic

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/aether-music-player/aether-server/internal/model"
	"github.com/aether-music-player/aether-server/internal/store"
)

// seedManySongs stores n tracks titled "Song N", all in one album and the
// "Rock" genre, so a page size above the cap has more rows than the cap to
// return.
func seedManySongs(t *testing.T, s *store.Store, n int) {
	t.Helper()
	db := s.DB()
	rock := model.Genre{Name: "Rock"}
	db.Create(&rock)
	album := model.Album{Name: "Big", NameNorm: "big", AlbumArtistNorm: "a"}
	db.Create(&album)
	tracks := make([]model.Track, 0, n)
	for i := range n {
		tracks = append(tracks, model.Track{
			AlbumID:   album.ID,
			Title:     fmt.Sprintf("Song %d", i),
			TitleNorm: fmt.Sprintf("song %d", i),
			Filename:  fmt.Sprintf("%d.mp3", i),
			FilePath:  fmt.Sprintf("/%d.mp3", i),
			Genres:    []*model.Genre{&rock},
		})
	}
	if err := db.CreateInBatches(&tracks, 100).Error; err != nil {
		t.Fatal(err)
	}
}

// restList calls a /rest endpoint and returns its status and the length of
// the array at container.key ("" for absent).
func restList(t *testing.T, srvURL, endpoint, container, key string) (string, int) {
	t.Helper()
	resp, err := http.Get(srvURL + "/rest/" + endpoint)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var body struct {
		SubsonicResponse map[string]json.RawMessage `json:"subsonic-response"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	var status string
	_ = json.Unmarshal(body.SubsonicResponse["status"], &status)
	var inner map[string]json.RawMessage
	_ = json.Unmarshal(body.SubsonicResponse[container], &inner)
	var items []json.RawMessage
	_ = json.Unmarshal(inner[key], &items)
	return status, len(items)
}

// A negative size or count must not reach GORM, where Limit(-1) means "no
// limit", and an oversized one must stop at the cap: either way one request
// could dump the whole catalog.
func TestListSizesAreClampedToZeroAndCap(t *testing.T) {
	s := testStore(t)
	seedManySongs(t, s, maxPageSize+1)
	srv := newTestServer(t, s)
	defer srv.Close()

	tests := []struct {
		name, endpoint, container, key string
		want                           int
	}{
		{"albumList2 negative size", "getAlbumList2.view?type=newest&size=-1", "albumList2", "album", 0},
		{"randomSongs negative size", "getRandomSongs.view?size=-1", "randomSongs", "song", 0},
		{"randomSongs oversized", "getRandomSongs.view?size=100000", "randomSongs", "song", maxPageSize},
		{"songsByGenre negative count", "getSongsByGenre.view?genre=Rock&count=-1", "songsByGenre", "song", 0},
		{"songsByGenre oversized", "getSongsByGenre.view?genre=Rock&count=100000", "songsByGenre", "song", maxPageSize},
		{"songsByGenre negative offset", "getSongsByGenre.view?genre=Rock&count=5&offset=-1", "songsByGenre", "song", 5},
		{"search3 oversized songCount", "search3.view?query=song&songCount=100000", "searchResult3", "song", maxPageSize},
		{"search3 negative songCount", "search3.view?query=song&songCount=-1", "searchResult3", "song", 0},
		{"search3 zero songCount", "search3.view?query=song&songCount=0", "searchResult3", "song", 0},
		{"search3 negative albumCount", "search3.view?query=big&albumCount=-1", "searchResult3", "album", 0},
		{"search3 negative songOffset", "search3.view?query=song&songCount=3&songOffset=-1", "searchResult3", "song", 3},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			status, got := restList(t, srv.URL, tc.endpoint, tc.container, tc.key)
			if status != "ok" {
				t.Fatalf("status = %q, want ok", status)
			}
			if got != tc.want {
				t.Fatalf("%s returned %d items, want %d", tc.key, got, tc.want)
			}
		})
	}
}

// A negative genreOffset used to slice matches[-1:] in SearchGenres and panic.
func TestSearch3NegativeGenreOffsetDoesNotPanic(t *testing.T) {
	s := testStore(t)
	s.DB().Create(&model.Genre{Name: "Rock"})
	srv := newTestServer(t, s)
	defer srv.Close()

	status, got := restList(t, srv.URL, "search3.view?query=roc&genreCount=1&genreOffset=-1", "searchResult3", "genre")
	if status != "ok" {
		t.Fatalf("status = %q, want ok", status)
	}
	if got != 1 {
		t.Fatalf("genres = %d, want 1", got)
	}
}

func TestClampInt(t *testing.T) {
	tests := []struct{ v, want int }{{-5, 0}, {0, 0}, {7, 7}, {500, 500}, {501, 500}}
	for _, tc := range tests {
		if got := clampInt(tc.v, 0, 500); got != tc.want {
			t.Errorf("clampInt(%d, 0, 500) = %d, want %d", tc.v, got, tc.want)
		}
	}
}

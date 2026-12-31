package subsonic

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"net/http"
	"strings"
	"testing"

	"github.com/aether-music-player/aether-server/internal/assetkey"
	"github.com/aether-music-player/aether-server/internal/assetstore"
)

// claimedPNG is a few-hundred-byte PNG whose header claims w×h: a
// decompression bomb's header without its body.
func claimedPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	out := bytes.Clone(pngBytes(t))
	// IHDR follows the 8-byte signature: length(4) "IHDR"(4) width(4) height(4)
	// ..., and its CRC over type+data sits at offset 29.
	binary.BigEndian.PutUint32(out[16:], uint32(w))
	binary.BigEndian.PutUint32(out[20:], uint32(h))
	binary.BigEndian.PutUint32(out[29:], crc32.ChecksumIEEE(out[12:29]))
	return out
}

// A cover upload whose header claims more pixels than the server decodes is
// refused before it is stored, so no later getCoverArt ever decodes it.
func TestCoverUploadRefusesOversizedImage(t *testing.T) {
	s := testStore(t)
	pl, err := s.CreatePlaylist("Bomb", "admin", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	srv, as := newRadioServer(t, s)
	defer srv.Close()
	bomb := claimedPNG(t, 65535, 65535)

	tests := []struct {
		name     string
		endpoint string
		fields   map[string]string
		kind     string
		key      string
	}{
		{"playlist", "updatePlaylist", map[string]string{"playlistId": encodePlaylistID(pl.ID)},
			assetstore.KindPlaylist, assetkey.PlaylistOf(pl)},
		{"radio station", "createInternetRadioStation", map[string]string{"name": "R", "streamUrl": "http://bomb"},
			assetstore.KindRadio, assetkey.Radio("http://bomb")},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			body, contentType := buildMultipart(t, tc.fields, bomb, "c.png")
			resp, err := http.Post(srv.URL+"/rest/"+tc.endpoint+".view", contentType, body)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = resp.Body.Close() }()
			env := decodeRadio(t, resp)
			if env.SubsonicResponse.Status != "failed" || !strings.Contains(env.SubsonicResponse.Error.Message, "too large") {
				t.Fatalf("response = %+v, want failed with a too-large message", env.SubsonicResponse)
			}
			if _, ok := as.Get(tc.kind, tc.key); ok {
				t.Fatal("oversized cover was stored")
			}
		})
	}
}

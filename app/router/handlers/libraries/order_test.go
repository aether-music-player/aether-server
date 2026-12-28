package libraries_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/gorilla/mux"
)

// createNamed creates one library per name through the API and answers their
// ids in creation order.
func createNamed(t *testing.T, r *mux.Router, names ...string) []uint {
	t.Helper()
	ids := make([]uint, 0, len(names))
	for _, name := range names {
		ids = append(ids, decodeViews(t, send(t, r, "POST", "/libraries", `{"name":"`+name+`"}`), http.StatusCreated).ID)
	}
	return ids
}

// listed answers the names and positions GET /libraries reports, in order.
func listed(t *testing.T, r *mux.Router) (names []string, positions []int) {
	t.Helper()
	w := send(t, r, "GET", "/libraries", "")
	if w.Code != http.StatusOK {
		t.Fatalf("GET /libraries = %d: %s", w.Code, w.Body.String())
	}
	var body struct {
		Libraries []struct {
			Name     string `json:"name"`
			Position *int   `json:"position"`
		} `json:"libraries"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	for _, lib := range body.Libraries {
		if lib.Position == nil {
			t.Fatalf("library %q has no position: %s", lib.Name, w.Body.String())
		}
		names = append(names, lib.Name)
		positions = append(positions, *lib.Position)
	}
	return names, positions
}

func idsBody(ids ...uint) string {
	parts := make([]string, 0, len(ids))
	for _, id := range ids {
		parts = append(parts, strconv.FormatUint(uint64(id), 10))
	}
	return `{"ids":[` + strings.Join(parts, ",") + `]}`
}

// pointers answers the errors[] pointers of a 422, failing on any other status.
func pointers(t *testing.T, w *httptest.ResponseRecorder) []string {
	t.Helper()
	if w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422, got %d: %s", w.Code, w.Body.String())
	}
	var problem struct {
		Errors []struct {
			Pointer string `json:"pointer"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &problem); err != nil {
		t.Fatal(err)
	}
	out := make([]string, 0, len(problem.Errors))
	for _, e := range problem.Errors {
		out = append(out, e.Pointer)
	}
	return out
}

func TestReorderLibraries(t *testing.T) {
	_, _, r := newTestHandler(t)
	ids := createNamed(t, r, "A", "B", "C")

	w := send(t, r, "PUT", "/libraries/order", idsBody(ids[2], ids[0], ids[1]))
	if w.Code != http.StatusNoContent {
		t.Fatalf("expected 204, got %d: %s", w.Code, w.Body.String())
	}
	if w.Body.Len() != 0 {
		t.Fatalf("expected no body, got %s", w.Body.String())
	}
	names, positions := listed(t, r)
	if want := []string{"C", "A", "B"}; !reflect.DeepEqual(names, want) {
		t.Fatalf("order = %v, want %v", names, want)
	}
	if want := []int{0, 1, 2}; !reflect.DeepEqual(positions, want) {
		t.Fatalf("positions = %v, want %v", positions, want)
	}
}

// Anything but an exact permutation of the libraries is refused, every fault
// itemised at its own pointer, and nothing is written.
func TestReorderLibrariesRejectsAnythingButAPermutation(t *testing.T) {
	_, _, r := newTestHandler(t)
	ids := createNamed(t, r, "A", "B", "C")
	a, b, c := ids[0], ids[1], ids[2]

	tests := []struct {
		name string
		body string
		want []string
	}{
		{"missing", idsBody(c, a), []string{"/ids"}},
		{"empty", `{"ids":[]}`, []string{"/ids"}},
		{"absent", `{}`, []string{"/ids"}},
		{"unknown", idsBody(c, a, b, 999), []string{"/ids/3"}},
		{"duplicate", idsBody(c, a, b, a), []string{"/ids/3"}},
		{"every fault", idsBody(999, c, c, 998), []string{"/ids/0", "/ids/2", "/ids/3", "/ids"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := send(t, r, "PUT", "/libraries/order", tt.body)
			if got := pointers(t, w);!reflect.DeepEqual(got, tt.want) {
				t.Fatalf("pointers = %v, want %v", got, tt.want)
			}
			if names, _ := listed(t, r); !reflect.DeepEqual(names, []string{"A", "B", "C"}) {
				t.Fatalf("a refused order changed the list: %v", names)
			}
		})
	}
}

func TestReorderLibrariesMalformedJSONIs400(t *testing.T) {
	_, _, r := newTestHandler(t)
	createNamed(t, r, "A")
	for _, body := range []string{`{`, `{"ids":["x"]}`, `{"ids":[-1]}`, `{"ids":3}`} {
		if w := send(t, r, "PUT", "/libraries/order", body); w.Code != http.StatusBadRequest {
			t.Fatalf("%s: expected 400, got %d: %s", body, w.Code, w.Body.String())
		}
	}
}

// The root library and its settings are gone: /libraries/catalog names nothing.
func TestCatalogSettingsAreGone(t *testing.T) {
	_, _, r := newTestHandler(t)
	for _, method := range []string{"GET", "PUT"} {
		if w := send(t, r, method, "/libraries/catalog", `{"split_views":false}`); w.Code != http.StatusNotFound {
			t.Fatalf("%s /libraries/catalog = %d, want 404: %s", method, w.Code, w.Body.String())
		}
	}
}

// position is read-only: create appends whatever it is sent, and update keeps
// the stored one.
func TestLibraryPositionIsReadOnly(t *testing.T) {
	_, _, r := newTestHandler(t)
	createNamed(t, r, "A", "B")
	created := send(t, r, "POST", "/libraries", `{"name":"C","position":0}`)
	id := decodeViews(t, created, http.StatusCreated).ID
	if names, positions := listed(t, r); !reflect.DeepEqual(names, []string{"A", "B", "C"}) || positions[2] != 2 {
		t.Fatalf("create honoured position: %v %v", names, positions)
	}
	send(t, r, "PUT", "/libraries/"+itoa(id), `{"name":"C","position":0}`)
	if names, positions := listed(t, r); !reflect.DeepEqual(names, []string{"A", "B", "C"}) || positions[2] != 2 {
		t.Fatalf("update honoured position: %v %v", names, positions)
	}
}

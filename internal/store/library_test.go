package store_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/aether-music-player/aether-server/internal/model"
	"github.com/aether-music-player/aether-server/internal/store"
)

func TestCreateAndGetLibrary(t *testing.T) {
	s := testStore(t)
	lib := &model.Library{Name: "Main"}
	if err := s.CreateLibrary(lib); err != nil {
		t.Fatal(err)
	}
	if lib.ID == 0 {
		t.Fatal("expected ID to be set after Create")
	}

	got, err := s.GetLibrary(lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Main" {
		t.Fatalf("got %+v", got)
	}
}

func TestGetLibraryNotFound(t *testing.T) {
	s := testStore(t)
	_, err := s.GetLibrary(999)
	if !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("expected store.ErrNotFound, got %v", err)
	}
}

func TestListLibraries(t *testing.T) {
	s := testStore(t)
	if err := s.CreateLibrary(&model.Library{Name: "A"}); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateLibrary(&model.Library{Name: "B"}); err != nil {
		t.Fatal(err)
	}
	libs, err := s.ListLibraries()
	if err != nil {
		t.Fatal(err)
	}
	if len(libs) != 2 {
		t.Fatalf("expected 2 libraries, got %d", len(libs))
	}
}

// createLibraries creates one library per name, in order, and returns their ids.
func createLibraries(t *testing.T, s *store.Store, names ...string) []uint {
	t.Helper()
	ids := make([]uint, 0, len(names))
	for _, n := range names {
		lib := &model.Library{Name: n}
		if err := s.CreateLibrary(lib); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, lib.ID)
	}
	return ids
}

// listedNames answers the library names in ListLibraries order.
func listedNames(t *testing.T, s *store.Store) []string {
	t.Helper()
	libs, err := s.ListLibraries()
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(libs))
	for _, l := range libs {
		names = append(names, l.Name)
	}
	return names
}

// A new library goes last, whatever its name.
func TestCreateLibraryAppends(t *testing.T) {
	s := testStore(t)
	createLibraries(t, s, "Zulu", "Alpha", "Mike")
	if got, want := listedNames(t, s), []string{"Zulu", "Alpha", "Mike"}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	libs, err := s.ListLibraries()
	if err != nil {
		t.Fatal(err)
	}
	for i, l := range libs {
		if l.Position != i {
			t.Fatalf("%s: got position %d, want %d", l.Name, l.Position, i)
		}
	}
}

// The list follows position, and id breaks a tie.
func TestListLibrariesOrderByPositionThenID(t *testing.T) {
	s := testStore(t)
	db := s.DB()
	db.Create(&model.Library{Name: "Late", Position: 2})
	db.Create(&model.Library{Name: "TieFirst", Position: 1})
	db.Create(&model.Library{Name: "TieSecond", Position: 1})
	db.Create(&model.Library{Name: "Early", Position: 0})
	want := []string{"Early", "TieFirst", "TieSecond", "Late"}
	if got := listedNames(t, s); !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestReorderLibraries(t *testing.T) {
	s := testStore(t)
	ids := createLibraries(t, s, "A", "B", "C")
	if err := s.ReorderLibraries(t.Context(), []uint{ids[2], ids[0], ids[1]}); err != nil {
		t.Fatal(err)
	}
	if got, want := listedNames(t, s), []string{"C", "A", "B"}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	// A library created after a reorder still goes last.
	createLibraries(t, s, "D")
	if got, want := listedNames(t, s), []string{"C", "A", "B", "D"}; !slices.Equal(got, want) {
		t.Fatalf("after create: got %v, want %v", got, want)
	}
}

// Anything but an exact permutation of the libraries is refused, with each
// fault reported and nothing written.
func TestReorderLibrariesRejectsMismatch(t *testing.T) {
	tests := []struct {
		name          string
		order         func(ids []uint) []uint
		wantUnknown   []int
		wantDuplicate []int
		wantMissing   func(ids []uint) []uint
	}{
		{
			name:        "missing",
			order:       func(ids []uint) []uint { return []uint{ids[1], ids[0]} },
			wantMissing: func(ids []uint) []uint { return []uint{ids[2]} },
		},
		{
			name:        "empty",
			order:       func([]uint) []uint { return nil },
			wantMissing: func(ids []uint) []uint { return ids },
		},
		{
			name:        "unknown",
			order:       func(ids []uint) []uint { return []uint{ids[2], 9999, ids[1], ids[0]} },
			wantUnknown: []int{1},
		},
		{
			name:          "duplicate",
			order:         func(ids []uint) []uint { return []uint{ids[2], ids[1], ids[0], ids[1]} },
			wantDuplicate: []int{3},
		},
		{
			name:          "unknown in place of one",
			order:         func(ids []uint) []uint { return []uint{ids[2], ids[2], 9999} },
			wantUnknown:   []int{2},
			wantDuplicate: []int{1},
			wantMissing:   func(ids []uint) []uint { return []uint{ids[0], ids[1]} },
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := testStore(t)
			ids := createLibraries(t, s, "A", "B", "C")
			err := s.ReorderLibraries(t.Context(), tc.order(ids))
			var mismatch *store.OrderMismatchError
			if !errors.As(err, &mismatch) {
				t.Fatalf("got %v, want an *OrderMismatchError", err)
			}
			var wantMissing []uint
			if tc.wantMissing != nil {
				wantMissing = tc.wantMissing(ids)
			}
			if !slices.Equal(mismatch.Unknown, tc.wantUnknown) ||
				!slices.Equal(mismatch.Duplicate, tc.wantDuplicate) ||
				!slices.Equal(mismatch.Missing, wantMissing) {
				t.Fatalf("got unknown=%v duplicate=%v missing=%v, want %v %v %v",
					mismatch.Unknown, mismatch.Duplicate, mismatch.Missing, tc.wantUnknown, tc.wantDuplicate, wantMissing)
			}
			if got, want := listedNames(t, s), []string{"A", "B", "C"}; !slices.Equal(got, want) {
				t.Fatalf("order changed to %v", got)
			}
		})
	}
}

// An edit leaves the library where the admin put it.
func TestUpdateLibraryKeepsPosition(t *testing.T) {
	s := testStore(t)
	ids := createLibraries(t, s, "A", "B")
	if err := s.ReorderLibraries(t.Context(), []uint{ids[1], ids[0]}); err != nil {
		t.Fatal(err)
	}
	lib, err := s.GetLibrary(ids[0])
	if err != nil {
		t.Fatal(err)
	}
	lib.Name = "A2"
	if err := s.UpdateLibrary(&lib); err != nil {
		t.Fatal(err)
	}
	if got, want := listedNames(t, s), []string{"B", "A2"}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

// An empty table gets Main, unfiltered and first, once.
func TestEnsureDefaultLibraryCreatesMainOnce(t *testing.T) {
	s := testStore(t)
	created, err := s.EnsureDefaultLibrary(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !created {
		t.Fatal("expected Main to be created on an empty table")
	}
	if created, err = s.EnsureDefaultLibrary(t.Context()); err != nil || created {
		t.Fatalf("second run: got created=%v err=%v, want false and no error", created, err)
	}
	libs, err := s.ListLibraries()
	if err != nil {
		t.Fatal(err)
	}
	if len(libs) != 1 {
		t.Fatalf("expected one library, got %d", len(libs))
	}
	main := libs[0]
	if main.Name != "Main" || !slices.Equal(main.Views, model.DefaultLibraryViews()) ||
		main.DefaultView != model.ViewDiscover || !main.SplitViews || main.Icon != "library_music" ||
		len(main.Filters) != 0 || main.Position != 0 || main.HideFromArtistIndex {
		t.Fatalf("unexpected seed: %+v", main)
	}
}

// Any library, Main or not, means nothing is seeded.
func TestEnsureDefaultLibrarySkipsWhenAnyExists(t *testing.T) {
	s := testStore(t)
	createLibraries(t, s, "Jazz")
	created, err := s.EnsureDefaultLibrary(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if created {
		t.Fatal("expected no seed when a library exists")
	}
	if got, want := listedNames(t, s), []string{"Jazz"}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestCreateLibraryDuplicateName(t *testing.T) {
	s := testStore(t)
	if err := s.CreateLibrary(&model.Library{Name: "Main"}); err != nil {
		t.Fatal(err)
	}
	err := s.CreateLibrary(&model.Library{Name: "Main"})
	if err == nil {
		t.Fatal("expected duplicate-name error")
	}
}

func TestUpdateLibrary(t *testing.T) {
	s := testStore(t)
	lib := &model.Library{Name: "Main", DefaultView: "albums"}
	if err := s.CreateLibrary(lib); err != nil {
		t.Fatal(err)
	}
	lib.Name = "Renamed"
	lib.DefaultView = "artists"
	if err := s.UpdateLibrary(lib); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetLibrary(lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Renamed" || got.DefaultView != "artists" {
		t.Fatalf("update did not persist: %+v", got)
	}
}

// A library is a view: deleting it must leave every track in place.
func TestDeleteLibraryKeepsTracks(t *testing.T) {
	s := testStore(t)
	db := s.DB()
	lib := &model.Library{Name: "L", Filters: scanFolderFilter("L")}
	if err := s.CreateLibrary(lib); err != nil {
		t.Fatal(err)
	}
	album := model.Album{Name: "A", NameNorm: "a", AlbumArtistNorm: "x"}
	db.Create(&album)
	db.Create(&model.Track{AlbumID: album.ID, ScanFolder: "L", Filename: "1.mp3", FilePath: "/l/1.mp3"})

	if err := s.DeleteLibrary(t.Context(), lib.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetLibrary(lib.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("expected the library gone, got %v", err)
	}
	var n int64
	db.Model(&model.Track{}).Count(&n)
	if n != 1 {
		t.Fatalf("expected the track to survive, got %d", n)
	}
}

func TestCreateLibraryHideFromArtistIndexRoundTrip(t *testing.T) {
	s := testStore(t)
	lib := &model.Library{Name: "Main", Filters: scanFolderFilter("Main"), HideFromArtistIndex: true}
	if err := s.CreateLibrary(lib); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetLibrary(lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !got.HideFromArtistIndex {
		t.Fatal("expected HideFromArtistIndex to persist on create")
	}
	if got.CreatedAt.IsZero() || got.UpdatedAt.IsZero() {
		t.Fatalf("expected timestamps to be set on create, got created=%v updated=%v", got.CreatedAt, got.UpdatedAt)
	}
}

// The root library's settings answer the defaults until saved, and a saved
// false survives — the column has no default to turn it back into true.
func TestCatalogSettingsDefaultsAndRoundTrip(t *testing.T) {
	s := testStore(t)
	got, err := s.GetCatalogSettings()
	if err != nil {
		t.Fatal(err)
	}
	if got != model.DefaultCatalogSettings() {
		t.Fatalf("got %+v before any save, want the defaults", got)
	}
	for _, split := range []bool{false, true, false} {
		if err := s.SaveCatalogSettings(model.CatalogSettings{SplitViews: split}); err != nil {
			t.Fatal(err)
		}
		if got, err = s.GetCatalogSettings(); err != nil {
			t.Fatal(err)
		}
		if got.SplitViews != split {
			t.Fatalf("saved split_views=%v, read back %v", split, got.SplitViews)
		}
	}
}

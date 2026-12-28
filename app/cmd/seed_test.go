package cmd

import (
	"bytes"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/aether-music-player/aether-server/internal/model"
	"github.com/aether-music-player/aether-server/internal/store"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

// Two starts on a migrated, empty DB leave exactly one Main, logged once.
func TestSeedDefaultLibraryRunsOnce(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := model.Migrate(db); err != nil {
		t.Fatal(err)
	}
	s := store.New(db)
	var logs bytes.Buffer
	l := slog.New(slog.NewTextHandler(&logs, nil))

	for range 2 {
		if err := seedDefaultLibrary(l, s); err != nil {
			t.Fatal(err)
		}
	}

	libs, err := s.ListLibraries()
	if err != nil {
		t.Fatal(err)
	}
	if len(libs) != 1 {
		t.Fatalf("expected one library, got %d: %+v", len(libs), libs)
	}
	main := libs[0]
	if main.Name != "Main" || !slices.Equal(main.Views, model.DefaultLibraryViews()) ||
		main.DefaultView != model.ViewDiscover || !main.SplitViews || main.Icon != "library_music" ||
		len(main.Filters) != 0 || main.Position != 0 {
		t.Fatalf("unexpected seed: %+v", main)
	}
	if n := strings.Count(logs.String(), "level=INFO"); n != 1 {
		t.Fatalf("expected one INFO line for the one seed, got %d:\n%s", n, logs.String())
	}
}

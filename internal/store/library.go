package store

import (
	"context"
	"fmt"

	"github.com/aether-music-player/aether-server/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ListLibraries answers every library in the admin's order: by position, then
// id, so the order stays deterministic should two positions ever collide.
func (s *Store) ListLibraries() ([]model.Library, error) {
	var libs []model.Library
	if err := s.db.Order("position ASC").Order("id ASC").Find(&libs).Error; err != nil {
		return nil, err
	}
	return libs, nil
}

func (s *Store) GetLibrary(id uint) (model.Library, error) {
	var lib model.Library
	if err := s.db.First(&lib, id).Error; err != nil {
		return model.Library{}, notFound(err)
	}
	return lib, nil
}

// CreateLibrary stores a new library last in the order: whatever Position it
// carries is replaced by one past the highest stored.
func (s *Store) CreateLibrary(lib *model.Library) error {
	// s.db.Transaction, not s.Transaction: inside a caller's transaction this
	// nests as a savepoint and keeps that transaction's context.
	return s.db.Transaction(func(tx *gorm.DB) error {
		var next int
		if err := tx.Model(&model.Library{}).
			Select("COALESCE(MAX(position) + 1, 0)").Scan(&next).Error; err != nil {
			return err
		}
		lib.Position = next
		return tx.Create(lib).Error
	})
}

// EnsureDefaultLibrary creates the library "Main" — no filters, so the whole
// catalog, every default view opening on Discover, one sidebar entry per view —
// when no library exists, and reports whether it did. Main is an ordinary
// library: once deleted, it only comes back while the table is empty.
func (s *Store) EnsureDefaultLibrary(ctx context.Context) (bool, error) {
	created := false
	err := s.TransactionContext(ctx, func(tx *Store) error {
		var n int64
		if err := tx.db.Model(&model.Library{}).Count(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			return nil
		}
		main := model.Library{
			Name:        "Main",
			Views:       model.DefaultLibraryViews(),
			DefaultView: model.ViewDiscover,
			SplitViews:  true,
			Icon:        "library_music",
		}
		if err := tx.CreateLibrary(&main); err != nil {
			return err
		}
		created = true
		return nil
	})
	if err != nil {
		return false, err
	}
	return created, nil
}

// OrderMismatchError is ReorderLibraries' refusal of an id list that is not an
// exact permutation of the stored libraries. Unknown and Duplicate hold
// indexes into that list; Missing the stored libraries it leaves out.
type OrderMismatchError struct {
	// Unknown are the indexes of ids that name no library.
	Unknown []int
	// Duplicate are the indexes of ids already named earlier in the list.
	Duplicate []int
	// Missing are the ids of the libraries the list does not name, ascending.
	Missing []uint
}

func (e *OrderMismatchError) Error() string {
	return fmt.Sprintf("library order is not a permutation of the libraries: unknown at %v, duplicate at %v, missing %v",
		e.Unknown, e.Duplicate, e.Missing)
}

// ReorderLibraries rewrites the order: ids, every library exactly once, first
// to last. Any other list is refused with an *OrderMismatchError and nothing
// is written.
func (s *Store) ReorderLibraries(ctx context.Context, ids []uint) error {
	return s.TransactionContext(ctx, func(tx *Store) error {
		var stored []uint
		if err := tx.db.Model(&model.Library{}).Order("id ASC").Pluck("id", &stored).Error; err != nil {
			return err
		}
		known := make(map[uint]bool, len(stored))
		for _, id := range stored {
			known[id] = false // not named yet
		}
		var mismatch OrderMismatchError
		for i, id := range ids {
			named, ok := known[id]
			switch {
			case !ok:
				mismatch.Unknown = append(mismatch.Unknown, i)
			case named:
				mismatch.Duplicate = append(mismatch.Duplicate, i)
			default:
				known[id] = true
			}
		}
		for _, id := range stored {
			if !known[id] {
				mismatch.Missing = append(mismatch.Missing, id)
			}
		}
		if mismatch.Unknown != nil || mismatch.Duplicate != nil || mismatch.Missing != nil {
			return &mismatch
		}
		for pos, id := range ids {
			if err := tx.db.Model(&model.Library{}).Where("id = ?", id).
				Update("position", pos).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) UpdateLibrary(lib *model.Library) error {
	return s.db.Save(lib).Error
}

// DeleteLibrary removes the library row. A library owns no tracks — they belong
// to scan folders — so nothing else is touched.
func (s *Store) DeleteLibrary(ctx context.Context, id uint) error {
	return s.db.WithContext(ctx).Delete(&model.Library{}, id).Error
}

// GetCatalogSettings answers the root library's settings: the saved row, or the
// defaults when none has been saved yet.
func (s *Store) GetCatalogSettings() (model.CatalogSettings, error) {
	var cs model.CatalogSettings
	err := s.db.Limit(1).Find(&cs, 1).Error
	if err != nil {
		return model.CatalogSettings{}, err
	}
	if cs.ID == 0 {
		return model.DefaultCatalogSettings(), nil
	}
	return cs, nil
}

// SaveCatalogSettings stores the root library's settings, creating the row on
// first save.
func (s *Store) SaveCatalogSettings(cs model.CatalogSettings) error {
	cs.ID = 1
	return s.db.Clauses(clause.OnConflict{UpdateAll: true}).Create(&cs).Error
}

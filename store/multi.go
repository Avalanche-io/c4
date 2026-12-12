package store

import (
	"errors"
	"fmt"
	"io"
	"io/fs"

	"github.com/Avalanche-io/c4"
)

// MultiStore combines multiple stores into one. Writes go to the first
// store. Reads check all stores in order, returning the first hit.
// Has returns true if any store has the content.
type MultiStore struct {
	stores []Store
}

// NewMultiStore creates a store that writes to the first store and reads
// from all stores in order.
func NewMultiStore(stores ...Store) *MultiStore {
	return &MultiStore{stores: stores}
}

func (m *MultiStore) Has(id c4.ID) bool {
	for _, s := range m.stores {
		if s.Has(id) {
			return true
		}
	}
	return false
}

// Open returns the object from the first store that opens it. A store that
// holds it but can't serve it is an error, never "absent": when no store
// opens it, Open returns the first error other than not-exist, and
// fs.ErrNotExist only when every store reports the object absent. Through
// 1.0.26 Open asked each store's Has first, which answers false for a store
// that can't tell, so such a store was skipped and the object read as found
// in no store.
func (m *MultiStore) Open(id c4.ID) (io.ReadCloser, error) {
	var firstErr error
	for _, s := range m.stores {
		rc, err := s.Open(id)
		if err == nil {
			return rc, nil
		}
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if firstErr == nil {
			firstErr = err
		}
	}
	if firstErr != nil {
		return nil, firstErr
	}
	return nil, fmt.Errorf("c4 id %s not found in any store: %w", id, fs.ErrNotExist)
}

// ContentPath returns a local filesystem path for id from the first
// member store that can provide one.
func (m *MultiStore) ContentPath(id c4.ID) (string, bool) {
	for _, s := range m.stores {
		cp, ok := s.(interface {
			ContentPath(c4.ID) (string, bool)
		})
		if !ok {
			continue
		}
		if p, ok := cp.ContentPath(id); ok {
			return p, true
		}
	}
	return "", false
}

func (m *MultiStore) Create(id c4.ID) (io.WriteCloser, error) {
	if len(m.stores) == 0 {
		return nil, ErrNotImplemented
	}
	return m.stores[0].Create(id)
}

func (m *MultiStore) Put(r io.Reader) (c4.ID, error) {
	if len(m.stores) == 0 {
		return c4.ID{}, ErrNotImplemented
	}
	return m.stores[0].Put(r)
}

// SetSyncMode forwards the write-durability policy to member stores
// that support it.
func (m *MultiStore) SetSyncMode(mode SyncMode) {
	for _, s := range m.stores {
		sm, ok := s.(interface{ SetSyncMode(SyncMode) })
		if !ok {
			continue
		}
		sm.SetSyncMode(mode)
	}
}

// Sync flushes every member store that supports a durability barrier.
func (m *MultiStore) Sync() error {
	for _, s := range m.stores {
		sy, ok := s.(Syncer)
		if !ok {
			continue
		}
		if err := sy.Sync(); err != nil {
			return err
		}
	}
	return nil
}

func (m *MultiStore) Remove(id c4.ID) error {
	// Remove from all stores that have it.
	var lastErr error
	for _, s := range m.stores {
		if s.Has(id) {
			if err := s.Remove(id); err != nil {
				lastErr = err
			}
		}
	}
	return lastErr
}

package main

import (
	"io"

	"github.com/Avalanche-io/c4"
	"github.com/Avalanche-io/c4/store"
)

// A configured store that can't be opened is not the same as no store.
// Through 1.0.26 every command took one for none: a printed "Warning:
// store error" and then the no-store path, so c4 patch changed a folder
// with no capture of its prior state, c4 patch DIR OUT.c4m and data on
// stdin stored nothing, all exit 0, and the commands that refused gave a
// reason that wasn't the store's ("none is configured", "not found in
// store"). Every command now opens the store here: a store that is
// configured and can't be opened is an error wherever the store would be
// used, one message naming the store and why. No store configured is
// unchanged.

// storeOpenError is a store that is configured and couldn't be opened.
type storeOpenError struct {
	cause error
}

func (e *storeOpenError) Error() string {
	return "the configured content store couldn't be opened: " + e.cause.Error()
}

// storeOpenError has no Unwrap: it is never fs.ErrNotExist, whatever its
// cause. On Windows the cause of a store under a regular file is "the
// system cannot find the path specified", which is fs.ErrNotExist there,
// and a planner that settles a missing object by opening it would take
// the store for one that lacks the content ("Missing content") instead of
// one that can't be opened.

// openConfiguredStore opens the configured store. It returns nil, nil when
// none is configured; the store when it opened; and a *storeOpenError when
// one is configured and couldn't be opened.
func openConfiguredStore() (store.Store, error) {
	s, err := store.OpenStore()
	if err != nil {
		return nil, &storeOpenError{cause: err}
	}
	return s, nil
}

// fatalStoreOpen is the one way a command stops for a configured store
// that couldn't be opened: exit 1, the store and its cause named.
func fatalStoreOpen(err error) {
	fatalf("Error: %v", err)
}

// openConfiguredStoreOrExit opens the store where a command will use it:
// nil when none is configured, and exit 1 when one is configured and
// couldn't be opened.
func openConfiguredStoreOrExit() store.Store {
	s, err := openConfiguredStore()
	if err != nil {
		fatalStoreOpen(err)
	}
	return s
}

// storeOrUnopened is for a command that uses the store only if it has to
// (a base to backfill, a listing to expand, content under --no-store). A
// configured store that couldn't be opened comes back as an unopenedStore:
// a command that never touches it is unaffected, and one that does gets
// the open error, so its refusal names the store and why.
func storeOrUnopened() store.Store {
	s, err := openConfiguredStore()
	if err != nil {
		return unopenedStore{err: err}
	}
	return s
}

// unopenedStore stands for a configured store that couldn't be opened.
// It holds nothing (Has is false) and every read or write returns the
// open error, never fs.ErrNotExist, so a planner that opens to settle a
// missing object refuses with it rather than calling the content absent.
type unopenedStore struct {
	err error
}

func (u unopenedStore) Open(c4.ID) (io.ReadCloser, error)    { return nil, u.err }
func (u unopenedStore) Create(c4.ID) (io.WriteCloser, error) { return nil, u.err }
func (u unopenedStore) Has(c4.ID) bool                       { return false }
func (u unopenedStore) Put(io.Reader) (c4.ID, error)         { return c4.ID{}, u.err }
func (u unopenedStore) Remove(c4.ID) error                   { return u.err }

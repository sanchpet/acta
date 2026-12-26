// Package store keeps each feed as one JSON file in a directory.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sync"
	"time"
)

// ErrNotFound is returned for a feed or an entry that does not exist.
var ErrNotFound = errors.New("not found")

// ErrInvalid is returned for a feed name or an entry ID that is not allowed.
var ErrInvalid = errors.New("invalid name")

var (
	feedName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
	entryID  = regexp.MustCompile(`^[A-Za-z0-9._-]{1,128}$`)
)

// Entry is one item of a feed. Content is HTML.
type Entry struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Content   string    `json:"content"`
	URL       string    `json:"url,omitempty"`
	Published time.Time `json:"published"`
	Updated   time.Time `json:"updated"`
}

// Store reads and writes feeds. It is safe for concurrent use by one process.
type Store struct {
	dir  string
	keep int
	now  func() time.Time
	mu   sync.Mutex
}

// New returns a store that keeps the newest keep entries of each feed under dir.
func New(dir string, keep int) *Store {
	return &Store{dir: dir, keep: keep, now: time.Now}
}

// Put adds an entry, or replaces the one with the same ID and keeps its publication time, so a
// repeated post does not show up twice. It reports whether the entry is new.
func (s *Store) Put(feed string, e Entry) (Entry, bool, error) {
	if !feedName.MatchString(feed) || !entryID.MatchString(e.ID) {
		return Entry{}, false, ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	entries, err := s.load(feed)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return Entry{}, false, err
	}
	now := s.now().UTC().Truncate(time.Second)
	e.Published, e.Updated = now, now
	created := true
	if i := slices.IndexFunc(entries, func(x Entry) bool { return x.ID == e.ID }); i >= 0 {
		e.Published = entries[i].Published
		entries[i] = e
		created = false
	} else {
		entries = append([]Entry{e}, entries...)
	}
	if len(entries) > s.keep {
		entries = entries[:s.keep]
	}
	return e, created, s.save(feed, entries)
}

// Feed returns the entries of a feed, newest first.
func (s *Store) Feed(feed string) ([]Entry, error) {
	if !feedName.MatchString(feed) {
		return nil, ErrNotFound
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.load(feed)
}

// Entry returns one entry of a feed.
func (s *Store) Entry(feed, id string) (Entry, error) {
	entries, err := s.Feed(feed)
	if err != nil {
		return Entry{}, err
	}
	for _, e := range entries {
		if e.ID == id {
			return e, nil
		}
	}
	return Entry{}, ErrNotFound
}

func (s *Store) path(feed string) string {
	return filepath.Join(s.dir, feed+".json")
}

func (s *Store) load(feed string) ([]Entry, error) {
	data, err := os.ReadFile(s.path(feed))
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	var entries []Entry
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, fmt.Errorf("feed %s: %w", feed, err)
	}
	return entries, nil
}

// save replaces the file by rename, so a crash leaves the old feed or the new one, never half.
func (s *Store) save(feed string, entries []Entry) error {
	data, err := json.Marshal(entries)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.dir, feed+".*.tmp")
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	err = errors.Join(err, tmp.Sync(), tmp.Close())
	if err == nil {
		err = os.Rename(tmp.Name(), s.path(feed))
	}
	if err != nil {
		return errors.Join(err, os.Remove(tmp.Name()))
	}
	return nil
}

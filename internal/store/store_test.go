package store

import (
	"errors"
	"fmt"
	"testing"
	"time"
)

func newStore(t *testing.T, keep int) (*Store, *time.Time) {
	t.Helper()
	s := New(t.TempDir(), keep)
	clock := time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return clock }
	return s, &clock
}

func TestPutAddsNewestFirst(t *testing.T) {
	s, clock := newStore(t, 10)
	for _, id := range []string{"a", "b"} {
		if _, created, err := s.Put("capacity", Entry{ID: id, Title: id}); err != nil || !created {
			t.Fatalf("Put(%s) = created %v, err %v", id, created, err)
		}
		*clock = clock.Add(time.Hour)
	}
	got, err := s.Feed("capacity")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ID != "b" || got[1].ID != "a" {
		t.Fatalf("order = %+v", got)
	}
}

func TestPutReplacesSameID(t *testing.T) {
	s, clock := newStore(t, 10)
	first, _, err := s.Put("capacity", Entry{ID: "w52", Title: "old"})
	if err != nil {
		t.Fatal(err)
	}
	*clock = clock.Add(time.Hour)
	second, created, err := s.Put("capacity", Entry{ID: "w52", Title: "new"})
	if err != nil || created {
		t.Fatalf("created %v, err %v", created, err)
	}
	if !second.Published.Equal(first.Published) || !second.Updated.After(first.Updated) {
		t.Fatalf("published %v -> %v, updated %v -> %v", first.Published, second.Published, first.Updated, second.Updated)
	}
	got, _ := s.Feed("capacity")
	if len(got) != 1 || got[0].Title != "new" {
		t.Fatalf("feed = %+v", got)
	}
}

func TestPutKeepsOnlyNewest(t *testing.T) {
	s, _ := newStore(t, 3)
	for i := range 5 {
		if _, _, err := s.Put("capacity", Entry{ID: fmt.Sprint(i), Title: "t"}); err != nil {
			t.Fatal(err)
		}
	}
	got, _ := s.Feed("capacity")
	if len(got) != 3 || got[0].ID != "4" || got[2].ID != "2" {
		t.Fatalf("feed = %+v", got)
	}
}

func TestFeedSurvivesRestart(t *testing.T) {
	s, _ := newStore(t, 10)
	if _, _, err := s.Put("capacity", Entry{ID: "a", Title: "t"}); err != nil {
		t.Fatal(err)
	}
	got, err := New(s.dir, 10).Feed("capacity")
	if err != nil || len(got) != 1 {
		t.Fatalf("feed = %+v, err %v", got, err)
	}
}

func TestInvalidNames(t *testing.T) {
	s, _ := newStore(t, 10)
	for _, feed := range []string{"", "../etc", "Capacity", "a/b", "-a"} {
		if _, _, err := s.Put(feed, Entry{ID: "a"}); !errors.Is(err, ErrInvalid) {
			t.Errorf("Put(feed %q) err = %v", feed, err)
		}
		if _, err := s.Feed(feed); !errors.Is(err, ErrNotFound) {
			t.Errorf("Feed(%q) err = %v", feed, err)
		}
	}
	for _, id := range []string{"", "a/b", "a b"} {
		if _, _, err := s.Put("capacity", Entry{ID: id}); !errors.Is(err, ErrInvalid) {
			t.Errorf("Put(id %q) err = %v", id, err)
		}
	}
}

func TestMissing(t *testing.T) {
	s, _ := newStore(t, 10)
	if _, err := s.Feed("nothing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Feed err = %v", err)
	}
	if _, _, err := s.Put("capacity", Entry{ID: "a"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Entry("capacity", "b"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Entry err = %v", err)
	}
}

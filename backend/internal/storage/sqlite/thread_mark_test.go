package sqlite

import (
	"errors"
	"testing"

	"github.com/gluonfield/jaz/backend/internal/storage"
)

func TestThreadMarkIsValidatedOwnRowAndSurvivesSessionSaves(t *testing.T) {
	store, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	parent, err := store.CreateSession(storage.CreateSession{Slug: "parent"})
	if err != nil {
		t.Fatal(err)
	}
	child, err := store.CreateSession(storage.CreateSession{Slug: "child", ParentID: parent.ID})
	if err != nil {
		t.Fatal(err)
	}

	bad := "finished"
	if _, err := store.PatchThreadUserState(parent.ID, storage.ThreadUserStatePatch{Mark: &bad}); !errors.Is(err, storage.ErrInvalidUserMark) {
		t.Fatalf("invalid mark err = %v, want ErrInvalidUserMark", err)
	}

	done := "done"
	state, err := store.PatchThreadUserState(parent.ID, storage.ThreadUserStatePatch{Mark: &done})
	if err != nil || state.Mark != "done" {
		t.Fatalf("patch = %#v, %v", state, err)
	}
	until := int64(4102444800000)
	if state, err := store.PatchThreadUserState(parent.ID, storage.ThreadUserStatePatch{SnoozedUntil: &until}); err != nil || state.SnoozedUntil != until || state.Mark != "done" {
		t.Fatalf("snooze = %#v, %v", state, err)
	}
	stale := parent // loaded before the mark: an upsert from it must not clear the mark
	stale.Title = "renamed"
	if err := store.SaveSession(stale); err != nil {
		t.Fatal(err)
	}
	got, err := store.LoadSession(parent.ID)
	if err != nil || got.UserMark != "done" || got.SnoozedUntil != until {
		t.Fatalf("parent mark = %q, snooze = %d, %v; want both after a stale save", got.UserMark, got.SnoozedUntil, err)
	}
	kid, err := store.LoadSession(child.ID)
	if err != nil || kid.UserMark != "" {
		t.Fatalf("child mark = %q, %v; marks must not cascade", kid.UserMark, err)
	}

	clear := ""
	if _, err := store.PatchThreadUserState(parent.ID, storage.ThreadUserStatePatch{Mark: &clear}); err != nil {
		t.Fatal(err)
	}
	if got, _ := store.LoadSession(parent.ID); got.UserMark != "" {
		t.Fatalf("cleared mark = %q", got.UserMark)
	}
}

package sqlite

import (
	"testing"

	"github.com/gluonfield/jaz/backend/internal/storage"
)

func TestSupervisedReachesChildrenAndSurvivesSaves(t *testing.T) {
	store, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	create := func(input storage.CreateSession) storage.Session {
		t.Helper()
		session, err := store.CreateSession(input)
		if err != nil {
			t.Fatal(err)
		}
		loaded, err := store.LoadSession(session.ID)
		if err != nil || loaded.Supervised != session.Supervised {
			t.Fatalf("created supervised=%v, stored %v, %v", session.Supervised, loaded.Supervised, err)
		}
		return session
	}
	parent := create(storage.CreateSession{Slug: "parent", Supervised: true})
	child := create(storage.CreateSession{Slug: "child", ParentID: parent.ID})
	grandchild := create(storage.CreateSession{Slug: "grandchild", ParentID: child.ID})
	if !parent.Supervised || !child.Supervised || !grandchild.Supervised {
		t.Fatalf("supervised = %v, %v, %v; want all", parent.Supervised, child.Supervised, grandchild.Supervised)
	}
	if other := create(storage.CreateSession{Slug: "other"}); other.Supervised {
		t.Fatal("a thread nobody asked to supervise is supervised")
	}

	stale := parent
	stale.Supervised = false
	if err := store.SaveSession(stale); err != nil {
		t.Fatal(err)
	}
	if got, err := store.LoadSession(parent.ID); err != nil || !got.Supervised {
		t.Fatalf("after a save: supervised=%v, %v", got.Supervised, err)
	}
}

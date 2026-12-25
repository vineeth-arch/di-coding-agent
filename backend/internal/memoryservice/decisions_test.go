package memoryservice

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/pressly/goose/v3"
	_ "modernc.org/sqlite"
)

func newTestDecisionStore(t *testing.T) *DecisionStore {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "decisions.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	provider, err := goose.NewProvider(goose.DialectSQLite3, db, os.DirFS("../storage/sqlite/migrations"), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.Up(context.Background()); err != nil {
		t.Fatal(err)
	}
	store := NewDecisionStore(db)
	tick := time.UnixMilli(1_700_000_000_000)
	store.now = func() time.Time { tick = tick.Add(time.Second); return tick }
	return store
}

func TestDecisionRecordRoundTrip(t *testing.T) {
	store := newTestDecisionStore(t)
	ctx := context.Background()
	got, err := store.Record(ctx, Decision{
		ProjectID: "prj_a", Title: "Use SQLite", Rationale: "Already embedded",
		Files: []string{"backend/db.go", "backend/schema.sql"}, ThreadID: "thr_1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.ID == "" || got.Status != DecisionProposed || got.ApprovedBy != "" || got.CreatedAt.IsZero() {
		t.Fatalf("recorded = %#v", got)
	}
	list, err := store.List(ctx, "prj_a", "", 0)
	if err != nil || len(list) != 1 {
		t.Fatalf("list = %#v, %v", list, err)
	}
	if !reflect.DeepEqual(list[0], got) {
		t.Fatalf("round trip\n got %#v\nwant %#v", list[0], got)
	}
}

func TestDecisionRecordValidation(t *testing.T) {
	store := newTestDecisionStore(t)
	for name, d := range map[string]Decision{
		"no project": {Title: "x"},
		"no title":   {ProjectID: "prj_a", Title: "  "},
	} {
		if _, err := store.Record(context.Background(), d); !errors.Is(err, ErrInvalidDecision) {
			t.Fatalf("%s: err = %v", name, err)
		}
	}
}

func TestDecisionApprove(t *testing.T) {
	store := newTestDecisionStore(t)
	ctx := context.Background()
	d, _ := store.Record(ctx, Decision{ProjectID: "prj_a", Title: "t"})
	got, err := store.Approve(ctx, "prj_a", d.ID, "user")
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != DecisionApproved || got.ApprovedBy != "user" || !got.UpdatedAt.After(d.UpdatedAt) {
		t.Fatalf("approved = %#v", got)
	}
	if _, err := store.Approve(ctx, "prj_a", d.ID, ""); !errors.Is(err, ErrInvalidDecision) {
		t.Fatalf("empty approver err = %v", err)
	}
	if _, err := store.Approve(ctx, "prj_b", d.ID, "user"); !errors.Is(err, ErrDecisionNotFound) {
		t.Fatalf("cross-project err = %v", err)
	}
	if _, err := store.Approve(ctx, "prj_a", "missing", "user"); !errors.Is(err, ErrDecisionNotFound) {
		t.Fatalf("missing err = %v", err)
	}
	again, err := store.Approve(ctx, "prj_a", d.ID, "codex")
	if err != nil || again.ApprovedBy != "user" {
		t.Fatalf("re-approve should keep the original approver: %#v, %v", again, err)
	}
}

func TestDecisionSupersede(t *testing.T) {
	store := newTestDecisionStore(t)
	ctx := context.Background()
	old, _ := store.Record(ctx, Decision{ProjectID: "prj_a", Title: "old"})
	if _, err := store.Approve(ctx, "prj_a", old.ID, "user"); err != nil {
		t.Fatal(err)
	}
	next, err := store.Supersede(ctx, "prj_a", old.ID, Decision{Title: "new", Rationale: "better"}, SupersedeOpts{AllowApproved: true})
	if err != nil {
		t.Fatal(err)
	}
	if next.Status != DecisionProposed || next.SupersedesID != old.ID || next.ProjectID != "prj_a" {
		t.Fatalf("next = %#v", next)
	}
	list, _ := store.List(ctx, "prj_a", DecisionSuperseded, 0)
	if len(list) != 1 || list[0].ID != old.ID {
		t.Fatalf("superseded list = %#v", list)
	}
	if _, err := store.Approve(ctx, "prj_a", old.ID, "user"); !errors.Is(err, ErrDecisionSuperseded) {
		t.Fatalf("approving superseded err = %v", err)
	}
	if _, err := store.Supersede(ctx, "prj_a", old.ID, Decision{Title: "again"}, SupersedeOpts{AllowApproved: true}); !errors.Is(err, ErrDecisionSuperseded) {
		t.Fatalf("double supersede err = %v", err)
	}
	if _, err := store.Supersede(ctx, "prj_b", next.ID, Decision{Title: "x"}, SupersedeOpts{}); !errors.Is(err, ErrDecisionNotFound) {
		t.Fatalf("cross-project supersede err = %v", err)
	}
	all, _ := store.List(ctx, "prj_a", "", 0)
	if len(all) != 2 {
		t.Fatalf("failed supersedes must not insert rows: %#v", all)
	}
}

func TestDecisionListFiltering(t *testing.T) {
	store := newTestDecisionStore(t)
	ctx := context.Background()
	a, _ := store.Record(ctx, Decision{ProjectID: "prj_a", Title: "a"})
	b, _ := store.Record(ctx, Decision{ProjectID: "prj_a", Title: "b"})
	c, _ := store.Record(ctx, Decision{ProjectID: "prj_a", Title: "c"})
	_, _ = store.Record(ctx, Decision{ProjectID: "prj_other", Title: "other"})
	if _, err := store.Approve(ctx, "prj_a", b.ID, "user"); err != nil {
		t.Fatal(err)
	}
	ids := func(ds []Decision) []string {
		out := []string{}
		for _, d := range ds {
			out = append(out, d.ID)
		}
		return out
	}
	all, _ := store.List(ctx, "prj_a", "", 0)
	if !reflect.DeepEqual(ids(all), []string{c.ID, b.ID, a.ID}) {
		t.Fatalf("newest first, project scoped: %v", ids(all))
	}
	approved, _ := store.List(ctx, "prj_a", DecisionApproved, 0)
	if !reflect.DeepEqual(ids(approved), []string{b.ID}) {
		t.Fatalf("approved = %v", ids(approved))
	}
	limited, _ := store.List(ctx, "prj_a", "", 2)
	if !reflect.DeepEqual(ids(limited), []string{c.ID, b.ID}) {
		t.Fatalf("limited = %v", ids(limited))
	}
	if _, err := store.List(ctx, "prj_a", "bogus", 0); !errors.Is(err, ErrInvalidDecision) {
		t.Fatalf("bad status err = %v", err)
	}
	none, err := store.List(ctx, "prj_empty", "", 0)
	if err != nil || none == nil || len(none) != 0 {
		t.Fatalf("empty = %#v, %v", none, err)
	}
}

func TestDecisionSupersedeApprovedNeedsOptIn(t *testing.T) {
	store := newTestDecisionStore(t)
	ctx := context.Background()
	d, _ := store.Record(ctx, Decision{ProjectID: "prj_a", Title: "keep"})
	if _, err := store.Approve(ctx, "prj_a", d.ID, "user"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Supersede(ctx, "prj_a", d.ID, Decision{Title: "n"}, SupersedeOpts{}); !errors.Is(err, ErrDecisionApproved) {
		t.Fatalf("err = %v", err)
	}
	all, _ := store.List(ctx, "prj_a", "", 0)
	if len(all) != 1 || all[0].Status != DecisionApproved {
		t.Fatalf("nothing may change: %#v", all)
	}
	if _, err := store.Supersede(ctx, "prj_a", d.ID, Decision{Title: "n"}, SupersedeOpts{AllowApproved: true}); err != nil {
		t.Fatal(err)
	}
}

func TestDecisionRecordZeroesSupersedesID(t *testing.T) {
	store := newTestDecisionStore(t)
	d, err := store.Record(context.Background(), Decision{ProjectID: "prj_a", Title: "t", SupersedesID: "dec_other", Status: DecisionApproved, ApprovedBy: "x"})
	if err != nil || d.SupersedesID != "" || d.Status != DecisionProposed || d.ApprovedBy != "" {
		t.Fatalf("d = %#v, %v", d, err)
	}
}

func TestDecisionValidation(t *testing.T) {
	store := newTestDecisionStore(t)
	ctx := context.Background()
	long := func(n int) string { return strings.Repeat("a", n) }
	many := make([]string, 51)
	for i := range many {
		many[i] = "f.go"
	}
	for name, d := range map[string]Decision{
		"long title":       {Title: long(201)},
		"long rationale":   {Title: "t", Rationale: long(8001)},
		"too many files":   {Title: "t", Files: many},
		"long file":        {Title: "t", Files: []string{long(501)}},
		"absolute file":    {Title: "t", Files: []string{"/etc/passwd"}},
		"dotdot file":      {Title: "t", Files: []string{"a/../../b"}},
		"dotdot only":      {Title: "t", Files: []string{".."}},
		"backslash dotdot": {Title: "t", Files: []string{`a\..\b`}},
	} {
		d.ProjectID = "prj_a"
		if _, err := store.Record(ctx, d); !errors.Is(err, ErrInvalidDecision) {
			t.Fatalf("%s: err = %v", name, err)
		}
	}
	got, err := store.Record(ctx, Decision{ProjectID: " prj_a ", Title: " t ", Rationale: " why ", Files: []string{" a.go ", "", "  ", "dir/b.go"}})
	if err != nil {
		t.Fatal(err)
	}
	if got.ProjectID != "prj_a" || got.Title != "t" || got.Rationale != "why" || !reflect.DeepEqual(got.Files, []string{"a.go", "dir/b.go"}) {
		t.Fatalf("got = %#v", got)
	}
	if _, err := store.Record(ctx, Decision{ProjectID: "prj_a", Title: long(200), Rationale: long(8000)}); err != nil {
		t.Fatalf("boundary values rejected: %v", err)
	}
}

func TestDecisionProjectIDTrimmed(t *testing.T) {
	store := newTestDecisionStore(t)
	ctx := context.Background()
	d, _ := store.Record(ctx, Decision{ProjectID: "prj_a", Title: "t"})
	if _, err := store.Approve(ctx, " prj_a ", d.ID, "user"); err != nil {
		t.Fatalf("approve: %v", err)
	}
	if list, err := store.List(ctx, " prj_a ", "", 0); err != nil || len(list) != 1 {
		t.Fatalf("list = %#v, %v", list, err)
	}
	if _, err := store.Supersede(ctx, " prj_a ", d.ID, Decision{Title: "n"}, SupersedeOpts{AllowApproved: true}); err != nil {
		t.Fatalf("supersede: %v", err)
	}
}

func TestDecisionFromRowSurfacesBadFiles(t *testing.T) {
	store := newTestDecisionStore(t)
	ctx := context.Background()
	d, _ := store.Record(ctx, Decision{ProjectID: "prj_a", Title: "t"})
	if _, err := store.db.Exec(`UPDATE project_decisions SET files = 'not json' WHERE id = ?`, d.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.List(ctx, "prj_a", "", 0); err == nil {
		t.Fatal("corrupt files column was ignored")
	}
}

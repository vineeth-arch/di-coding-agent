package inspect

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fixture(t *testing.T) string {
	t.Helper()
	abs, err := filepath.Abs("testdata/proj")
	if err != nil {
		t.Fatal(err)
	}
	return abs
}

func TestDataSourceRelative(t *testing.T) {
	r, err := Locate(context.Background(), fixture(t), Element{Tag: "button", DataSource: "src/App.tsx:6:7"})
	if err != nil {
		t.Fatal(err)
	}
	if r.Source == nil || r.Source.File != "src/App.tsx" || r.Source.Line != 6 || r.Source.Column != 7 {
		t.Fatalf("bad source %+v", r.Source)
	}
	if len(r.Candidates) != 0 {
		t.Fatal("no search expected when dataSource present")
	}
}

func TestDataSourceAbsoluteAndLineOnly(t *testing.T) {
	dir := fixture(t)
	r, err := Locate(context.Background(), dir, Element{DataSource: filepath.Join(dir, "src/App.tsx") + ":9"})
	if err != nil {
		t.Fatal(err)
	}
	if r.Source.File != "src/App.tsx" || r.Source.Line != 9 || r.Source.Column != 0 {
		t.Fatalf("bad source %+v", r.Source)
	}
}

func TestDataSourceRejected(t *testing.T) {
	dir := fixture(t)
	outside := t.TempDir()
	os.WriteFile(filepath.Join(outside, "a.tsx"), []byte("x"), 0o644)
	os.Symlink(outside, filepath.Join(t.TempDir(), "l"))
	for _, ds := range []string{"../../etc/passwd:1", filepath.Join(outside, "a.tsx") + ":1", "src/App.tsx", "src/App.tsx:0", "src/App.tsx:x", "src/Nope.tsx:1", "src/App.tsx:1:2:3", "src/App.tsx:+5", "src/App.tsx:-1", "src/App.tsx:10000001", "src/App.tsx:0x5", "node_modules/x/a.html:1", "src/theme.css:1"} {
		_, err := Locate(context.Background(), dir, Element{DataSource: ds})
		if err == nil || (!errors.Is(err, ErrOutsideRoot) && !errors.Is(err, ErrInvalid)) {
			t.Errorf("%q: want rejection, got %v", ds, err)
		}
	}
}

func TestDataSourceAbsoluteConfinement(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	outside, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(root, "src"), 0o755)
	os.WriteFile(filepath.Join(root, "src", "In.tsx"), []byte("x\n"), 0o644)
	os.WriteFile(filepath.Join(outside, "Out.tsx"), []byte("x\n"), 0o644)
	if err := os.Symlink(filepath.Join(outside, "Out.tsx"), filepath.Join(root, "src", "Link.tsx")); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	ctx := context.Background()
	r, err := Locate(ctx, root, Element{DataSource: filepath.Join(root, "src", "In.tsx") + ":1"})
	if err != nil || r.Source == nil || r.Source.File != "src/In.tsx" {
		t.Fatalf("inside absolute: %+v %v", r, err)
	}
	for name, ds := range map[string]string{
		"outside missing":  filepath.Join(outside, "Missing.tsx") + ":1",
		"unc-style":        "//host/share/x.tsx:1",
		"outside absolute": filepath.Join(outside, "Out.tsx") + ":1",
		"symlink escape":   filepath.Join(root, "src", "Link.tsx") + ":1",
	} {
		if _, err := Locate(ctx, root, Element{DataSource: ds}); !errors.Is(err, ErrOutsideRoot) {
			t.Errorf("%s: want ErrOutsideRoot, got %v", name, err)
		}
	}
}

func TestSearchByID(t *testing.T) {
	r, err := Locate(context.Background(), fixture(t), Element{Tag: "button", ID: "save-btn", Classes: []string{"btn", "btn-primary"}, Text: "Save changes"})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Candidates) == 0 || r.Candidates[0].File != "src/App.tsx" || r.Candidates[0].Line != 6 {
		t.Fatalf("bad ranking %+v", r.Candidates)
	}
	for _, c := range r.Candidates {
		if strings.Contains(c.File, "node_modules") {
			t.Fatal("node_modules searched")
		}
	}
	if r.Candidates[0].Snippet == "" || r.Candidates[0].Score <= 0 {
		t.Fatalf("missing snippet/score %+v", r.Candidates[0])
	}
}

func TestSearchByTextAndClass(t *testing.T) {
	r, err := Locate(context.Background(), fixture(t), Element{Tag: "h1", Classes: []string{"hero-title"}, Text: "Welcome to the Dashboard"})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Candidates) == 0 || r.Candidates[0].File != "src/Hero.vue" || r.Candidates[0].Line != 2 {
		t.Fatalf("got %+v", r.Candidates)
	}
}

func TestSearchNoDistinctiveMatch(t *testing.T) {
	r, err := Locate(context.Background(), fixture(t), Element{Tag: "div"})
	if err != nil || len(r.Candidates) != 0 {
		t.Fatalf("got %+v %v", r.Candidates, err)
	}
}

func TestTopFiveCap(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.html"), []byte(strings.Repeat("<p class=\"x-thing\">hi</p>\n", 20)), 0o644)
	r, _ := Locate(context.Background(), dir, Element{Classes: []string{"x-thing"}, Tag: "p", Text: "hi"})
	if len(r.Candidates) != 5 {
		t.Fatalf("want 5, got %d", len(r.Candidates))
	}
}

func TestTextTooLong(t *testing.T) {
	_, err := Locate(context.Background(), fixture(t), Element{Text: strings.Repeat("a", 201)})
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("got %v", err)
	}
}

func TestContextCancelled(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Nanosecond)
	defer cancel()
	time.Sleep(time.Millisecond)
	r, err := Locate(ctx, fixture(t), Element{ID: "save-btn"})
	if err != nil {
		t.Fatal(err)
	}
	if !r.Truncated {
		t.Fatal("expected truncated result")
	}
}

func TestLimits(t *testing.T) {
	dir := fixture(t)
	many := make([]string, 21)
	for i := range many {
		many[i] = "c"
	}
	for _, el := range []Element{
		{ID: strings.Repeat("a", 101)}, {Tag: strings.Repeat("a", 33)}, {Classes: many}, {Classes: []string{strings.Repeat("a", 101)}},
	} {
		if _, err := Locate(context.Background(), dir, el); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v: %v", el, err)
		}
	}
}

func TestLongLinesSkipped(t *testing.T) {
	dir := t.TempDir()
	long := "<p id=\"findme\">" + strings.Repeat("x", 11<<10) + "</p>\n<p id=\"findme\">ok</p>\n"
	os.WriteFile(filepath.Join(dir, "a.html"), []byte(long), 0o644)
	r, err := Locate(context.Background(), dir, Element{ID: "findme"})
	if err != nil || len(r.Candidates) != 1 || r.Candidates[0].Line != 2 {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestDotDotPrefixedNameAllowed(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "..a.tsx"), []byte("x"), 0o644)
	if _, err := Locate(context.Background(), dir, Element{DataSource: "..a.tsx:1"}); err != nil {
		t.Fatal(err)
	}
}

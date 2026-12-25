package designtokens

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func copyFixture(t *testing.T) string {
	t.Helper()
	dst := t.TempDir()
	src := "testdata/proj"
	err := filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), b, 0o640)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

func find(tokens []Token, name, selector string) *Token {
	for i := range tokens {
		if tokens[i].Name == name && tokens[i].Selector == selector {
			return &tokens[i]
		}
	}
	return nil
}

func TestScan(t *testing.T) {
	dir := copyFixture(t)
	tokens, err := Scan(dir)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name, sel, value, file string
		line                   int
	}{
		{"--color-primary", ":root", "#3366ff", "src/theme.css", 3},
		{"--font-sans", ":root", `"Inter; {weird}", sans-serif`, "src/theme.css", 4},
		{"--bg", ":root", "url(data:image/png;base64,AAAA)", "src/theme.css", 5},
		{"--color-primary", ":root", "#99bbff", "src/theme.css", 11},
		{"--color-primary", `[data-theme="dark"]`, "#88aaff", "src/theme.css", 16},
		{"--surface", ".dark, .other", "#111", "src/theme.css", 20},
		{"--radius", "html", "4px", "src/vars.scss", 3},
	}
	for _, c := range cases {
		found := false
		for _, tk := range tokens {
			if tk.Name == c.name && tk.Selector == c.sel && tk.Value == c.value && tk.File == c.file && tk.Line == c.line {
				found = true
			}
		}
		if !found {
			t.Errorf("missing token %+v in %+v", c, tokens)
		}
	}
	for _, tk := range tokens {
		switch tk.Name {
		case "--fake", "--x", "--ignored", "--not-a-token", "--inner":
			t.Errorf("unexpected token %+v", tk)
		}
	}
}

func TestScanMissingDir(t *testing.T) {
	if _, err := Scan(filepath.Join(t.TempDir(), "nope")); err == nil {
		t.Fatal("expected error")
	}
}

func TestScanFileCapAndSize(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < MaxFiles+5; i++ {
		os.WriteFile(filepath.Join(dir, "f"+strings.Repeat("a", 1)+string(rune('a'+i%26))+string(rune('a'+i/26%26))+string(rune('a'+i/676))+".css"), []byte(":root{--a:1}"), 0o644)
	}
	tokens, err := Scan(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(tokens) > MaxFiles {
		t.Fatalf("file cap exceeded: %d", len(tokens))
	}
	big := t.TempDir()
	os.WriteFile(filepath.Join(big, "big.css"), []byte(":root{--a:1}"+strings.Repeat(" ", MaxFileSize)), 0o644)
	tokens, _ = Scan(big)
	if len(tokens) != 0 {
		t.Fatal("oversized file should be skipped")
	}
}

func TestUpdate(t *testing.T) {
	dir := copyFixture(t)
	diff, err := Update(dir, "src/theme.css", "--color-primary", ":root", "#3366ff", "#ff0000")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "src/theme.css"))
	s := string(b)
	if !strings.Contains(s, "--color-primary: #ff0000;") || !strings.Contains(s, "#99bbff") {
		t.Fatalf("bad rewrite:\n%s", s)
	}
	if strings.Contains(s, "#3366ff") {
		t.Fatal("old value remains")
	}
	for _, want := range []string{"--- a/src/theme.css", "+++ b/src/theme.css", "-  --color-primary: #3366ff;", "+  --color-primary: #ff0000;", "@@"} {
		if !strings.Contains(diff, want) {
			t.Errorf("diff missing %q:\n%s", want, diff)
		}
	}
	fi, _ := os.Stat(filepath.Join(dir, "src/theme.css"))
	if fi.Mode().Perm() != 0o640 {
		t.Fatalf("mode changed: %v", fi.Mode())
	}
	entries, _ := os.ReadDir(filepath.Join(dir, "src"))
	for _, e := range entries {
		if strings.Contains(e.Name(), "tmp") {
			t.Fatalf("temp file left: %s", e.Name())
		}
	}
}

func TestUpdateSelectorDisambiguation(t *testing.T) {
	dir := copyFixture(t)
	if _, err := Update(dir, "src/theme.css", "--color-primary", `[data-theme="dark"]`, "#88aaff", "#000"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "src/theme.css"))
	if !strings.Contains(string(b), "#3366ff") || !strings.Contains(string(b), "--color-primary: #000;") {
		t.Fatalf("wrong decl rewritten:\n%s", b)
	}
}

func TestUpdateLastDeclWithoutSemicolon(t *testing.T) {
	dir := copyFixture(t)
	if _, err := Update(dir, "src/theme.css", "--surface", ".dark, .other", "#111", "#222"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "src/theme.css"))
	if !strings.Contains(string(b), "--surface: #222\n}") {
		t.Fatalf("bad:\n%s", b)
	}
}

func TestUpdateConflictAndNotFound(t *testing.T) {
	dir := copyFixture(t)
	_, err := Update(dir, "src/theme.css", "--color-primary", ":root", "#000000", "#fff")
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("want conflict, got %v", err)
	}
	_, err = Update(dir, "src/theme.css", "--nope", ":root", "1", "2")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("want not found, got %v", err)
	}
}

func TestUpdateValidation(t *testing.T) {
	dir := copyFixture(t)
	bad := []string{
		"red; color: blue", "red}", "{red", "a\nb", "a</style>", "url(javascript:alert(1))",
		"URL( 'JavaScript:alert(1)' )", strings.Repeat("a", 201), "", "x/*y",
	}
	for _, v := range bad {
		_, err := Update(dir, "src/theme.css", "--color-primary", ":root", "#3366ff", v)
		if !errors.Is(err, ErrInvalid) {
			t.Errorf("value %q: want ErrInvalid, got %v", v, err)
		}
	}
	if _, err := Update(dir, "src/theme.css", "--color-primary", ":root", "#3366ff", strings.Repeat("a", 200)); err != nil {
		t.Fatalf("200 chars should pass: %v", err)
	}
}

func TestUpdatePathEscape(t *testing.T) {
	dir := copyFixture(t)
	outside := t.TempDir()
	os.WriteFile(filepath.Join(outside, "o.css"), []byte(":root{--a:1}"), 0o644)
	os.Symlink(filepath.Join(outside, "o.css"), filepath.Join(dir, "link.css"))
	os.Symlink(outside, filepath.Join(dir, "linkdir"))
	for _, f := range []string{"../x.css", filepath.Join(outside, "o.css"), "link.css", "linkdir/o.css", "src/../../x.css", "src/theme.txt"} {
		_, err := Update(dir, f, "--a", ":root", "1", "2")
		if !errors.Is(err, ErrOutsideRoot) && !errors.Is(err, ErrInvalid) {
			t.Errorf("file %q: want path error, got %v", f, err)
		}
	}
	b, _ := os.ReadFile(filepath.Join(outside, "o.css"))
	if string(b) != ":root{--a:1}" {
		t.Fatal("outside file modified")
	}
}

// Package designtokens scans a project's stylesheets for CSS custom
// properties and rewrites individual declarations safely.
package designtokens

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	MaxFiles    = 2000
	MaxFileSize = 1 << 20
	MaxValueLen = 200
	MaxEntries  = 50000
	MaxTokens   = 5000
	MaxLine     = 10_000_000
	staleTmpAge = time.Hour
	tmpPrefix   = ".designtokens-"
)

const bom = "\xEF\xBB\xBF"

var (
	ErrConflict    = errors.New("designtokens: value changed since it was read")
	ErrNotFound    = errors.New("designtokens: declaration not found")
	ErrInvalid     = errors.New("designtokens: invalid input")
	ErrOutsideRoot = errors.New("designtokens: path outside project folder")
)

var skipDirs = map[string]bool{
	"node_modules": true, ".git": true, "dist": true, "build": true, ".next": true, "out": true,
}

type Token struct {
	Name     string `json:"name"`
	Value    string `json:"value"`
	File     string `json:"file"`
	Line     int    `json:"line"`
	Selector string `json:"selector"`
}

func isStyleFile(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".css", ".scss", ".pcss":
		return true
	}
	return false
}

// escapes reports whether a Rel result leaves its base.
func escapes(rel string) bool {
	return rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel)
}

func hasSkipComponent(rel string) bool {
	for _, c := range strings.Split(filepath.ToSlash(rel), "/") {
		if skipDirs[c] {
			return true
		}
	}
	return false
}

func isSCSS(path string) bool { return strings.EqualFold(filepath.Ext(path), ".scss") }

// Scan returns the custom properties declared in theme-like blocks of every
// stylesheet under dir. The bool reports that a cap or the context cut it short.
func Scan(ctx context.Context, dir string) ([]Token, bool, error) {
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, false, err
	}
	var out []Token
	files, entries := 0, 0
	truncated := false
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			truncated = true
			return filepath.SkipAll
		}
		if err != nil {
			if p == root {
				return err
			}
			return nil
		}
		if entries++; entries > MaxEntries {
			truncated = true
			return filepath.SkipAll
		}
		if d.IsDir() {
			if p != root && skipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		if strings.HasPrefix(d.Name(), tmpPrefix) && strings.HasSuffix(d.Name(), ".tmp") {
			if info, err := d.Info(); err == nil && time.Since(info.ModTime()) > staleTmpAge {
				os.Remove(p)
			}
			return nil
		}
		if !isStyleFile(d.Name()) {
			return nil
		}
		if files >= MaxFiles {
			truncated = true
			return filepath.SkipAll
		}
		files++
		b, err := readRegular(p)
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		for _, d := range parse(strings.TrimPrefix(string(b), bom), isSCSS(p)) {
			if len(out) >= MaxTokens {
				truncated = true
				return filepath.SkipAll
			}
			out = append(out, Token{Name: d.name, Value: d.value, File: rel, Line: d.line, Selector: d.selector})
		}
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].File != out[j].File {
			return out[i].File < out[j].File
		}
		return out[i].Line < out[j].Line
	})
	return out, truncated, nil
}

// readRegular opens path, confirms it is a regular file within the size cap
// and reads it.
func readRegular(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > MaxFileSize {
		return nil, fmt.Errorf("%w: unsupported file", ErrInvalid)
	}
	return io.ReadAll(io.LimitReader(f, MaxFileSize+1))
}

// ValidateValue rejects values that could break out of a declaration.
func ValidateValue(v string) error {
	bad := func(why string) error { return fmt.Errorf("%w: %s", ErrInvalid, why) }
	if strings.TrimSpace(v) == "" {
		return bad("empty value")
	}
	if len(v) > MaxValueLen {
		return bad("value too long")
	}
	for _, r := range v {
		if r < 0x20 || r == 0x7f {
			return bad("control character")
		}
	}
	if strings.ContainsAny(v, ";{}\\") {
		return bad("forbidden character")
	}
	lower := strings.ToLower(v)
	for _, s := range []string{"</", "<!--", "-->", "#{", "/*", "*/", "@import", "expression("} {
		if strings.Contains(lower, s) {
			return bad("forbidden sequence")
		}
	}
	if strings.Contains(lower, "url(") {
		if err := checkURLs(lower); err != nil {
			return err
		}
		lower = strings.NewReplacer("https://", "", "http://", "").Replace(lower)
	}
	if strings.Contains(lower, "//") {
		return bad("forbidden sequence")
	}
	depth := 0
	var quote rune
	for _, r := range v {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case r == '"' || r == '\'':
			quote = r
		case r == '(':
			depth++
		case r == ')':
			if depth--; depth < 0 {
				return bad("unbalanced parentheses")
			}
		}
	}
	if depth != 0 || quote != 0 {
		return bad("unbalanced parentheses or quotes")
	}
	return nil
}

// checkURLs allows url() only with http, https or relative targets.
func checkURLs(lower string) error {
	rest := lower
	for {
		i := strings.Index(rest, "url(")
		if i < 0 {
			return nil
		}
		rest = rest[i+4:]
		end := strings.IndexByte(rest, ')')
		if end < 0 {
			return fmt.Errorf("%w: unbalanced url()", ErrInvalid)
		}
		target := strings.Trim(strings.TrimSpace(rest[:end]), `"'`)
		target = strings.TrimSpace(target)
		if colon := strings.IndexByte(target, ':'); colon >= 0 && !strings.ContainsAny(target[:colon], "/?#") {
			if sch := target[:colon]; sch != "http" && sch != "https" {
				return fmt.Errorf("%w: url scheme not allowed", ErrInvalid)
			}
		}
		rest = rest[end+1:]
	}
}

// resolve returns the real path of rel, which must be a stylesheet inside dir.
func resolve(dir, rel string) (string, error) {
	if rel == "" || filepath.IsAbs(rel) || !isStyleFile(rel) {
		return "", fmt.Errorf("%w: %q", ErrInvalid, rel)
	}
	clean := filepath.Clean(filepath.FromSlash(rel))
	if escapes(clean) {
		return "", ErrOutsideRoot
	}
	if hasSkipComponent(clean) {
		return "", fmt.Errorf("%w: excluded directory", ErrInvalid)
	}
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", err
	}
	real, err := filepath.EvalSymlinks(filepath.Join(root, clean))
	if err != nil {
		return "", err
	}
	r, err := filepath.Rel(root, real)
	if err != nil || escapes(r) {
		return "", ErrOutsideRoot
	}
	if !isStyleFile(real) || hasSkipComponent(r) {
		return "", fmt.Errorf("%w: %q", ErrInvalid, rel)
	}
	return real, nil
}

var locks sync.Map // real path -> *sync.Mutex

func lockFor(path string) *sync.Mutex {
	m, _ := locks.LoadOrStore(path, &sync.Mutex{})
	return m.(*sync.Mutex)
}

func sameDecls(a, b []decl, changed int, newValue string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		x, y := a[i], b[i]
		if i == changed {
			x.value = newValue
		}
		if x.name != y.name || x.value != y.value || x.selector != y.selector || x.line != y.line {
			return false
		}
	}
	return true
}

// Update rewrites one declaration, identified by file, name, selector and
// line, and returns a unified diff of the change.
func Update(dir, file, name, selector string, line int, oldValue, newValue string) (string, error) {
	if err := ValidateValue(newValue); err != nil {
		return "", err
	}
	real, err := resolve(dir, file)
	if err != nil {
		return "", err
	}
	mu := lockFor(real)
	mu.Lock()
	defer mu.Unlock()

	f, err := os.Open(real)
	if err != nil {
		return "", err
	}
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > MaxFileSize {
		f.Close()
		return "", fmt.Errorf("%w: unsupported file", ErrInvalid)
	}
	b, err := io.ReadAll(io.LimitReader(f, MaxFileSize+1))
	f.Close()
	if err != nil {
		return "", err
	}
	src := string(b)
	prefix := ""
	if strings.HasPrefix(src, bom) {
		prefix, src = bom, src[len(bom):]
	}
	scss := isSCSS(real)
	decls := parse(src, scss)
	sawName, target := false, -1
	for i, d := range decls {
		if d.name != name || d.selector != selector {
			continue
		}
		sawName = true
		if d.line == line && d.value == oldValue {
			target = i
			break
		}
	}
	if target < 0 {
		if sawName {
			return "", ErrConflict
		}
		return "", ErrNotFound
	}
	t := decls[target]
	updated := src[:t.start] + newValue + src[t.end:]
	if !sameDecls(decls, parse(updated, scss), target, newValue) {
		return "", fmt.Errorf("%w: change would alter other declarations", ErrInvalid)
	}
	// Re-check the file and its confinement right before replacing it.
	cur, err := os.Stat(real)
	if err != nil || cur.Size() != info.Size() || !cur.ModTime().Equal(info.ModTime()) {
		return "", ErrConflict
	}
	if again, err := resolve(dir, file); err != nil || again != real {
		return "", ErrOutsideRoot
	}
	if err := writeAtomic(real, []byte(prefix+updated), info.Mode().Perm()); err != nil {
		return "", err
	}
	return unifiedDiff(filepath.ToSlash(file), src, updated), nil
}

func writeAtomic(path string, data []byte, mode fs.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), tmpPrefix+"*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(name, path); err != nil {
		return err
	}
	if d, err := os.Open(filepath.Dir(path)); err == nil {
		d.Sync()
		d.Close()
	}
	return nil
}

// unifiedDiff renders one hunk covering the differing line range with 3 lines
// of context.
func unifiedDiff(file, a, b string) string {
	al, bl := strings.Split(a, "\n"), strings.Split(b, "\n")
	pre := 0
	for pre < len(al) && pre < len(bl) && al[pre] == bl[pre] {
		pre++
	}
	suf := 0
	for suf < len(al)-pre && suf < len(bl)-pre && al[len(al)-1-suf] == bl[len(bl)-1-suf] {
		suf++
	}
	if pre == len(al) && pre == len(bl) {
		return ""
	}
	const ctx = 3
	start := max(pre-ctx, 0)
	aEnd, bEnd := len(al)-suf, len(bl)-suf
	aStop, bStop := min(aEnd+ctx, len(al)), min(bEnd+ctx, len(bl))
	var sb strings.Builder
	fmt.Fprintf(&sb, "--- a/%s\n+++ b/%s\n@@ -%d,%d +%d,%d @@\n", file, file, start+1, aStop-start, start+1, bStop-start)
	for _, l := range al[start:pre] {
		sb.WriteString(" " + l + "\n")
	}
	for _, l := range al[pre:aEnd] {
		sb.WriteString("-" + l + "\n")
	}
	for _, l := range bl[pre:bEnd] {
		sb.WriteString("+" + l + "\n")
	}
	for _, l := range al[aEnd:aStop] {
		sb.WriteString(" " + l + "\n")
	}
	return sb.String()
}

// Package designtokens scans a project's stylesheets for CSS custom
// properties and rewrites individual declarations safely.
package designtokens

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	MaxFiles    = 2000
	MaxFileSize = 1 << 20
	MaxValueLen = 200
)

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

// Scan returns the custom properties declared in theme-like blocks of every
// stylesheet under dir.
func Scan(dir string) ([]Token, error) {
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, err
	}
	var out []Token
	files := 0
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == root {
				return err
			}
			return nil
		}
		if d.IsDir() {
			if p != root && skipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || !isStyleFile(d.Name()) {
			return nil
		}
		if files >= MaxFiles {
			return filepath.SkipAll
		}
		files++
		info, err := d.Info()
		if err != nil || info.Size() > MaxFileSize {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		for _, d := range parse(string(b), !strings.EqualFold(filepath.Ext(p), ".css")) {
			out = append(out, Token{Name: d.name, Value: d.value, File: rel, Line: d.line, Selector: d.selector})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].File != out[j].File {
			return out[i].File < out[j].File
		}
		return out[i].Line < out[j].Line
	})
	return out, nil
}

// ValidateValue rejects values that could break out of a declaration.
func ValidateValue(v string) error {
	if strings.TrimSpace(v) == "" {
		return fmt.Errorf("%w: empty value", ErrInvalid)
	}
	if len(v) > MaxValueLen {
		return fmt.Errorf("%w: value longer than %d characters", ErrInvalid, MaxValueLen)
	}
	if strings.ContainsAny(v, ";{}\n\r") {
		return fmt.Errorf("%w: value contains forbidden character", ErrInvalid)
	}
	lower := strings.ToLower(v)
	if strings.Contains(lower, "</") || strings.Contains(lower, "/*") || strings.Contains(lower, "*/") {
		return fmt.Errorf("%w: value contains forbidden sequence", ErrInvalid)
	}
	squeezed := strings.NewReplacer(" ", "", "\t", "", "'", "", `"`, "").Replace(lower)
	if strings.Contains(squeezed, "url(javascript:") {
		return fmt.Errorf("%w: javascript url", ErrInvalid)
	}
	return nil
}

// resolve returns the real path of rel, which must be a stylesheet inside dir.
func resolve(dir, rel string) (string, error) {
	if rel == "" || filepath.IsAbs(rel) || !isStyleFile(rel) {
		return "", fmt.Errorf("%w: %q", ErrInvalid, rel)
	}
	if c := filepath.Clean(filepath.FromSlash(rel)); c == ".." || strings.HasPrefix(c, ".."+string(filepath.Separator)) {
		return "", ErrOutsideRoot
	}
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", err
	}
	real, err := filepath.EvalSymlinks(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		return "", err
	}
	r, err := filepath.Rel(root, real)
	if err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) || filepath.IsAbs(r) {
		return "", ErrOutsideRoot
	}
	return real, nil
}

// Update rewrites one declaration and returns a unified diff of the change.
func Update(dir, file, name, selector, oldValue, newValue string) (string, error) {
	if err := ValidateValue(newValue); err != nil {
		return "", err
	}
	real, err := resolve(dir, file)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(real)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() > MaxFileSize {
		return "", fmt.Errorf("%w: unsupported file", ErrInvalid)
	}
	b, err := os.ReadFile(real)
	if err != nil {
		return "", err
	}
	src := string(b)
	sawName := false
	var target *decl
	decls := parse(src, !strings.EqualFold(filepath.Ext(real), ".css"))
	for i := range decls {
		d := &decls[i]
		if d.name != name || d.selector != selector {
			continue
		}
		sawName = true
		if d.value == oldValue {
			target = d
			break
		}
	}
	if target == nil {
		if sawName {
			return "", ErrConflict
		}
		return "", ErrNotFound
	}
	updated := src[:target.start] + newValue + src[target.end:]
	if err := writeAtomic(real, []byte(updated), info.Mode().Perm()); err != nil {
		return "", err
	}
	return unifiedDiff(filepath.ToSlash(file), src, updated), nil
}

func writeAtomic(path string, data []byte, mode fs.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".designtokens-*.tmp")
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
	return os.Rename(name, path)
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

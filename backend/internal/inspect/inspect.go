// Package inspect maps a preview element descriptor back to project source.
package inspect

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	MaxFiles      = 2000
	MaxFileSize   = 1 << 20
	MaxText       = 200
	MaxCandidates = 5
	searchTimeout = 10 * time.Second
	minScore      = 10
	MaxLineNumber = 10_000_000
	maxLineBytes  = 10 << 10
	maxClasses    = 20
	maxIdent      = 100
	maxTag        = 32
)

var (
	ErrInvalid     = errors.New("inspect: invalid input")
	ErrOutsideRoot = errors.New("inspect: path outside project folder")
)

var skipDirs = map[string]bool{
	"node_modules": true, ".git": true, "dist": true, "build": true, ".next": true, "out": true,
}

var sourceExts = map[string]bool{
	".tsx": true, ".jsx": true, ".ts": true, ".js": true, ".vue": true, ".svelte": true, ".html": true, ".astro": true,
}

type Element struct {
	Tag        string   `json:"tag"`
	ID         string   `json:"id"`
	Classes    []string `json:"classes"`
	Text       string   `json:"text"`
	DataSource string   `json:"dataSource,omitempty"`
}

type Location struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Column int    `json:"column,omitempty"`
}

type Candidate struct {
	File    string `json:"file"`
	Line    int    `json:"line"`
	Score   int    `json:"score"`
	Snippet string `json:"snippet"`
}

type Result struct {
	Source     *Location   `json:"source,omitempty"`
	Candidates []Candidate `json:"candidates"`
	Truncated  bool        `json:"truncated,omitempty"`
}

// Locate resolves el to a source location. An explicit dataSource wins;
// otherwise project files are searched and the best candidates returned.
func Locate(ctx context.Context, dir string, el Element) (Result, error) {
	if len([]rune(el.Text)) > MaxText {
		return Result{}, fmt.Errorf("%w: text longer than %d characters", ErrInvalid, MaxText)
	}
	if len(el.ID) > maxIdent || len(el.Tag) > maxTag || len(el.Classes) > maxClasses {
		return Result{}, fmt.Errorf("%w: descriptor too large", ErrInvalid)
	}
	for _, c := range el.Classes {
		if len(c) > maxIdent {
			return Result{}, fmt.Errorf("%w: class too long", ErrInvalid)
		}
	}
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return Result{}, err
	}
	if el.DataSource != "" {
		loc, err := resolveSource(root, el.DataSource)
		if err != nil {
			return Result{}, err
		}
		return Result{Source: loc, Candidates: []Candidate{}}, nil
	}
	ctx, cancel := context.WithTimeout(ctx, searchTimeout)
	defer cancel()
	return search(ctx, root, el), nil
}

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

func isSourceFile(name string) bool { return sourceExts[strings.ToLower(filepath.Ext(name))] }

// parseNumber accepts only ASCII digits, 0 < n <= MaxLineNumber (0 allowed when zeroOK).
func parseNumber(s string, zeroOK bool) (int, bool) {
	if s == "" || len(s) > 8 {
		return 0, false
	}
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, false
		}
		n = n*10 + int(r-'0')
	}
	if n > MaxLineNumber || (n == 0 && !zeroOK) {
		return 0, false
	}
	return n, true
}

func resolveSource(root, ds string) (*Location, error) {
	parts := strings.Split(ds, ":")
	// Peel up to two trailing numeric segments (line, column).
	var nums []int
	for len(parts) > 1 && len(nums) < 2 {
		last := parts[len(parts)-1]
		if _, ok := parseNumber(last, true); !ok {
			break
		}
		n, _ := parseNumber(last, true)
		nums = append([]int{n}, nums...)
		parts = parts[:len(parts)-1]
	}
	file := strings.Join(parts, ":")
	if len(nums) == 0 || nums[0] < 1 || file == "" || !isSourceFile(file) {
		return nil, fmt.Errorf("%w: dataSource must be file:line[:col] of a source file", ErrInvalid)
	}
	if v := filepath.VolumeName(file); v != "" && (len(v) != 2 || v[1] != ':') {
		return nil, ErrOutsideRoot // UNC and other non-drive volumes
	}
	if !filepath.IsAbs(file) {
		if c := filepath.Clean(filepath.FromSlash(file)); escapes(c) {
			return nil, ErrOutsideRoot
		}
		file = filepath.Join(root, filepath.FromSlash(file))
	}
	// Lexical confinement first, so nothing outside the root is ever probed.
	if rel, rerr := filepath.Rel(root, filepath.Clean(file)); rerr != nil || escapes(rel) {
		return nil, ErrOutsideRoot
	}
	real, err := filepath.EvalSymlinks(file)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("%w: file not found", ErrInvalid)
		}
		return nil, fmt.Errorf("%w: unreadable file", ErrInvalid)
	}
	rel, err := filepath.Rel(root, real)
	if err != nil || escapes(rel) {
		return nil, ErrOutsideRoot
	}
	if !isSourceFile(real) || hasSkipComponent(rel) {
		return nil, fmt.Errorf("%w: file not allowed", ErrInvalid)
	}
	f, err := os.Open(real)
	if err != nil {
		return nil, fmt.Errorf("%w: unreadable file", ErrInvalid)
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: not a file", ErrInvalid)
	}
	if si, err := os.Stat(real); err != nil || !os.SameFile(fi, si) {
		return nil, ErrOutsideRoot // swapped between check and open
	}
	loc := &Location{File: filepath.ToSlash(rel), Line: nums[0]}
	if len(nums) == 2 {
		loc.Column = nums[1]
	}
	return loc, nil
}

func search(ctx context.Context, root string, el Element) Result {
	res := Result{Candidates: []Candidate{}}
	text := strings.TrimSpace(el.Text)
	if el.ID == "" && len([]rune(text)) < 3 && len(el.Classes) == 0 {
		return res
	}
	var found []Candidate
	files := 0
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			res.Truncated = true
			return filepath.SkipAll
		}
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if p != root && skipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || !isSourceFile(d.Name()) {
			return nil
		}
		if files >= MaxFiles {
			res.Truncated = true
			return filepath.SkipAll
		}
		files++
		if info, err := d.Info(); err != nil || info.Size() > MaxFileSize {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		found = append(found, scanFile(ctx, p, filepath.ToSlash(rel), el, text)...)
		if ctx.Err() != nil {
			res.Truncated = true
			return filepath.SkipAll
		}
		return nil
	})
	sort.SliceStable(found, func(i, j int) bool {
		if found[i].Score != found[j].Score {
			return found[i].Score > found[j].Score
		}
		if found[i].File != found[j].File {
			return found[i].File < found[j].File
		}
		return found[i].Line < found[j].Line
	})
	if len(found) > MaxCandidates {
		found = found[:MaxCandidates]
	}
	if found != nil {
		res.Candidates = found
	}
	return res
}

func scanFile(ctx context.Context, path, rel string, el Element, text string) []Candidate {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return nil
	}
	var out []Candidate
	r := bufio.NewReaderSize(f, 16<<10)
	for n := 1; ; n++ {
		if n%50 == 0 && ctx.Err() != nil {
			return out
		}
		chunk, isPrefix, err := r.ReadLine()
		if err != nil {
			return out
		}
		long := isPrefix || len(chunk) > maxLineBytes
		for isPrefix { // discard the rest of an over-long line
			_, isPrefix, err = r.ReadLine()
			if err != nil {
				return out
			}
		}
		if long {
			continue
		}
		line := string(chunk)
		if s := scoreLine(line, el, text); s >= minScore {
			out = append(out, Candidate{File: rel, Line: n, Score: s, Snippet: snippet(line)})
		}
	}
}

func scoreLine(line string, el Element, text string) int {
	score := 0
	if el.ID != "" {
		for _, q := range []string{`"`, `'`, "`"} {
			if strings.Contains(line, q+el.ID+q) && strings.Contains(strings.ToLower(line), "id") {
				score += 50
				break
			}
		}
	}
	if len([]rune(text)) >= 3 {
		switch {
		case strings.Contains(line, ">"+text+"<"):
			score += 40
		case strings.Contains(line, text):
			score += 25
		}
	}
	matched := 0
	for _, c := range el.Classes {
		if c != "" && hasToken(line, c) {
			matched++
			score += 10
		}
	}
	if len(el.Classes) > 1 && matched == len(el.Classes) {
		score += 20
	}
	if score > 0 && el.Tag != "" && strings.Contains(strings.ToLower(line), "<"+strings.ToLower(el.Tag)) {
		score += 5
	}
	return score
}

func hasToken(line, tok string) bool {
	for i := 0; ; {
		j := strings.Index(line[i:], tok)
		if j < 0 {
			return false
		}
		s, e := i+j, i+j+len(tok)
		if (s == 0 || !isIdent(line[s-1])) && (e == len(line) || !isIdent(line[e])) {
			return true
		}
		i = s + 1
	}
}

func isIdent(b byte) bool {
	return b == '-' || b == '_' || b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

func snippet(line string) string {
	line = strings.TrimSpace(line)
	if r := []rune(line); len(r) > 200 {
		return string(r[:200])
	}
	return line
}

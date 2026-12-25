package github

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
)

var (
	ErrInvalidNumber = errors.New("number must be a positive integer")
	ErrInvalidBranch = errors.New("invalid branch name")
	ErrInvalidInput  = errors.New("invalid input")
)

func checkRepo(r string) error {
	if !repoName.MatchString(r) || strings.Contains(r, "..") {
		return ErrInvalidRepo
	}
	return nil
}

func checkNumber(n int) error {
	if n <= 0 {
		return ErrInvalidNumber
	}
	return nil
}

func checkBranch(b string) error {
	if b == "" || len(b) > 200 || strings.HasPrefix(b, "-") || strings.HasPrefix(b, "/") ||
		strings.HasSuffix(b, "/") || strings.HasSuffix(b, ".") || strings.HasSuffix(b, ".lock") ||
		strings.Contains(b, "..") || strings.Contains(b, "@{") || strings.Contains(b, "//") || b == "@" {
		return fmt.Errorf("%w: %q", ErrInvalidBranch, b)
	}
	for _, r := range b {
		if unicode.IsSpace(r) || unicode.IsControl(r) || strings.ContainsRune("~^:?*[\\", r) {
			return fmt.Errorf("%w: %q", ErrInvalidBranch, b)
		}
	}
	return nil
}

// checkText rejects control characters other than newline and tab (titles must be single line).
func checkText(field, s string, multiline bool) error {
	for _, r := range s {
		if r == '\x00' || (unicode.IsControl(r) && !(multiline && (r == '\n' || r == '\t' || r == '\r'))) {
			return fmt.Errorf("%w: %s contains control characters", ErrInvalidInput, field)
		}
	}
	return nil
}

func checkLabels(labels []string) error {
	for _, l := range labels {
		if l == "" || strings.HasPrefix(l, "-") || strings.Contains(l, ",") {
			return fmt.Errorf("%w: label %q", ErrInvalidInput, l)
		}
		if err := checkText("label", l, false); err != nil {
			return err
		}
	}
	return nil
}

func normalizeLimit(n int) (int, error) {
	switch {
	case n == 0:
		return 30, nil
	case n < 0 || n > 100:
		return 0, fmt.Errorf("%w: limit must be 1-100", ErrInvalidInput)
	}
	return n, nil
}

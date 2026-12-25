package github

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	ErrInvalidNumber = errors.New("number must be a positive integer")
	ErrInvalidBranch = errors.New("invalid branch name")
	ErrInvalidInput  = errors.New("invalid input")
)

const (
	maxTitleRunes = 256
	maxBodyBytes  = 60 << 10
	maxLabels     = 20
	maxLabelRunes = 50
)

func checkRepo(r string) error {
	if !repoName.MatchString(r) || strings.Contains(r, "..") {
		return ErrInvalidRepo
	}
	for _, part := range strings.Split(r, "/") {
		if strings.Trim(part, ".") == "" {
			return ErrInvalidRepo
		}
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
	bad := fmt.Errorf("%w: %q", ErrInvalidBranch, b)
	if b == "" || len(b) > 200 || b == "@" || strings.Contains(b, "..") || strings.Contains(b, "@{") || strings.HasSuffix(b, ".") {
		return bad
	}
	for _, comp := range strings.Split(b, "/") {
		if comp == "" || strings.HasPrefix(comp, "-") || strings.HasPrefix(comp, ".") || strings.HasSuffix(comp, ".lock") {
			return bad
		}
	}
	for _, r := range b {
		if unicode.IsSpace(r) || unicode.IsControl(r) || strings.ContainsRune("~^:?*[\\", r) {
			return bad
		}
	}
	return nil
}

// checkText rejects invalid UTF-8 and control characters (multiline text may keep newline, tab, CR).
func checkText(field, s string, multiline bool) error {
	if !utf8.ValidString(s) {
		return fmt.Errorf("%w: %s is not valid UTF-8", ErrInvalidInput, field)
	}
	for _, r := range s {
		if unicode.IsControl(r) && !(multiline && (r == '\n' || r == '\t' || r == '\r')) {
			return fmt.Errorf("%w: %s contains control characters", ErrInvalidInput, field)
		}
	}
	return nil
}

func checkTitle(s string) error {
	if strings.TrimSpace(s) == "" {
		return fmt.Errorf("%w: title is required", ErrInvalidInput)
	}
	if utf8.RuneCountInString(s) > maxTitleRunes {
		return fmt.Errorf("%w: title longer than %d characters", ErrInvalidInput, maxTitleRunes)
	}
	return checkText("title", s, false)
}

func checkBody(s string) error {
	if len(s) > maxBodyBytes {
		return fmt.Errorf("%w: body larger than %d bytes", ErrInvalidInput, maxBodyBytes)
	}
	return checkText("body", s, true)
}

func checkLabels(labels []string) error {
	if len(labels) > maxLabels {
		return fmt.Errorf("%w: more than %d labels", ErrInvalidInput, maxLabels)
	}
	for _, l := range labels {
		if l == "" || strings.HasPrefix(l, "-") || strings.Contains(l, ",") || utf8.RuneCountInString(l) > maxLabelRunes {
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

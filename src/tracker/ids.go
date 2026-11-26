package tracker

import (
	"fmt"
	"regexp"
	"strconv"
)

var (
	keyRe = regexp.MustCompile(`^[A-Z][A-Z0-9]{1,9}$`)
	idRe  = regexp.MustCompile(`^([A-Z][A-Z0-9]{1,9})-([1-9][0-9]*)$`)
)

// ValidateKey checks a project key.
func ValidateKey(key string) error {
	if !keyRe.MatchString(key) {
		return fmt.Errorf("project key %q must be 2-10 characters: A-Z first, then A-Z or 0-9: %w", key, ErrInvalid)
	}
	return nil
}

// FormatID builds a task ID such as PROJ-12.
func FormatID(key string, n int) string {
	return fmt.Sprintf("%s-%d", key, n)
}

// ParseID splits a task ID into its project key and number.
func ParseID(id string) (key string, n int, err error) {
	m := idRe.FindStringSubmatch(id)
	if m == nil {
		return "", 0, fmt.Errorf("task ID %q must look like PROJ-12: %w", id, ErrInvalid)
	}
	n, err = strconv.Atoi(m[2])
	if err != nil {
		return "", 0, fmt.Errorf("task ID %q has an out-of-range number: %w", id, ErrInvalid)
	}
	return m[1], n, nil
}

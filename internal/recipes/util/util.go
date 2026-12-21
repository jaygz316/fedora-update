// Package util holds tiny shared helpers reused across recipe packages.
package util

import (
	"os"
	"regexp"
	"strings"
)

// SemverRe matches a standard MAJOR.MINOR.PATCH version substring.
var SemverRe = regexp.MustCompile(`[0-9]+\.[0-9]+\.[0-9]+`)

// FileExists reports whether path exists and is not a directory.
func FileExists(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && !fi.IsDir()
}

// IsExec reports whether path exists, is not a directory, and has any execute bit set.
func IsExec(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0
}

// ReadTrimmed reads path as text and trims surrounding whitespace, returning "" on error.
func ReadTrimmed(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// ShortSHA truncates s to at most 7 characters.
func ShortSHA(s string) string {
	if len(s) > 7 {
		return s[:7]
	}
	return s
}

// ContainsAny reports whether s contains any substring in subs.
func ContainsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

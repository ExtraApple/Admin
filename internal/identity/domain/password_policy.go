package domain

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	MinPasswordRunes = 8
	MaxPasswordBytes = 72
)

// ValidPasswordFormat enforces the shared stateless new-password policy:
// valid UTF-8, between 8 Unicode code points and 72 UTF-8 bytes, no control or
// whitespace characters, and at least 3 of 4 Unicode character categories.
func ValidPasswordFormat(password string) bool {
	if len(password) > MaxPasswordBytes || !utf8.ValidString(password) || utf8.RuneCountInString(password) < MinPasswordRunes {
		return false
	}
	var upper, lower, digit, special bool
	for _, r := range password {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return false
		}
		switch {
		case unicode.IsUpper(r):
			upper = true
		case unicode.IsLower(r):
			lower = true
		case unicode.IsDigit(r):
			digit = true
		case unicode.IsPunct(r) || unicode.IsSymbol(r):
			special = true
		}
	}
	categories := 0
	if upper {
		categories++
	}
	if lower {
		categories++
	}
	if digit {
		categories++
	}
	if special {
		categories++
	}
	return categories >= 3
}

// PasswordHasUsername reports whether password contains the trimmed username
// using case-insensitive matching. Empty or whitespace-only usernames return false.
func PasswordHasUsername(password, username string) bool {
	trimmed := strings.TrimSpace(username)
	if trimmed == "" {
		return false
	}
	return strings.Contains(strings.ToLower(password), strings.ToLower(trimmed))
}

// ValidPassword validates both the stateless password format and username exclusion.
func ValidPassword(password, username string) bool {
	return ValidPasswordFormat(password) && !PasswordHasUsername(password, username)
}

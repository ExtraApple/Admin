package domain_test

import (
	"strings"
	"testing"
	"unicode/utf8"

	"admin/internal/identity/domain"
)

func TestValidPasswordFormatLengthAndUTF8Boundaries(t *testing.T) {
	exact72ASCII := "Aa1!" + strings.Repeat("b", 68)
	exact73ASCII := "Aa1!" + strings.Repeat("b", 69)
	exact72Chinese := "Aa1!" + strings.Repeat("界", 22) + "xx"
	exact73Chinese := "Aa1!" + strings.Repeat("界", 23)
	exact72Emoji := "Aa1" + strings.Repeat("😀", 17) + "x"
	exact73Emoji := "Aa1!" + strings.Repeat("😀", 17) + "x"

	for _, check := range []struct {
		name string
		val  string
		want int
	}{
		{"exact72ASCII", exact72ASCII, 72},
		{"exact73ASCII", exact73ASCII, 73},
		{"exact72Chinese", exact72Chinese, 72},
		{"exact73Chinese", exact73Chinese, 73},
		{"exact72Emoji", exact72Emoji, 72},
		{"exact73Emoji", exact73Emoji, 73},
	} {
		if len(check.val) != check.want {
			t.Fatalf("%s byte len = %d, want %d", check.name, len(check.val), check.want)
		}
	}

	if utf8.RuneCountInString("Aa1!界界界") != 7 || len("Aa1!界界界") <= 8 {
		t.Fatal("7-char multibyte fixture must have 7 runes and >8 UTF-8 bytes")
	}
	if utf8.RuneCountInString("Aa1!界界界界") != 8 {
		t.Fatal("8-char multibyte fixture must have 8 runes")
	}

	tests := []struct {
		name     string
		password string
		want     bool
	}{
		{name: "empty", password: "", want: false},
		{name: "7 ASCII chars", password: "Aa1!567", want: false},
		{name: "8 ASCII chars", password: "Aa1!5678", want: true},
		{name: "7 multibyte chars over 8 bytes", password: "Aa1!界界界", want: false},
		{name: "8 multibyte chars", password: "Aa1!界界界界", want: true},
		{name: "72 ASCII bytes", password: exact72ASCII, want: true},
		{name: "73 ASCII bytes", password: exact73ASCII, want: false},
		{name: "72 Chinese UTF-8 bytes", password: exact72Chinese, want: true},
		{name: "73 Chinese UTF-8 bytes", password: exact73Chinese, want: false},
		{name: "72 Emoji UTF-8 bytes", password: exact72Emoji, want: true},
		{name: "73 Emoji UTF-8 bytes", password: exact73Emoji, want: false},
		{name: "invalid UTF-8 bytes replacing runes", password: "Aa1!" + string([]byte{0xff, 0xfe, 0xfd, 0xfc}), want: false},
		{name: "invalid UTF-8 trailing byte", password: "Aa1!5678" + string([]byte{0x80}), want: false},
		{name: "fullwidth non-whitespace without NFKC", password: "Ａａ１xyz!!", want: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := domain.ValidPasswordFormat(test.password); got != test.want {
				t.Fatalf("ValidPasswordFormat(%q) = %v, want %v", test.password, got, test.want)
			}
		})
	}
}

func TestValidPasswordFormatRejectsWhitespaceAndControlChars(t *testing.T) {
	tests := []struct {
		name     string
		password string
	}{
		{name: "leading ASCII space", password: " Aa1!5678"},
		{name: "middle ASCII space", password: "Aa1! 5678"},
		{name: "trailing ASCII space", password: "Aa1!5678 "},
		{name: "untrimmed 7 inner chars with spaces", password: " Aa1!567 "},
		{name: "tab", password: "Aa1!\t5678"},
		{name: "newline LF", password: "Aa1!\n5678"},
		{name: "carriage return CR", password: "Aa1!\r5678"},
		{name: "NUL control char", password: "Aa1!\x005678"},
		{name: "DEL control char", password: "Aa1!\x7f5678"},
		{name: "NEL control whitespace", password: "Aa1!\u00855678"},
		{name: "NBSP U+00A0", password: "Aa1!\u00a05678"},
		{name: "ideographic space U+3000", password: "Aa1!\u30005678"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if domain.ValidPasswordFormat(test.password) {
				t.Fatalf("ValidPasswordFormat(%q) = true, want false", test.password)
			}
		})
	}
}

func TestValidPasswordFormatCharacterCategories(t *testing.T) {
	tests := []struct {
		name     string
		password string
		want     bool
	}{
		{name: "1 of 4 lower only", password: "abcdefgh", want: false},
		{name: "1 of 4 upper only", password: "ABCDEFGH", want: false},
		{name: "1 of 4 digit only", password: "12345678", want: false},
		{name: "1 of 4 special only", password: "!@#$%^&*", want: false},
		{name: "2 of 4 upper+lower", password: "ABCDabcd", want: false},
		{name: "2 of 4 upper+digit", password: "ABCD1234", want: false},
		{name: "2 of 4 upper+special", password: "ABCD!@#$", want: false},
		{name: "2 of 4 lower+digit", password: "abcd1234", want: false},
		{name: "2 of 4 lower+special", password: "abcd!@#$", want: false},
		{name: "2 of 4 digit+special", password: "1234!@#$", want: false},
		{name: "3 of 4 upper+lower+digit", password: "Abcd1234", want: true},
		{name: "3 of 4 upper+lower+punct", password: "Abcd!@#$", want: true},
		{name: "3 of 4 upper+lower+symbol", password: "ABCDabcd€", want: true},
		{name: "3 of 4 upper+digit+special", password: "ABCD123!", want: true},
		{name: "3 of 4 lower+digit+special", password: "abcd123!", want: true},
		{name: "4 of 4 all categories", password: "Abcd123!", want: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := domain.ValidPasswordFormat(test.password); got != test.want {
				t.Fatalf("ValidPasswordFormat(%q) = %v, want %v", test.password, got, test.want)
			}
		})
	}
}

func TestPasswordHasUsernameAndValidPassword(t *testing.T) {
	tests := []struct {
		name        string
		password    string
		username    string
		hasUsername bool
		valid       bool
	}{
		{name: "exact match", password: "Admin123!", username: "Admin123!", hasUsername: true, valid: false},
		{name: "mixed case substring", password: "myAdMiN123!", username: "admin", hasUsername: true, valid: false},
		{name: "embedded substring", password: "xXx_OpErAtOr_99!", username: "operator", hasUsername: true, valid: false},
		{name: "trimmed username match", password: "xXx_alice_99!", username: "  Alice \t", hasUsername: true, valid: false},
		{name: "empty username no false positive", password: "ValidPass123!", username: "", hasUsername: false, valid: true},
		{name: "whitespace username no false positive", password: "ValidPass123!", username: " \t\n ", hasUsername: false, valid: true},
		{name: "distinct username accepted", password: "ValidPass123!", username: "alice", hasUsername: false, valid: true},
		{name: "fullwidth not NFKC normalized against ASCII username", password: "Ａｄｍｉｎ1234!", username: "admin", hasUsername: false, valid: true},
		{name: "invalid format still invalid without username", password: "Aa1!界界界", username: "alice", hasUsername: false, valid: false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := domain.PasswordHasUsername(test.password, test.username); got != test.hasUsername {
				t.Fatalf("PasswordHasUsername(%q, %q) = %v, want %v", test.password, test.username, got, test.hasUsername)
			}
			if got := domain.ValidPassword(test.password, test.username); got != test.valid {
				t.Fatalf("ValidPassword(%q, %q) = %v, want %v", test.password, test.username, got, test.valid)
			}
		})
	}
}

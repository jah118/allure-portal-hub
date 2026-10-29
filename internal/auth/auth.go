// Package auth hashes portal passwords and opaque secrets (session cookies, project tokens).
package auth

import (
	"crypto/pbkdf2"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"allure-portal-hub/internal/model"
)

const (
	passwordScheme           = "pbkdf2-sha256"
	legacyPasswordIterations = 600000
	passwordIterations       = 600000 // OWASP's PBKDF2-HMAC-SHA256 work factor.
	maxPasswordBytes         = 1024
)

// Test binaries hash new passwords cheaply so race-enabled suites stay fast; production is unaffected.
var newPasswordIterations, minPasswordIterations = passwordIterations, legacyPasswordIterations

func init() {
	if testing.Testing() {
		newPasswordIterations, minPasswordIterations = 1000, 1000
	}
}

// Hash is the stored form of a high-entropy secret such as a session cookie or project token.
func Hash(value string) string {
	v := sha256.Sum256([]byte(value))
	return hex.EncodeToString(v[:])
}

// ValidatePassword applies the password policy when creating or resetting credentials.
func ValidatePassword(value string) error {
	// OWASP requires at least 15 characters without MFA; bytes overcount Unicode passwords.
	if len(value) > maxPasswordBytes || !utf8.ValidString(value) || utf8.RuneCountInString(value) < 15 {
		return errors.New("passwords must contain at least 15 characters and at most 1024 bytes")
	}
	return nil
}

// Password returns the salted PBKDF2 encoding, including its work factor, of a user password.
func Password(value string) (string, error) {
	if err := ValidatePassword(value); err != nil {
		return "", err
	}
	salt := model.ID()
	key, err := pbkdf2.Key(sha256.New, value, []byte(salt), newPasswordIterations, 32)
	if err != nil {
		return "", err
	}
	return passwordScheme + "$" + strconv.Itoa(newPasswordIterations) + "$" + salt + "$" + hex.EncodeToString(key), nil
}

// CheckPassword compares derived keys in constant time. Legacy credentials keep their original
// work factor and remain usable even when they do not meet the new-password policy.
func CheckPassword(encoded, value string) bool {
	parts := strings.Split(encoded, "$")
	if (len(parts) != 3 && len(parts) != 4) || parts[0] != passwordScheme || len(value) > maxPasswordBytes {
		return false
	}
	iterations := legacyPasswordIterations
	if len(parts) == 4 {
		var err error
		iterations, err = strconv.Atoi(parts[1])
		// Bound stored work factors so malformed hashes cannot request unbounded hashing work.
		if err != nil || iterations < minPasswordIterations || iterations > passwordIterations {
			return false
		}
	}
	salt, err := hex.DecodeString(parts[len(parts)-2])
	if err != nil || len(salt) != 32 {
		return false
	}
	expected, err := hex.DecodeString(parts[len(parts)-1])
	if err != nil || len(expected) != sha256.Size {
		return false
	}
	key, err := pbkdf2.Key(sha256.New, value, []byte(parts[len(parts)-2]), iterations, sha256.Size)
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(key, expected) == 1
}

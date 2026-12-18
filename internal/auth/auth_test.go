package auth

import (
	"strconv"
	"strings"
	"testing"
)

func TestPasswordPolicy(t *testing.T) {
	for _, tc := range []struct {
		name, password string
		valid          bool
	}{
		{"empty", "", false},
		{"short ASCII", strings.Repeat("a", 14), false},
		{"minimum ASCII", strings.Repeat("a", 15), true},
		{"short Unicode", strings.Repeat("界", 14), false},
		{"minimum Unicode", strings.Repeat("界", 15), true},
		{"spaces allowed", strings.Repeat(" ", 15), true},
		{"maximum bytes", strings.Repeat("a", maxPasswordBytes), true},
		{"too many bytes", strings.Repeat("界", maxPasswordBytes/3+1), false},
		{"invalid UTF-8", strings.Repeat("a", 15) + "\xff", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := ValidatePassword(tc.password); (err == nil) != tc.valid {
				t.Fatalf("valid = %v, want %v", err == nil, tc.valid)
			}
		})
	}
	if hash, err := Password(strings.Repeat("界", 4)); err == nil || hash != "" {
		t.Fatal("Password accepted a short Unicode password")
	}
}

func TestPasswordSaltAndVerification(t *testing.T) {
	const password = "correct horse battery"
	first, err := Password(password)
	if err != nil {
		t.Fatal(err)
	}
	second, err := Password(password)
	if err != nil {
		t.Fatal(err)
	}
	firstParts, secondParts := strings.Split(first, "$"), strings.Split(second, "$")
	if len(firstParts) != 4 || firstParts[0] != "pbkdf2-sha256" || firstParts[1] != strconv.Itoa(newPasswordIterations) {
		t.Fatal("password encoding does not identify its algorithm and work factor")
	}
	if firstParts[2] == secondParts[2] || firstParts[3] == secondParts[3] {
		t.Fatal("the same password must have an independent salt and derived key")
	}
	if !CheckPassword(first, password) || !CheckPassword(second, password) {
		t.Fatal("new password encoding does not verify")
	}
	if CheckPassword(first, password+"!") || CheckPassword(first, password[:15]) {
		t.Fatal("incorrect or truncated password accepted")
	}
}

func TestPasswordAndMalformedEncodings(t *testing.T) {
	// Independently generated with Python hashlib.pbkdf2_hmac; the old policy allowed 12 bytes.
	const salt = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	const digest = "78e0454d296908a98a487a92cd1b7f6bb01bac7003d875df30307ff0ce51fe26"
	const current = "pbkdf2-sha256$600000$" + salt + "$" + digest
	if !CheckPassword(current, "legacy-pass!") {
		t.Fatal("stored password no longer verifies")
	}
	for name, encoded := range map[string]string{
		"empty":            "",
		"no work factor":   "pbkdf2-sha256$" + salt + "$" + digest,
		"unknown scheme":   strings.Replace(current, "pbkdf2-sha256", "sha256", 1),
		"missing salt":     "pbkdf2-sha256$600000$$" + digest,
		"short salt":       "pbkdf2-sha256$600000$abcd$" + digest,
		"invalid salt":     strings.Replace(current, salt, strings.Repeat("z", 64), 1),
		"short key":        current[:len(current)-2],
		"invalid key":      current[:len(current)-1] + "z",
		"extra field":      current + "$extra",
		"missing work":     "pbkdf2-sha256$$" + salt + "$" + digest,
		"noninteger work":  strings.Replace(current, "600000", "bad", 1),
		"negative work":    strings.Replace(current, "600000", "-600000", 1),
		"low work":         strings.Replace(current, "600000", "1", 1),
		"excessive work":   strings.Replace(current, "600000", "2147483647", 1),
		"overflowing work": strings.Replace(current, "600000", "9999999999999999999999999999", 1),
	} {
		t.Run(name, func(t *testing.T) {
			if CheckPassword(encoded, "legacy-pass!") {
				t.Fatal("malformed password encoding accepted")
			}
		})
	}
	if CheckPassword(current, strings.Repeat("a", maxPasswordBytes+1)) {
		t.Fatal("overlong password accepted")
	}
	longest := strings.Repeat("a", maxPasswordBytes)
	if encoded, err := Password(longest); err != nil || !CheckPassword(encoded, longest) {
		t.Fatal("a password of exactly the maximum length must verify", err)
	}
}

func FuzzCheckPassword(f *testing.F) {
	const known = "correct horse battery staple"
	// Fixed test vector so every worker starts with the same corpus.
	const salt = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	const hash = "pbkdf2-sha256$1000$" + salt + "$69d20941db2c10d4c18c340ef54619b2af312906c53455fffb1f9ad99bae5b67"
	f.Add(hash, known)
	f.Add(hash, known+" ")
	f.Add(hash+"$extra", known)
	f.Add("pbkdf2-sha256$1000$"+salt+"$00", known)
	f.Add("pbkdf2-sha256$1000$$", "")
	f.Add("pbkdf2-sha256$999999999$00$00", known)
	f.Add("sha1$1000$aa$bb", known)
	f.Fuzz(func(t *testing.T, encoded, value string) {
		ok := CheckPassword(encoded, value)
		if encoded == hash && value == known && !ok {
			t.Fatal("rejected the known test vector")
		}
		if !ok {
			return
		}
		fields := strings.Split(encoded, "$")
		if len(fields) != 4 || fields[0] != "pbkdf2-sha256" || len(fields[2]) != 64 || len(fields[3]) != 64 || len(value) > maxPasswordBytes {
			t.Fatal("accepted a malformed password record or overlong password")
		}
	})
}

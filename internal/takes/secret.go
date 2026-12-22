package takes

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"
	"unicode"
)

// newToken returns a bearer token and the only form of it that is kept.
func newToken() (token, key string) {
	var b [32]byte
	_, _ = rand.Read(b[:]) // crypto/rand ends the process instead of failing
	token = base64.RawURLEncoding.EncodeToString(b[:])
	return token, tokenKey(token)
}

// tokenKey is "" for anything that cannot be a token, which matches no record.
func tokenKey(token string) string {
	b, err := base64.RawURLEncoding.Strict().DecodeString(token)
	if err != nil || len(b) != 32 || len(token) != 43 {
		return ""
	}
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func bearerKey(r *http.Request) string {
	scheme, token, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return ""
	}
	return tokenKey(token)
}

func newID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func validID(id string) bool {
	if len(id) != 32 || strings.ToLower(id) != id {
		return false
	}
	_, err := hex.DecodeString(id)
	return err == nil
}

// takeID ties a take to the recording it was made from. A repeated request
// then finds the first take instead of storing a second one.
func takeID(session string, number int) string {
	sum := sha256.Sum256([]byte("take\n" + session + "\n" + strconv.Itoa(number)))
	return hex.EncodeToString(sum[:16])
}

// Letters and digits that people do not confuse when they read them out.
const (
	codeAlphabet = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"
	codeLength   = 8
)

func newCode() string {
	code := make([]byte, 0, codeLength)
	fair := 256 / len(codeAlphabet) * len(codeAlphabet) // no letter may be likelier
	for b := make([]byte, 1); len(code) < codeLength; {
		_, _ = rand.Read(b)
		if n := int(b[0]); n < fair {
			code = append(code, codeAlphabet[n%len(codeAlphabet)])
		}
	}
	return string(code)
}

// readCode accepts what people really type: small letters, spaces, any hyphen
// and the wide characters of a Japanese keyboard.
func readCode(typed string) string {
	return strings.Map(func(r rune) rune {
		if r >= '！' && r <= '～' {
			r -= '！' - '!'
		}
		if unicode.IsSpace(r) || strings.ContainsRune("-‐‑‒–—―−ー", r) {
			return -1
		}
		return unicode.ToUpper(r)
	}, typed)
}

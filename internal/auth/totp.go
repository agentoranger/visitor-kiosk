package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// The second factor is a time-based one-time code as RFC 6238 has it, in
// the form every authenticator app and password manager reads: HMAC-SHA-1,
// six digits, a step of thirty seconds.
const (
	totpStep   = 30 * time.Second
	totpDigits = 6
	totpKeyLen = 20
)

var keyText = base32.StdEncoding.WithPadding(base32.NoPadding)

// NewKey makes the key of a second factor.
func NewKey() []byte {
	key := make([]byte, totpKeyLen)
	rand.Read(key)
	return key
}

// KeyText is a key as a person types it into an app.
func KeyText(key []byte) string {
	return keyText.EncodeToString(key)
}

// ParseKey reads a key from its text.
func ParseKey(text string) ([]byte, error) {
	key, err := keyText.DecodeString(strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(text), " ", "")))
	if err != nil || len(key) != totpKeyLen {
		return nil, fmt.Errorf("not a second factor's key")
	}
	return key, nil
}

// KeyURI is a key as an app reads it from a QR code.
func KeyURI(issuer, account string, key []byte) string {
	q := url.Values{"secret": {KeyText(key)}, "issuer": {issuer}}
	return "otpauth://totp/" + url.PathEscape(issuer+":"+account) + "?" + q.Encode()
}

// code is the code of one time step.
func code(key []byte, step int64) string {
	mac := hmac.New(sha1.New, key)
	var counter [8]byte
	binary.BigEndian.PutUint64(counter[:], uint64(step))
	mac.Write(counter[:])
	sum := mac.Sum(nil)
	at := sum[len(sum)-1] & 0x0f
	value := binary.BigEndian.Uint32(sum[at:at+4]) & 0x7fffffff
	return fmt.Sprintf("%0*d", totpDigits, value%1_000_000)
}

// Code is the code a key shows at a time.
func Code(key []byte, at time.Time) string {
	return code(key, at.Unix()/int64(totpStep/time.Second))
}

// Verify checks a typed code against a key. A code of the step before or
// after the present one is accepted, for a clock that is a little off, and
// none of a step at or before last, the step of the code accepted last: a
// code works once. It returns the step to store as the new last.
func Verify(key []byte, typed string, now time.Time, last int64) (step int64, ok bool) {
	typed = strings.ReplaceAll(strings.TrimSpace(typed), " ", "")
	if len(typed) != totpDigits {
		return 0, false
	}
	present := now.Unix() / int64(totpStep/time.Second)
	for _, step := range []int64{present, present - 1, present + 1} {
		if step > last && subtle.ConstantTimeCompare([]byte(code(key, step)), []byte(typed)) == 1 {
			return step, true
		}
	}
	return 0, false
}

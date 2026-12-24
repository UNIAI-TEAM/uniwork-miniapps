package uniworkapp

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const toleranceSeconds = 300

// ErrSignature means that a call was not signed with one of your secrets, or
// not in the last 5 minutes.
var ErrSignature = errors.New("uniworkapp: the UniWork signature is missing, wrong or too old")

var (
	timePattern      = regexp.MustCompile(`^[1-9][0-9]{0,11}$`)
	signaturePattern = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// Verify returns nil when UniWork signed body with one of secrets, and
// ErrSignature otherwise. header is the value of X-UniWork-Signature and body
// the bytes exactly as received: decoding them and encoding them again changes
// them. Pass every secret in use, during a rotation the new one and the old
// one; empty ones are ignored.
func Verify(header string, body []byte, now time.Time, secrets ...string) error {
	t, candidates, ok := parseHeader(header)
	if !ok {
		return ErrSignature
	}
	seconds, err := strconv.ParseInt(t, 10, 64)
	if err != nil {
		return ErrSignature
	}
	if age := now.Unix() - seconds; age > toleranceSeconds || age < -toleranceSeconds {
		return ErrSignature
	}
	valid := false
	for _, secret := range secrets {
		// The HMAC with an empty key is something anyone can compute.
		if secret == "" {
			continue
		}
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write([]byte(t + "."))
		mac.Write(body)
		expected := mac.Sum(nil)
		for _, candidate := range candidates {
			if hmac.Equal(expected, candidate) {
				valid = true
			}
		}
	}
	if !valid {
		return ErrSignature
	}
	return nil
}

func parseHeader(header string) (t string, candidates [][]byte, ok bool) {
	for _, element := range strings.Split(header, ",") {
		key, value, found := strings.Cut(strings.TrimSpace(element), "=")
		if !found {
			return "", nil, false
		}
		switch key {
		case "t":
			if t != "" || !timePattern.MatchString(value) {
				return "", nil, false
			}
			t = value
		case "v1":
			if signaturePattern.MatchString(value) {
				candidate, err := hex.DecodeString(value)
				if err != nil {
					return "", nil, false
				}
				candidates = append(candidates, candidate)
			}
		}
	}
	return t, candidates, t != ""
}

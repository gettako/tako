package security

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
	"sync"
	"time"
)

const (
	totpDigits = 6
	totpPeriod = 30
)

// GenerateTOTPSecret generates a cryptographically random 160-bit Base32-encoded TOTP secret.
func GenerateTOTPSecret() (string, error) {
	buf := make([]byte, 20)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("failed to generate TOTP secret: %w", err)
	}
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(buf), nil
}

// BuildOTPAuthURL constructs a standard otpauth://totp URI for authenticator apps.
func BuildOTPAuthURL(issuer, account, secret string) string {
	label := url.PathEscape(issuer) + ":" + url.PathEscape(account)
	return fmt.Sprintf("otpauth://totp/%s?secret=%s&issuer=%s", label, url.QueryEscape(secret), url.QueryEscape(issuer))
}

func decodeTOTPSecret(secret string) ([]byte, error) {
	clean := strings.ToUpper(strings.TrimSpace(secret))
	clean = strings.ReplaceAll(clean, " ", "")
	clean = strings.TrimRight(clean, "=")
	if clean == "" {
		return nil, fmt.Errorf("empty TOTP secret")
	}
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(clean)
	if err != nil {
		return nil, fmt.Errorf("invalid base32 TOTP secret: %w", err)
	}
	return key, nil
}

// GenerateTOTPCode computes the 6-digit RFC 6238 TOTP code (SHA-1, 30s period) for time t.
func GenerateTOTPCode(secret string, t time.Time) (string, error) {
	key, err := decodeTOTPSecret(secret)
	if err != nil {
		return "", err
	}
	counter := uint64(t.UTC().Unix() / totpPeriod)
	var counterBytes [8]byte
	binary.BigEndian.PutUint64(counterBytes[:], counter)

	mac := hmac.New(sha1.New, key)
	_, _ = mac.Write(counterBytes[:])
	sum := mac.Sum(nil)

	offset := sum[len(sum)-1] & 0x0f
	codeInt := (uint32(sum[offset]&0x7f) << 24) |
		(uint32(sum[offset+1]) << 16) |
		(uint32(sum[offset+2]) << 8) |
		uint32(sum[offset+3])

	otp := codeInt % 1000000
	return fmt.Sprintf("%0*d", totpDigits, otp), nil
}

// usedTOTPSteps holds the time step of the last code accepted for each secret. A code lives 90
// seconds at most, so it does not need to outlast a restart.
var usedTOTPSteps = struct {
	sync.Mutex
	last map[string]int64
}{last: map[string]int64{}}

// UseTOTPCode reports whether code is valid for secret now, and accepts each code once (RFC 6238,
// section 5.2).
func UseTOTPCode(secret, code string, now time.Time) bool {
	step, ok := matchTOTPStep(secret, code, now)
	if !ok {
		return false
	}
	usedTOTPSteps.Lock()
	defer usedTOTPSteps.Unlock()
	if last, used := usedTOTPSteps.last[secret]; used && step <= last {
		return false
	}
	usedTOTPSteps.last[secret] = step
	return true
}

// matchTOTPStep finds the time step a 6-digit code belongs to, within one step of now.
func matchTOTPStep(secret, code string, now time.Time) (int64, bool) {
	code = strings.TrimSpace(code)
	if len(code) != totpDigits {
		return 0, false
	}
	for _, ch := range code {
		if ch < '0' || ch > '9' {
			return 0, false
		}
	}

	for _, delta := range []int64{-totpPeriod, 0, totpPeriod} {
		at := now.Add(time.Duration(delta) * time.Second)
		candidate, err := GenerateTOTPCode(secret, at)
		if err != nil {
			return 0, false
		}
		if subtle.ConstantTimeCompare([]byte(candidate), []byte(code)) == 1 {
			return at.Unix() / totpPeriod, true
		}
	}
	return 0, false
}

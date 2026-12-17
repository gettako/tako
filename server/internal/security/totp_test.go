package security

import (
	"encoding/base32"
	"strings"
	"testing"
	"time"
)

func TestTOTP_RFC6238TestVector(t *testing.T) {
	// RFC 6238 Appendix B SHA-1 test secret: "12345678901234567890"
	secret := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString([]byte("12345678901234567890"))

	// T = 59s -> 8-digit RFC vector is 94287082, so 6-digit is 287082
	code, err := GenerateTOTPCode(secret, time.Unix(59, 0).UTC())
	if err != nil {
		t.Fatalf("GenerateTOTPCode failed: %v", err)
	}
	if code != "287082" {
		t.Fatalf("expected RFC 6238 6-digit code 287082, got %s", code)
	}

	if !VerifyTOTPCode(secret, "287082", time.Unix(59, 0).UTC()) {
		t.Fatalf("expected VerifyTOTPCode to accept exact step")
	}
	// +/-1 step window (30s)
	if !VerifyTOTPCode(secret, "287082", time.Unix(89, 0).UTC()) {
		t.Fatalf("expected VerifyTOTPCode to accept +1 step drift")
	}
	if VerifyTOTPCode(secret, "287082", time.Unix(150, 0).UTC()) {
		t.Fatalf("expected VerifyTOTPCode to reject code outside +/-1 step window")
	}
	if VerifyTOTPCode(secret, "000000", time.Unix(59, 0).UTC()) {
		t.Fatalf("expected VerifyTOTPCode to reject wrong code")
	}
}

func TestTOTP_GenerateAndURL(t *testing.T) {
	secret, err := GenerateTOTPSecret()
	if err != nil {
		t.Fatalf("GenerateTOTPSecret failed: %v", err)
	}
	if len(secret) < 16 {
		t.Fatalf("expected >=16 char base32 secret, got %q", secret)
	}
	uri := BuildOTPAuthURL("Tako", "admin@gettako.dev", secret)
	wantPrefix := "otpauth://totp/Tako:admin@gettako.dev?secret=" + secret + "&issuer=Tako"
	if !strings.EqualFold(uri, wantPrefix) {
		t.Fatalf("unexpected otpauth URL: got %q want %q", uri, wantPrefix)
	}
}

package auth

import (
	"testing"
	"time"
)

func TestTOTP(t *testing.T) {
	secret, err := NewTOTPSecret()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1700000000, 0)
	code, err := TOTPCode(secret, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(code) != 6 {
		t.Fatalf("code %q", code)
	}
	if !ValidateTOTP(secret, code, now) {
		t.Fatal("valid code rejected")
	}
	if ValidateTOTP(secret, "000000", now) && code != "000000" {
		t.Fatal("invalid code accepted")
	}
	if !ValidateTOTP(secret, code, now.Add(30*time.Second)) {
		t.Fatal("skew code rejected")
	}
}

func TestPassword(t *testing.T) {
	h, err := HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	if !VerifyPassword(h, "correct horse battery staple") {
		t.Fatal("password rejected")
	}
	if VerifyPassword(h, "wrong") {
		t.Fatal("wrong password accepted")
	}
	if _, err := HashPassword("short"); err == nil {
		t.Fatal("short password accepted")
	}
}

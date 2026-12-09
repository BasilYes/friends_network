package provider

import (
	"testing"
	"time"
)

func TestRateLimiter(t *testing.T) {
	l := newRateLimiter()
	for i := 0; i < 3; i++ {
		if !l.allow("k", 3, time.Minute) {
			t.Fatalf("attempt %d rejected", i)
		}
	}
	if l.allow("k", 3, time.Minute) {
		t.Fatal("limit not enforced")
	}
	if !l.allow("other", 3, time.Minute) {
		t.Fatal("independent key was limited")
	}
}

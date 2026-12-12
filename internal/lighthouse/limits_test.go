package lighthouse

import (
	"testing"
	"time"
)

func TestRateLimiterDisabledAlwaysAllows(t *testing.T) {
	l := newRateLimiter()
	for i := 0; i < 50; i++ {
		if !l.allow("k", 0, time.Minute) {
			t.Fatal("a zero limit refused traffic")
		}
		if !l.allow("k", -3, time.Minute) {
			t.Fatal("a negative limit refused traffic")
		}
	}
}

func TestRateLimiterWindow(t *testing.T) {
	// A zero window falls back to one minute, so the second hit inside the
	// default window is still refused.
	l := newRateLimiter()
	if !l.allow("k", 1, 0) {
		t.Fatal("first hit refused")
	}
	if l.allow("k", 1, 0) {
		t.Fatal("second hit inside the default window passed")
	}
	// Hits under a different key do not interfere.
	if !l.allow("other", 1, 0) {
		t.Fatal("keys are not isolated")
	}
}

func TestRemoteIP(t *testing.T) {
	cases := []struct {
		name string
		addr string
		want string
	}{
		{name: "host and port", addr: "127.0.0.1:5000", want: "127.0.0.1"},
		{name: "bracketed v6", addr: "[2001:db8::1]:443", want: "2001:db8::1"},
		{name: "empty", addr: "", want: ""},
		{name: "no port", addr: "10.0.0.5", want: "10.0.0.5"},
		{name: "malformed", addr: "host:port:extra", want: "host:port:extra"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := remoteIP(tc.addr); got != tc.want {
				t.Fatalf("remoteIP(%q) = %q, want %q", tc.addr, got, tc.want)
			}
		})
	}
}

package ids

import (
	"regexp"
	"testing"
)

func TestNew(t *testing.T) {
	got := New("host")
	re := regexp.MustCompile(`^host_[0-9a-f]{24}$`)
	if !re.MatchString(got) {
		t.Fatalf("New(\"host\") = %q, want host_<24 hex chars>", got)
	}
	if New("net") == New("net") {
		t.Fatal("two New calls returned the same id")
	}
	if New("") == New("") {
		t.Fatal("two New calls with empty prefix returned the same id")
	}
}

func TestToken(t *testing.T) {
	tok, err := Token()
	if err != nil {
		t.Fatal(err)
	}
	// 32 bytes encoded as raw URL-safe base64 is always 43 characters.
	if len(tok) != 43 {
		t.Fatalf("Token() length = %d, want 43", len(tok))
	}
	if regexp.MustCompile(`[^A-Za-z0-9_-]`).MatchString(tok) {
		t.Fatalf("Token() = %q, want URL-safe characters only", tok)
	}
	tok2, err := Token()
	if err != nil {
		t.Fatal(err)
	}
	if tok == tok2 {
		t.Fatal("two Token calls returned the same token")
	}
}

func TestHashToken(t *testing.T) {
	const token = "abc123"
	got := HashToken(token)
	// sha256 hex of "abc123".
	want := "6ca13d52ca70c883e0f0bb101e425a89e8624de51db2d2392593af6a84118090"
	if got != want {
		t.Fatalf("HashToken(%q) = %q, want %q", token, got, want)
	}
	if len(HashToken("")) != 64 {
		t.Fatal("HashToken(\"\") is not a 64-char hex digest")
	}
}

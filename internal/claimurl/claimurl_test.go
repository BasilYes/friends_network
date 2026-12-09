package claimurl

import "testing"

func TestRoundTrip(t *testing.T) {
	link := Encode("lh.example", 9443, "sha256:abcd", "code123")
	c, err := Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	if c.Host != "lh.example" || c.Port != 9443 || c.PIN != "sha256:abcd" || c.Code != "code123" {
		t.Fatalf("bad parse: %+v", c)
	}
}

func TestHTTPS(t *testing.T) {
	c, err := Parse("https://lh.example:9443/claim?pin=sha256%3Aabcd&code=xyz")
	if err != nil {
		t.Fatal(err)
	}
	if c.Host != "lh.example" || c.Code != "xyz" {
		t.Fatalf("bad parse: %+v", c)
	}
}

func TestMissing(t *testing.T) {
	for _, s := range []string{"", "https://h/claim?code=x", "https://h/claim?pin=p"} {
		if _, err := Parse(s); err == nil {
			t.Fatalf("accepted %q", s)
		}
	}
}

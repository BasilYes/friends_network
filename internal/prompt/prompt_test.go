package prompt

import (
	"bytes"
	"strings"
	"testing"
)

func TestLineUsesDefaultAndValidates(t *testing.T) {
	var out bytes.Buffer
	p := New(strings.NewReader("nope\n\n"), &out)
	var answers []string
	got, err := p.Line("Network", "friends", func(v string) error {
		answers = append(answers, v)
		if v == "nope" {
			return errTest
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if got != "friends" {
		t.Fatalf("Line = %q, want friends", got)
	}
	if len(answers) != 2 || answers[0] != "nope" || answers[1] != "friends" {
		t.Fatalf("validation answers = %v", answers)
	}

	if _, err := p.Line("Name", "", nil); err == nil {
		t.Fatal("expected EOF")
	}
}

func TestConfirmDefaults(t *testing.T) {
	tests := []struct {
		name  string
		input string
		def   bool
		want  bool
	}{
		{name: "empty default yes", input: "\n", def: true, want: true},
		{name: "empty default no", input: "\n", def: false, want: false},
		{name: "yes", input: "y\n", def: false, want: true},
		{name: "no", input: "NO\n", def: true, want: false},
		{name: "retry", input: "maybe\ny\n", def: false, want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			got, err := New(strings.NewReader(tt.input), &out).Confirm("Install?", tt.def)
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Fatalf("Confirm = %v, want %v (out %q)", got, tt.want, out.String())
			}
		})
	}
}

func TestSecretReadsLineWhenNotTerminal(t *testing.T) {
	var out bytes.Buffer
	got, err := New(strings.NewReader("hunter2\n"), &out).Secret("Password")
	if err != nil {
		t.Fatal(err)
	}
	if got != "hunter2" {
		t.Fatalf("Secret = %q", got)
	}
}

type testError struct{}

func (testError) Error() string { return "invalid" }

var errTest = testError{}

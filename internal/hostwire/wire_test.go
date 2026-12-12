package hostwire

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net"
	"strings"
	"testing"
)

type framePoint struct {
	Name string `json:"name"`
	N    int    `json:"n"`
}

func TestJSONRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	in := framePoint{Name: "laptop-a", N: 7}
	if err := WriteJSON(&buf, in); err != nil {
		t.Fatal(err)
	}
	var out framePoint
	if err := ReadJSON(&buf, &out); err != nil {
		t.Fatal(err)
	}
	if out != in {
		t.Fatalf("round trip = %+v, want %+v", out, in)
	}
}

func TestJSONRejectsUnknownFieldsAndTrailingData(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteBlob(&buf, []byte(`{"name":"x","tun":"fn0"}`)); err != nil {
		t.Fatal(err)
	}
	var out framePoint
	if err := ReadJSON(&buf, &out); err == nil {
		t.Fatal("unknown field was accepted")
	}

	buf.Reset()
	if err := WriteBlob(&buf, []byte(`{"name":"x"} trailing`)); err != nil {
		t.Fatal(err)
	}
	if err := ReadJSON(&buf, &out); err == nil {
		t.Fatal("trailing data was accepted")
	}
}

func TestBlobRoundTrip(t *testing.T) {
	tests := []struct {
		name string
		size int
	}{
		{"empty", 0},
		{"small", 16},
		{"max", MaxMessage},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			payload := bytes.Repeat([]byte{0xa5}, tt.size)
			var buf bytes.Buffer
			if err := WriteBlob(&buf, payload); err != nil {
				t.Fatal(err)
			}
			got, err := ReadBlob(&buf)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, payload) {
				t.Fatalf("round trip mismatch: len %d != %d", len(got), len(payload))
			}
		})
	}
}

func TestWriteBlobRejectsOversized(t *testing.T) {
	payload := make([]byte, MaxMessage+1)
	var buf bytes.Buffer
	if err := WriteBlob(&buf, payload); err == nil {
		t.Fatal("oversized blob was written")
	} else if !strings.Contains(err.Error(), "too large") {
		t.Fatalf("unexpected error: %v", err)
	}
	// Nothing may be written on rejection, not even the header.
	if buf.Len() != 0 {
		t.Fatalf("%d bytes written before rejection", buf.Len())
	}
}

func TestReadBlobRejectsOversizedHeader(t *testing.T) {
	// A hostile peer announces a length beyond MaxMessage. The header is
	// exactly 4 bytes so the rejection must not allocate the payload.
	var buf bytes.Buffer
	buf.Write([]byte{0x89, 0x00, 0x00, 0x01}) // 0x89000001 > 8 MiB
	if _, err := ReadBlob(&buf); err == nil {
		t.Fatal("oversized header was accepted")
	} else if !strings.Contains(err.Error(), "too large") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestReadBlobTruncatedPayload(t *testing.T) {
	var buf bytes.Buffer
	buf.Write([]byte{0, 0, 0, 10})
	buf.Write([]byte("short")) // header promises 10, only 6 arrive
	if _, err := ReadBlob(&buf); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("truncated payload error = %v, want io.ErrUnexpectedEOF", err)
	}
}

func TestReadBlobClosedReader(t *testing.T) {
	var buf bytes.Buffer
	if _, err := ReadBlob(&buf); !errors.Is(err, io.EOF) {
		t.Fatalf("closed reader error = %v, want io.EOF", err)
	}
}

func TestWriteJSONUnmarshalable(t *testing.T) {
	// JSON cannot marshal a channel; the error must surface before framing.
	if err := WriteJSON(io.Discard, make(chan int)); err == nil {
		t.Fatal("unmarshalable value was written")
	}
}

func TestFramingOverConn(t *testing.T) {
	// Drive the framing over a real pipe the way the transfer listener
	// consumes it: several messages back to back, each independently framed.
	// net.Pipe writes block until the peer reads, so every write below has a
	// matching read on the other side.
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()

	type msg struct {
		Kind string `json:"kind"`
	}
	go func() {
		for _, m := range []msg{{"hello"}, {"state"}, {"bye"}} {
			if err := WriteJSON(a, m); err != nil {
				a.Close()
				return
			}
		}
	}()
	for _, want := range []string{"hello", "state", "bye"} {
		var got msg
		if err := ReadJSON(b, &got); err != nil {
			t.Fatalf("read %q: %v", want, err)
		}
		if got.Kind != want {
			t.Fatalf("got %q, want %q", got.Kind, want)
		}
	}
}

func TestEmptyFrameDecodes(t *testing.T) {
	// A zero-length frame decodes as an empty blob, and strict JSON
	// rejects the empty document.
	var buf bytes.Buffer
	if err := WriteBlob(&buf, nil); err != nil {
		t.Fatal(err)
	}
	blob, err := ReadBlob(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if len(blob) != 0 {
		t.Fatalf("empty frame decoded to %d bytes", len(blob))
	}
	var v json.RawMessage
	if err := ReadJSON(bytes.NewReader(nil), &v); err == nil {
		t.Fatal("empty JSON document was accepted")
	}
}

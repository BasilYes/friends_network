// Package hostwire implements the length-prefixed JSON and blob framing used
// between a host, a lighthouse transfer endpoint and the provider relay.
package hostwire

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"

	"github.com/basilyes/friends_network/internal/apiv1"
)

// MaxMessage bounds one framed message.
const MaxMessage = 8 << 20

// WriteJSON writes one length-prefixed JSON document.
func WriteJSON(w io.Writer, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return WriteBlob(w, b)
}

// ReadJSON reads one length-prefixed JSON document with unknown fields
// rejected.
func ReadJSON(r io.Reader, v any) error {
	b, err := ReadBlob(r)
	if err != nil {
		return err
	}
	return apiv1.DecodeStrictBytes(b, v)
}

// WriteBlob writes one length-prefixed byte slice.
func WriteBlob(w io.Writer, b []byte) error {
	if len(b) > MaxMessage {
		return fmt.Errorf("message too large: %d", len(b))
	}
	var hdr [4]byte
	binary.BigEndian.PutUint32(hdr[:], uint32(len(b)))
	if _, err := w.Write(hdr[:]); err != nil {
		return err
	}
	_, err := w.Write(b)
	return err
}

// ReadBlob reads one length-prefixed byte slice.
func ReadBlob(r io.Reader) ([]byte, error) {
	var hdr [4]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return nil, err
	}
	n := binary.BigEndian.Uint32(hdr[:])
	if n > MaxMessage {
		return nil, fmt.Errorf("message too large: %d", n)
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(r, b); err != nil {
		return nil, err
	}
	return b, nil
}

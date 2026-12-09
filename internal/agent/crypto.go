package agent

import (
	"crypto/ecdh"
	"fmt"
)

func x25519NewPrivateKey(b []byte) (*ecdh.PrivateKey, error) {
	if len(b) != 32 {
		return nil, fmt.Errorf("x25519 private key must be 32 bytes, got %d", len(b))
	}
	return ecdh.X25519().NewPrivateKey(b)
}

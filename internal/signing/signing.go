// Package signing implements the canonical host-authentication preamble shared
// by the agent and the lighthouse. A signature is bound to the provider,
// network, lighthouse, device key, purpose, timestamp, and nonce.
package signing

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/basilyes/friends_network/internal/apiv1"
)

// HostScheme identifies the canonical host-authentication preamble format.
const HostScheme = "FNHOST1"

// MaxClockSkew is the default allowed difference between the request
// timestamp and the verifier's clock.
const MaxClockSkew = 5 * time.Minute

// ErrStale is returned when a request timestamp is outside the allowed skew.
var ErrStale = errors.New("request timestamp outside allowed clock skew")

// ErrInvalidSignature is returned when the signature does not verify.
var ErrInvalidSignature = errors.New("invalid request signature")

// HostCanonical builds the exact bytes signed by a host-authentication
// preamble. The lighthouse identifier is part of the audience so a preamble
// signed for one lighthouse cannot be replayed to another. inviteHash is empty
// for state requests.
func HostCanonical(providerID, networkID, lighthouseID, purpose, deviceKey, inviteHash string, unix int64, nonce string) string {
	return strings.Join([]string{
		HostScheme,
		providerID,
		networkID,
		lighthouseID,
		purpose,
		deviceKey,
		inviteHash,
		strconv.FormatInt(unix, 10),
		nonce,
	}, "\n")
}

// SignHost signs a host preamble with the device key.
func SignHost(priv ed25519.PrivateKey, providerID, networkID, lighthouseID, purpose, deviceKey, inviteHash string, unix int64, nonce string) string {
	sig := ed25519.Sign(priv, []byte(HostCanonical(providerID, networkID, lighthouseID, purpose, deviceKey, inviteHash, unix, nonce)))
	return base64.StdEncoding.EncodeToString(sig)
}

// VerifyHost checks a host preamble signature and clock skew.
func VerifyHost(deviceKey, providerID, networkID, lighthouseID, purpose, inviteHash string, unix int64, nonce, sigB64 string, now time.Time, skew time.Duration) error {
	pub, err := ParsePublicKeyHeader(deviceKey)
	if err != nil {
		return fmt.Errorf("%w: bad device public key", ErrInvalidSignature)
	}
	if nonce == "" {
		return fmt.Errorf("%w: missing nonce", ErrInvalidSignature)
	}
	if purpose != apiv1.PurposeEnroll && purpose != apiv1.PurposeState {
		return fmt.Errorf("%w: unknown purpose", ErrInvalidSignature)
	}
	if skew <= 0 {
		skew = MaxClockSkew
	}
	at := time.Unix(unix, 0)
	if now.IsZero() {
		now = time.Now()
	}
	if at.Before(now.Add(-skew)) || at.After(now.Add(skew)) {
		return ErrStale
	}
	sig, err := base64.StdEncoding.DecodeString(sigB64)
	if err != nil {
		return fmt.Errorf("%w: bad signature encoding", ErrInvalidSignature)
	}
	if !ed25519.Verify(pub, []byte(HostCanonical(providerID, networkID, lighthouseID, purpose, deviceKey, inviteHash, unix, nonce)), sig) {
		return ErrInvalidSignature
	}
	return nil
}

// NewNonce returns a fresh random request nonce.
func NewNonce() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}

// PublicKeyHeader encodes a raw Ed25519 public key for the device key field.
func PublicKeyHeader(pub ed25519.PublicKey) string {
	return base64.StdEncoding.EncodeToString(pub)
}

// ParsePublicKeyHeader decodes a raw Ed25519 public key field.
func ParsePublicKeyHeader(v string) (ed25519.PublicKey, error) {
	b, err := base64.StdEncoding.DecodeString(v)
	if err != nil {
		return nil, err
	}
	if len(b) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("device public key must be %d bytes", ed25519.PublicKeySize)
	}
	return ed25519.PublicKey(b), nil
}

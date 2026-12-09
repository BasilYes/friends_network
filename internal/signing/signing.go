// Package signing implements the canonical request signature shared by the
// provider and the agent. The signature is bound to the provider identifier,
// never to a transfer endpoint, so failover and endpoint changes do not
// invalidate requests.
package signing

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/basilyes/friends_network/internal/apiv1"
)

// Scheme identifies the canonical signature format.
const Scheme = "FNSIG1"

// MaxClockSkew is the default allowed difference between the request
// timestamp and the verifier's clock.
const MaxClockSkew = 5 * time.Minute

// ErrStale is returned when a request timestamp is outside the allowed skew.
var ErrStale = errors.New("request timestamp outside allowed clock skew")

// ErrInvalidSignature is returned when the signature does not verify.
var ErrInvalidSignature = errors.New("invalid request signature")

// Canonical builds the exact bytes that are signed. path must include the
// query string when present. The nonce makes a captured signature single-use
// even within the timestamp window.
func Canonical(providerID, method, path string, body []byte, unix int64, nonce string) string {
	sum := sha256.Sum256(body)
	return strings.Join([]string{
		Scheme,
		providerID,
		strings.ToUpper(method),
		path,
		hex.EncodeToString(sum[:]),
		strconv.FormatInt(unix, 10),
		nonce,
	}, "\n")
}

// Headers returns the signed request headers for the supplied request. A fresh
// nonce is generated for each call.
func Headers(priv ed25519.PrivateKey, providerID, deviceKey string, method, path string, body []byte, now time.Time) http.Header {
	nonce, err := NewNonce()
	if err != nil {
		// NewNonce only fails if the system RNG is unavailable; signing would be
		// unsafe without it, so callers get an unpredictable empty string that
		// cannot verify.
		nonce = ""
	}
	return HeadersWithNonce(priv, providerID, deviceKey, method, path, body, now, nonce)
}

// HeadersWithNonce is Headers with an explicit nonce, used by tests.
func HeadersWithNonce(priv ed25519.PrivateKey, providerID, deviceKey string, method, path string, body []byte, now time.Time, nonce string) http.Header {
	if now.IsZero() {
		now = time.Now()
	}
	ts := now.Unix()
	h := http.Header{}
	h.Set(apiv1.HeaderProvider, providerID)
	h.Set(apiv1.HeaderDeviceKey, deviceKey)
	h.Set(apiv1.HeaderTimestamp, strconv.FormatInt(ts, 10))
	h.Set(apiv1.HeaderNonce, nonce)
	h.Set(apiv1.HeaderAPIVersion, apiv1.Version)
	sig := ed25519.Sign(priv, []byte(Canonical(providerID, method, path, body, ts, nonce)))
	h.Set(apiv1.HeaderSignature, base64.StdEncoding.EncodeToString(sig))
	return h
}

// NewNonce returns a fresh random request nonce.
func NewNonce() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}

// Verify checks a signed request. The caller supplies the registered device
// public key; the provider identifier comes from the signed header, not from
// the caller, so a signature for one provider cannot be replayed to another.
func Verify(pub ed25519.PublicKey, providerID, method, path string, body []byte, timestamp, nonce, sigB64 string, now time.Time, skew time.Duration) error {
	if len(pub) != ed25519.PublicKeySize {
		return fmt.Errorf("%w: bad device public key length", ErrInvalidSignature)
	}
	if nonce == "" {
		return fmt.Errorf("%w: missing nonce", ErrInvalidSignature)
	}
	if skew <= 0 {
		skew = MaxClockSkew
	}
	ts, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil {
		return fmt.Errorf("%w: bad timestamp", ErrInvalidSignature)
	}
	at := time.Unix(ts, 0)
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
	if !ed25519.Verify(pub, []byte(Canonical(providerID, method, path, body, ts, nonce)), sig) {
		return ErrInvalidSignature
	}
	return nil
}

// PublicKeyHeader encodes a raw Ed25519 public key for the device key header.
func PublicKeyHeader(pub ed25519.PublicKey) string {
	return base64.StdEncoding.EncodeToString(pub)
}

// ParsePublicKeyHeader decodes a raw Ed25519 public key header.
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

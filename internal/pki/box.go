package pki

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"strconv"
	"strings"

	"golang.org/x/crypto/hkdf"

	"github.com/basilyes/friends_network/internal/apiv1"
)

const boxInfo = "friendsnet-box-v1"

// SealedKeySize is the raw X25519 public/private key size.
const SealedKeySize = 32

// ParseX25519PublicKey decodes and validates a base64 raw X25519 public key.
func ParseX25519PublicKey(v string) ([]byte, error) {
	b, err := base64.StdEncoding.DecodeString(v)
	if err != nil {
		return nil, err
	}
	if len(b) != SealedKeySize {
		return nil, fmt.Errorf("x25519 public key must be %d bytes", SealedKeySize)
	}
	if _, err := ecdh.X25519().NewPublicKey(b); err != nil {
		return nil, err
	}
	return b, nil
}

// SealTo encrypts plaintext to an X25519 recipient public key using an
// ephemeral key, HKDF-SHA256 and AES-256-GCM. The associated data is
// authenticated but not transmitted.
func SealTo(recipientPub, plaintext, aad []byte) (apiv1.SealedBox, error) {
	priv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return apiv1.SealedBox{}, err
	}
	return sealTo(priv, recipientPub, plaintext, aad, nil)
}

// SealToWithKey is SealTo with a caller-supplied ephemeral private key. It is
// used to derive a deterministic envelope for an unchanged revision.
func SealToWithKey(recipientPub, ephemeralPriv, plaintext, aad []byte) (apiv1.SealedBox, error) {
	return SealToWithKeyNonce(recipientPub, ephemeralPriv, nil, plaintext, aad)
}

// SealToWithKeyNonce is SealToWithKey with an explicit nonce. Passing nil
// generates a random nonce. A deterministic nonce is safe only when the
// ephemeral key is unique for every message.
func SealToWithKeyNonce(recipientPub, ephemeralPriv, nonce, plaintext, aad []byte) (apiv1.SealedBox, error) {
	if len(ephemeralPriv) != SealedKeySize {
		return apiv1.SealedBox{}, fmt.Errorf("ephemeral key must be %d bytes", SealedKeySize)
	}
	priv, err := ecdh.X25519().NewPrivateKey(ephemeralPriv)
	if err != nil {
		return apiv1.SealedBox{}, err
	}
	return sealTo(priv, recipientPub, plaintext, aad, nonce)
}

func sealTo(priv *ecdh.PrivateKey, recipientPub, plaintext, aad, nonce []byte) (apiv1.SealedBox, error) {
	if len(recipientPub) != SealedKeySize {
		return apiv1.SealedBox{}, fmt.Errorf("recipient public key must be %d bytes", SealedKeySize)
	}
	pub, err := ecdh.X25519().NewPublicKey(recipientPub)
	if err != nil {
		return apiv1.SealedBox{}, err
	}
	shared, err := priv.ECDH(pub)
	if err != nil {
		return apiv1.SealedBox{}, err
	}
	ephPub := priv.PublicKey().Bytes()
	salt := append(append([]byte{}, ephPub...), recipientPub...)
	key := make([]byte, 32)
	if _, err := io.ReadFull(hkdf.New(sha256.New, shared, salt, []byte(boxInfo)), key); err != nil {
		return apiv1.SealedBox{}, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return apiv1.SealedBox{}, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return apiv1.SealedBox{}, err
	}
	if nonce == nil {
		nonce = make([]byte, gcm.NonceSize())
		if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
			return apiv1.SealedBox{}, err
		}
	}
	if len(nonce) != gcm.NonceSize() {
		return apiv1.SealedBox{}, fmt.Errorf("nonce must be %d bytes", gcm.NonceSize())
	}
	ct := gcm.Seal(nil, nonce, plaintext, aad)
	return apiv1.SealedBox{
		EphemeralPublicKey: base64.StdEncoding.EncodeToString(ephPub),
		Nonce:              base64.StdEncoding.EncodeToString(nonce),
		Ciphertext:         base64.StdEncoding.EncodeToString(ct),
	}, nil
}

// OpenBox decrypts a sealed box with the recipient X25519 private key.
func OpenBox(recipientPriv []byte, box apiv1.SealedBox, aad []byte) ([]byte, error) {
	if len(recipientPriv) != SealedKeySize {
		return nil, fmt.Errorf("recipient private key must be %d bytes", SealedKeySize)
	}
	priv, err := ecdh.X25519().NewPrivateKey(recipientPriv)
	if err != nil {
		return nil, err
	}
	ephPub, err := base64.StdEncoding.DecodeString(box.EphemeralPublicKey)
	if err != nil || len(ephPub) != SealedKeySize {
		return nil, fmt.Errorf("invalid ephemeral public key")
	}
	pub, err := ecdh.X25519().NewPublicKey(ephPub)
	if err != nil {
		return nil, err
	}
	shared, err := priv.ECDH(pub)
	if err != nil {
		return nil, err
	}
	salt := append(append([]byte{}, ephPub...), priv.PublicKey().Bytes()...)
	key := make([]byte, 32)
	if _, err := io.ReadFull(hkdf.New(sha256.New, shared, salt, []byte(boxInfo)), key); err != nil {
		return nil, err
	}
	nonce, err := base64.StdEncoding.DecodeString(box.Nonce)
	if err != nil {
		return nil, fmt.Errorf("invalid nonce")
	}
	ct, err := base64.StdEncoding.DecodeString(box.Ciphertext)
	if err != nil {
		return nil, fmt.Errorf("invalid ciphertext")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(nonce) != gcm.NonceSize() {
		return nil, fmt.Errorf("invalid nonce length")
	}
	return gcm.Open(nil, nonce, ct, aad)
}

// StateID returns the hex SHA-256 of a state ciphertext.
func StateID(ciphertext string) string {
	sum := sha256.Sum256([]byte(ciphertext))
	return hex.EncodeToString(sum[:])
}

// StateEnvelopeAAD binds the stable metadata that is available before
// encryption. The ephemeral key, nonce and ciphertext are additionally bound by
// the provider signature.
func StateEnvelopeAAD(providerID, networkID, hostID, deviceKey string, revision int64) []byte {
	return []byte(strings.Join([]string{
		"FNSTATEAAD1",
		providerID,
		networkID,
		hostID,
		deviceKey,
		strconv.FormatInt(revision, 10),
	}, "\n"))
}

// StateEnvelopeCanonical builds the bytes signed by the provider. It binds
// every metadata field and the ciphertext. The signature covers state_id too.
func StateEnvelopeCanonical(env apiv1.StateEnvelope) string {
	return strings.Join([]string{
		"FNSTATE1",
		env.ProviderID,
		env.NetworkID,
		env.HostID,
		env.DeviceKey,
		strconv.FormatInt(env.Revision, 10),
		env.StateID,
		env.EphemeralPublicKey,
		env.Nonce,
		env.Ciphertext,
	}, "\n")
}

// InviteAcceptanceAAD binds an invitation acceptance to its audience.
func InviteAcceptanceAAD(providerID, networkID, inviteHash string) []byte {
	return []byte(strings.Join([]string{"FNACCEPT1", providerID, networkID, inviteHash}, "\n"))
}

// EnrollmentResponseAAD binds a provider response to its audience.
func EnrollmentResponseAAD(providerID, networkID, inviteHash string) []byte {
	return []byte(strings.Join([]string{"FNENROLLRESP1", providerID, networkID, inviteHash}, "\n"))
}

// EnrollmentResultAAD binds the sealed enrollment result to the host device
// key. The invite audience is authenticated by the acceptance encryption.
func EnrollmentResultAAD(deviceKey string) []byte {
	return []byte("FNENROLLRESULT1\n" + deviceKey)
}

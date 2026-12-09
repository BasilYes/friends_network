package pki

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"io"
)

const keyEnvelopeVersion byte = 1

func deriveKey(master []byte) [32]byte {
	return sha256.Sum256(master)
}

func encrypt(master, plaintext []byte) ([]byte, error) {
	if len(master) == 0 {
		return nil, ErrBadKey
	}
	key := deriveKey(master)
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	out := make([]byte, 1+len(nonce), 1+len(nonce)+len(plaintext)+gcm.Overhead())
	out[0] = keyEnvelopeVersion
	copy(out[1:], nonce)
	return gcm.Seal(out, nonce, plaintext, []byte("friendsnet-key-v1")), nil
}

func decrypt(master, ciphertext []byte) ([]byte, error) {
	if len(master) == 0 {
		return nil, ErrBadKey
	}
	if len(ciphertext) < 2 {
		return nil, fmt.Errorf("%w: short key envelope", ErrBadKey)
	}
	if ciphertext[0] != keyEnvelopeVersion {
		return nil, fmt.Errorf("%w: unknown key envelope version %d", ErrBadKey, ciphertext[0])
	}
	key := deriveKey(master)
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(ciphertext) < 1+gcm.NonceSize() {
		return nil, fmt.Errorf("%w: short key envelope", ErrBadKey)
	}
	nonce := ciphertext[1 : 1+gcm.NonceSize()]
	return gcm.Open(nil, nonce, ciphertext[1+gcm.NonceSize():], []byte("friendsnet-key-v1"))
}

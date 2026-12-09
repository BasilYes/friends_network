package provider

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"

	"github.com/basilyes/friends_network/internal/auth"
	"github.com/basilyes/friends_network/internal/ids"
)

func newID(prefix string) string { return ids.New(prefix) }

func newTOTPSecret() (string, error) { return auth.NewTOTPSecret() }

func authHashPassword(p string) (string, error) { return auth.HashPassword(p) }

func randomPassword() (string, error) {
	b := make([]byte, 18)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func mustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(b)
}

// Package invite encodes and parses friendsnet invitation URLs. The invite
// payload lives in the URL fragment so it is not sent to web servers.
package invite

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/basilyes/friends_network/internal/apiv1"
)

// Scheme is the invite URL scheme.
const Scheme = "friendsnet://join#"

// Encode renders an invite as a link.
func Encode(inv apiv1.Invite) (string, error) {
	b, err := json.Marshal(inv)
	if err != nil {
		return "", err
	}
	return Scheme + base64.RawURLEncoding.EncodeToString(b), nil
}

// Parse decodes and validates an invite link or bare payload.
func Parse(link string, now time.Time) (*apiv1.Invite, error) {
	link = strings.TrimSpace(link)
	if link == "" {
		return nil, errors.New("empty invite")
	}
	payload := link
	if i := strings.LastIndex(link, "#"); i >= 0 {
		payload = link[i+1:]
	}
	if strings.Contains(payload, "://") {
		u, err := url.Parse(payload)
		if err == nil && u.Fragment != "" {
			payload = u.Fragment
		}
	}
	b, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return nil, fmt.Errorf("invite payload is not valid base64: %w", err)
	}
	var inv apiv1.Invite
	if err := apiv1.DecodeStrictBytes(b, &inv); err != nil {
		return nil, fmt.Errorf("invite payload: %w", err)
	}
	if err := Validate(&inv, now); err != nil {
		return nil, err
	}
	return &inv, nil
}

// Validate checks the required invite fields and expiry.
func Validate(inv *apiv1.Invite, now time.Time) error {
	if inv.APIVersion != apiv1.Version {
		e := apiv1.Incompatible(inv.APIVersion)
		return e
	}
	if inv.Token == "" || inv.ProviderID == "" || inv.NetworkID == "" {
		return errors.New("invite is missing token, provider or network")
	}
	if inv.ControlPlaneFingerprint == "" || inv.CAFingerprint == "" {
		return errors.New("invite is missing a trust fingerprint")
	}
	if inv.ControlPlanePublicKey == "" {
		return errors.New("invite is missing the provider signing key")
	}
	if inv.InviteEncryptionPublicKey == "" {
		return errors.New("invite is missing its one-time encryption key")
	}
	if len(inv.TransferEndpoints) != 1 {
		return errors.New("invite must name exactly one lighthouse")
	}
	for _, ep := range inv.TransferEndpoints {
		if ep.Address == "" || ep.LighthouseID == "" {
			return errors.New("invite has an incomplete transfer endpoint")
		}
	}
	if !inv.ExpiresAt.IsZero() && now.After(inv.ExpiresAt) {
		return fmt.Errorf("invite expired at %s", inv.ExpiresAt.UTC().Format(time.RFC3339))
	}
	return nil
}

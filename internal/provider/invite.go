package provider

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"time"

	"github.com/basilyes/friends_network/internal/apiv1"
	"github.com/basilyes/friends_network/internal/ids"
	"github.com/basilyes/friends_network/internal/invite"
	"github.com/basilyes/friends_network/internal/pki"
)

// InviteResult is a newly created invite.
type InviteResult struct {
	Invite  Invite
	Token   string
	URL     string
	Payload apiv1.Invite
}

// CreateInvite creates a single-use invite for a network. It refuses to create
// an invite before a lighthouse has been registered.
func (s *Service) CreateInvite(ctx context.Context, networkName string, ttl time.Duration, proposedName string, proposedGroups []string, hints []apiv1.ExposureHint) (*InviteResult, error) {
	n, err := s.store.GetNetworkByName(ctx, networkName)
	if err != nil {
		return nil, fmt.Errorf("network %q: %w", networkName, err)
	}
	lhs, err := s.store.ListLighthouses(ctx, n.ID)
	if err != nil {
		return nil, err
	}
	if len(lhs) == 0 {
		return nil, fmt.Errorf("network %q has no registered lighthouse; claim a lighthouse before creating invites", networkName)
	}
	// An invitation is scoped to exactly one designated lighthouse.
	target := lhs[0]
	endpoints, err := s.store.TransferEndpoints(ctx, n.ID)
	if err != nil {
		return nil, err
	}
	if len(endpoints) == 0 {
		return nil, fmt.Errorf("network %q has no transfer endpoints", networkName)
	}
	var designated *apiv1.TransferEndpoint
	for i := range endpoints {
		if endpoints[i].LighthouseID == target.InstanceID {
			designated = &endpoints[i]
			break
		}
	}
	if designated == nil {
		return nil, fmt.Errorf("lighthouse %s has no transfer endpoint", target.InstanceID)
	}
	ca, err := s.store.GetActiveCA(ctx, n.ID)
	if err != nil {
		return nil, fmt.Errorf("active CA: %w", err)
	}
	if ttl <= 0 {
		ttl = 7 * 24 * time.Hour
	}
	token, err := ids.Token()
	if err != nil {
		return nil, err
	}
	encPriv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	encPrivEnc, err := pki.Encrypt(s.master, encPriv.Bytes())
	if err != nil {
		return nil, err
	}
	now := s.Now()
	rec := Invite{
		ID: newID("inv"), NetworkID: n.ID, TokenHash: ids.HashToken(token),
		ExpiresAt: now.Add(ttl), ProposedName: SanitizeName(proposedName), ProposedGroups: proposedGroups,
		EncryptedPrivateKey: encPrivEnc,
		EncryptionPublicKey: base64.StdEncoding.EncodeToString(encPriv.PublicKey().Bytes()),
		LighthouseID:        target.ID,
		CreatedAt:           now,
	}
	if proposedName == "" {
		rec.ProposedName = ""
	}
	if err := s.store.CreateInvite(ctx, rec); err != nil {
		return nil, err
	}
	payload := apiv1.Invite{
		APIVersion: apiv1.Version, Token: token, ProviderID: s.provider.ID,
		ProviderName: s.provider.Name, NetworkID: n.ID, NetworkName: n.Name,
		ControlPlaneFingerprint:   s.provider.ControlPlaneFingerprint,
		ControlPlanePublicKey:     s.cp.SigningPublicKey(),
		CAFingerprint:             ca.Fingerprint,
		InviteEncryptionPublicKey: rec.EncryptionPublicKey,
		TransferEndpoints:         []apiv1.TransferEndpoint{*designated},
		ProposedName:              rec.ProposedName, ProposedGroups: proposedGroups,
		ExpiresAt: rec.ExpiresAt, ExposureHints: hints,
	}
	// Publish the hash and expiry only to the designated lighthouse before the
	// invite URL is returned.
	if err := s.publishInvite(ctx, rec); err != nil {
		// The invite never became usable. Revoke it and discard its private key
		// so a failed creation cannot leave key material behind.
		_ = s.store.RevokeInvite(ctx, rec.ID)
		_ = s.store.ClearInviteKey(ctx, rec.ID)
		return nil, fmt.Errorf("publish invite to lighthouse: %w", err)
	}
	link, err := invite.Encode(payload)
	if err != nil {
		return nil, err
	}
	_ = s.store.Audit(ctx, "admin", "invite.create", rec.ID, map[string]any{
		"network": n.Name, "expires_at": rec.ExpiresAt, "proposed_name": rec.ProposedName, "lighthouse": target.ID,
	})
	return &InviteResult{Invite: rec, Token: token, URL: link, Payload: payload}, nil
}

// ListInvites lists invites for a network name.
func (s *Service) ListInvites(ctx context.Context, networkName string) ([]Invite, error) {
	n, err := s.store.GetNetworkByName(ctx, networkName)
	if err != nil {
		return nil, err
	}
	return s.store.ListInvites(ctx, n.ID)
}

// RevokeInvite revokes an invite by ID and deletes its published hash.
func (s *Service) RevokeInvite(ctx context.Context, id string) error {
	inv, err := s.store.GetInviteByID(ctx, id)
	if err != nil {
		return err
	}
	if err := s.store.RevokeInvite(ctx, id); err != nil {
		return err
	}
	_ = s.store.ClearInviteKey(ctx, id)
	_ = s.publishInviteDeletion(ctx, *inv)
	_ = s.store.Audit(ctx, "admin", "invite.revoke", id, nil)
	return nil
}

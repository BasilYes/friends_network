// Package apiv1 contains the wire types shared by the provider, agent and
// lighthouse. All JSON is decoded with unknown fields rejected so that a
// provider cannot quietly push local configuration through an extended schema.
package apiv1

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"time"
)

// Version is the control-plane API version spoken by all components.
const Version = "1"

// SupportedVersions lists API versions this build understands.
var SupportedVersions = []string{Version}

// Error codes returned by the API.
const (
	CodeBadRequest          = "bad_request"
	CodeUnauthorized        = "unauthorized"
	CodeForbidden           = "forbidden"
	CodeNotFound            = "not_found"
	CodeConflict            = "conflict"
	CodeExpired             = "expired"
	CodeUsed                = "used"
	CodeIncompatibleVersion = "incompatible_version"
	CodeRateLimited         = "rate_limited"
	CodeUnavailable         = "unavailable"
	CodeInternal            = "internal"
)

// TransferEndpoint is a public lighthouse address that serves host state and
// relays invitation acceptance.
type TransferEndpoint struct {
	LighthouseID string `json:"lighthouse_id"`
	Address      string `json:"address"`
	// NebulaUnderlay is the lighthouse's public UDP address used for Nebula
	// discovery, when known.
	NebulaUnderlay string `json:"nebula_underlay,omitempty"`
}

// Host connection purposes.
const (
	PurposeEnroll = "enroll"
	PurposeState  = "state"
)

// HostAuth is the one-way signed preamble that opens every host connection to
// a lighthouse. Signature is base64 Ed25519 over signing.HostCanonical.
type HostAuth struct {
	APIVersion   string `json:"api_version"`
	ProviderID   string `json:"provider_id"`
	NetworkID    string `json:"network_id"`
	LighthouseID string `json:"lighthouse_id"`
	DeviceKey    string `json:"device_key"`
	Purpose      string `json:"purpose"`
	InviteHash   string `json:"invite_hash,omitempty"`
	Timestamp    int64  `json:"timestamp"`
	Nonce        string `json:"nonce"`
	Signature    string `json:"signature"`
}

// StateEnvelope is provider-signed and encrypted to the host's Nebula key.
// StateID is the SHA-256 of the ciphertext.
type StateEnvelope struct {
	ProviderID         string `json:"provider_id"`
	NetworkID          string `json:"network_id"`
	HostID             string `json:"host_id"`
	DeviceKey          string `json:"device_key"`
	Revision           int64  `json:"revision"`
	StateID            string `json:"state_id"`
	EphemeralPublicKey string `json:"ephemeral_public_key"`
	Nonce              string `json:"nonce"`
	Ciphertext         string `json:"ciphertext"`
	Signature          string `json:"signature"`
}

// HostEntry is one latest-only cache entry served to a host.
type HostEntry struct {
	DeviceKey string        `json:"device_key"`
	HostID    string        `json:"host_id"`
	Revision  int64         `json:"revision"`
	StateID   string        `json:"state_id"`
	IssuedAt  time.Time     `json:"issued_at"`
	Envelope  StateEnvelope `json:"envelope"`
}

// Cache update modes.
const (
	CacheModeDelta    = "delta"
	CacheModeSnapshot = "snapshot"
)

// InviteRecord is the provider-published invite metadata. It never contains
// the raw token.
type InviteRecord struct {
	TokenHash string    `json:"token_hash"`
	ExpiresAt time.Time `json:"expires_at"`
}

// HostObservation is lighthouse-observed state-fetch activity. It contains no
// Nebula instance state or health payload.
type HostObservation struct {
	DeviceKey string    `json:"device_key"`
	HostID    string    `json:"host_id"`
	Revision  int64     `json:"revision"`
	SeenAt    time.Time `json:"seen_at"`
}

// CacheUpdate is the revisioned update published over a provider tunnel.
type CacheUpdate struct {
	Revision      int64             `json:"revision"`
	Mode          string            `json:"mode"`
	HostsPut      []HostEntry       `json:"hosts_put,omitempty"`
	HostsDelete   []string          `json:"hosts_delete,omitempty"`
	InvitesPut    []InviteRecord    `json:"invites_put,omitempty"`
	InvitesDelete []string          `json:"invites_delete,omitempty"`
	Observed      []HostObservation `json:"observed,omitempty"`
}

// StateResult is a lighthouse's answer to a state request.
type StateResult struct {
	OK    bool           `json:"ok"`
	Error *ErrorResponse `json:"error,omitempty"`
	Entry *HostEntry     `json:"entry,omitempty"`
}

// InviteAcceptance is encrypted to the per-invite X25519 public key before it
// leaves the host. The lighthouse never sees the plaintext.
type InviteAcceptance struct {
	APIVersion        string         `json:"api_version"`
	ProviderID        string         `json:"provider_id"`
	NetworkID         string         `json:"network_id"`
	Token             string         `json:"token"`
	Device            DeviceInfo     `json:"device"`
	NebulaPublicKey   string         `json:"nebula_public_key"`
	DevicePublicKey   string         `json:"device_public_key"`
	ProposedName      string         `json:"proposed_name,omitempty"`
	ProposedGroups    []string       `json:"proposed_groups,omitempty"`
	ExistingPrefixes  []string       `json:"existing_prefixes,omitempty"`
	ConflictingRoutes []string       `json:"conflicting_routes,omitempty"`
	ExposureHints     []ExposureHint `json:"exposure_hints,omitempty"`
}

// SealedBox is an ephemeral X25519 + HKDF-SHA256 + AES-256-GCM ciphertext.
type SealedBox struct {
	EphemeralPublicKey string `json:"ephemeral_public_key"`
	Nonce              string `json:"nonce"`
	Ciphertext         string `json:"ciphertext"`
}

// InviteRelayHeader tells the provider which invite key to use before it reads
// the opaque acceptance. The lighthouse already knows these values.
type InviteRelayHeader struct {
	APIVersion   string `json:"api_version"`
	ProviderID   string `json:"provider_id"`
	NetworkID    string `json:"network_id"`
	LighthouseID string `json:"lighthouse_id"`
	DeviceKey    string `json:"device_key"`
	InviteHash   string `json:"invite_hash"`
}

// EnrollmentResult is the provider's sealed answer to an invitation relay.
type EnrollmentResult struct {
	OK    bool           `json:"ok"`
	Error *ErrorResponse `json:"error,omitempty"`
	Entry *HostEntry     `json:"entry,omitempty"`
}

// EnrollmentReply is the host-facing relay response. Either Sealed holds an
// encrypted EnrollmentResult, or Error explains why the relay was refused.
type EnrollmentReply struct {
	Sealed *SealedBox     `json:"sealed,omitempty"`
	Error  *ErrorResponse `json:"error,omitempty"`
}

// Invite is the trust bootstrap payload. It is normally delivered in the URL
// fragment of an invite link.
type Invite struct {
	APIVersion              string `json:"api_version"`
	Token                   string `json:"token"`
	ProviderID              string `json:"provider_id"`
	ProviderName            string `json:"provider_name"`
	NetworkID               string `json:"network_id"`
	NetworkName             string `json:"network_name"`
	ControlPlaneFingerprint string `json:"control_plane_fingerprint"`
	// ControlPlanePublicKey is the provider's Ed25519 signing public key
	// (base64 raw) used to verify cached state.
	ControlPlanePublicKey string `json:"control_plane_public_key"`
	CAFingerprint         string `json:"ca_fingerprint"`
	// InviteEncryptionPublicKey is the fresh X25519 public key for this invite.
	InviteEncryptionPublicKey string             `json:"invite_encryption_public_key"`
	TransferEndpoints         []TransferEndpoint `json:"transfer_endpoints"`
	ProposedName              string             `json:"proposed_name,omitempty"`
	ProposedGroups            []string           `json:"proposed_groups,omitempty"`
	ExpiresAt                 time.Time          `json:"expires_at"`
	ExposureHints             []ExposureHint     `json:"exposure_hints,omitempty"`
}

// ExposureHint is advisory only. An agent records it but never applies it
// without a local owner action.
type ExposureHint struct {
	Service string   `json:"service"`
	Port    int      `json:"port"`
	Proto   string   `json:"proto"`
	Allow   []string `json:"allow,omitempty"`
}

// DeviceInfo describes the agent and the host it runs on.
type DeviceInfo struct {
	Name         string `json:"name"`
	OS           string `json:"os"`
	Arch         string `json:"arch"`
	AgentVersion string `json:"agent_version"`
}

// EnrollmentRequest redeems an invite. Only public keys are ever sent.
type EnrollmentRequest struct {
	APIVersion        string         `json:"api_version"`
	NetworkID         string         `json:"network_id"`
	Token             string         `json:"token"`
	Device            DeviceInfo     `json:"device"`
	NebulaPublicKey   string         `json:"nebula_public_key"`
	DevicePublicKey   string         `json:"device_public_key"`
	ProposedName      string         `json:"proposed_name,omitempty"`
	ProposedGroups    []string       `json:"proposed_groups,omitempty"`
	ExistingPrefixes  []string       `json:"existing_prefixes,omitempty"`
	ConflictingRoutes []string       `json:"conflicting_routes,omitempty"`
	ExposureHints     []ExposureHint `json:"exposure_hints,omitempty"`
}

// Membership is the network-scoped identity of one host.
type Membership struct {
	HostID          string    `json:"host_id"`
	DeviceID        string    `json:"device_id"`
	HostName        string    `json:"host_name"`
	OverlayIPs      []string  `json:"overlay_ips"`
	Groups          []string  `json:"groups"`
	CertPEM         string    `json:"cert_pem"`
	CABundlePEM     []string  `json:"ca_bundle_pem"`
	Blocklist       []string  `json:"blocklist"`
	CertFingerprint string    `json:"cert_fingerprint"`
	NotAfter        time.Time `json:"not_after"`
	NotBefore       time.Time `json:"not_before"`
}

// Lighthouse is a discovery node and transfer point for a network.
type Lighthouse struct {
	ID           string   `json:"id"`
	OverlayIPs   []string `json:"overlay_ips"`
	Underlay     string   `json:"underlay"`
	Groups       []string `json:"groups"`
	TransferPort int      `json:"transfer_port,omitempty"`
}

// State is the typed, revisioned network-scoped document returned to agents.
// It deliberately has no local fields such as paths, TUN devices, ports,
// firewall rules, DNS, unsafe routes or hooks.
type State struct {
	APIVersion              string             `json:"api_version"`
	ProviderID              string             `json:"provider_id"`
	ProviderName            string             `json:"provider_name"`
	NetworkID               string             `json:"network_id"`
	NetworkName             string             `json:"network_name"`
	ControlPlaneFingerprint string             `json:"control_plane_fingerprint"`
	ControlPlanePublicKey   string             `json:"control_plane_public_key"`
	AllowedCIDRs            []string           `json:"allowed_cidrs"`
	GroupsCatalog           []string           `json:"groups_catalog"`
	Membership              Membership         `json:"membership"`
	Lighthouses             []Lighthouse       `json:"lighthouses"`
	TransferEndpoints       []TransferEndpoint `json:"transfer_endpoints"`
	Hosts                   []string           `json:"hosts,omitempty"`
	Revision                int64              `json:"revision"`
}

// ExposureRule is the effective local rule reported to the owner.
type ExposureRule struct {
	Network string   `json:"network"`
	Service string   `json:"service"`
	Port    int      `json:"port"`
	Proto   string   `json:"proto"`
	Allow   []string `json:"allow,omitempty"`
}

// HostStatus is the provider's view of a host. It includes only the owning
// membership's exposure rules.
type HostStatus struct {
	HostID           string     `json:"host_id"`
	DeviceID         string     `json:"device_id"`
	Name             string     `json:"name"`
	NetworkID        string     `json:"network_id"`
	Groups           []string   `json:"groups"`
	OverlayIPs       []string   `json:"overlay_ips"`
	CertFingerprint  string     `json:"cert_fingerprint"`
	CertNotAfter     time.Time  `json:"cert_not_after"`
	RevokedAt        *time.Time `json:"revoked_at,omitempty"`
	LastSeen         time.Time  `json:"last_seen"`
	AppliedRevision  int64      `json:"applied_revision"`
	TransferEndpoint string     `json:"transfer_endpoint,omitempty"`
	Stale            bool       `json:"stale"`
}

// ErrorResponse is the uniform error envelope.
type ErrorResponse struct {
	Code             string `json:"code"`
	Message          string `json:"message"`
	SupportedVersion string `json:"supported_version,omitempty"`
}

// Error implements the error interface for typed API errors.
func (e ErrorResponse) Error() string { return e.Code + ": " + e.Message }

// ClaimRequest is sent by a provider to a lighthouse's claim endpoint.
type ClaimRequest struct {
	APIVersion              string   `json:"api_version"`
	Code                    string   `json:"code"`
	ProviderID              string   `json:"provider_id"`
	ProviderName            string   `json:"provider_name"`
	ControlPlaneFingerprint string   `json:"control_plane_fingerprint"`
	NetworkID               string   `json:"network_id"`
	NetworkName             string   `json:"network_name"`
	Groups                  []string `json:"groups,omitempty"`
}

// Claim phases.
const (
	ClaimStatusPending  = "pending"
	ClaimStatusApproved = "approved"
	ClaimStatusRejected = "rejected"
)

// ClaimResponse is returned when a claim request is accepted for review.
type ClaimResponse struct {
	Status                string            `json:"status"`
	ClaimID               string            `json:"claim_id"`
	LighthouseID          string            `json:"lighthouse_id"`
	LighthouseName        string            `json:"lighthouse_name"`
	LighthouseIdentityKey string            `json:"lighthouse_identity_key"`
	LighthouseNebulaKey   string            `json:"lighthouse_nebula_key"`
	TransferEndpoint      *TransferEndpoint `json:"transfer_endpoint,omitempty"`
	Underlay              string            `json:"underlay,omitempty"`
	UDPPort               int               `json:"udp_port,omitempty"`
	Message               string            `json:"message,omitempty"`
}

// LighthouseConfig is the typed provisioning payload. The lighthouse renders
// its own firewall; no provider-supplied firewall, paths, DNS or hooks are
// accepted.
type LighthouseConfig struct {
	APIVersion    string   `json:"api_version"`
	NetworkID     string   `json:"network_id"`
	NetworkName   string   `json:"network_name"`
	ProviderID    string   `json:"provider_id"`
	ProviderName  string   `json:"provider_name"`
	GroupsCatalog []string `json:"groups_catalog"`
	Groups        []string `json:"groups"`
	OverlayIPs    []string `json:"overlay_ips"`
	Underlay      string   `json:"underlay"`
	ListenPort    int      `json:"listen_port"`
	CACertPEM     []string `json:"ca_cert_pem"`
	Blocklist     []string `json:"blocklist"`
	CertPEM       string   `json:"cert_pem"`
	// Lighthouses is the static host map, including this lighthouse.
	Lighthouses []Lighthouse       `json:"lighthouses"`
	Endpoints   []TransferEndpoint `json:"transfer_endpoints,omitempty"`
}

// ProvisionResult is the lighthouse's answer to a provisioning message.
type ProvisionResult struct {
	OK      bool   `json:"ok"`
	Message string `json:"message,omitempty"`
	// Underlay and UDPPort let the provider refresh its registration when the
	// lighthouse's public address or port changes.
	Underlay string `json:"underlay,omitempty"`
	UDPPort  int    `json:"udp_port,omitempty"`
}

// Tunnel control message types.
const (
	TunnelControlProvision = "provision"
	TunnelControlRevoke    = "revoke"
	TunnelControlUpdate    = "cache_update"
	TunnelControlObserve   = "host_observed"
)

// HeaderTunnelNetwork identifies the network binding a provider tunnel serves.
// HTTP/2 CONNECT requests cannot carry a query string, so the selector travels
// in a request header.
const HeaderTunnelNetwork = "X-Friendsnet-Network"

// TunnelControl wraps a control message carried inside the provider tunnel.
type TunnelControl struct {
	Type      string            `json:"type"`
	Provision *LighthouseConfig `json:"provision,omitempty"`
	Revoke    *TunnelRevoke     `json:"revoke,omitempty"`
	Update    *CacheUpdate      `json:"cache_update,omitempty"`
	Observed  []HostObservation `json:"observed,omitempty"`
}

// TunnelRevoke asks the lighthouse to close this provider association.
type TunnelRevoke struct {
	Reason string `json:"reason,omitempty"`
}

// APIError builds an ErrorResponse.
func APIError(code, message string) ErrorResponse {
	return ErrorResponse{Code: code, Message: message}
}

// Incompatible builds the standard incompatible-version error.
func Incompatible(version string) ErrorResponse {
	return ErrorResponse{
		Code:             CodeIncompatibleVersion,
		Message:          fmt.Sprintf("unsupported API version %q; this provider supports %s", version, Version),
		SupportedVersion: Version,
	}
}

// DecodeStrict decodes one JSON value, rejecting unknown fields and trailing
// data.
func DecodeStrict(r io.Reader, v any) error {
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			return fmt.Errorf("unexpected trailing JSON value")
		}
		return err
	}
	return nil
}

// DecodeStrictBytes decodes one JSON value from b with strict field handling.
func DecodeStrictBytes(b []byte, v any) error {
	return DecodeStrict(bytes.NewReader(b), v)
}

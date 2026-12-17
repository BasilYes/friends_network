package provider

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/basilyes/friends_network/internal/apiv1"
	"github.com/basilyes/friends_network/internal/db"
)

// ErrNotFound is returned when a record does not exist.
var ErrNotFound = errors.New("not found")

// Store is the provider's SQLite store.
type Store struct {
	db   *sql.DB
	path string
}

// ProviderRecord is the singleton provider identity.
type ProviderRecord struct {
	ID                      string
	Name                    string
	ControlPlaneCertPEM     string
	ControlPlaneKeyEnc      []byte
	ControlPlaneFingerprint string
	AdminPasswordHash       string
	AdminTOTPSecret         string
	CreatedAt               time.Time
}

// Network is one overlay network owned by the provider.
type Network struct {
	ID         string
	ProviderID string
	Name       string
	PrefixV4   string
	PrefixV6   string
	Groups     []string
	Revision   int64
	CreatedAt  time.Time
}

// CARecord is a stored certificate authority.
type CARecord struct {
	ID            string
	NetworkID     string
	Name          string
	CertPEM       string
	KeyEnc        []byte
	Fingerprint   string
	NotBefore     time.Time
	NotAfter      time.Time
	PredecessorID string
	Status        string
	CreatedAt     time.Time
}

// CA statuses.
const (
	CAStatusActive      = "active"
	CAStatusPredecessor = "predecessor"
	CAStatusSuccessor   = "successor"
	CAStatusRetired     = "retired"
)

// Device is an agent identity, deduplicated by API public key.
type Device struct {
	ID           string
	ProviderID   string
	APIPubKey    string
	Name         string
	OS           string
	Arch         string
	AgentVersion string
	CreatedAt    time.Time
	LastSeen     time.Time
}

// Host is a membership of a device in a network.
type Host struct {
	ID              string
	NetworkID       string
	DeviceID        string
	Name            string
	NebulaPubKey    string
	CertPEM         string
	CertFingerprint string
	Groups          []string
	Addresses       []string
	CAID            string
	RevokedAt       *time.Time
	CertNotBefore   time.Time
	CertNotAfter    time.Time
	AppliedRevision int64
	// HealthJSON is a legacy column retained for migration compatibility. The
	// provider no longer accepts or stores host health payloads.
	HealthJSON       string
	LastSeen         time.Time
	TransferEndpoint string
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// LighthouseRecord is a claimed lighthouse.
type LighthouseRecord struct {
	// ID is the provider-local registration key. InstanceID is the stable
	// lighthouse instance identifier and is the identity used on the wire:
	// transfer endpoints, host state, and host-authentication audiences.
	ID              string
	InstanceID      string
	NetworkID       string
	ProviderID      string
	IdentityPubKey  string
	TLSPin          string
	TunnelAddress   string
	TransferPort    int
	TransferAddress string
	UnderlayAddress string
	UDPPort         int
	NebulaPubKey    string
	CertPEM         string
	NebulaIP        string
	NebulaIPs       []string
	Groups          []string
	Status          string
	LastSeen        time.Time
	CreatedAt       time.Time
}

// OverlayIPs returns every assigned overlay address, falling back to the
// legacy single address field for records written before addresses_json.
func (l LighthouseRecord) OverlayIPs() []string {
	if len(l.NebulaIPs) > 0 {
		return l.NebulaIPs
	}
	if l.NebulaIP != "" {
		return []string{l.NebulaIP}
	}
	return nil
}

// Invite is a hashed, single-use invitation. EncryptedPrivateKey is the
// per-invite X25519 private key, encrypted with the provider master key;
// EncryptionPublicKey is the matching raw public key in base64.
type Invite struct {
	ID                  string
	NetworkID           string
	TokenHash           string
	ExpiresAt           time.Time
	ProposedName        string
	ProposedGroups      []string
	UsedAt              *time.Time
	UsedByHostID        string
	RevokedAt           *time.Time
	EncryptedPrivateKey []byte
	EncryptionPublicKey string
	LighthouseID        string
	CreatedAt           time.Time
}

// Audit is one audit-log record.
type Audit struct {
	ID      int64
	Actor   string
	Action  string
	Target  string
	At      time.Time
	Details map[string]any
}

// OpenStore opens and migrates the provider database.
func OpenStore(ctx context.Context, path string) (*Store, error) {
	d, err := db.Open(path)
	if err != nil {
		return nil, err
	}
	if err := db.Migrate(ctx, d, migrations); err != nil {
		d.Close()
		return nil, err
	}
	return &Store{db: d, path: path}, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// DB exposes the underlying database for backup and tests.
func (s *Store) DB() *sql.DB { return s.db }

// Migrate runs pending migrations. It is used by restore and tests.
func (s *Store) Migrate(ctx context.Context) error { return db.Migrate(ctx, s.db, migrations) }

// Migrations returns the provider schema migrations.
func Migrations() []db.Migration { return migrations }

func unix(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.Unix()
}

func fromUnix(v int64) time.Time {
	if v == 0 {
		return time.Time{}
	}
	return time.Unix(v, 0).UTC()
}

func ptrTime(v sql.NullInt64) *time.Time {
	if !v.Valid || v.Int64 == 0 {
		return nil
	}
	t := time.Unix(v.Int64, 0).UTC()
	return &t
}

func jsonList(v []string) string {
	if v == nil {
		v = []string{}
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func parseList(s string) []string {
	var v []string
	if s == "" {
		return nil
	}
	_ = json.Unmarshal([]byte(s), &v)
	return v
}

// SaveProvider inserts the singleton provider record.
func (s *Store) SaveProvider(ctx context.Context, p ProviderRecord) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO providers(id,name,control_plane_cert_pem,control_plane_key_enc,
		control_plane_fingerprint,admin_password_hash,admin_totp_secret,created_at)
		VALUES(?,?,?,?,?,?,?,?)`,
		p.ID, p.Name, p.ControlPlaneCertPEM, p.ControlPlaneKeyEnc, p.ControlPlaneFingerprint,
		p.AdminPasswordHash, p.AdminTOTPSecret, unix(p.CreatedAt))
	return err
}

// GetProvider returns the singleton provider.
func (s *Store) GetProvider(ctx context.Context) (*ProviderRecord, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id,name,control_plane_cert_pem,control_plane_key_enc,
		control_plane_fingerprint,admin_password_hash,admin_totp_secret,created_at FROM providers LIMIT 1`)
	var p ProviderRecord
	var created int64
	if err := row.Scan(&p.ID, &p.Name, &p.ControlPlaneCertPEM, &p.ControlPlaneKeyEnc, &p.ControlPlaneFingerprint,
		&p.AdminPasswordHash, &p.AdminTOTPSecret, &created); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	p.CreatedAt = fromUnix(created)
	return &p, nil
}

// CreateNetwork inserts a network.
func (s *Store) CreateNetwork(ctx context.Context, n Network) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO networks(id,provider_id,name,prefix_v4,prefix_v6,groups_json,revision,created_at)
		VALUES(?,?,?,?,?,?,?,?)`, n.ID, n.ProviderID, n.Name, n.PrefixV4, n.PrefixV6, jsonList(n.Groups), n.Revision, unix(n.CreatedAt))
	return err
}

func scanNetwork(row interface{ Scan(...any) error }) (*Network, error) {
	var n Network
	var groups string
	var created int64
	if err := row.Scan(&n.ID, &n.ProviderID, &n.Name, &n.PrefixV4, &n.PrefixV6, &groups, &n.Revision, &created); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	n.Groups = parseList(groups)
	n.CreatedAt = fromUnix(created)
	return &n, nil
}

// GetNetwork returns a network by ID.
func (s *Store) GetNetwork(ctx context.Context, id string) (*Network, error) {
	return scanNetwork(s.db.QueryRowContext(ctx, `SELECT id,provider_id,name,prefix_v4,prefix_v6,groups_json,revision,created_at FROM networks WHERE id=?`, id))
}

// GetNetworkByName returns a network by name.
func (s *Store) GetNetworkByName(ctx context.Context, name string) (*Network, error) {
	return scanNetwork(s.db.QueryRowContext(ctx, `SELECT id,provider_id,name,prefix_v4,prefix_v6,groups_json,revision,created_at FROM networks WHERE name=?`, name))
}

// ListNetworks returns all networks ordered by name.
func (s *Store) ListNetworks(ctx context.Context) ([]Network, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,provider_id,name,prefix_v4,prefix_v6,groups_json,revision,created_at FROM networks ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Network
	for rows.Next() {
		n, err := scanNetwork(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *n)
	}
	return out, rows.Err()
}

// DeleteNetwork deletes a network with no hosts, removing its dependent
// lighthouses, invites, and CAs first so foreign keys do not block the delete.
func (s *Store) DeleteNetwork(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var n int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM hosts WHERE network_id=?`, id).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return fmt.Errorf("network has %d active hosts", n)
	}
	dependents := []string{
		`DELETE FROM transfer_endpoints WHERE lighthouse_id IN (SELECT id FROM lighthouses WHERE network_id=?)`,
		`DELETE FROM lighthouses WHERE network_id=?`,
		`DELETE FROM invites WHERE network_id=?`,
		`DELETE FROM cas WHERE network_id=?`,
	}
	for _, q := range dependents {
		if _, err := tx.ExecContext(ctx, q, id); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM networks WHERE id=?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// BumpRevision increments a network revision and returns the new value.
func (s *Store) BumpRevision(ctx context.Context, networkID string) (int64, error) {
	if _, err := s.db.ExecContext(ctx, `UPDATE networks SET revision=revision+1 WHERE id=?`, networkID); err != nil {
		return 0, err
	}
	var rev int64
	if err := s.db.QueryRowContext(ctx, `SELECT revision FROM networks WHERE id=?`, networkID).Scan(&rev); err != nil {
		return 0, err
	}
	return rev, nil
}

// CreateCA inserts a CA record.
func (s *Store) CreateCA(ctx context.Context, ca CARecord) error {
	var pred any
	if ca.PredecessorID != "" {
		pred = ca.PredecessorID
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO cas(id,network_id,name,cert_pem,key_enc,fingerprint,not_before,not_after,predecessor_id,status,created_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?)`, ca.ID, ca.NetworkID, ca.Name, ca.CertPEM, ca.KeyEnc, ca.Fingerprint,
		unix(ca.NotBefore), unix(ca.NotAfter), pred, ca.Status, unix(ca.CreatedAt))
	return err
}

func scanCA(row interface{ Scan(...any) error }) (*CARecord, error) {
	var c CARecord
	var nb, na, created int64
	if err := row.Scan(&c.ID, &c.NetworkID, &c.Name, &c.CertPEM, &c.KeyEnc, &c.Fingerprint, &nb, &na, &c.PredecessorID, &c.Status, &created); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	c.NotBefore, c.NotAfter, c.CreatedAt = fromUnix(nb), fromUnix(na), fromUnix(created)
	return &c, nil
}

const caCols = `id,network_id,name,cert_pem,key_enc,fingerprint,not_before,not_after,COALESCE(predecessor_id,''),status,created_at`

// GetCA returns a CA by ID.
func (s *Store) GetCA(ctx context.Context, id string) (*CARecord, error) {
	return scanCA(s.db.QueryRowContext(ctx, `SELECT `+caCols+` FROM cas WHERE id=?`, id))
}

// GetActiveCA returns the signing CA for a network.
func (s *Store) GetActiveCA(ctx context.Context, networkID string) (*CARecord, error) {
	return scanCA(s.db.QueryRowContext(ctx, `SELECT `+caCols+` FROM cas WHERE network_id=? AND status=? ORDER BY created_at DESC LIMIT 1`,
		networkID, CAStatusActive))
}

// GetTrustBundle returns the active and predecessor CA PEM blocks.
func (s *Store) GetTrustBundle(ctx context.Context, networkID string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT cert_pem FROM cas WHERE network_id=? AND status IN (?,?) ORDER BY created_at`,
		networkID, CAStatusActive, CAStatusPredecessor)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var pem string
		if err := rows.Scan(&pem); err != nil {
			return nil, err
		}
		out = append(out, pem)
	}
	return out, rows.Err()
}

// ListBlocklist returns revoked certificate fingerprints for a network.
func (s *Store) ListBlocklist(ctx context.Context, networkID string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT cert_fingerprint FROM hosts WHERE network_id=? AND revoked_at IS NOT NULL ORDER BY cert_fingerprint`, networkID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var fp string
		if err := rows.Scan(&fp); err != nil {
			return nil, err
		}
		out = append(out, fp)
	}
	return out, rows.Err()
}

// GetHostByDevice returns a device's host in a network.
func (s *Store) GetHostByDevice(ctx context.Context, networkID, deviceID string) (*Host, error) {
	return scanHost(s.db.QueryRowContext(ctx, `SELECT `+hostCols+` FROM hosts WHERE network_id=? AND device_id=?`, networkID, deviceID))
}

// ListCAs returns every CA for a network.
func (s *Store) ListCAs(ctx context.Context, networkID string) ([]CARecord, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+caCols+` FROM cas WHERE network_id=? ORDER BY created_at`, networkID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CARecord
	for rows.Next() {
		c, err := scanCA(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	return out, rows.Err()
}

// SetCAStatus updates a CA status.
func (s *Store) SetCAStatus(ctx context.Context, id, status string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE cas SET status=? WHERE id=?`, status, id)
	return err
}

// CountHostsByCA counts hosts whose live certificate is signed by caID.
func (s *Store) CountHostsByCA(ctx context.Context, caID string) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM hosts WHERE ca_id=? AND revoked_at IS NULL`, caID).Scan(&n)
	return n, err
}

// UpsertDevice inserts or updates a device by (provider, api key).
func (s *Store) UpsertDevice(ctx context.Context, d Device) (*Device, error) {
	existing, err := s.GetDeviceByKey(ctx, d.ProviderID, d.APIPubKey)
	if err == nil {
		_, err = s.db.ExecContext(ctx, `UPDATE devices SET name=?,os=?,arch=?,agent_version=?,last_seen=? WHERE id=?`,
			d.Name, d.OS, d.Arch, d.AgentVersion, unix(d.LastSeen), existing.ID)
		if err != nil {
			return nil, err
		}
		existing.Name, existing.OS, existing.Arch, existing.AgentVersion, existing.LastSeen = d.Name, d.OS, d.Arch, d.AgentVersion, d.LastSeen
		return existing, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO devices(id,provider_id,api_pubkey,name,os,arch,agent_version,created_at,last_seen)
		VALUES(?,?,?,?,?,?,?,?,?)`, d.ID, d.ProviderID, d.APIPubKey, d.Name, d.OS, d.Arch, d.AgentVersion, unix(d.CreatedAt), unix(d.LastSeen))
	if err != nil {
		return nil, err
	}
	return &d, nil
}

// GetDeviceByID returns a device by ID.
func (s *Store) GetDeviceByID(ctx context.Context, id string) (*Device, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id,provider_id,api_pubkey,name,os,arch,agent_version,created_at,last_seen FROM devices WHERE id=?`, id)
	var d Device
	var created, seen int64
	if err := row.Scan(&d.ID, &d.ProviderID, &d.APIPubKey, &d.Name, &d.OS, &d.Arch, &d.AgentVersion, &created, &seen); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	d.CreatedAt, d.LastSeen = fromUnix(created), fromUnix(seen)
	return &d, nil
}

// GetDeviceByKey returns a device by provider and API public key.
func (s *Store) GetDeviceByKey(ctx context.Context, providerID, key string) (*Device, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id,provider_id,api_pubkey,name,os,arch,agent_version,created_at,last_seen FROM devices WHERE provider_id=? AND api_pubkey=?`, providerID, key)
	var d Device
	var created, seen int64
	if err := row.Scan(&d.ID, &d.ProviderID, &d.APIPubKey, &d.Name, &d.OS, &d.Arch, &d.AgentVersion, &created, &seen); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	d.CreatedAt, d.LastSeen = fromUnix(created), fromUnix(seen)
	return &d, nil
}

// CreateHost inserts a host.
func (s *Store) CreateHost(ctx context.Context, h Host) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO hosts(id,network_id,device_id,name,nebula_pubkey,cert_pem,cert_fingerprint,
		groups_json,addresses_json,ca_id,revoked_at,cert_not_before,cert_not_after,applied_revision,health_json,last_seen,transfer_endpoint,created_at,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		h.ID, h.NetworkID, h.DeviceID, h.Name, h.NebulaPubKey, h.CertPEM, h.CertFingerprint, jsonList(h.Groups), jsonList(h.Addresses),
		h.CAID, nil, unix(h.CertNotBefore), unix(h.CertNotAfter), h.AppliedRevision, h.HealthJSON, unix(h.LastSeen), h.TransferEndpoint, unix(h.CreatedAt), unix(h.UpdatedAt))
	return err
}

const hostCols = `id,network_id,device_id,name,nebula_pubkey,cert_pem,cert_fingerprint,groups_json,addresses_json,ca_id,
	revoked_at,cert_not_before,cert_not_after,applied_revision,COALESCE(health_json,'{}'),last_seen,transfer_endpoint,created_at,updated_at`

func scanHost(row interface{ Scan(...any) error }) (*Host, error) {
	var h Host
	var groups, addrs string
	var revoked sql.NullInt64
	var nb, na, seen, created, updated int64
	if err := row.Scan(&h.ID, &h.NetworkID, &h.DeviceID, &h.Name, &h.NebulaPubKey, &h.CertPEM, &h.CertFingerprint,
		&groups, &addrs, &h.CAID, &revoked, &nb, &na, &h.AppliedRevision, &h.HealthJSON, &seen, &h.TransferEndpoint, &created, &updated); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	h.Groups, h.Addresses = parseList(groups), parseList(addrs)
	h.RevokedAt = ptrTime(revoked)
	h.CertNotBefore, h.CertNotAfter = fromUnix(nb), fromUnix(na)
	h.LastSeen, h.CreatedAt, h.UpdatedAt = fromUnix(seen), fromUnix(created), fromUnix(updated)
	return &h, nil
}

// GetHost returns a host by ID.
func (s *Store) GetHost(ctx context.Context, id string) (*Host, error) {
	return scanHost(s.db.QueryRowContext(ctx, `SELECT `+hostCols+` FROM hosts WHERE id=?`, id))
}

// GetHostByName returns a host in a network by name.
func (s *Store) GetHostByName(ctx context.Context, networkID, name string) (*Host, error) {
	return scanHost(s.db.QueryRowContext(ctx, `SELECT `+hostCols+` FROM hosts WHERE network_id=? AND name=?`, networkID, name))
}

// ListHosts returns hosts, optionally filtered by network ("" = all).
func (s *Store) ListHosts(ctx context.Context, networkID string) ([]Host, error) {
	q := `SELECT ` + hostCols + ` FROM hosts`
	var args []any
	if networkID != "" {
		q += ` WHERE network_id=?`
		args = append(args, networkID)
	}
	q += ` ORDER BY name`
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Host
	for rows.Next() {
		h, err := scanHost(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *h)
	}
	return out, rows.Err()
}

// UpdateHostCert replaces a host's certificate and identity.
func (s *Store) UpdateHostCert(ctx context.Context, hostID, certPEM, fingerprint, caID string, groups, addresses []string, nb, na time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE hosts SET cert_pem=?,cert_fingerprint=?,ca_id=?,groups_json=?,addresses_json=?,
		cert_not_before=?,cert_not_after=?,updated_at=? WHERE id=?`,
		certPEM, fingerprint, caID, jsonList(groups), jsonList(addresses), unix(nb), unix(na), time.Now().Unix(), hostID)
	return err
}

// RevokeHost marks a host revoked.
func (s *Store) RevokeHost(ctx context.Context, hostID string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE hosts SET revoked_at=?,updated_at=? WHERE id=?`, time.Now().Unix(), time.Now().Unix(), hostID)
	return err
}

// CreateLighthouse inserts a lighthouse record.
func (s *Store) CreateLighthouse(ctx context.Context, l LighthouseRecord) error {
	ips := l.OverlayIPs()
	if l.InstanceID == "" {
		l.InstanceID = l.ID
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO lighthouses(id,instance_id,network_id,provider_id,identity_pubkey,tls_pin,tunnel_address,transfer_port,transfer_address,
		underlay_address,udp_port,nebula_pubkey,cert_pem,nebula_ip,addresses_json,groups_json,status,last_seen,created_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, l.ID, l.InstanceID, l.NetworkID, l.ProviderID, l.IdentityPubKey, l.TLSPin, l.TunnelAddress, l.TransferPort,
		l.TransferAddress, l.UnderlayAddress, l.UDPPort, l.NebulaPubKey, l.CertPEM, firstIP(ips), jsonList(ips), jsonList(l.Groups), l.Status, unix(l.LastSeen), unix(l.CreatedAt))
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO transfer_endpoints(lighthouse_id,address,priority) VALUES(?,?,0)`, l.ID, l.TransferAddress)
	return err
}

const lhCols = `id,instance_id,network_id,provider_id,identity_pubkey,tls_pin,tunnel_address,transfer_port,transfer_address,underlay_address,udp_port,
	nebula_pubkey,cert_pem,nebula_ip,addresses_json,groups_json,status,last_seen,created_at`

func scanLighthouse(row interface{ Scan(...any) error }) (*LighthouseRecord, error) {
	var l LighthouseRecord
	var groups, addresses string
	var seen, created int64
	if err := row.Scan(&l.ID, &l.InstanceID, &l.NetworkID, &l.ProviderID, &l.IdentityPubKey, &l.TLSPin, &l.TunnelAddress, &l.TransferPort, &l.TransferAddress,
		&l.UnderlayAddress, &l.UDPPort, &l.NebulaPubKey, &l.CertPEM, &l.NebulaIP, &addresses, &groups, &l.Status, &seen, &created); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if l.InstanceID == "" {
		l.InstanceID = l.ID
	}
	l.NebulaIPs = parseList(addresses)
	if len(l.NebulaIPs) == 0 && l.NebulaIP != "" {
		l.NebulaIPs = []string{l.NebulaIP}
	}
	l.Groups = parseList(groups)
	l.LastSeen, l.CreatedAt = fromUnix(seen), fromUnix(created)
	return &l, nil
}

// GetLighthouse returns a lighthouse by ID.
func (s *Store) GetLighthouse(ctx context.Context, id string) (*LighthouseRecord, error) {
	return scanLighthouse(s.db.QueryRowContext(ctx, `SELECT `+lhCols+` FROM lighthouses WHERE id=?`, id))
}

// ListLighthouses returns lighthouses, optionally scoped to a network.
func (s *Store) ListLighthouses(ctx context.Context, networkID string) ([]LighthouseRecord, error) {
	q := `SELECT ` + lhCols + ` FROM lighthouses`
	var args []any
	if networkID != "" {
		q += ` WHERE network_id=?`
		args = append(args, networkID)
	}
	q += ` ORDER BY transfer_port`
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []LighthouseRecord
	for rows.Next() {
		l, err := scanLighthouse(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *l)
	}
	return out, rows.Err()
}

// UpdateLighthouseCert records the signed Nebula identity and all assigned
// overlay addresses.
func (s *Store) UpdateLighthouseCert(ctx context.Context, id, certPEM string, nebulaIPs []string, groups []string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE lighthouses SET cert_pem=?,nebula_ip=?,addresses_json=?,groups_json=?,status='ready',last_seen=? WHERE id=?`,
		certPEM, firstIP(nebulaIPs), jsonList(nebulaIPs), jsonList(groups), time.Now().Unix(), id)
	return err
}

// UpdateLighthouseUnderlay records a changed public Nebula underlay. It reports
// whether anything changed.
func (s *Store) UpdateLighthouseUnderlay(ctx context.Context, id, underlay string, udpPort int) (bool, error) {
	var oldUnderlay string
	var oldUDP int
	err := s.db.QueryRowContext(ctx, `SELECT underlay_address,udp_port FROM lighthouses WHERE id=?`, id).Scan(&oldUnderlay, &oldUDP)
	if err != nil {
		return false, err
	}
	if oldUnderlay == underlay && oldUDP == udpPort {
		return false, nil
	}
	_, err = s.db.ExecContext(ctx, `UPDATE lighthouses SET underlay_address=?,udp_port=?,last_seen=? WHERE id=?`,
		underlay, udpPort, time.Now().Unix(), id)
	return err == nil, err
}

// SetLighthouseStatus updates status and last seen.
func (s *Store) SetLighthouseStatus(ctx context.Context, id, status string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE lighthouses SET status=?,last_seen=? WHERE id=?`, status, time.Now().Unix(), id)
	return err
}

// DeleteLighthouse removes a lighthouse and its endpoints.
func (s *Store) DeleteLighthouse(ctx context.Context, id string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM transfer_endpoints WHERE lighthouse_id=?`, id); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM lighthouses WHERE id=?`, id)
	return err
}

// TransferEndpoints returns the advertised endpoints for a network.
func (s *Store) TransferEndpoints(ctx context.Context, networkID string) ([]apiv1.TransferEndpoint, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT l.instance_id,te.address,COALESCE(l.underlay_address,'') FROM transfer_endpoints te
		JOIN lighthouses l ON l.id=te.lighthouse_id WHERE l.network_id=? ORDER BY te.priority, l.transfer_port`, networkID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []apiv1.TransferEndpoint
	for rows.Next() {
		var e apiv1.TransferEndpoint
		if err := rows.Scan(&e.LighthouseID, &e.Address, &e.NebulaUnderlay); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// CreateInvite inserts an invite.
func (s *Store) CreateInvite(ctx context.Context, i Invite) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO invites(id,network_id,token_hash,expires_at,proposed_name,proposed_groups_json,created_at,enc_priv_key,enc_pub_key,lighthouse_id)
		VALUES(?,?,?,?,?,?,?,?,?,?)`, i.ID, i.NetworkID, i.TokenHash, unix(i.ExpiresAt), i.ProposedName, jsonList(i.ProposedGroups), unix(i.CreatedAt),
		i.EncryptedPrivateKey, i.EncryptionPublicKey, i.LighthouseID)
	return err
}

const inviteCols = `id,network_id,token_hash,expires_at,proposed_name,proposed_groups_json,used_at,COALESCE(used_by_host_id,''),revoked_at,created_at,
	COALESCE(enc_priv_key,X''),COALESCE(enc_pub_key,''),COALESCE(lighthouse_id,'')`

func scanInvite(row interface{ Scan(...any) error }) (*Invite, error) {
	var i Invite
	var groups string
	var used, revoked sql.NullInt64
	var exp, created int64
	if err := row.Scan(&i.ID, &i.NetworkID, &i.TokenHash, &exp, &i.ProposedName, &groups, &used, &i.UsedByHostID, &revoked, &created,
		&i.EncryptedPrivateKey, &i.EncryptionPublicKey, &i.LighthouseID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	i.ProposedGroups = parseList(groups)
	i.ExpiresAt, i.CreatedAt = fromUnix(exp), fromUnix(created)
	i.UsedAt, i.RevokedAt = ptrTime(used), ptrTime(revoked)
	return &i, nil
}

// ListUsableInvites returns unexpired, unused, unrevoked invites for a
// lighthouse. An empty lighthouseID returns invites for every lighthouse.
func (s *Store) ListUsableInvites(ctx context.Context, networkID, lighthouseID string) ([]Invite, error) {
	q := `SELECT ` + inviteCols + ` FROM invites WHERE network_id=? AND used_at IS NULL AND revoked_at IS NULL AND expires_at>?`
	args := []any{networkID, time.Now().Unix()}
	if lighthouseID != "" {
		q += ` AND lighthouse_id=?`
		args = append(args, lighthouseID)
	}
	q += ` ORDER BY created_at`
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Invite
	for rows.Next() {
		i, err := scanInvite(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *i)
	}
	return out, rows.Err()
}

// ClearInviteKey discards the per-invite decryption key.
func (s *Store) ClearInviteKey(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE invites SET enc_priv_key=NULL,enc_pub_key='' WHERE id=?`, id)
	return err
}

// ClearExpiredInviteKeys discards keys for terminal invites in a network:
// consumed, revoked, or expired. It reports whether anything changed.
func (s *Store) ClearExpiredInviteKeys(ctx context.Context, networkID string, now time.Time) (bool, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE invites SET enc_priv_key=NULL,enc_pub_key=''
		WHERE network_id=? AND (used_at IS NOT NULL OR revoked_at IS NOT NULL OR expires_at<=?)
		AND enc_priv_key IS NOT NULL`, networkID, now.Unix())
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// UpdateHostObservation records lighthouse-observed activity. It never stores
// host health details.
func (s *Store) UpdateHostObservation(ctx context.Context, hostID string, revision int64, endpoint string, seen time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE hosts SET applied_revision=?,transfer_endpoint=CASE WHEN ?='' THEN transfer_endpoint ELSE ? END,last_seen=?,updated_at=? WHERE id=?`,
		revision, endpoint, endpoint, unix(seen), time.Now().Unix(), hostID)
	return err
}

// GetInviteByID returns an invite by ID.
func (s *Store) GetInviteByID(ctx context.Context, id string) (*Invite, error) {
	return scanInvite(s.db.QueryRowContext(ctx, `SELECT `+inviteCols+` FROM invites WHERE id=?`, id))
}

// GetInviteByHash returns an invite by token hash.
func (s *Store) GetInviteByHash(ctx context.Context, hash string) (*Invite, error) {
	return scanInvite(s.db.QueryRowContext(ctx, `SELECT `+inviteCols+` FROM invites WHERE token_hash=?`, hash))
}

// ListInvites returns invites for a network.
func (s *Store) ListInvites(ctx context.Context, networkID string) ([]Invite, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+inviteCols+` FROM invites WHERE network_id=? ORDER BY created_at DESC`, networkID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Invite
	for rows.Next() {
		i, err := scanInvite(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *i)
	}
	return out, rows.Err()
}

// ListAllInvites returns every invite across all networks, newest first. The
// console's invite listing is global; ListInvites requires a network.
func (s *Store) ListAllInvites(ctx context.Context) ([]Invite, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+inviteCols+` FROM invites ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Invite
	for rows.Next() {
		i, err := scanInvite(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *i)
	}
	return out, rows.Err()
}

// MarkInviteUsed atomically consumes an invite. It returns false when the
// invite was concurrently used or revoked.
func (s *Store) MarkInviteUsed(ctx context.Context, id, hostID string) (bool, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE invites SET used_at=?,used_by_host_id=? WHERE id=? AND used_at IS NULL AND revoked_at IS NULL`,
		time.Now().Unix(), hostID, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// RevokeInvite revokes an unused invite.
func (s *Store) RevokeInvite(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE invites SET revoked_at=? WHERE id=? AND used_at IS NULL`, time.Now().Unix(), id)
	return err
}

// Audit appends an audit record.
func (s *Store) Audit(ctx context.Context, actor, action, target string, details map[string]any) error {
	b, _ := json.Marshal(details)
	_, err := s.db.ExecContext(ctx, `INSERT INTO audit(actor,action,target,at,details_json) VALUES(?,?,?,?,?)`,
		actor, action, target, time.Now().Unix(), string(b))
	return err
}

// ListAudit returns the most recent audit records.
func (s *Store) ListAudit(ctx context.Context, limit int) ([]Audit, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id,actor,action,target,at,details_json FROM audit ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Audit
	for rows.Next() {
		var a Audit
		var at int64
		var details string
		if err := rows.Scan(&a.ID, &a.Actor, &a.Action, &a.Target, &at, &details); err != nil {
			return nil, err
		}
		a.At = fromUnix(at)
		_ = json.Unmarshal([]byte(details), &a.Details)
		out = append(out, a)
	}
	return out, rows.Err()
}

// Session is a server-side admin session.
type Session struct {
	ID         string
	ProviderID string
	CreatedAt  time.Time
	ExpiresAt  time.Time
	RevokedAt  *time.Time
}

// CreateSession inserts a session.
func (s *Store) CreateSession(ctx context.Context, sess Session) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO sessions(id,provider_id,created_at,expires_at) VALUES(?,?,?,?)`,
		sess.ID, sess.ProviderID, unix(sess.CreatedAt), unix(sess.ExpiresAt))
	return err
}

// GetSession returns a live session.
func (s *Store) GetSession(ctx context.Context, id string) (*Session, error) {
	var sess Session
	var created, exp int64
	var revoked sql.NullInt64
	err := s.db.QueryRowContext(ctx, `SELECT id,provider_id,created_at,expires_at,revoked_at FROM sessions WHERE id=?`, id).
		Scan(&sess.ID, &sess.ProviderID, &created, &exp, &revoked)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	sess.CreatedAt, sess.ExpiresAt, sess.RevokedAt = fromUnix(created), fromUnix(exp), ptrTime(revoked)
	if sess.RevokedAt != nil || time.Now().After(sess.ExpiresAt) {
		return nil, ErrNotFound
	}
	return &sess, nil
}

// RevokeSession revokes a session.
func (s *Store) RevokeSession(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE sessions SET revoked_at=? WHERE id=?`, time.Now().Unix(), id)
	return err
}

// ListSessions returns every session row for the provider, including
// expired and revoked ones. Callers decide what "live" means.
func (s *Store) ListSessions(ctx context.Context) ([]Session, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,provider_id,created_at,expires_at,revoked_at FROM sessions ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Session
	for rows.Next() {
		var sess Session
		var created, exp int64
		var revoked sql.NullInt64
		if err := rows.Scan(&sess.ID, &sess.ProviderID, &created, &exp, &revoked); err != nil {
			return nil, err
		}
		sess.CreatedAt, sess.ExpiresAt, sess.RevokedAt = fromUnix(created), fromUnix(exp), ptrTime(revoked)
		out = append(out, sess)
	}
	return out, rows.Err()
}

// UpdateProviderControlPlane replaces the provider control-plane identity.
func (s *Store) UpdateProviderControlPlane(ctx context.Context, id, certPEM string, keyEnc []byte, fingerprint string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE providers SET control_plane_cert_pem=?,control_plane_key_enc=?,control_plane_fingerprint=? WHERE id=?`,
		certPEM, keyEnc, fingerprint, id)
	return err
}

// AdminTLSCertRecord is the stored provider administration certificate. The
// private key is encrypted with the master key; SANs is the normalized desired
// set used to decide whether the certificate can be reused.
type AdminTLSCertRecord struct {
	CertPEM string
	KeyEnc  []byte
	SANs    []string
}

// GetAdminTLSCert returns the stored administration certificate record on the
// singleton provider row.
func (s *Store) GetAdminTLSCert(ctx context.Context) (*AdminTLSCertRecord, error) {
	row := s.db.QueryRowContext(ctx, `SELECT admin_tls_cert_pem,COALESCE(admin_tls_key_enc,X''),admin_tls_sans_json FROM providers LIMIT 1`)
	var rec AdminTLSCertRecord
	var sans string
	if err := row.Scan(&rec.CertPEM, &rec.KeyEnc, &sans); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	rec.SANs = parseList(sans)
	return &rec, nil
}

// SaveAdminTLSCert stores the administration certificate record on the
// singleton provider row.
func (s *Store) SaveAdminTLSCert(ctx context.Context, rec AdminTLSCertRecord) error {
	res, err := s.db.ExecContext(ctx, `UPDATE providers SET admin_tls_cert_pem=?,admin_tls_key_enc=?,admin_tls_sans_json=?`,
		rec.CertPEM, rec.KeyEnc, jsonList(rec.SANs))
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// RevokeUnusedInvites revokes every unused invite across the provider.
func (s *Store) RevokeUnusedInvites(ctx context.Context, providerID string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE invites SET revoked_at=?,enc_priv_key=NULL,enc_pub_key=''
		WHERE used_at IS NULL AND revoked_at IS NULL
		AND network_id IN (SELECT id FROM networks WHERE provider_id=?)`, time.Now().Unix(), providerID)
	return err
}

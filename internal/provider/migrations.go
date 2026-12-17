package provider

import "github.com/basilyes/friends_network/internal/db"

// migrations is the provider schema. Timestamps are Unix seconds.
var migrations = []db.Migration{
	{
		Version: 1,
		Name:    "initial",
		Up: []string{
			`CREATE TABLE providers (
				id TEXT PRIMARY KEY,
				name TEXT NOT NULL,
				control_plane_cert_pem TEXT NOT NULL,
				control_plane_key_enc BLOB NOT NULL,
				control_plane_fingerprint TEXT NOT NULL,
				admin_password_hash TEXT NOT NULL,
				admin_totp_secret TEXT NOT NULL,
				created_at INTEGER NOT NULL
			)`,
			`CREATE TABLE networks (
				id TEXT PRIMARY KEY,
				provider_id TEXT NOT NULL REFERENCES providers(id),
				name TEXT NOT NULL,
				prefix_v4 TEXT NOT NULL,
				prefix_v6 TEXT NOT NULL,
				groups_json TEXT NOT NULL,
				revision INTEGER NOT NULL DEFAULT 1,
				created_at INTEGER NOT NULL,
				UNIQUE(provider_id, name)
			)`,
			`CREATE TABLE cas (
				id TEXT PRIMARY KEY,
				network_id TEXT NOT NULL REFERENCES networks(id),
				name TEXT NOT NULL,
				cert_pem TEXT NOT NULL,
				key_enc BLOB NOT NULL,
				fingerprint TEXT NOT NULL,
				not_before INTEGER NOT NULL,
				not_after INTEGER NOT NULL,
				predecessor_id TEXT,
				status TEXT NOT NULL,
				created_at INTEGER NOT NULL,
				UNIQUE(network_id, fingerprint)
			)`,
			`CREATE INDEX cas_network_status ON cas(network_id, status)`,
			`CREATE TABLE devices (
				id TEXT PRIMARY KEY,
				provider_id TEXT NOT NULL REFERENCES providers(id),
				api_pubkey TEXT NOT NULL,
				name TEXT NOT NULL,
				os TEXT NOT NULL,
				arch TEXT NOT NULL,
				agent_version TEXT NOT NULL,
				created_at INTEGER NOT NULL,
				last_seen INTEGER NOT NULL DEFAULT 0,
				UNIQUE(provider_id, api_pubkey)
			)`,
			`CREATE TABLE hosts (
				id TEXT PRIMARY KEY,
				network_id TEXT NOT NULL REFERENCES networks(id),
				device_id TEXT NOT NULL REFERENCES devices(id),
				name TEXT NOT NULL,
				nebula_pubkey TEXT NOT NULL,
				cert_pem TEXT NOT NULL,
				cert_fingerprint TEXT NOT NULL,
				groups_json TEXT NOT NULL,
				addresses_json TEXT NOT NULL,
				ca_id TEXT NOT NULL REFERENCES cas(id),
				revoked_at INTEGER,
				cert_not_before INTEGER NOT NULL,
				cert_not_after INTEGER NOT NULL,
				applied_revision INTEGER NOT NULL DEFAULT 0,
				health_json TEXT NOT NULL DEFAULT '{}',
				last_seen INTEGER NOT NULL DEFAULT 0,
				transfer_endpoint TEXT NOT NULL DEFAULT '',
				created_at INTEGER NOT NULL,
				updated_at INTEGER NOT NULL,
				UNIQUE(network_id, name)
			)`,
			`CREATE INDEX hosts_network ON hosts(network_id)`,
			`CREATE TABLE lighthouses (
				id TEXT PRIMARY KEY,
				network_id TEXT NOT NULL REFERENCES networks(id),
				provider_id TEXT NOT NULL REFERENCES providers(id),
				identity_pubkey TEXT NOT NULL,
				tls_pin TEXT NOT NULL DEFAULT '',
				tunnel_address TEXT NOT NULL DEFAULT '',
				transfer_port INTEGER NOT NULL,
				transfer_address TEXT NOT NULL,
				underlay_address TEXT NOT NULL,
				udp_port INTEGER NOT NULL DEFAULT 0,
				nebula_pubkey TEXT NOT NULL,
				cert_pem TEXT NOT NULL DEFAULT '',
				nebula_ip TEXT NOT NULL DEFAULT '',
				groups_json TEXT NOT NULL DEFAULT '[]',
				status TEXT NOT NULL DEFAULT 'claimed',
				last_seen INTEGER NOT NULL DEFAULT 0,
				created_at INTEGER NOT NULL,
				UNIQUE(network_id, transfer_address)
			)`,
			`CREATE TABLE transfer_endpoints (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				lighthouse_id TEXT NOT NULL REFERENCES lighthouses(id),
				address TEXT NOT NULL,
				priority INTEGER NOT NULL DEFAULT 0,
				UNIQUE(lighthouse_id, address)
			)`,
			`CREATE TABLE invites (
				id TEXT PRIMARY KEY,
				network_id TEXT NOT NULL REFERENCES networks(id),
				token_hash TEXT NOT NULL UNIQUE,
				expires_at INTEGER NOT NULL,
				proposed_name TEXT NOT NULL DEFAULT '',
				proposed_groups_json TEXT NOT NULL DEFAULT '[]',
				used_at INTEGER,
				used_by_host_id TEXT,
				revoked_at INTEGER,
				created_at INTEGER NOT NULL
			)`,
			`CREATE INDEX invites_network ON invites(network_id)`,
			`CREATE TABLE audit (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				actor TEXT NOT NULL,
				action TEXT NOT NULL,
				target TEXT NOT NULL,
				at INTEGER NOT NULL,
				details_json TEXT NOT NULL DEFAULT '{}'
			)`,
			`CREATE TABLE sessions (
				id TEXT PRIMARY KEY,
				provider_id TEXT NOT NULL REFERENCES providers(id),
				created_at INTEGER NOT NULL,
				expires_at INTEGER NOT NULL,
				revoked_at INTEGER
			)`,
		},
		Down: []string{
			`DROP TABLE sessions`,
			`DROP TABLE audit`,
			`DROP TABLE invites`,
			`DROP TABLE transfer_endpoints`,
			`DROP TABLE lighthouses`,
			`DROP TABLE hosts`,
			`DROP TABLE devices`,
			`DROP TABLE cas`,
			`DROP TABLE networks`,
			`DROP TABLE providers`,
		},
	},
	{
		Version: 2,
		Name:    "lighthouse_addresses",
		Up: []string{
			`ALTER TABLE lighthouses ADD COLUMN addresses_json TEXT NOT NULL DEFAULT '[]'`,
			`UPDATE lighthouses SET addresses_json = CASE WHEN nebula_ip = '' THEN '[]' ELSE json_array(nebula_ip) END`,
		},
		Down: []string{
			`ALTER TABLE lighthouses DROP COLUMN addresses_json`,
		},
	},
	{
		Version: 3,
		Name:    "invite_encryption_and_lighthouse",
		Up: []string{
			`ALTER TABLE invites ADD COLUMN enc_priv_key BLOB`,
			`ALTER TABLE invites ADD COLUMN enc_pub_key TEXT NOT NULL DEFAULT ''`,
			`ALTER TABLE invites ADD COLUMN lighthouse_id TEXT NOT NULL DEFAULT ''`,
		},
		Down: []string{
			`ALTER TABLE invites DROP COLUMN lighthouse_id`,
			`ALTER TABLE invites DROP COLUMN enc_pub_key`,
			`ALTER TABLE invites DROP COLUMN enc_priv_key`,
		},
	},
	{
		Version: 4,
		Name:    "lighthouse_instance_id",
		Up: []string{
			`ALTER TABLE lighthouses ADD COLUMN instance_id TEXT NOT NULL DEFAULT ''`,
			`UPDATE lighthouses SET instance_id = id WHERE instance_id = ''`,
			`CREATE UNIQUE INDEX lighthouses_network_instance ON lighthouses(network_id, instance_id)`,
		},
		Down: []string{
			`DROP INDEX lighthouses_network_instance`,
			`ALTER TABLE lighthouses DROP COLUMN instance_id`,
		},
	},
	{
		Version: 5,
		Name:    "admin_tls_certificate",
		Up: []string{
			`ALTER TABLE providers ADD COLUMN admin_tls_cert_pem TEXT NOT NULL DEFAULT ''`,
			`ALTER TABLE providers ADD COLUMN admin_tls_key_enc BLOB`,
			`ALTER TABLE providers ADD COLUMN admin_tls_sans_json TEXT NOT NULL DEFAULT '[]'`,
		},
		Down: []string{
			`ALTER TABLE providers DROP COLUMN admin_tls_sans_json`,
			`ALTER TABLE providers DROP COLUMN admin_tls_key_enc`,
			`ALTER TABLE providers DROP COLUMN admin_tls_cert_pem`,
		},
	},
}

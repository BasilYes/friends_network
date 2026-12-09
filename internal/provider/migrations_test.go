package provider

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/basilyes/friends_network/internal/db"
)

func TestProviderMigrationsUpAndDown(t *testing.T) {
	ctx := context.Background()
	d, err := db.Open(filepath.Join(t.TempDir(), "p.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if err := db.Migrate(ctx, d, migrations); err != nil {
		t.Fatal(err)
	}
	if err := db.Downgrade(ctx, d, migrations, 0); err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(ctx, d, migrations); err != nil {
		t.Fatal(err)
	}
}

func TestLighthouseAddressMigration(t *testing.T) {
	ctx := context.Background()
	d, err := db.Open(filepath.Join(t.TempDir(), "p.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if err := db.Migrate(ctx, d, migrations[:1]); err != nil {
		t.Fatal(err)
	}
	if _, err := d.ExecContext(ctx, `INSERT INTO providers(id,name,control_plane_cert_pem,control_plane_key_enc,control_plane_fingerprint,admin_password_hash,admin_totp_secret,created_at) VALUES('pr','p','c','k','f','h','t',0)`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.ExecContext(ctx, `INSERT INTO networks(id,provider_id,name,prefix_v4,prefix_v6,groups_json,revision,created_at) VALUES('nw','pr','n','10.0.0.0/24','fd00::/64','[]',1,0)`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.ExecContext(ctx, `INSERT INTO lighthouses(id,network_id,provider_id,identity_pubkey,transfer_port,transfer_address,underlay_address,nebula_pubkey,nebula_ip,created_at) VALUES('lh','nw','pr','i',20000,'lh:20000','lh:4242','n','fd00::1/128',0)`); err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(ctx, d, migrations); err != nil {
		t.Fatal(err)
	}
	var addresses string
	if err := d.QueryRowContext(ctx, `SELECT addresses_json FROM lighthouses WHERE id='lh'`).Scan(&addresses); err != nil {
		t.Fatal(err)
	}
	if addresses != `["fd00::1/128"]` {
		t.Fatalf("addresses_json = %q", addresses)
	}
}

func TestNetworkUniqueness(t *testing.T) {
	h := newTestService(t)
	if _, err := h.CreateNetwork(context.Background(), "family", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := h.CreateNetwork(context.Background(), "family", nil); err == nil {
		t.Fatal("duplicate network name accepted")
	}
}

func newTestService(t *testing.T) *Service {
	t.Helper()
	dir := t.TempDir()
	if _, err := Init(context.Background(), InitOptions{Dir: dir, ProviderName: "Alice", AdminPassword: "password123",
		AdminAddr: "127.0.0.1:0", DeviceAddr: "127.0.0.1:0"}); err != nil {
		t.Fatal(err)
	}
	svc, err := Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { svc.Close() })
	return svc
}

package provider

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/basilyes/friends_network/internal/apiv1"
	"github.com/basilyes/friends_network/internal/ids"
	"github.com/basilyes/friends_network/internal/pki"
)

// newStoreInvite inserts an invite row directly into the store and returns
// its plaintext token and record.
func newStoreInvite(t *testing.T, svc *Service, networkID string, expires time.Time) (string, *Invite) {
	t.Helper()
	tok, err := ids.Token()
	if err != nil {
		t.Fatal(err)
	}
	rec := Invite{ID: newID("inv"), NetworkID: networkID, TokenHash: ids.HashToken(tok),
		ExpiresAt: expires, CreatedAt: time.Now(), LighthouseID: "lh_test"}
	if err := svc.store.CreateInvite(context.Background(), rec); err != nil {
		t.Fatal(err)
	}
	return tok, &rec
}

// mustEnroll redeems an invite for a freshly generated device and returns the
// resulting state plus the base64 device public key.
func mustEnroll(t *testing.T, svc *Service, networkID, token string) (*apiv1.State, string) {
	t.Helper()
	_, devPriv, _ := ed25519.GenerateKey(rand.Reader)
	devKey := base64.StdEncoding.EncodeToString(devPriv.Public().(ed25519.PublicKey))
	nebPub, _, _ := pki.GenerateNebulaKey()
	st, err := svc.Enroll(context.Background(), apiv1.EnrollmentRequest{
		APIVersion: apiv1.Version, NetworkID: networkID, Token: token,
		Device:          apiv1.DeviceInfo{Name: "laptop", OS: "linux", Arch: "amd64", AgentVersion: "test"},
		NebulaPublicKey: pki.NebulaPublicPEM(nebPub),
		DevicePublicKey: devKey,
	})
	if err != nil {
		t.Fatal(err)
	}
	return st, devKey
}

// validEnrollRequest builds a structurally valid request for a token.
func validEnrollRequest(networkID, token string) apiv1.EnrollmentRequest {
	_, devPriv, _ := ed25519.GenerateKey(rand.Reader)
	nebPub, _, _ := pki.GenerateNebulaKey()
	return apiv1.EnrollmentRequest{
		APIVersion: apiv1.Version, NetworkID: networkID, Token: token,
		Device:          apiv1.DeviceInfo{Name: "laptop"},
		NebulaPublicKey: pki.NebulaPublicPEM(nebPub),
		DevicePublicKey: base64.StdEncoding.EncodeToString(devPriv.Public().(ed25519.PublicKey)),
	}
}

// assertEnrollErr checks that err is a typed enrollment error with the
// expected HTTP-ish status and API error code.
func assertEnrollErr(t *testing.T, err error, status int, code string) *EnrollmentError {
	t.Helper()
	if err == nil {
		t.Fatal("expected an enrollment error")
	}
	var ee *EnrollmentError
	if !errors.As(err, &ee) {
		t.Fatalf("error %v is not a *EnrollmentError", err)
	}
	if ee.Status != status {
		t.Fatalf("status = %d, want %d (%s)", ee.Status, status, err)
	}
	if ee.Response.Code != code {
		t.Fatalf("code = %q, want %q", ee.Response.Code, code)
	}
	if !strings.Contains(err.Error(), code) {
		t.Fatalf("error %q does not mention its code", err.Error())
	}
	return ee
}

func TestEnrollValidationMatrix(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	n, err := svc.CreateNetwork(ctx, "family", nil)
	if err != nil {
		t.Fatal(err)
	}
	other, err := svc.CreateNetwork(ctx, "othernet", nil)
	if err != nil {
		t.Fatal(err)
	}

	inv := func(t *testing.T) string {
		t.Helper()
		tok, _ := newStoreInvite(t, svc, n.ID, time.Now().Add(time.Hour))
		return tok
	}

	cases := []struct {
		name   string
		status int
		code   string
		verify func(t *testing.T, ee *EnrollmentError)
		build  func(t *testing.T) apiv1.EnrollmentRequest
	}{
		{
			name:   "incompatible api version",
			status: 400,
			code:   apiv1.CodeIncompatibleVersion,
			verify: func(t *testing.T, ee *EnrollmentError) {
				if ee.Response.SupportedVersion != apiv1.Version {
					t.Fatalf("supported version = %q, want %q", ee.Response.SupportedVersion, apiv1.Version)
				}
				if !strings.Contains(ee.Response.Message, `"999"`) {
					t.Fatalf("message %q does not carry the requested version", ee.Response.Message)
				}
			},
			build: func(t *testing.T) apiv1.EnrollmentRequest {
				req := validEnrollRequest(n.ID, inv(t))
				req.APIVersion = "999"
				return req
			},
		},
		{
			name:   "missing token",
			status: 400,
			code:   apiv1.CodeBadRequest,
			build: func(t *testing.T) apiv1.EnrollmentRequest {
				return validEnrollRequest(n.ID, "")
			},
		},
		{
			name:   "malformed device key",
			status: 400,
			code:   apiv1.CodeBadRequest,
			build: func(t *testing.T) apiv1.EnrollmentRequest {
				req := validEnrollRequest(n.ID, inv(t))
				req.DevicePublicKey = "not base64!!"
				return req
			},
		},
		{
			name:   "wrong device key length",
			status: 400,
			code:   apiv1.CodeBadRequest,
			build: func(t *testing.T) apiv1.EnrollmentRequest {
				req := validEnrollRequest(n.ID, inv(t))
				req.DevicePublicKey = base64.StdEncoding.EncodeToString(make([]byte, 16))
				return req
			},
		},
		{
			name:   "malformed nebula key",
			status: 400,
			code:   apiv1.CodeBadRequest,
			build: func(t *testing.T) apiv1.EnrollmentRequest {
				req := validEnrollRequest(n.ID, inv(t))
				req.NebulaPublicKey = "-----BEGIN PUBLIC KEY-----\nnot a key\n-----END PUBLIC KEY-----\n"
				return req
			},
		},
		{
			name:   "invite not found",
			status: 404,
			code:   apiv1.CodeNotFound,
			build: func(t *testing.T) apiv1.EnrollmentRequest {
				return validEnrollRequest(n.ID, "no-such-invite-token")
			},
		},
		{
			name:   "revoked invite",
			status: 403,
			code:   apiv1.CodeForbidden,
			build: func(t *testing.T) apiv1.EnrollmentRequest {
				tok, rec := newStoreInvite(t, svc, n.ID, time.Now().Add(time.Hour))
				if err := svc.store.RevokeInvite(ctx, rec.ID); err != nil {
					t.Fatal(err)
				}
				return validEnrollRequest(n.ID, tok)
			},
		},
		{
			name:   "expired invite",
			status: 410,
			code:   apiv1.CodeExpired,
			build: func(t *testing.T) apiv1.EnrollmentRequest {
				tok, _ := newStoreInvite(t, svc, n.ID, time.Now().Add(time.Hour))
				// Age the provider clock past the invite instead of sleeping.
				realNow := svc.Now
				svc.Now = func() time.Time { return time.Now().Add(2 * time.Hour) }
				t.Cleanup(func() { svc.Now = realNow })
				return validEnrollRequest(n.ID, tok)
			},
		},
		{
			name:   "invite scoped to another network",
			status: 400,
			code:   apiv1.CodeBadRequest,
			build: func(t *testing.T) apiv1.EnrollmentRequest {
				tok, _ := newStoreInvite(t, svc, n.ID, time.Now().Add(time.Hour))
				req := validEnrollRequest(n.ID, tok)
				req.NetworkID = other.ID
				return req
			},
		},
	}

	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			req := tt.build(t)
			_, err := svc.Enroll(ctx, req)
			ee := assertEnrollErr(t, err, tt.status, tt.code)
			if tt.verify != nil {
				tt.verify(t, ee)
			}
		})
	}
}

func TestEnrollNoActiveCA(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	n, err := svc.CreateNetwork(ctx, "family", nil)
	if err != nil {
		t.Fatal(err)
	}
	ca, err := svc.store.GetActiveCA(ctx, n.ID)
	if err != nil {
		t.Fatal(err)
	}
	tok, _ := newStoreInvite(t, svc, n.ID, time.Now().Add(time.Hour))
	if err := svc.store.SetCAStatus(ctx, ca.ID, CAStatusRetired); err != nil {
		t.Fatal(err)
	}
	_, err = svc.Enroll(ctx, validEnrollRequest(n.ID, tok))
	ee := assertEnrollErr(t, err, 500, apiv1.CodeInternal)
	if !strings.Contains(ee.Response.Message, "no active CA") {
		t.Fatalf("message = %q", ee.Response.Message)
	}
}

func TestEnrollExpiredCA(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	n, err := svc.CreateNetwork(ctx, "family", nil)
	if err != nil {
		t.Fatal(err)
	}
	// The invite outlives the aged clock so the CA expiry is what fires.
	tok, _ := newStoreInvite(t, svc, n.ID, time.Now().Add(200*365*24*time.Hour))
	realNow := svc.Now
	svc.Now = func() time.Time { return time.Now().Add(3660 * 24 * time.Hour) }
	defer func() { svc.Now = realNow }()
	_, err = svc.Enroll(ctx, validEnrollRequest(n.ID, tok))
	ee := assertEnrollErr(t, err, 500, apiv1.CodeExpired)
	if !strings.Contains(ee.Response.Message, "CA has expired") {
		t.Fatalf("message = %q", ee.Response.Message)
	}
}

func TestEnrollSameDeviceReissuesCertificate(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	n, err := svc.CreateNetwork(ctx, "family", nil)
	if err != nil {
		t.Fatal(err)
	}
	tok1, _ := newStoreInvite(t, svc, n.ID, time.Now().Add(time.Hour))
	st1, devKey := mustEnroll(t, svc, n.ID, tok1)

	// A second invite redeemed by the SAME device reissues the membership on
	// the existing host instead of creating a duplicate.
	tok2, inv2 := newStoreInvite(t, svc, n.ID, time.Now().Add(time.Hour))
	nebPub2, _, _ := pki.GenerateNebulaKey()
	st2, err := svc.Enroll(ctx, apiv1.EnrollmentRequest{
		APIVersion: apiv1.Version, NetworkID: n.ID, Token: tok2,
		Device:          apiv1.DeviceInfo{Name: "laptop"},
		NebulaPublicKey: pki.NebulaPublicPEM(nebPub2),
		DevicePublicKey: devKey,
	})
	if err != nil {
		t.Fatal(err)
	}
	if st2.Membership.HostID != st1.Membership.HostID {
		t.Fatalf("re-enrollment created a second host: %q vs %q",
			st2.Membership.HostID, st1.Membership.HostID)
	}
	hosts, err := svc.store.ListHosts(ctx, n.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(hosts) != 1 {
		t.Fatalf("network has %d hosts, want 1", len(hosts))
	}
	if hosts[0].CertFingerprint == st1.Membership.CertFingerprint {
		t.Fatal("re-enrollment did not reissue the certificate")
	}
	used, err := svc.store.GetInviteByID(ctx, inv2.ID)
	if err != nil {
		t.Fatal(err)
	}
	if used.UsedAt == nil || used.UsedByHostID != st1.Membership.HostID {
		t.Fatalf("second invite not consumed by the existing host: %+v", used)
	}
}

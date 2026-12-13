package docs_test

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/basilyes/friends_network/internal/agent"
	"github.com/basilyes/friends_network/internal/agentconfig"
	"github.com/basilyes/friends_network/internal/apiv1"
	"github.com/basilyes/friends_network/internal/invite"
)

func read(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("examples", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestDocumentedExamplesParse(t *testing.T) {
	var inv apiv1.Invite
	if err := apiv1.DecodeStrictBytes(read(t, "invite.json"), &inv); err != nil {
		t.Fatal(err)
	}
	if err := invite.Validate(&inv, inv.ExpiresAt.Add(-1)); err != nil {
		t.Fatal(err)
	}
	for _, ep := range inv.TransferEndpoints {
		if _, _, err := net.SplitHostPort(ep.Address); err != nil {
			t.Fatalf("bad transfer endpoint %q: %v", ep.Address, err)
		}
	}

	var st apiv1.State
	if err := apiv1.DecodeStrictBytes(read(t, "state.json"), &st); err != nil {
		t.Fatal(err)
	}
	if st.APIVersion != apiv1.Version || len(st.Membership.OverlayIPs) != 2 {
		t.Fatalf("bad state example: %+v", st)
	}

	var claim apiv1.ClaimResponse
	if err := apiv1.DecodeStrictBytes(read(t, "claim-response.json"), &claim); err != nil {
		t.Fatal(err)
	}
	if claim.Status != apiv1.ClaimStatusApproved || claim.TransferEndpoint == nil || claim.UDPPort == 0 {
		t.Fatalf("bad claim example: %+v", claim)
	}
	if claim.TransferEndpoint.LighthouseID != claim.LighthouseID {
		t.Fatalf("wire identity must be the instance ID: %+v", claim)
	}
	if _, _, err := net.SplitHostPort(claim.TransferEndpoint.NebulaUnderlay); err != nil {
		t.Fatalf("bad underlay %q: %v", claim.TransferEndpoint.NebulaUnderlay, err)
	}

	var raw agentconfig.Config
	if err := json.Unmarshal(read(t, "agent-config.json"), &raw); err != nil {
		t.Fatal(err)
	}
	raw.ApplyDefaults()
	if err := raw.Validate(); err != nil {
		t.Fatal(err)
	}

	var ex agentconfig.Exposure
	if err := yaml.Unmarshal(read(t, "expose.yaml"), &ex); err != nil {
		t.Fatal(err)
	}
	if len(ex.Expose) != 4 {
		t.Fatalf("exposures = %d", len(ex.Expose))
	}
	// The example uses a host: prefix for host rules and group names otherwise.
	st.Hosts = append(st.Hosts, "alice-phone")
	var family agentconfig.Exposure
	for _, e := range ex.Expose {
		if e.Network == "family" {
			family.Expose = append(family.Expose, e)
		}
	}
	if err := agent.ValidateExposure(&family, &st, raw.Guardrails); err != nil {
		t.Fatal(err)
	}
	rendered, err := agent.RenderConfig(&st, &agentconfig.Membership{TUN: "fn0"}, "/x", family.Expose)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rendered, "port: 22") || !strings.Contains(rendered, "group: \"admin\"") {
		t.Fatalf("documented exposure did not render:\n%s", rendered)
	}
}

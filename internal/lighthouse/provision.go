package lighthouse

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/basilyes/friends_network/internal/apiv1"
	"github.com/basilyes/friends_network/internal/pki"
)

// Status is the operator-facing state of the lighthouse.
type Status struct {
	InstanceID    string           `json:"instance_id"`
	Name          string           `json:"name"`
	PublicHost    string           `json:"public_host"`
	UDPPort       int              `json:"udp_port"`
	ClaimReady    bool             `json:"claim_ready"`
	ClaimExpiry   time.Time        `json:"claim_expiry,omitempty"`
	Provider      *ProviderBinding `json:"provider,omitempty"`
	TunnelOnline  bool             `json:"tunnel_online"`
	TransferPorts []int            `json:"transfer_ports"`
	Provisioned   bool             `json:"provisioned"`
	LastProvision time.Time        `json:"last_provision,omitempty"`
	PendingClaims []PendingClaim   `json:"pending_claims"`
}

// PendingClaim is an operator-visible claim awaiting confirmation.
type PendingClaim struct {
	ID                      string    `json:"id"`
	ProviderID              string    `json:"provider_id"`
	ProviderName            string    `json:"provider_name"`
	NetworkID               string    `json:"network_id"`
	NetworkName             string    `json:"network_name"`
	ControlPlaneFingerprint string    `json:"control_plane_fingerprint"`
	CreatedAt               time.Time `json:"created_at"`
}

// Status returns the current operator-facing status.
func (i *Instance) Status() Status {
	i.mu.Lock()
	defer i.mu.Unlock()
	st := Status{
		InstanceID: i.state.InstanceID, Name: i.state.Name, PublicHost: i.cfg.PublicHost,
		UDPPort: i.cfg.UDPPort, ClaimReady: i.state.ClaimCodeHash != "" && i.state.Provider == nil,
		ClaimExpiry: i.state.ClaimCodeExpiry,
		Provider:    i.state.Provider, TunnelOnline: len(i.tunnels) > 0,
		Provisioned: i.state.Provisioned, LastProvision: i.state.LastProvision,
	}
	for p := range i.listeners {
		st.TransferPorts = append(st.TransferPorts, p)
	}
	for _, pc := range i.pending {
		st.PendingClaims = append(st.PendingClaims, PendingClaim{
			ID: pc.ID, ProviderID: pc.Request.ProviderID, ProviderName: pc.Request.ProviderName,
			NetworkID: pc.Request.NetworkID, NetworkName: pc.Request.NetworkName,
			ControlPlaneFingerprint: pc.Fingerprint, CreatedAt: pc.CreatedAt,
		})
	}
	return st
}

func (i *Instance) handleControl(payload []byte) ([]byte, error) {
	var msg apiv1.TunnelControl
	if err := apiv1.DecodeStrictBytes(payload, &msg); err != nil {
		return json.Marshal(apiv1.ProvisionResult{OK: false, Message: "invalid control message: " + err.Error()})
	}
	switch msg.Type {
	case apiv1.TunnelControlProvision:
		if msg.Provision == nil {
			return json.Marshal(apiv1.ProvisionResult{OK: false, Message: "missing provisioning payload"})
		}
		return i.handleProvision(msg.Provision)
	case apiv1.TunnelControlRevoke:
		reason := "provider revoked"
		if msg.Revoke != nil && msg.Revoke.Reason != "" {
			reason = msg.Revoke.Reason
		}
		// Answer first so the provider can finish its control exchange, then
		// tear the association down. Revocation closes this tunnel.
		go func() {
			time.Sleep(100 * time.Millisecond)
			_, _ = i.revokeProvider(reason)
		}()
		return json.Marshal(apiv1.ProvisionResult{OK: true, Message: reason})
	case apiv1.TunnelControlUpdate:
		if err := i.applyUpdate(msg.Update); err != nil {
			return json.Marshal(apiv1.ProvisionResult{OK: false, Message: err.Error()})
		}
		return json.Marshal(apiv1.ProvisionResult{OK: true})
	default:
		return json.Marshal(apiv1.ProvisionResult{OK: false, Message: "unknown control message type"})
	}
}

func (i *Instance) handleProvision(cfg *apiv1.LighthouseConfig) ([]byte, error) {
	i.mu.Lock()
	binding := i.state.Provider
	i.mu.Unlock()
	if binding == nil {
		return json.Marshal(apiv1.ProvisionResult{OK: false, Message: "no approved provider"})
	}
	if cfg.ProviderID != binding.ProviderID || cfg.NetworkID != binding.NetworkID {
		return json.Marshal(apiv1.ProvisionResult{OK: false, Message: "configuration is for a different provider or network"})
	}
	if err := i.validateConfig(cfg); err != nil {
		return json.Marshal(apiv1.ProvisionResult{OK: false, Message: err.Error()})
	}
	if err := i.applyConfig(context.Background(), cfg); err != nil {
		return json.Marshal(apiv1.ProvisionResult{OK: false, Message: err.Error()})
	}
	i.mu.Lock()
	i.state.Provisioned = true
	i.state.LastProvision = time.Now()
	_ = SaveState(i.paths.StatePath, i.state)
	i.mu.Unlock()
	return json.Marshal(apiv1.ProvisionResult{OK: true, Underlay: i.underlay(), UDPPort: i.cfg.UDPPort})
}

// validateConfig enforces the provider/lighthouse authority boundary and
// validates the signed Nebula identity.
func (i *Instance) validateConfig(cfg *apiv1.LighthouseConfig) error {
	if cfg.APIVersion != apiv1.Version {
		return fmt.Errorf("unsupported API version %q", cfg.APIVersion)
	}
	if cfg.ListenPort < 1 || cfg.ListenPort > 65535 {
		return fmt.Errorf("invalid listen port %d", cfg.ListenPort)
	}
	if cfg.Underlay == "" {
		return fmt.Errorf("missing public underlay address")
	}
	if len(cfg.OverlayIPs) == 0 {
		return fmt.Errorf("missing overlay addresses")
	}
	if cfg.CertPEM == "" {
		return fmt.Errorf("missing Nebula certificate")
	}
	cert, err := pki.ParseCertificate([]byte(cfg.CertPEM))
	if err != nil {
		return fmt.Errorf("parse Nebula certificate: %w", err)
	}
	if cert.IsCA() {
		return fmt.Errorf("lighthouse certificate must not be a CA")
	}
	if _, err := cert.Fingerprint(); err != nil {
		return fmt.Errorf("certificate fingerprint: %w", err)
	}
	// The certificate must be signed by one of the supplied CAs.
	var signer bool
	var caNetworks []netip.Prefix
	for _, pemBlock := range cfg.CACertPEM {
		ca, err := pki.ParseCertificate([]byte(pemBlock))
		if err != nil {
			return fmt.Errorf("parse CA: %w", err)
		}
		if !ca.IsCA() {
			return fmt.Errorf("trust bundle contains a non-CA certificate")
		}
		if cert.CheckSignature(ca.PublicKey()) {
			signer = true
			caNetworks = append(caNetworks, ca.Networks()...)
		}
	}
	if !signer {
		return fmt.Errorf("lighthouse certificate is not signed by a supplied CA")
	}
	// Every assigned address must fall inside a CA-permitted prefix.
	for _, a := range cert.Networks() {
		ok := false
		for _, n := range caNetworks {
			if n.Contains(a.Addr()) && a.Bits() >= n.Bits() {
				ok = true
				break
			}
		}
		if !ok {
			return fmt.Errorf("certificate address %s is outside the CA's allowed prefixes", a)
		}
	}
	// Provider-supplied rules must never include an inbound service rule.
	for _, fp := range cfg.Blocklist {
		if fp == "" {
			return fmt.Errorf("empty blocklist fingerprint")
		}
	}
	return nil
}

// RenderNebulaConfig renders the lighthouse's local Nebula configuration. The
// firewall is always default-deny with ICMP only; no provider rule is used.
func RenderNebulaConfig(cfg *apiv1.LighthouseConfig, dir, configPath string) string {
	var b strings.Builder
	b.WriteString("pki:\n")
	fmt.Fprintf(&b, "  ca: %s\n", filepath.Join(dir, "ca.crt"))
	fmt.Fprintf(&b, "  cert: %s\n", filepath.Join(dir, "host.crt"))
	fmt.Fprintf(&b, "  key: %s\n", filepath.Join(dir, "host.key"))
	fmt.Fprintf(&b, "  blocklist: %s\n", filepath.Join(dir, "blocklist.txt"))
	b.WriteString("lighthouse:\n  am_lighthouse: true\n  interval: 60\n  hosts:\n")
	for _, l := range cfg.Lighthouses {
		for _, ip := range l.OverlayIPs {
			fmt.Fprintf(&b, "    - %s\n", bareIP(ip))
		}
	}
	b.WriteString("listen:\n  host: 0.0.0.0\n")
	fmt.Fprintf(&b, "  port: %d\n", cfg.ListenPort)
	b.WriteString("tun:\n  disabled: true\n")
	b.WriteString("logging:\n  level: info\n  format: text\n")
	b.WriteString("firewall:\n  inbound_action: drop\n  outbound_action: drop\n  outbound:\n    - port: any\n      proto: any\n      host: any\n  inbound:\n    - port: any\n      proto: icmp\n      host: any\n")
	b.WriteString("static_host_map:\n")
	for _, l := range cfg.Lighthouses {
		if l.Underlay == "" {
			continue
		}
		for _, ip := range l.OverlayIPs {
			fmt.Fprintf(&b, "  %q: [%q]\n", bareIP(ip), l.Underlay)
		}
	}
	return b.String()
}

func bareIP(s string) string {
	if p, err := netip.ParsePrefix(s); err == nil {
		return p.Addr().String()
	}
	if a, err := netip.ParseAddr(s); err == nil {
		return a.String()
	}
	return s
}

func (i *Instance) applyConfig(ctx context.Context, cfg *apiv1.LighthouseConfig) error {
	stage, err := os.MkdirTemp(i.paths.Dir, ".stage-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	files := map[string]string{
		"ca.crt":        strings.Join(cfg.CACertPEM, ""),
		"host.crt":      cfg.CertPEM,
		"host.key":      i.state.NebulaPrivPEM,
		"blocklist.txt": strings.Join(cfg.Blocklist, "\n"),
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(stage, name), []byte(content), 0o600); err != nil {
			return err
		}
	}
	stageConfig := filepath.Join(stage, "config.yml")
	if err := os.WriteFile(stageConfig, []byte(RenderNebulaConfig(cfg, stage, stageConfig)), 0o600); err != nil {
		return err
	}
	if err := i.testConfig(ctx, stageConfig); err != nil {
		return fmt.Errorf("nebula config test failed: %w", err)
	}
	// Promote staged files, then write the final config.
	if err := os.MkdirAll(i.paths.ConfigDir, 0o700); err != nil {
		return err
	}
	for name := range files {
		if err := os.Rename(filepath.Join(stage, name), filepath.Join(i.paths.ConfigDir, name)); err != nil {
			return err
		}
	}
	finalConfig := filepath.Join(i.paths.ConfigDir, "config.yml")
	// Write the final configuration atomically so a reader never observes a
	// partial file between promotion and reload.
	if err := writeAtomic(finalConfig, []byte(RenderNebulaConfig(cfg, i.paths.ConfigDir, finalConfig)), 0o600); err != nil {
		return err
	}
	return i.runNebula(ctx, i.state.Provisioned)
}

func (i *Instance) testConfig(ctx context.Context, configPath string) error {
	bin := i.cfg.NebulaBin
	if bin == "" {
		bin = "nebula"
	}
	path, err := exec.LookPath(bin)
	if err != nil {
		// Structural validation only when Nebula is not installed. Deployment
		// units pin a real Nebula binary.
		return nil
	}
	cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, path, "-test", "-config", configPath)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func (i *Instance) runNebula(ctx context.Context, reload bool) error {
	switch i.supervisionMode() {
	case supervisionCommands:
		return i.runNebulaCommands(ctx, reload)
	case supervisionSystemd:
		// The configuration is installed atomically; the deployment unit owns
		// process supervision. Never call systemctl implicitly from a test or
		// an unprivileged operator process.
		i.warnSystemd()
		return nil
	default:
		child := i.ensureChild()
		if reload {
			child.Reload()
		} else {
			child.Start()
		}
		return nil
	}
}

func (i *Instance) runNebulaCommands(ctx context.Context, reload bool) error {
	cmdline := i.cfg.NebulaStartCommand
	if reload && i.cfg.NebulaReloadCommand != "" {
		cmdline = i.cfg.NebulaReloadCommand
	}
	if cmdline == "" {
		return nil
	}
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, "/bin/sh", "-c", cmdline)
	cmd.Env = append(os.Environ(), "FNL_INSTANCE="+i.state.InstanceID, "FNL_DIR="+i.paths.Dir,
		"FNL_CONFIG="+filepath.Join(i.paths.ConfigDir, "config.yml"))
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("start/reload Nebula: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// RevokeProvider removes the provider association and closes its endpoints.
func (i *Instance) RevokeProvider() (newClaimURL string, err error) {
	return i.revokeProvider("operator revoked")
}

func (i *Instance) revokeProvider(reason string) (newClaimURL string, err error) {
	// Stop supervision before the association is removed so a supervised Nebula
	// never keeps running past the binding it serves. A stop failure is reported
	// after the state is cleaned up so revocation still completes.
	stopErr := i.stopNebula(context.Background())
	i.mu.Lock()
	for _, t := range i.tunnels {
		t.close()
	}
	i.tunnels = map[string]*activeTunnel{}
	for p, ln := range i.listeners {
		ln.Close()
		delete(i.listeners, p)
	}
	i.state.Provider = nil
	i.state.Provisioned = false
	i.state.LastProvision = time.Time{}
	code, err := newClaimCode()
	if err != nil {
		i.mu.Unlock()
		return "", err
	}
	i.state.ClaimCodeHash = hashClaimCode(code)
	i.state.ClaimCodeExpiry = time.Now().Add(time.Hour)
	err = SaveState(i.paths.StatePath, i.state)
	i.mu.Unlock()
	if err != nil {
		return "", err
	}
	if stopErr != nil {
		return "", fmt.Errorf("stop nebula: %w", stopErr)
	}
	_ = reason
	return claimURLFor(i.cfg, i.state.TLSPin, code), nil
}

func (i *Instance) stopNebula(ctx context.Context) error {
	switch i.supervisionMode() {
	case supervisionCommands:
		return i.stopNebulaCommands(ctx)
	case supervisionSystemd:
		return nil
	default:
		i.mu.Lock()
		child := i.child
		i.mu.Unlock()
		if child == nil {
			return nil
		}
		cctx, cancel := context.WithTimeout(ctx, childStopTimeout)
		defer cancel()
		return child.Stop(cctx)
	}
}

func (i *Instance) stopNebulaCommands(ctx context.Context) error {
	cmdline := i.cfg.NebulaStopCommand
	if cmdline == "" {
		return nil
	}
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, "/bin/sh", "-c", cmdline)
	cmd.Env = append(os.Environ(), "FNL_INSTANCE="+i.state.InstanceID, "FNL_DIR="+i.paths.Dir)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func newClaimCode() (string, error) {
	t, err := idsToken()
	if err != nil {
		return "", err
	}
	return t[:16], nil
}

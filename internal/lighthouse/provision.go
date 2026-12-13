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

// BindingStatus is the operator-facing state of one provider/network binding.
type BindingStatus struct {
	ID                      string    `json:"id"`
	ProviderID              string    `json:"provider_id"`
	ProviderName            string    `json:"provider_name"`
	NetworkID               string    `json:"network_id"`
	NetworkName             string    `json:"network_name"`
	ControlPlaneFingerprint string    `json:"control_plane_fingerprint"`
	TransferPort            int       `json:"transfer_port"`
	TransferAddress         string    `json:"transfer_address"`
	UDPPort                 int       `json:"udp_port"`
	TunnelOnline            bool      `json:"tunnel_online"`
	Provisioned             bool      `json:"provisioned"`
	LastProvision           time.Time `json:"last_provision,omitempty"`
}

// Status is the operator-facing state of the lighthouse.
type Status struct {
	InstanceID           string          `json:"instance_id"`
	Name                 string          `json:"name"`
	PublicHost           string          `json:"public_host"`
	UDPPortStart         int             `json:"udp_port_start"`
	UDPPortEnd           int             `json:"udp_port_end"`
	ClaimReady           bool            `json:"claim_ready"`
	ClaimRequireApproval bool            `json:"claim_require_approval"`
	ClaimExpiry          time.Time       `json:"claim_expiry,omitempty"`
	Bindings             []BindingStatus `json:"bindings"`
	PendingClaims        []PendingClaim  `json:"pending_claims"`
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
		UDPPortStart: i.cfg.UDPPortStart, UDPPortEnd: i.cfg.UDPPortEnd,
		ClaimReady:           i.state.ClaimCodeHash != "" && time.Now().Before(i.state.ClaimCodeExpiry),
		ClaimRequireApproval: i.cfg.ClaimRequireApproval,
		ClaimExpiry:          i.state.ClaimCodeExpiry,
		Bindings:             []BindingStatus{},
	}
	for _, b := range i.state.Bindings {
		_, online := i.tunnels[b.ID]
		st.Bindings = append(st.Bindings, BindingStatus{
			ID: b.ID, ProviderID: b.ProviderID, ProviderName: b.ProviderName,
			NetworkID: b.NetworkID, NetworkName: b.NetworkName,
			ControlPlaneFingerprint: b.ControlPlaneFingerprint,
			TransferPort:            b.TransferPort, TransferAddress: b.TransferAddress, UDPPort: b.UDPPort,
			TunnelOnline: online, Provisioned: b.Provisioned, LastProvision: b.LastProvision,
		})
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

func (i *Instance) handleControl(bindingID string, payload []byte) ([]byte, error) {
	var msg apiv1.TunnelControl
	if err := apiv1.DecodeStrictBytes(payload, &msg); err != nil {
		return json.Marshal(apiv1.ProvisionResult{OK: false, Message: "invalid control message: " + err.Error()})
	}
	switch msg.Type {
	case apiv1.TunnelControlProvision:
		if msg.Provision == nil {
			return json.Marshal(apiv1.ProvisionResult{OK: false, Message: "missing provisioning payload"})
		}
		return i.handleProvision(bindingID, msg.Provision)
	case apiv1.TunnelControlRevoke:
		reason := "provider revoked"
		if msg.Revoke != nil && msg.Revoke.Reason != "" {
			reason = msg.Revoke.Reason
		}
		// Answer first so the provider can finish its control exchange, then
		// tear the binding down. Revocation closes this tunnel.
		go func() {
			time.Sleep(100 * time.Millisecond)
			_ = i.revokeBinding(bindingID, reason)
		}()
		return json.Marshal(apiv1.ProvisionResult{OK: true, Message: reason})
	case apiv1.TunnelControlUpdate:
		if err := i.applyUpdate(bindingID, msg.Update); err != nil {
			return json.Marshal(apiv1.ProvisionResult{OK: false, Message: err.Error()})
		}
		return json.Marshal(apiv1.ProvisionResult{OK: true})
	default:
		return json.Marshal(apiv1.ProvisionResult{OK: false, Message: "unknown control message type"})
	}
}

func (i *Instance) handleProvision(bindingID string, cfg *apiv1.LighthouseConfig) ([]byte, error) {
	binding := i.bindingByID(bindingID)
	if binding == nil {
		return json.Marshal(apiv1.ProvisionResult{OK: false, Message: "no approved provider"})
	}
	if cfg.ProviderID != binding.ProviderID || cfg.NetworkID != binding.NetworkID {
		return json.Marshal(apiv1.ProvisionResult{OK: false, Message: "configuration is for a different provider or network"})
	}
	if err := i.validateConfig(cfg); err != nil {
		return json.Marshal(apiv1.ProvisionResult{OK: false, Message: err.Error()})
	}
	if cfg.ListenPort != binding.UDPPort {
		return json.Marshal(apiv1.ProvisionResult{OK: false, Message: fmt.Sprintf("provisioned listen port %d does not match the binding's UDP port %d", cfg.ListenPort, binding.UDPPort)})
	}
	if err := i.applyConfig(context.Background(), binding, cfg); err != nil {
		return json.Marshal(apiv1.ProvisionResult{OK: false, Message: err.Error()})
	}
	i.mu.Lock()
	if live := i.bindingByIDLocked(bindingID); live != nil {
		live.Provisioned = true
		live.LastProvision = time.Now()
		_ = SaveState(i.paths.StatePath, i.state)
	}
	i.mu.Unlock()
	return json.Marshal(apiv1.ProvisionResult{OK: true, Underlay: i.underlay(binding), UDPPort: binding.UDPPort})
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

func (i *Instance) applyConfig(ctx context.Context, binding *ProviderBinding, cfg *apiv1.LighthouseConfig) error {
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
	dir := i.bindingDir(binding.ID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	for name := range files {
		if err := os.Rename(filepath.Join(stage, name), filepath.Join(dir, name)); err != nil {
			return err
		}
	}
	finalConfig := filepath.Join(dir, "config.yml")
	// Write the final configuration atomically so a reader never observes a
	// partial file between promotion and reload.
	if err := writeAtomic(finalConfig, []byte(RenderNebulaConfig(cfg, dir, finalConfig)), 0o600); err != nil {
		return err
	}
	return i.runNebula(ctx, binding, binding.Provisioned)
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

func (i *Instance) runNebula(ctx context.Context, binding *ProviderBinding, reload bool) error {
	switch i.supervisionMode() {
	case supervisionCommands:
		return i.runNebulaCommands(ctx, binding, reload)
	case supervisionSystemd:
		// The configuration is installed atomically; the deployment unit owns
		// process supervision. Never call systemctl implicitly from a test or
		// an unprivileged operator process.
		i.warnSystemd()
		return nil
	default:
		child := i.ensureChild(binding)
		if reload {
			child.Reload()
		} else {
			child.Start()
		}
		return nil
	}
}

func (i *Instance) runNebulaCommands(ctx context.Context, binding *ProviderBinding, reload bool) error {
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
	cmd.Env = append(os.Environ(), i.bindingEnv(binding)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("start/reload Nebula: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func (i *Instance) bindingEnv(binding *ProviderBinding) []string {
	if binding == nil {
		return []string{"FNL_INSTANCE=" + i.state.InstanceID, "FNL_DIR=" + i.paths.Dir}
	}
	return []string{
		"FNL_INSTANCE=" + i.state.InstanceID,
		"FNL_DIR=" + i.paths.Dir,
		"FNL_BINDING=" + binding.ID,
		"FNL_NETWORK=" + binding.NetworkID,
		"FNL_CONFIG=" + filepath.Join(i.bindingDir(binding.ID), "config.yml"),
	}
}

// RevokeBinding removes one binding and closes only its endpoints and Nebula
// process. It never mints a replacement claim code.
func (i *Instance) RevokeBinding(id string) error {
	return i.revokeBinding(id, "operator revoked")
}

func (i *Instance) revokeBinding(id, reason string) error {
	binding := i.bindingByID(id)
	if binding == nil {
		return fmt.Errorf("binding %q not found", id)
	}
	// Stop supervision before the association is removed so a supervised
	// Nebula never keeps running past the binding it serves. A stop failure is
	// reported after the state is cleaned up so revocation still completes.
	stopErr := i.stopNebula(context.Background(), binding)
	i.mu.Lock()
	if at := i.tunnels[id]; at != nil {
		at.close()
		delete(i.tunnels, id)
	}
	if tl := i.listeners[binding.TransferPort]; tl != nil {
		tl.ln.Close()
		delete(i.listeners, binding.TransferPort)
	}
	kept := i.state.Bindings[:0]
	for _, b := range i.state.Bindings {
		if b.ID != id {
			kept = append(kept, b)
		}
	}
	i.state.Bindings = kept
	err := SaveState(i.paths.StatePath, i.state)
	i.mu.Unlock()
	if err != nil {
		return err
	}
	_ = reason
	if stopErr != nil {
		return fmt.Errorf("stop nebula: %w", stopErr)
	}
	return nil
}

// RevokeAll removes every binding.
func (i *Instance) RevokeAll() error {
	var firstErr error
	for _, b := range i.Bindings() {
		if err := i.revokeBinding(b.ID, "operator revoked all"); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (i *Instance) stopNebula(ctx context.Context, binding *ProviderBinding) error {
	switch i.supervisionMode() {
	case supervisionCommands:
		return i.stopNebulaCommands(ctx, binding)
	case supervisionSystemd:
		return nil
	default:
		i.mu.Lock()
		child := i.children[binding.ID]
		delete(i.children, binding.ID)
		i.mu.Unlock()
		if child == nil {
			return nil
		}
		cctx, cancel := context.WithTimeout(ctx, childStopTimeout)
		defer cancel()
		return child.Stop(cctx)
	}
}

func (i *Instance) stopNebulaCommands(ctx context.Context, binding *ProviderBinding) error {
	cmdline := i.cfg.NebulaStopCommand
	if cmdline == "" {
		return nil
	}
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, "/bin/sh", "-c", cmdline)
	cmd.Env = append(os.Environ(), i.bindingEnv(binding)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

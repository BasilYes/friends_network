package agent

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/basilyes/friends_network/internal/agentconfig"
	"github.com/basilyes/friends_network/internal/apiv1"
)

// Apply stages a state, validates it with Nebula, atomically swaps files, and
// reloads or restarts the membership instance. A validation failure leaves the
// previous files intact.
func (a *Agent) Apply(ctx context.Context, provider agentconfig.Provider, m *agentconfig.Membership, state *apiv1.State) error {
	if err := ValidateState(state, provider.ID, provider.NetworkID); err != nil {
		return err
	}
	if conflicts := a.applyConflicts(state, m); len(conflicts) > 0 {
		return fmt.Errorf("membership conflicts with existing configuration: %s", formatConflicts(conflicts))
	}
	if state.Revision < m.Revision {
		return nil
	}
	exposure, err := LoadExposure(agentconfig.ExposurePath(a.Dir))
	if err != nil {
		return err
	}
	rules := ExposureForState(exposure, state)
	if err := ValidateExposure(&agentconfig.Exposure{Expose: rules}, state, a.Cfg.Guardrails); err != nil {
		return fmt.Errorf("exposure policy: %w", err)
	}
	dir := a.MembershipDir(*m)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	snapshot, err := snapshotDir(dir)
	if err != nil {
		return err
	}
	stage, err := os.MkdirTemp(dir, ".stage-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	keyPEM, err := a.Keys.MembershipPrivateKeyPEM(m.Key)
	if err != nil {
		return err
	}
	files := map[string]string{
		"ca.crt":        strings.Join(state.Membership.CABundlePEM, ""),
		"host.crt":      state.Membership.CertPEM,
		"nebula.key":    keyPEM,
		"blocklist.txt": strings.Join(state.Membership.Blocklist, "\n"),
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(stage, name), []byte(content), 0o600); err != nil {
			return err
		}
	}
	stageConfig, err := RenderConfig(state, m, stage, rules)
	if err != nil {
		return err
	}
	stageConfigPath := filepath.Join(stage, "config.yml")
	if err := os.WriteFile(stageConfigPath, []byte(stageConfig), 0o600); err != nil {
		return err
	}
	if err := a.configTest(ctx, stageConfigPath); err != nil {
		return fmt.Errorf("nebula config test failed; keeping previous configuration: %w", err)
	}
	for name := range files {
		if err := os.Rename(filepath.Join(stage, name), filepath.Join(dir, name)); err != nil {
			_ = restoreDir(dir, snapshot)
			return err
		}
	}
	finalConfig, err := RenderConfig(state, m, dir, rules)
	if err != nil {
		_ = restoreDir(dir, snapshot)
		return err
	}
	configPath := filepath.Join(dir, "config.yml")
	if err := writeFileAtomic(configPath, []byte(finalConfig), 0o600); err != nil {
		_ = restoreDir(dir, snapshot)
		return err
	}
	if err := a.enableService(ctx, m); err != nil {
		_ = restoreDir(dir, snapshot)
		_ = a.reload(ctx, m, true)
		return fmt.Errorf("enable failed; previous configuration restored: %w", err)
	}
	restart := m.Revision == 0 || len(m.OverlayIPs) == 0 || !sameAddresses(m.OverlayIPs, state.Membership.OverlayIPs)
	if err := a.reload(ctx, m, restart); err != nil {
		_ = restoreDir(dir, snapshot)
		_ = a.reload(ctx, m, true)
		return fmt.Errorf("reload failed; previous configuration restored: %w", err)
	}
	if err := a.healthCheck(ctx, m); err != nil {
		_ = restoreDir(dir, snapshot)
		_ = a.reload(ctx, m, true)
		return fmt.Errorf("health check failed; previous configuration restored: %w", err)
	}
	m.Revision = state.Revision
	m.CertFingerprint = state.Membership.CertFingerprint
	m.NotAfter = state.Membership.NotAfter.UTC().Format(time.RFC3339)
	m.Groups = append([]string{}, state.Membership.Groups...)
	m.OverlayIPs = append([]string{}, state.Membership.OverlayIPs...)
	m.HostID = state.Membership.HostID
	m.HostName = state.Membership.HostName
	m.NetworkName = state.NetworkName
	copyState := *state
	m.State = &copyState
	return nil
}

func (a *Agent) applyConflicts(state *apiv1.State, self *agentconfig.Membership) []Conflict {
	others := map[string][]netip.Prefix{}
	for i := range a.Cfg.Memberships {
		m := &a.Cfg.Memberships[i]
		if m.Key == self.Key || m.State == nil {
			continue
		}
		others[m.ProviderID+"/"+m.NetworkName] = ParsePrefixes(m.State.AllowedCIDRs)
	}
	return DetectConflicts(ParsePrefixes(state.AllowedCIDRs), others, LocalRoutePrefixesExcluding(self.TUN))
}

func sameAddresses(a, b []string) bool {
	aa, bb := canonicalAddresses(a), canonicalAddresses(b)
	if len(aa) != len(bb) {
		return false
	}
	for i := range aa {
		if aa[i] != bb[i] {
			return false
		}
	}
	return true
}

func canonicalAddresses(in []string) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		if p, err := netip.ParsePrefix(s); err == nil {
			out = append(out, p.Addr().String())
			continue
		}
		if a, err := netip.ParseAddr(s); err == nil {
			out = append(out, a.String())
			continue
		}
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

func (a *Agent) configTest(ctx context.Context, configPath string) error {
	if a.RunConfigTest != nil {
		return a.RunConfigTest(configPath)
	}
	bin := a.Cfg.Guardrails.ConfigTestPath
	if bin == "" {
		bin = "nebula"
	}
	path, err := exec.LookPath(bin)
	if err != nil {
		return nil // structural validation only when Nebula is not installed
	}
	cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, path, "-test", "-config", configPath).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func (a *Agent) reload(ctx context.Context, m *agentconfig.Membership, restart bool) error {
	cmd := a.Cfg.Guardrails.ReloadCommand
	if restart || cmd == "" {
		cmd = a.Cfg.Guardrails.RestartCommand
	}
	if cmd == "" {
		return nil
	}
	if err := a.runServiceCommand(ctx, 30*time.Second, formatCommand(cmd, m.Service)); err != nil {
		return fmt.Errorf("reload instance: %w", err)
	}
	return nil
}

func (a *Agent) enableService(ctx context.Context, m *agentconfig.Membership) error {
	cmd := a.Cfg.Guardrails.EnableCommand
	if cmd == "" || m.Service == "" {
		return nil
	}
	if err := a.runServiceCommand(ctx, 30*time.Second, formatCommand(cmd, m.Service)); err != nil {
		return fmt.Errorf("enable instance: %w", err)
	}
	return nil
}

func (a *Agent) disableService(ctx context.Context, m *agentconfig.Membership) error {
	cmd := a.Cfg.Guardrails.DisableCommand
	if cmd == "" || m.Service == "" {
		return nil
	}
	if err := a.runServiceCommand(ctx, 30*time.Second, formatCommand(cmd, m.Service)); err != nil {
		return fmt.Errorf("disable instance: %w", err)
	}
	return nil
}

func (a *Agent) runServiceCommand(ctx context.Context, timeout time.Duration, cmd string) error {
	if cmd == "" {
		return nil
	}
	if a.RunCommand != nil {
		return a.RunCommand(cmd)
	}
	_, err := runShell(ctx, timeout, cmd)
	return err
}

// healthCheck confirms the instance is active after a reload. The command is
// local and configurable; an empty command skips the check.
func (a *Agent) healthCheck(ctx context.Context, m *agentconfig.Membership) error {
	cmd := a.Cfg.Guardrails.StatusCommand
	if cmd == "" {
		return nil
	}
	out, err := a.runStatus(ctx, formatCommand(cmd, m.Service))
	if err != nil {
		return fmt.Errorf("instance is not healthy: %w", err)
	}
	switch strings.ToLower(strings.TrimSpace(out)) {
	case "active", "running", "reloading":
		return nil
	default:
		return fmt.Errorf("instance state is %q", strings.TrimSpace(out))
	}
}

func formatCommand(cmd, service string) string {
	return strings.ReplaceAll(cmd, "%s", service)
}

func (a *Agent) runStatus(ctx context.Context, cmd string) (string, error) {
	if a.RunStatus != nil {
		return a.RunStatus(cmd)
	}
	return runShell(ctx, 15*time.Second, cmd)
}

func runShell(ctx context.Context, timeout time.Duration, cmd string) (string, error) {
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	out, err := exec.CommandContext(cctx, "/bin/sh", "-c", cmd).CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	return string(out), nil
}

type fileState struct {
	name   string
	data   []byte
	mode   os.FileMode
	exists bool
}

func snapshotDir(dir string) ([]fileState, error) {
	names := []string{"ca.crt", "host.crt", "nebula.key", "blocklist.txt", "config.yml"}
	out := make([]fileState, 0, len(names))
	for _, name := range names {
		path := filepath.Join(dir, name)
		b, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			out = append(out, fileState{name: name})
			continue
		}
		if err != nil {
			return nil, err
		}
		info, err := os.Stat(path)
		if err != nil {
			return nil, err
		}
		out = append(out, fileState{name: name, data: b, mode: info.Mode().Perm(), exists: true})
	}
	return out, nil
}

func restoreDir(dir string, snapshot []fileState) error {
	for _, f := range snapshot {
		path := filepath.Join(dir, f.name)
		if !f.exists {
			_ = os.Remove(path)
			continue
		}
		mode := f.mode
		if mode == 0 {
			mode = 0o600
		}
		if err := writeFileAtomic(path, f.data, mode); err != nil {
			return err
		}
	}
	return nil
}

// NeedsRenewal reports whether a certificate is at or below 50 percent of its
// lifetime.
func NeedsRenewal(notBefore, notAfter time.Time, now time.Time) bool {
	if notAfter.IsZero() || !notAfter.After(notBefore) {
		return false
	}
	total := notAfter.Sub(notBefore)
	remaining := notAfter.Sub(now)
	return remaining <= total/2
}

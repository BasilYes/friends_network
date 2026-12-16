package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"

	"gopkg.in/yaml.v3"

	"github.com/basilyes/friends_network/internal/agentconfig"
	"github.com/basilyes/friends_network/internal/apiv1"
)

// LoadExposure loads expose.yaml, returning an empty policy when it does not
// exist.
func LoadExposure(path string) (*agentconfig.Exposure, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return &agentconfig.Exposure{}, nil
		}
		return nil, err
	}
	var e agentconfig.Exposure
	if err := yaml.Unmarshal(b, &e); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	return &e, nil
}

// SaveExposure writes expose.yaml atomically without taking expose.lock. It is
// for tests and one-shot fixture setup; production paths use UpdateExposure.
func SaveExposure(path string, e *agentconfig.Exposure) error {
	agentconfig.SortExposure(e.Expose)
	b, err := yaml.Marshal(e)
	if err != nil {
		return err
	}
	return writeFileAtomic(path, b, 0o600)
}

func exposureLockPath(path string) string {
	return filepath.Join(filepath.Dir(path), "expose.lock")
}

func withExposureLock(path string, fn func() error) error {
	lockPath := exposureLockPath(path)
	if err := os.MkdirAll(filepath.Dir(lockPath), 0o700); err != nil {
		return err
	}
	lock, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return fmt.Errorf("open exposure lock: %w", err)
	}
	defer lock.Close()
	for {
		err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX)
		if err == nil {
			break
		}
		if errors.Is(err, syscall.EINTR) {
			continue
		}
		return fmt.Errorf("lock %s: %w", lockPath, err)
	}
	defer func() { _ = syscall.Flock(int(lock.Fd()), syscall.LOCK_UN) }()
	return fn()
}

// UpdateExposure reloads expose.yaml, applies mutate while holding an exclusive
// advisory lock on <dir>/expose.lock, and saves it atomically. The lock file is
// created lazily in the same directory as expose.yaml.
func UpdateExposure(path string, mutate func(*agentconfig.Exposure) error) (*agentconfig.Exposure, error) {
	if mutate == nil {
		return nil, fmt.Errorf("exposure update requires a mutation")
	}
	var out *agentconfig.Exposure
	err := withExposureLock(path, func() error {
		e, err := LoadExposure(path)
		if err != nil {
			return err
		}
		if err := mutate(e); err != nil {
			return err
		}
		if err := SaveExposure(path, e); err != nil {
			return err
		}
		out = e
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ValidateExposure validates entries using the provider's group catalog and
// host list, plus local allow/deny port guardrails.
func ValidateExposure(e *agentconfig.Exposure, state *apiv1.State, g agentconfig.Guardrails) error {
	catalog := map[string]bool{}
	for _, grp := range state.GroupsCatalog {
		catalog[grp] = true
	}
	hosts := map[string]bool{}
	for _, h := range state.Hosts {
		hosts[h] = true
	}
	hosts[state.Membership.HostName] = true
	denied := map[int]bool{}
	for _, p := range g.DeniedPorts {
		denied[p] = true
	}
	allowed := map[int]bool{}
	for _, p := range g.AllowedPorts {
		allowed[p] = true
	}
	for i, x := range e.Expose {
		if x.Network == "" {
			return fmt.Errorf("exposure %d: network is required", i)
		}
		if x.Port < 1 || x.Port > 65535 {
			return fmt.Errorf("exposure %d: port %d is out of range", i, x.Port)
		}
		if _, err := agentconfig.NormalizeProto(x.Proto); err != nil {
			return fmt.Errorf("exposure %d: %w", i, err)
		}
		if denied[x.Port] {
			return fmt.Errorf("port %d is on the local denied list", x.Port)
		}
		if len(allowed) > 0 && !allowed[x.Port] {
			return fmt.Errorf("port %d is not on the local allowed list", x.Port)
		}
		if len(x.Allow) == 0 {
			return fmt.Errorf("exposure %d: at least one group or host is required", i)
		}
		for _, a := range x.Allow {
			if strings.HasPrefix(a, "host:") {
				h := strings.TrimPrefix(a, "host:")
				if !hosts[h] {
					return fmt.Errorf("exposure %d: unknown host %q", i, h)
				}
				continue
			}
			if !catalog[a] {
				return fmt.Errorf("exposure %d: unknown group %q", i, a)
			}
		}
	}
	return nil
}

// AddExposure appends an entry and saves it under the exposure lock.
func AddExposure(path string, entry agentconfig.ExposeEntry) error {
	_, err := UpdateExposure(path, func(e *agentconfig.Exposure) error {
		e.Expose = append(e.Expose, entry)
		return nil
	})
	return err
}

// RemoveExposure removes entries matching network and service (or port) under
// the exposure lock.
func RemoveExposure(path, network, service string, port int) (int, error) {
	removed := 0
	_, err := UpdateExposure(path, func(e *agentconfig.Exposure) error {
		out := e.Expose[:0]
		removed = 0
		for _, x := range e.Expose {
			match := x.Network == network && ((service != "" && x.Service == service) || (service == "" && port == x.Port))
			if match {
				removed++
				continue
			}
			out = append(out, x)
		}
		e.Expose = out
		return nil
	})
	return removed, err
}

// ExposureForState returns entries scoped to one membership.
func ExposureForState(e *agentconfig.Exposure, state *apiv1.State) []agentconfig.ExposeEntry {
	var out []agentconfig.ExposeEntry
	want := state.NetworkID
	for _, x := range e.Expose {
		if x.Network == state.NetworkName || x.Network == state.ProviderName+"/"+state.NetworkName || x.Network == want {
			out = append(out, x)
		}
	}
	agentconfig.SortExposure(out)
	return out
}

// EffectiveRules converts local entries to the reportable rule form.
func EffectiveRules(e []agentconfig.ExposeEntry, network string) []apiv1.ExposureRule {
	out := make([]apiv1.ExposureRule, 0, len(e))
	for _, x := range e {
		out = append(out, apiv1.ExposureRule{Network: network, Service: x.Service, Port: x.Port,
			Proto: x.Proto, Allow: append([]string{}, x.Allow...)})
	}
	return out
}

// MarshalExposure is a helper for tests.
func MarshalExposure(e *agentconfig.Exposure) []byte {
	b, _ := json.Marshal(e)
	return b
}

// SortHosts returns sorted host names.
func SortHosts(h []string) []string { out := append([]string{}, h...); sort.Strings(out); return out }

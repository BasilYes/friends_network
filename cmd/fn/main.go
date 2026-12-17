package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/basilyes/friends_network/internal/agent"
	"github.com/basilyes/friends_network/internal/agentconfig"
	"github.com/basilyes/friends_network/internal/version"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "fn:", err)
		os.Exit(1)
	}
}

const defaultAgentDir = "/var/lib/friendsnet/agent"

// defaultDirBase holds the built-in agent directory used when FN_DIR is unset.
// Production initializes it to defaultAgentDir; only tests override it so CLI
// flows can run against temporary directories. Because it is a package-level
// variable, tests that mutate it must not use t.Parallel.
var defaultDirBase = defaultAgentDir

func defaultDir() string {
	if v := os.Getenv("FN_DIR"); v != "" {
		return v
	}
	return defaultDirBase
}

func run(args []string) error {
	if len(args) == 0 {
		usage()
		return fmt.Errorf("missing command")
	}
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "version":
		fmt.Println(version.String("fn"))
		return nil
	case "join":
		return cmdJoin(rest)
	case "status":
		return cmdStatus(rest)
	case "provider":
		return cmdProvider(rest)
	case "sync":
		return cmdSync(rest)
	case "daemon":
		return cmdDaemon(rest)
	case "leave":
		return cmdLeave(rest)
	case "expose":
		return cmdExpose(rest)
	case "help", "-h", "--help":
		usage()
		return nil
	default:
		usage()
		return fmt.Errorf("unknown command %q", cmd)
	}
}

func usage() { usageTo(os.Stderr) }

func usageTo(w io.Writer) {
	fmt.Fprintf(w, `fn - friendsnet device agent

Usage:
  fn version
  fn join URL [--name NAME] [--yes] [--expected-cp FP] [--expected-ca FP]
  fn status [--json]
  fn provider ls
  fn sync [--membership KEY]
  fn daemon [--interval SECONDS]
  fn leave PROVIDER/NETWORK
  fn expose add --network NET --service NAME --port N [--proto tcp] --allow g1,g2
  fn expose ls
  fn expose rm --network NET --service NAME
  fn expose rm --network NET --port N

The agent directory defaults to $FN_DIR or %s.
`, defaultAgentDir)
}

func open(dir string) (*agent.Agent, error) { return agent.Open(dir) }

func cmdJoin(args []string) error {
	fs := flag.NewFlagSet("join", flag.ContinueOnError)
	dir := fs.String("dir", defaultDir(), "")
	name := fs.String("name", "", "host name")
	yes := fs.Bool("yes", false, "do not prompt")
	cp := fs.String("expected-cp", "", "expected control-plane fingerprint")
	ca := fs.String("expected-ca", "", "expected CA fingerprint")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("usage: fn join URL")
	}
	a, err := open(*dir)
	if err != nil {
		return err
	}
	result, err := a.Join(context.Background(), fs.Arg(0), agent.JoinOptions{
		Yes: *yes, ExpectedControlPlane: *cp, ExpectedCA: *ca, Name: *name,
		Confirm: func(p agent.JoinPreview) error {
			fmt.Printf("Provider:            %s\n", p.ProviderName)
			fmt.Printf("Network:             %s\n", p.NetworkName)
			fmt.Printf("Control-plane pin:   %s\n", p.ControlPlaneFingerprint)
			fmt.Printf("CA fingerprint:      %s\n", p.CAFingerprint)
			fmt.Printf("Transfer endpoints:  %s\n", strings.Join(p.Endpoints, ", "))
			if p.ProposedName != "" {
				fmt.Printf("Proposed host name:  %s\n", p.ProposedName)
			}
			if len(p.ProposedGroups) > 0 {
				fmt.Printf("Proposed groups:     %s\n", strings.Join(p.ProposedGroups, ", "))
			}
			fmt.Print("Enroll this device? [y/N] ")
			line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
			line = strings.ToLower(strings.TrimSpace(line))
			if line != "y" && line != "yes" {
				return fmt.Errorf("enrollment cancelled")
			}
			return nil
		},
		OnEnrolled: func(p agent.JoinPreview) {
			fmt.Printf("Assigned host:       %s\n", p.HostName)
			fmt.Printf("Assigned addresses:  %s\n", strings.Join(p.Addresses, ", "))
			fmt.Printf("Assigned groups:     %s\n", strings.Join(p.Groups, ", "))
		},
	})
	if err != nil {
		return err
	}
	fmt.Printf("joined %s/%s\n  host:      %s\n  addresses: %s\n  groups:    %s\n  endpoint:  %s\n",
		result.Provider.Name, result.Provider.NetworkName, result.Membership.HostName,
		strings.Join(result.State.Membership.OverlayIPs, ", "), strings.Join(result.State.Membership.Groups, ", "), result.Endpoint)
	for _, hint := range result.Membership.ExposureHints {
		fmt.Printf("advisory exposure hint (not applied): %s port %d to %v\n", hint.Service, hint.Port, hint.Allow)
	}
	return nil
}

func cmdStatus(args []string) error {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	dir := fs.String("dir", defaultDir(), "")
	asJSON := fs.Bool("json", false, "")
	if err := fs.Parse(args); err != nil {
		return err
	}
	a, err := open(*dir)
	if err != nil {
		return err
	}
	st := a.BuildStatus()
	if *asJSON {
		b, _ := json.MarshalIndent(st, "", "  ")
		fmt.Println(string(b))
		return nil
	}
	for _, w := range st.Warnings {
		fmt.Printf("WARNING: %s\n", w)
	}
	for _, p := range st.Providers {
		fmt.Printf("provider %s (%s) network %s\n  control-plane: %s  ca: %s\n  endpoints: %s\n",
			p.Name, p.ID, p.Network, p.ControlPlaneFingerprint, p.CAFingerprint, strings.Join(p.Endpoints, ", "))
	}
	if len(st.Memberships) == 0 {
		fmt.Println("no memberships")
		return nil
	}
	for _, m := range st.Memberships {
		warn := ""
		if m.ExpiryWarning {
			warn = "  WARNING: expiring"
		}
		fmt.Printf("%s/%s\n  host: %s  tun: %s  service: %s\n  addresses: %s\n  groups: %s\n  cert expires: %s%s\n  revision: %d  instance: %s  endpoint: %s\n",
			m.Provider, m.Network, m.HostName, m.TUN, m.Service,
			strings.Join(m.Addresses, ", "), strings.Join(m.Groups, ", "), m.CertExpiry, warn, m.Revision, m.Instance, m.Endpoint)
		if len(m.Exposure) > 0 {
			for _, e := range m.Exposure {
				fmt.Printf("  expose %s %d/%s to %v\n", e.Service, e.Port, e.Proto, e.Allow)
			}
		}
	}
	return nil
}

func cmdProvider(args []string) error {
	if len(args) == 0 || args[0] != "ls" {
		return fmt.Errorf("usage: fn provider ls")
	}
	fs := flag.NewFlagSet("provider ls", flag.ContinueOnError)
	dir := fs.String("dir", defaultDir(), "")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	a, err := open(*dir)
	if err != nil {
		return err
	}
	for _, p := range a.Cfg.Providers {
		var eps []string
		for _, ep := range p.TransferEndpoints {
			eps = append(eps, ep.Address)
		}
		fmt.Printf("%s\t%s\tprovider=%s\n  control-plane: %s\n  ca: %s\n  endpoints: %s\n", p.Name, p.NetworkName, p.ID,
			p.ControlPlaneFingerprint, p.CAFingerprint, strings.Join(eps, ", "))
	}
	return nil
}

func cmdSync(args []string) error {
	fs := flag.NewFlagSet("sync", flag.ContinueOnError)
	dir := fs.String("dir", defaultDir(), "")
	key := fs.String("membership", "", "")
	if err := fs.Parse(args); err != nil {
		return err
	}
	a, err := open(*dir)
	if err != nil {
		return err
	}
	results := a.Sync(context.Background(), *key)
	for _, r := range results {
		status := "ok"
		if r.Unreachable {
			status = "provider unreachable"
		}
		if r.Error != "" && !r.Unreachable {
			status = r.Error
		}
		fmt.Printf("%s\t%s\trev=%d%s\n", r.Key, status, r.Revision, ifStr(r.Applied, " applied"))
	}
	return nil
}

func ifStr(b bool, s string) string {
	if b {
		return s
	}
	return ""
}

// daemonBackoffCap bounds how long the daemon waits between passes when every
// membership is unreachable.
const daemonBackoffCap = 15 * time.Minute

// nextDaemonWait returns the sleep before the next daemon pass and the backoff
// to carry forward. An all-unreachable pass doubles the backoff up to the cap;
// any reachable membership resets it to the poll interval.
func nextDaemonWait(allDown bool, interval, backoff time.Duration) (wait, next time.Duration) {
	if !allDown {
		return interval, interval
	}
	if backoff < daemonBackoffCap {
		return backoff, backoff * 2
	}
	return backoff, backoff
}

func cmdDaemon(args []string) error {
	fs := flag.NewFlagSet("daemon", flag.ContinueOnError)
	dir := fs.String("dir", defaultDir(), "")
	interval := fs.Int("interval", 60, "poll interval seconds")
	if err := fs.Parse(args); err != nil {
		return err
	}
	a, err := open(*dir)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	intervalDur := time.Duration(*interval) * time.Second
	backoff := intervalDur
	for {
		results := a.Sync(ctx, "")
		allDown := len(results) > 0
		for _, r := range results {
			if r.Error != "" || r.Unreachable {
				fmt.Fprintf(os.Stderr, "%s: %s\n", r.Key, firstNonEmpty(r.Error, "unreachable"))
			}
			if !r.Unreachable {
				allDown = false
			}
		}
		var wait time.Duration
		wait, backoff = nextDaemonWait(allDown, intervalDur, backoff)
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(wait):
		}
	}
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func cmdLeave(args []string) error {
	fs := flag.NewFlagSet("leave", flag.ContinueOnError)
	dir := fs.String("dir", defaultDir(), "")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 || !strings.Contains(fs.Arg(0), "/") {
		return fmt.Errorf("usage: fn leave PROVIDER/NETWORK")
	}
	parts := strings.SplitN(fs.Arg(0), "/", 2)
	a, err := open(*dir)
	if err != nil {
		return err
	}
	var key string
	for _, m := range a.Cfg.Memberships {
		p, _ := a.Cfg.FindProvider(m.ProviderID, m.NetworkID)
		if p != nil && (p.Name == parts[0] || p.ID == parts[0]) && (m.NetworkName == parts[1] || m.NetworkID == parts[1]) {
			key = m.Key
			break
		}
	}
	if key == "" {
		return fmt.Errorf("membership %s not found", fs.Arg(0))
	}
	m, _ := a.Cfg.FindMembershipByKey(key)
	if err := a.Leave(context.Background(), m.ProviderID, m.NetworkID); err != nil {
		return err
	}
	fmt.Printf("left %s; other memberships were not changed\n", fs.Arg(0))
	return nil
}

func cmdExpose(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("expose subcommand required")
	}
	switch args[0] {
	case "add":
		fs := flag.NewFlagSet("expose add", flag.ContinueOnError)
		dir := fs.String("dir", defaultDir(), "")
		network := fs.String("network", "", "membership network")
		service := fs.String("service", "", "service name")
		port := fs.Int("port", 0, "port")
		proto := fs.String("proto", "tcp", "protocol")
		allow := fs.String("allow", "", "groups and host:name entries")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		a, err := open(*dir)
		if err != nil {
			return err
		}
		m, st, err := a.FindState(*network)
		if err != nil {
			return err
		}
		entry := agentconfig.ExposeEntry{Network: *network, Service: *service, Port: *port, Proto: *proto, Allow: split(*allow)}
		if _, err := agent.UpdateExposure(agentconfig.ExposurePath(a.Dir), func(e *agentconfig.Exposure) error {
			e.Expose = append(e.Expose, entry)
			return agent.ValidateExposure(e, st, a.Cfg.Guardrails)
		}); err != nil {
			return err
		}
		p, _ := a.Cfg.FindProvider(m.ProviderID, m.NetworkID)
		if err := a.Apply(context.Background(), *p, m, st); err != nil {
			return err
		}
		if err := a.MergeMembership(*m); err != nil {
			return err
		}
		fmt.Println("exposure added and applied")
		return nil
	case "ls":
		fs := flag.NewFlagSet("expose ls", flag.ContinueOnError)
		dir := fs.String("dir", defaultDir(), "")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		a, err := open(*dir)
		if err != nil {
			return err
		}
		e, err := agent.LoadExposure(agentconfig.ExposurePath(a.Dir))
		if err != nil {
			return err
		}
		for _, x := range e.Expose {
			fmt.Printf("%s\t%s\t%d/%s\tallow=%s\n", x.Network, x.Service, x.Port, x.Proto, strings.Join(x.Allow, ","))
		}
		return nil
	case "rm":
		fs := flag.NewFlagSet("expose rm", flag.ContinueOnError)
		dir := fs.String("dir", defaultDir(), "")
		network := fs.String("network", "", "")
		service := fs.String("service", "", "")
		port := fs.Int("port", 0, "")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		a, err := open(*dir)
		if err != nil {
			return err
		}
		n, err := agent.RemoveExposure(agentconfig.ExposurePath(a.Dir), *network, *service, *port)
		if err != nil {
			return err
		}
		m, st, err := a.FindState(*network)
		if err == nil {
			p, _ := a.Cfg.FindProvider(m.ProviderID, m.NetworkID)
			if err := a.Apply(context.Background(), *p, m, st); err != nil {
				return err
			}
			if err := a.MergeMembership(*m); err != nil {
				return err
			}
		}
		fmt.Printf("removed %d exposure(s)\n", n)
		return nil
	default:
		return fmt.Errorf("unknown expose subcommand %q", args[0])
	}
}

func archName() string { return runtime.GOARCH }

func split(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

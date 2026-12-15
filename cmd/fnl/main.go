package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/basilyes/friends_network/internal/lighthouse"
	"github.com/basilyes/friends_network/internal/localpath"
	"github.com/basilyes/friends_network/internal/version"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "fnl:", err)
		os.Exit(1)
	}
}

func defaultDir() string {
	return localpath.DefaultDir("lighthouse", "FNL_DIR")
}

func run(args []string) error {
	if len(args) == 0 {
		usage()
		return fmt.Errorf("missing command")
	}
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "version":
		fmt.Println(version.String("fnl"))
		return nil
	case "serve":
		return cmdServe(rest)
	case "status":
		return cmdStatus(rest)
	case "health":
		return cmdHealth(rest)
	case "claim":
		return cmdClaim(rest)
	case "revoke":
		return cmdRevoke(rest)
	case "help", "-h", "--help":
		usage()
		return nil
	default:
		usage()
		return fmt.Errorf("unknown command %q", cmd)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `fnl - friendsnet lighthouse / transfer node

Usage:
  fnl version
  fnl serve [--dir DIR] [--nebula-mode auto|child|systemd]
  fnl status [--dir DIR] [--json]
  fnl health [--dir DIR]
  fnl claim code [--ttl 1h]
  fnl claim ls
  fnl claim accept ID
  fnl claim reject ID
  fnl revoke [--dir DIR] [--id ID | --network NAME | --all]

The lighthouse directory defaults to $FNL_DIR or
$XDG_DATA_HOME/friendsnet/lighthouse (normally ~/.local/share/friendsnet/lighthouse);
--dir overrides both. Write config.json there by hand (minimal example:
{"public_host": "lh.example.net"}). The first "fnl serve" creates state.json with
the instance identity, Nebula keypair, and self-signed TLS certificate; it never
mints a claim URL. Mint a single-use claim URL with "fnl claim code".
The operator admin endpoint binds loopback only.`)
}

func cmdServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	dir := fs.String("dir", defaultDir(), "")
	nebulaMode := fs.String("nebula-mode", "", "auto, child, or systemd")
	if err := fs.Parse(args); err != nil {
		return err
	}
	inst, err := lighthouse.OpenOrInitialize(*dir)
	if err != nil {
		return err
	}
	if *nebulaMode != "" {
		if err := inst.SetNebulaMode(*nebulaMode); err != nil {
			return err
		}
	}
	st := inst.Status()
	fmt.Printf("lighthouse %s\n", st.InstanceID)
	fmt.Printf("claim/tunnel listener on %s\n", inst.Config().ClaimAddr)
	fmt.Printf("admin http://%s\n", inst.Config().AdminAddr)
	if len(st.Bindings) == 0 {
		fmt.Println("no provider bound; run `fnl claim code` to mint a claim URL")
	}
	for _, b := range st.Bindings {
		fmt.Printf("binding %s: provider %s (%s) network %s transfer port %d udp port %d\n",
			b.ID, b.ProviderName, b.ProviderID, b.NetworkName, b.TransferPort, b.UDPPort)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	return inst.Run(ctx)
}

func adminBase(dir string) (string, error) {
	cfg, err := lighthouse.LoadConfig(lighthouse.Layout(dir).ConfigPath)
	if err != nil {
		return "", err
	}
	addr := cfg.AdminAddr
	if strings.HasPrefix(addr, "0.0.0.0:") {
		addr = "127.0.0.1:" + strings.TrimPrefix(addr, "0.0.0.0:")
	}
	return "http://" + addr, nil
}

func adminGet(dir, path string, out any) error {
	base, err := adminBase(dir)
	if err != nil {
		return err
	}
	resp, err := http.Get(base + path)
	if err != nil {
		return fmt.Errorf("lighthouse admin is not running: %w", err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode != 200 {
		return fmt.Errorf("admin error: %s", strings.TrimSpace(string(b)))
	}
	return json.Unmarshal(b, out)
}

func adminPost(dir, path string) (map[string]string, error) {
	base, err := adminBase(dir)
	if err != nil {
		return nil, err
	}
	resp, err := http.Post(base+path, "application/json", bytes.NewReader(nil))
	if err != nil {
		return nil, fmt.Errorf("lighthouse admin is not running: %w", err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	var out map[string]string
	_ = json.Unmarshal(b, &out)
	if resp.StatusCode != 200 {
		return out, fmt.Errorf("%s", strings.TrimSpace(string(b)))
	}
	return out, nil
}

func cmdStatus(args []string) error {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	dir := fs.String("dir", defaultDir(), "")
	asJSON := fs.Bool("json", false, "")
	if err := fs.Parse(args); err != nil {
		return err
	}
	var st lighthouse.Status
	if err := adminGet(*dir, "/status", &st); err != nil {
		inst, oerr := lighthouse.Open(*dir)
		if oerr != nil {
			return oerr
		}
		st = inst.Status()
	}
	if *asJSON {
		b, _ := json.MarshalIndent(st, "", "  ")
		fmt.Println(string(b))
		return nil
	}
	fmt.Printf("instance: %s (%s)\n", st.InstanceID, st.Name)
	fmt.Printf("public host: %s  udp range: %d-%d\n", st.PublicHost, st.UDPPortStart, st.UDPPortEnd)
	if !st.ClaimReady {
		fmt.Printf("claim code: none active\n")
	} else {
		fmt.Printf("claim code: ready (expires %s)\n", st.ClaimExpiry.Format(time.RFC3339))
	}
	if st.ClaimRequireApproval {
		fmt.Printf("claim approval: required\n")
	}
	if len(st.Bindings) == 0 {
		fmt.Println("bindings: none; run `fnl claim code` to mint a claim URL")
	}
	for _, b := range st.Bindings {
		fmt.Printf("binding: %s provider=%s (%s) network=%s (%s)\n", b.ID, b.ProviderName, b.ProviderID, b.NetworkName, b.NetworkID)
		fmt.Printf("  transfer: %s  udp: %d  tunnel online: %v\n", b.TransferAddress, b.UDPPort, b.TunnelOnline)
		fmt.Printf("  provisioned: %v  last provision: %s\n", b.Provisioned, b.LastProvision.Format(time.RFC3339))
	}
	for _, p := range st.PendingClaims {
		fmt.Printf("pending claim: %s provider=%s (%s) fp=%s\n", p.ID, p.ProviderName, p.ProviderID, p.ControlPlaneFingerprint)
	}
	return nil
}

// cmdHealth is a liveness probe for the loopback admin endpoint. Unlike
// `fnl status` it never falls back to reading local state, so it reports a dead
// control plane as unhealthy.
func cmdHealth(args []string) error {
	fs := flag.NewFlagSet("health", flag.ContinueOnError)
	dir := fs.String("dir", defaultDir(), "")
	if err := fs.Parse(args); err != nil {
		return err
	}
	base, err := adminBase(*dir)
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(base + "/status")
	if err != nil {
		return fmt.Errorf("lighthouse admin is not reachable: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
		return fmt.Errorf("lighthouse admin returned %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	return nil
}

func cmdClaim(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: fnl claim code|ls|accept|reject")
	}
	sub := args[0]
	rest := args[1:]
	switch sub {
	case "code":
		fs := flag.NewFlagSet("claim code", flag.ContinueOnError)
		dir := fs.String("dir", defaultDir(), "")
		ttl := fs.String("ttl", "1h", "claim URL lifetime")
		if err := fs.Parse(rest); err != nil {
			return err
		}
		if fs.NArg() != 0 {
			return fmt.Errorf("usage: fnl claim code [--ttl 1h]")
		}
		d, err := time.ParseDuration(*ttl)
		if err != nil || d <= 0 {
			return fmt.Errorf("invalid --ttl %q", *ttl)
		}
		out, err := adminPost(*dir, "/claim-code?ttl="+url.QueryEscape(d.String()))
		if err != nil {
			return err
		}
		fmt.Println(out["claim_url"])
		if exp := out["expires_at"]; exp != "" {
			fmt.Printf("expires: %s\n", exp)
		}
		return nil
	case "ls":
		fs := flag.NewFlagSet("claim ls", flag.ContinueOnError)
		dir := fs.String("dir", defaultDir(), "")
		if err := fs.Parse(rest); err != nil {
			return err
		}
		var pending []lighthouse.PendingClaim
		if err := adminGet(*dir, "/claims", &pending); err != nil {
			return err
		}
		if len(pending) == 0 {
			fmt.Println("no pending claims")
			return nil
		}
		for _, p := range pending {
			fmt.Printf("%s\tprovider=%s (%s)\tnetwork=%s\tfp=%s\tat=%s\n", p.ID, p.ProviderName, p.ProviderID, p.NetworkName, p.ControlPlaneFingerprint, p.CreatedAt.Format(time.RFC3339))
		}
		return nil
	case "accept", "reject":
		fs := flag.NewFlagSet("claim "+sub, flag.ContinueOnError)
		dir := fs.String("dir", defaultDir(), "")
		if err := fs.Parse(rest); err != nil {
			return err
		}
		if fs.NArg() != 1 {
			return fmt.Errorf("usage: fnl claim %s ID", sub)
		}
		out, err := adminPost(*dir, "/claims/"+sub+"?id="+url.QueryEscape(fs.Arg(0)))
		if err != nil {
			return err
		}
		fmt.Println(out["status"])
		return nil
	default:
		return fmt.Errorf("unknown claim subcommand %q", sub)
	}
}

func cmdRevoke(args []string) error {
	fs := flag.NewFlagSet("revoke", flag.ContinueOnError)
	dir := fs.String("dir", defaultDir(), "")
	id := fs.String("id", "", "binding ID")
	network := fs.String("network", "", "network name")
	all := fs.Bool("all", false, "revoke every binding")
	if err := fs.Parse(args); err != nil {
		return err
	}
	q := url.Values{}
	if *id != "" {
		q.Set("id", *id)
	}
	if *network != "" {
		q.Set("network", *network)
	}
	if *all {
		q.Set("all", "1")
	}
	out, err := adminPost(*dir, "/revoke?"+q.Encode())
	if err != nil {
		return err
	}
	fmt.Println(out["status"])
	return nil
}

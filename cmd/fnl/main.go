package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/basilyes/friends_network/internal/lighthouse"
	"github.com/basilyes/friends_network/internal/version"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "fnl:", err)
		os.Exit(1)
	}
}

func defaultDir() string {
	if v := os.Getenv("FNL_DIR"); v != "" {
		return v
	}
	return "./data/fnl"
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
	case "init":
		return cmdInit(rest)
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
	case "claim-code":
		return cmdClaimCode(rest)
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
  fnl init --public-host HOST [--dir DIR] [--name NAME] [--claim-port N]
  fnl serve [--dir DIR]
  fnl status [--json]
  fnl health [--dir DIR]
  fnl claim ls
  fnl claim accept ID
  fnl claim reject ID
  fnl revoke
  fnl claim-code

The lighthouse directory defaults to $FNL_DIR or ./data/fnl.
The operator admin endpoint binds loopback only.`)
}

func cmdInit(args []string) error {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	dir := fs.String("dir", defaultDir(), "")
	name := fs.String("name", "lighthouse", "")
	publicHost := fs.String("public-host", "", "public hostname or IP")
	claimAddr := fs.String("claim-addr", "", "")
	adminAddr := fs.String("admin-addr", "", "")
	claimPort := fs.Int("claim-port", 9443, "")
	start := fs.Int("transfer-start", 20000, "")
	end := fs.Int("transfer-end", 20100, "")
	udp := fs.Int("udp-port", 4242, "")
	if err := fs.Parse(args); err != nil {
		return err
	}
	res, err := lighthouse.Init(lighthouse.InitOptions{Dir: *dir, Name: *name, PublicHost: *publicHost,
		ClaimAddr: *claimAddr, AdminAddr: *adminAddr, ClaimPort: *claimPort,
		TransferPortStart: *start, TransferPortEnd: *end, UDPPort: *udp})
	if err != nil {
		return err
	}
	fmt.Printf("Lighthouse initialized at %s\n", res.Dir)
	fmt.Printf("Instance ID: %s\n", res.InstanceID)
	fmt.Printf("TLS pin:     %s\n", res.TLSPin)
	fmt.Printf("\nClaim URL (single use, expires in 1 hour):\n%s\n", res.ClaimURL)
	fmt.Println("\nShare this URL with the provider administrator over a trusted channel.")
	fmt.Println("Run `fnl serve` and then approve the pending claim with `fnl claim accept ID`.")
	return nil
}

func cmdServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	dir := fs.String("dir", defaultDir(), "")
	if err := fs.Parse(args); err != nil {
		return err
	}
	inst, err := lighthouse.Open(*dir)
	if err != nil {
		return err
	}
	st := inst.Status()
	fmt.Printf("lighthouse %s\n", st.InstanceID)
	fmt.Printf("claim/tunnel listener on %s\n", inst.Config().ClaimAddr)
	fmt.Printf("admin http://%s\n", inst.Config().AdminAddr)
	if st.Provider != nil {
		fmt.Printf("provider %s (%s) transfer port %d\n", st.Provider.ProviderName, st.Provider.ProviderID, st.Provider.TransferPort)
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
			return err
		}
		st = inst.Status()
	}
	if *asJSON {
		b, _ := json.MarshalIndent(st, "", "  ")
		fmt.Println(string(b))
		return nil
	}
	fmt.Printf("instance: %s (%s)\n", st.InstanceID, st.Name)
	fmt.Printf("public host: %s  udp: %d\n", st.PublicHost, st.UDPPort)
	if st.Provider == nil {
		fmt.Printf("provider: none; claim ready: %v (expires %s)\n", st.ClaimReady, st.ClaimExpiry.Format(time.RFC3339))
	} else {
		fmt.Printf("provider: %s (%s) network %s\n", st.Provider.ProviderName, st.Provider.ProviderID, st.Provider.NetworkName)
		fmt.Printf("transfer endpoint: %s  tunnel online: %v\n", st.Provider.TransferAddress, st.TunnelOnline)
		fmt.Printf("provisioned: %v  last provision: %s\n", st.Provisioned, st.LastProvision.Format(time.RFC3339))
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
		return fmt.Errorf("usage: fnl claim ls|accept|reject")
	}
	fs := flag.NewFlagSet("claim", flag.ContinueOnError)
	dir := fs.String("dir", defaultDir(), "")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	switch args[0] {
	case "ls":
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
		if fs.NArg() != 1 {
			return fmt.Errorf("usage: fnl claim %s ID", args[0])
		}
		out, err := adminPost(*dir, "/claims/"+args[0]+"?id="+fs.Arg(0))
		if err != nil {
			return err
		}
		fmt.Println(out["status"])
		return nil
	default:
		return fmt.Errorf("unknown claim subcommand %q", args[0])
	}
}

func cmdRevoke(args []string) error {
	fs := flag.NewFlagSet("revoke", flag.ContinueOnError)
	dir := fs.String("dir", defaultDir(), "")
	if err := fs.Parse(args); err != nil {
		return err
	}
	out, err := adminPost(*dir, "/revoke")
	if err != nil {
		return err
	}
	fmt.Printf("provider revoked; transfer port closed\nnew claim URL: %s\n", out["claim_url"])
	return nil
}

func cmdClaimCode(args []string) error {
	fs := flag.NewFlagSet("claim-code", flag.ContinueOnError)
	dir := fs.String("dir", defaultDir(), "")
	if err := fs.Parse(args); err != nil {
		return err
	}
	out, err := adminPost(*dir, "/claim-code")
	if err != nil {
		return err
	}
	fmt.Println(out["claim_url"])
	return nil
}

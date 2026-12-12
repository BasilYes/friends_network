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
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/basilyes/friends_network/internal/lighthouse"
	"github.com/basilyes/friends_network/internal/localpath"
	"github.com/basilyes/friends_network/internal/prompt"
	"github.com/basilyes/friends_network/internal/userservice"
	"github.com/basilyes/friends_network/internal/version"
)

// newInstaller is replaceable in tests so CLI initialization never reaches the
// real systemd user manager.
var newInstaller = userservice.NewInstaller

// isTerminal is replaceable in tests so the interactive prompt flow can be
// exercised without a real pseudo-terminal.
var isTerminal = prompt.IsTerminal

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
           [--transfer-start N] [--transfer-end N] [--udp-port N]
           [--nebula-mode auto|child|systemd] [--yes] [--service|--no-service]
  fnl serve [--dir DIR] [--nebula-mode auto|child|systemd]
  fnl status [--json]
  fnl health [--dir DIR]
  fnl claim ls
  fnl claim accept ID
  fnl claim reject ID
  fnl revoke
  fnl claim-code

The lighthouse directory defaults to $FNL_DIR or
$XDG_DATA_HOME/friendsnet/lighthouse (normally ~/.local/share/friendsnet/lighthouse).
On a terminal, "fnl init" prompts for the setup values and installs a systemd
user service that supervises Nebula as a child; --yes disables prompting and
--no-service skips the service.
The operator admin endpoint binds loopback only.`)
}

func cmdInit(args []string) error {
	return runInit(args, os.Stdin, os.Stdout, os.Stderr)
}

// runInit is the testable initialization flow. It never prompts when the
// streams are not terminals or --yes is set, and it never touches the user
// manager when --no-service is set.
func runInit(args []string, in io.Reader, out, errOut io.Writer) error {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	fs.SetOutput(errOut)
	defDir := defaultDir()
	dir := fs.String("dir", defDir, "")
	name := fs.String("name", "lighthouse", "")
	publicHost := fs.String("public-host", "", "public hostname or IP")
	claimAddr := fs.String("claim-addr", "", "")
	adminAddr := fs.String("admin-addr", "", "")
	claimPort := fs.Int("claim-port", 9443, "")
	start := fs.Int("transfer-start", 20000, "")
	end := fs.Int("transfer-end", 20100, "")
	udp := fs.Int("udp-port", 4242, "")
	nebulaMode := fs.String("nebula-mode", "", "auto, child, or systemd")
	yes := fs.Bool("yes", false, "use flags and defaults without prompting")
	service := fs.Bool("service", false, "install and start a systemd user service")
	noService := fs.Bool("no-service", false, "do not install a systemd user service")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *service && *noService {
		return fmt.Errorf("--service and --no-service are mutually exclusive")
	}
	if !lighthouse.ValidNebulaMode(*nebulaMode) {
		return fmt.Errorf("invalid --nebula-mode %q (want auto, child, or systemd)", *nebulaMode)
	}

	interactive := !*yes && isTerminal(in, out)
	installService := *service
	if interactive {
		p := prompt.New(in, out)
		var err error
		if *name, err = p.Line("Instance name", *name, nonEmpty); err != nil {
			return err
		}
		if *publicHost, err = p.Line("Public host", *publicHost, nonEmpty); err != nil {
			return err
		}
		if *claimPort, err = p.Int("Claim port", *claimPort); err != nil {
			return err
		}
		if *start, err = p.Int("Transfer port range start", *start); err != nil {
			return err
		}
		if *end, err = p.Int("Transfer port range end", *end); err != nil {
			return err
		}
		if *udp, err = p.Int("Nebula UDP port", *udp); err != nil {
			return err
		}
		if !*service && !*noService {
			if installService, err = p.Confirm("Install and start a systemd user service", true); err != nil {
				return err
			}
		}
	}

	if installService && *nebulaMode != "" && *nebulaMode != lighthouse.NebulaModeChild {
		return fmt.Errorf("--service requires --nebula-mode child")
	}
	if installService {
		*nebulaMode = lighthouse.NebulaModeChild
	}
	if err := validateUnprivilegedPorts(installService, *claimPort, *start, *end, *udp); err != nil {
		return err
	}

	absDir, err := filepath.Abs(*dir)
	if err != nil {
		return err
	}
	unitName := ""
	if installService {
		spec := userservice.Spec{Kind: userservice.Lighthouse, Instance: *name, Binary: "/placeholder", Dir: absDir}
		unitName = spec.UnitName()
		if err := userservice.CheckCollision(unitName, absDir); err != nil {
			return err
		}
	}

	claimAddress := *claimAddr
	if claimAddress == "" {
		claimAddress = fmt.Sprintf("0.0.0.0:%d", *claimPort)
	}
	res, err := lighthouse.Init(lighthouse.InitOptions{Dir: absDir, Name: *name, PublicHost: *publicHost,
		ClaimAddr: claimAddress, AdminAddr: *adminAddr, ClaimPort: *claimPort,
		TransferPortStart: *start, TransferPortEnd: *end, UDPPort: *udp, NebulaMode: *nebulaMode})
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Lighthouse initialized at %s\n", res.Dir)
	fmt.Fprintf(out, "Instance ID: %s\n", res.InstanceID)
	fmt.Fprintf(out, "TLS pin:     %s\n", res.TLSPin)
	fmt.Fprintf(out, "\nClaim URL (single use, expires in 1 hour):\n%s\n", res.ClaimURL)
	fmt.Fprintln(out, "\nShare this URL with the provider administrator over a trusted channel.")

	if installService {
		if err := installLighthouseService(context.Background(), absDir, *name, unitName, out); err != nil {
			return err
		}
	}
	fmt.Fprintln(out)
	fmt.Fprintln(out, "Next steps:")
	fmt.Fprintln(out, "  1. On the provider:  fnd lighthouse claim --network <network> <claim-url>")
	fmt.Fprintln(out, "  2. Approve it here:  fnl claim ls && fnl claim accept <claim-id>")
	if !installService {
		fmt.Fprintf(out, "  3. Start serving:    fnl serve --dir %s\n", absDir)
	}
	return nil
}

func nonEmpty(value string) error {
	if strings.TrimSpace(value) == "" {
		return fmt.Errorf("value must not be empty")
	}
	return nil
}

// validateUnprivilegedPorts rejects privileged ports for a user service, which
// by definition cannot bind them.
func validateUnprivilegedPorts(useService bool, ports ...int) error {
	if !useService {
		return nil
	}
	for _, p := range ports {
		if p < 1024 {
			return fmt.Errorf("port %d requires root; choose a port above 1023 for an unprivileged user service", p)
		}
	}
	return nil
}

func installLighthouseService(ctx context.Context, dir, instance, unitName string, out io.Writer) error {
	installer, err := newInstaller()
	if err != nil {
		fmt.Fprintf(out, "Systemd user service not installed: %v\n", err)
		fmt.Fprintf(out, "Start the lighthouse manually with: fnl serve --dir %s\n", dir)
		return nil
	}
	binary, err := executablePath()
	if err != nil {
		return err
	}
	spec := userservice.Spec{Kind: userservice.Lighthouse, Instance: instance, Binary: binary, Dir: dir}
	content, err := userservice.Render(spec)
	if err != nil {
		return err
	}
	res, err := installer.Install(ctx, unitName, content)
	if err != nil {
		return err
	}
	if res.Started {
		fmt.Fprintf(out, "Installed systemd user service %s and started it.\n", unitName)
		if res.Warning != nil {
			user := installer.User
			if user == "" {
				user = "$USER"
			}
			fmt.Fprintf(out, "Warning: %v\n", res.Warning)
			fmt.Fprintf(out, "To start the service after a reboot, run: loginctl enable-linger %s\n", user)
		}
		return nil
	}
	fmt.Fprintf(out, "Wrote %s, but the systemd user manager was unavailable: %v\n", res.UnitPath, res.Warning)
	fmt.Fprintln(out, "Start it manually with:")
	for _, cmd := range res.Manual {
		fmt.Fprintln(out, "  "+cmd)
	}
	return nil
}

func executablePath() (string, error) {
	p, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("locate the running binary: %w", err)
	}
	return filepath.Abs(p)
}

func cmdServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	dir := fs.String("dir", defaultDir(), "")
	nebulaMode := fs.String("nebula-mode", "", "auto, child, or systemd")
	if err := fs.Parse(args); err != nil {
		return err
	}
	inst, err := lighthouse.Open(*dir)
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

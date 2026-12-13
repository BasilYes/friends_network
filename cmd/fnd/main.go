package main

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/basilyes/friends_network/internal/localpath"
	"github.com/basilyes/friends_network/internal/prompt"
	"github.com/basilyes/friends_network/internal/provider"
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
		fmt.Fprintln(os.Stderr, "fnd:", err)
		os.Exit(1)
	}
}

func defaultDir() string {
	return localpath.DefaultDir("provider", "FND_DIR")
}

func run(args []string) error {
	if len(args) == 0 {
		usage()
		return fmt.Errorf("missing command")
	}
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "version":
		fmt.Println(version.String("fnd"))
		return nil
	case "init":
		return cmdInit(rest)
	case "serve":
		return cmdServe(rest)
	case "network":
		return cmdNetwork(rest)
	case "invite":
		return cmdInvite(rest)
	case "host":
		return cmdHost(rest)
	case "ca":
		return cmdCA(rest)
	case "lighthouse":
		return cmdLighthouse(rest)
	case "identity":
		return cmdIdentity(rest)
	case "audit":
		return cmdAudit(rest)
	case "backup":
		return cmdBackup(rest)
	case "restore":
		return cmdRestore(rest)
	case "help", "-h", "--help":
		usage()
		return nil
	default:
		usage()
		return fmt.Errorf("unknown command %q", cmd)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `fnd - friendsnet provider

Usage:
  fnd version
  fnd init [--dir DIR] [--name NAME] [--password PASSWORD]
           [--admin-addr ADDR] [--yes] [--service|--no-service]
  fnd serve [--dir DIR]
  fnd network create --name NAME [--groups a,b]
  fnd network ls
  fnd network show --name NAME
  fnd network delete --name NAME
  fnd invite create --network NAME [--name HOST] [--groups a,b] [--days N]
  fnd invite ls --network NAME
  fnd invite revoke --id ID
  fnd host ls [--network NAME] [--json]
  fnd host revoke --id ID
  fnd host groups --id ID --groups a,b
  fnd ca ls --network NAME
  fnd ca rotate --network NAME
  fnd ca retire --network NAME
  fnd lighthouse claim --network NAME URL
  fnd lighthouse ls [--network NAME]
  fnd lighthouse status --id ID
  fnd lighthouse revoke --id ID
  fnd lighthouse endpoint [--network NAME]
  fnd identity show
  fnd identity rotate
  fnd audit
  fnd backup --out FILE
  fnd restore --in FILE

The provider directory defaults to $FND_DIR or
$XDG_DATA_HOME/friendsnet/provider (normally ~/.local/share/friendsnet/provider).
On a terminal, "fnd init" prompts for the setup values and installs a systemd
user service; --yes disables prompting and --no-service skips the service.`)
}

func open(dir string) (*provider.Service, error) {
	return provider.Open(context.Background(), dir)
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
	dir := fs.String("dir", defDir, "provider directory")
	name := fs.String("name", "friendsnet", "provider display name")
	password := fs.String("password", "", "admin password (generated when empty)")
	admin := fs.String("admin-addr", "127.0.0.1:8444", "loopback admin address")
	yes := fs.Bool("yes", false, "use flags and defaults without prompting")
	service := fs.Bool("service", false, "install and start a systemd user service")
	noService := fs.Bool("no-service", false, "do not install a systemd user service")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *service && *noService {
		return fmt.Errorf("--service and --no-service are mutually exclusive")
	}

	interactive := !*yes && isTerminal(in, out)
	installService := *service

	absDir, err := filepath.Abs(*dir)
	if err != nil {
		return err
	}
	existing := provider.Exists(absDir)

	if interactive {
		p := prompt.New(in, out)
		if *name, err = p.Line("Provider name", *name, nonEmpty); err != nil {
			return err
		}
		if *dir, err = p.Line("Data directory", *dir, nonEmpty); err != nil {
			return err
		}
		if absDir, err = filepath.Abs(*dir); err != nil {
			return err
		}
		if existing = provider.Exists(absDir); existing {
			// An existing provider keeps its identity; only the service
			// question remains.
			fmt.Fprintf(out, "Provider already initialized at %s; keeping its identity.\n", absDir)
		}
		if !existing {
			if *admin, err = p.Line("Admin address", *admin, nonEmpty); err != nil {
				return err
			}
			if *password == "" {
				generate, genErr := p.Confirm("Generate a strong admin password", true)
				if genErr != nil {
					return genErr
				}
				if !generate {
					if *password, err = p.Secret("Admin password"); err != nil {
						return err
					}
					if *password == "" {
						return fmt.Errorf("admin password must not be empty")
					}
				}
			}
		}
		if !*service && !*noService {
			if installService, err = p.Confirm("Install and start a systemd user service", true); err != nil {
				return err
			}
		}
	}

	ctx := context.Background()

	if installService {
		if err := userservice.CheckCollision((userservice.Spec{Kind: userservice.Provider}).UnitName(), absDir); err != nil {
			return err
		}
	}

	if existing {
		if !interactive {
			fmt.Fprintf(out, "Provider already initialized at %s; keeping its identity.\n", absDir)
		}
		if err := maybeInstallProviderService(ctx, absDir, installService, out); err != nil {
			return err
		}
		svc, err := open(absDir)
		if err != nil {
			return err
		}
		defer svc.Close()
		printProviderNextSteps(out, svc.Provider().ControlPlaneFingerprint)
		return nil
	}

	res, err := provider.Init(ctx, provider.InitOptions{Dir: absDir, ProviderName: *name,
		AdminPassword: *password, AdminAddr: *admin})
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Provider initialized at %s\n", res.Dir)
	fmt.Fprintf(out, "Provider ID:                 %s\n", res.ProviderID)
	fmt.Fprintf(out, "Control-plane fingerprint:   %s\n", res.ControlPlaneFingerprint)
	if res.AdminPassword != "" {
		fmt.Fprintf(out, "Admin password:              %s\n", res.AdminPassword)
		fmt.Fprintf(out, "TOTP secret (base32):        %s\n", res.TOTPSecret)
		fmt.Fprintln(out, "Store these credentials now; the password is not shown again.")
	}
	if err := maybeInstallProviderService(ctx, absDir, installService, out); err != nil {
		return err
	}
	printProviderNextSteps(out, res.ControlPlaneFingerprint)
	return nil
}

func nonEmpty(value string) error {
	if strings.TrimSpace(value) == "" {
		return fmt.Errorf("value must not be empty")
	}
	return nil
}

func maybeInstallProviderService(ctx context.Context, dir string, enabled bool, out io.Writer) error {
	if !enabled {
		return nil
	}
	installer, err := newInstaller()
	if err != nil {
		fmt.Fprintf(out, "Systemd user service not installed: %v\n", err)
		fmt.Fprintf(out, "Start the provider manually with: fnd serve --dir %s\n", dir)
		return nil
	}
	binary, err := executablePath()
	if err != nil {
		return err
	}
	spec := userservice.Spec{Kind: userservice.Provider, Binary: binary, Dir: dir}
	content, err := userservice.Render(spec)
	if err != nil {
		return err
	}
	res, err := installer.Install(ctx, spec.UnitName(), content)
	if err != nil {
		return err
	}
	if res.Started {
		fmt.Fprintf(out, "Installed systemd user service %s and started it.\n", spec.UnitName())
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

func printProviderNextSteps(out io.Writer, fingerprint string) {
	fmt.Fprintln(out)
	fmt.Fprintln(out, "Next steps:")
	fmt.Fprintln(out, "  1. Create a network:  fnd network create --name family")
	fmt.Fprintln(out, "  2. Create an invite:  fnd invite create --network family")
	fmt.Fprintf(out, "  3. On a device:       fn join <invite-url> --expected-cp %s --expected-ca <ca-fingerprint>\n", fingerprint)
	fmt.Fprintln(out, "  4. Enable the agent:  sudo systemctl enable --now friendsnet-agent")
}

func cmdServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	dir := fs.String("dir", defaultDir(), "provider directory")
	if err := fs.Parse(args); err != nil {
		return err
	}
	svc, err := open(*dir)
	if err != nil {
		return err
	}
	defer svc.Close()
	fmt.Printf("provider %s (%s)\n", svc.Provider().Name, svc.Provider().ID)
	fmt.Printf("control-plane fingerprint %s\n", svc.Provider().ControlPlaneFingerprint)
	fmt.Printf("admin  http://%s (loopback only)\n", svc.Config().AdminAddr)
	fmt.Println("no device listener; hosts use lighthouse transfer endpoints")
	srv, err := provider.NewServer(svc)
	if err != nil {
		return err
	}
	return srv.Run(context.Background())
}

func cmdNetwork(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("network subcommand required")
	}
	switch args[0] {
	case "create":
		fs := flag.NewFlagSet("network create", flag.ContinueOnError)
		dir := fs.String("dir", defaultDir(), "")
		name := fs.String("name", "", "network name")
		groups := fs.String("groups", "", "comma-separated group catalog")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		svc, err := open(*dir)
		if err != nil {
			return err
		}
		defer svc.Close()
		n, err := svc.CreateNetwork(context.Background(), *name, split(*groups))
		if err != nil {
			return err
		}
		fmt.Printf("network %s created\n  id:   %s\n  ipv6: %s\n  ipv4: %s\n  groups: %s\n", n.Name, n.ID, n.PrefixV6, n.PrefixV4, strings.Join(n.Groups, ","))
		return nil
	case "ls":
		fs := flag.NewFlagSet("network ls", flag.ContinueOnError)
		dir := fs.String("dir", defaultDir(), "")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		svc, err := open(*dir)
		if err != nil {
			return err
		}
		defer svc.Close()
		nets, err := svc.Store().ListNetworks(context.Background())
		if err != nil {
			return err
		}
		for _, n := range nets {
			fmt.Printf("%s\t%s\t%s\t%s\trev=%d\n", n.Name, n.ID, n.PrefixV6, n.PrefixV4, n.Revision)
		}
		return nil
	case "show":
		fs := flag.NewFlagSet("network show", flag.ContinueOnError)
		dir := fs.String("dir", defaultDir(), "")
		name := fs.String("name", "", "")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		svc, err := open(*dir)
		if err != nil {
			return err
		}
		defer svc.Close()
		n, err := svc.Store().GetNetworkByName(context.Background(), *name)
		if err != nil {
			return err
		}
		cas, _ := svc.Store().ListCAs(context.Background(), n.ID)
		fmt.Printf("network %s (%s)\n  provider: %s\n  ipv6: %s\n  ipv4: %s\n  groups: %s\n  revision: %d\n", n.Name, n.ID, n.ProviderID, n.PrefixV6, n.PrefixV4, strings.Join(n.Groups, ","), n.Revision)
		for _, ca := range cas {
			fmt.Printf("  CA %s  %s  expires %s  status %s\n", ca.ID, ca.Fingerprint, ca.NotAfter.Format("2006-01-02"), ca.Status)
		}
		return nil
	case "delete":
		fs := flag.NewFlagSet("network delete", flag.ContinueOnError)
		dir := fs.String("dir", defaultDir(), "")
		name := fs.String("name", "", "")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		svc, err := open(*dir)
		if err != nil {
			return err
		}
		defer svc.Close()
		n, err := svc.Store().GetNetworkByName(context.Background(), *name)
		if err != nil {
			return err
		}
		if err := svc.Store().DeleteNetwork(context.Background(), n.ID); err != nil {
			return err
		}
		fmt.Println("network deleted")
		return nil
	default:
		return fmt.Errorf("unknown network subcommand %q", args[0])
	}
}

func cmdInvite(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("invite subcommand required")
	}
	switch args[0] {
	case "create":
		fs := flag.NewFlagSet("invite create", flag.ContinueOnError)
		dir := fs.String("dir", defaultDir(), "")
		network := fs.String("network", "", "network name")
		name := fs.String("name", "", "proposed host name")
		groups := fs.String("groups", "", "proposed groups")
		days := fs.Int("days", 7, "validity in days")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		svc, err := open(*dir)
		if err != nil {
			return err
		}
		defer svc.Close()
		res, err := svc.CreateInvite(context.Background(), *network, time.Duration(*days)*24*time.Hour, *name, split(*groups), nil)
		if err != nil {
			return err
		}
		fmt.Println(res.URL)
		fmt.Printf("\ninvite id: %s\nexpires:   %s\n", res.Invite.ID, res.Invite.ExpiresAt.Format(time.RFC3339))
		return nil
	case "ls":
		fs := flag.NewFlagSet("invite ls", flag.ContinueOnError)
		dir := fs.String("dir", defaultDir(), "")
		network := fs.String("network", "", "")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		svc, err := open(*dir)
		if err != nil {
			return err
		}
		defer svc.Close()
		invs, err := svc.ListInvites(context.Background(), *network)
		if err != nil {
			return err
		}
		for _, i := range invs {
			used := "no"
			if i.UsedAt != nil {
				used = "yes"
			}
			rev := "no"
			if i.RevokedAt != nil {
				rev = "yes"
			}
			fmt.Printf("%s\texpires=%s\tused=%s\trevoked=%s\tname=%s\n", i.ID, i.ExpiresAt.Format(time.RFC3339), used, rev, i.ProposedName)
		}
		return nil
	case "revoke":
		fs := flag.NewFlagSet("invite revoke", flag.ContinueOnError)
		dir := fs.String("dir", defaultDir(), "")
		id := fs.String("id", "", "")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		svc, err := open(*dir)
		if err != nil {
			return err
		}
		defer svc.Close()
		if err := svc.RevokeInvite(context.Background(), *id); err != nil {
			return err
		}
		fmt.Println("invite revoked")
		return nil
	default:
		return fmt.Errorf("unknown invite subcommand %q", args[0])
	}
}

func cmdHost(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("host subcommand required")
	}
	switch args[0] {
	case "ls":
		fs := flag.NewFlagSet("host ls", flag.ContinueOnError)
		dir := fs.String("dir", defaultDir(), "")
		network := fs.String("network", "", "")
		asJSON := fs.Bool("json", false, "")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		svc, err := open(*dir)
		if err != nil {
			return err
		}
		defer svc.Close()
		hosts, err := svc.HostStatuses(context.Background(), *network)
		if err != nil {
			return err
		}
		if *asJSON {
			b, _ := json.MarshalIndent(hosts, "", "  ")
			fmt.Println(string(b))
			return nil
		}
		for _, h := range hosts {
			status := "active"
			if h.RevokedAt != nil {
				status = "revoked"
			} else if h.Stale {
				status = "stale"
			}
			warn := ""
			if svc.ExpiryWarning(h.CertNotAfter) {
				warn = " WARNING-EXPIRING"
			}
			fmt.Printf("%s\t%s\t%s\tgroups=%s\taddrs=%s\texpires=%s\t%s%s\tlast_seen=%s\trev=%d\tendpoint=%s\n", h.Name, h.HostID, h.NetworkID,
				strings.Join(h.Groups, ","), strings.Join(h.OverlayIPs, ","), h.CertNotAfter.Format("2006-01-02"), status, warn,
				h.LastSeen.Format(time.RFC3339), h.AppliedRevision, h.TransferEndpoint)
		}
		return nil
	case "revoke":
		return hostAction(defaultDir(), args[1:], "revoke")
	case "groups":
		return hostAction(defaultDir(), args[1:], "groups")
	default:
		return fmt.Errorf("unknown host subcommand %q", args[0])
	}
}

func hostAction(defaultDirValue string, args []string, action string) error {
	fs := flag.NewFlagSet("host "+action, flag.ContinueOnError)
	dir := fs.String("dir", defaultDirValue, "")
	id := fs.String("id", "", "")
	groups := fs.String("groups", "", "")
	if err := fs.Parse(args); err != nil {
		return err
	}
	svc, err := open(*dir)
	if err != nil {
		return err
	}
	defer svc.Close()
	if action == "revoke" {
		if err := svc.RevokeHost(context.Background(), *id); err != nil {
			return err
		}
		fmt.Println("host revoked and added to the network blocklist")
		return nil
	}
	h, err := svc.SetHostGroups(context.Background(), *id, split(*groups))
	if err != nil {
		return err
	}
	fmt.Printf("groups updated; certificate reissued for %s, expires %s\n", h.Name, h.CertNotAfter.Format(time.RFC3339))
	return nil
}

func cmdCA(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("ca subcommand required")
	}
	fs := flag.NewFlagSet("ca "+args[0], flag.ContinueOnError)
	dir := fs.String("dir", defaultDir(), "")
	network := fs.String("network", "", "")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	svc, err := open(*dir)
	if err != nil {
		return err
	}
	defer svc.Close()
	switch args[0] {
	case "ls":
		n, err := svc.Store().GetNetworkByName(context.Background(), *network)
		if err != nil {
			return err
		}
		cas, err := svc.Store().ListCAs(context.Background(), n.ID)
		if err != nil {
			return err
		}
		for _, ca := range cas {
			fmt.Printf("%s\t%s\t%s\t%s\tstatus=%s\n", ca.ID, ca.Fingerprint, ca.NotBefore.Format("2006-01-02"), ca.NotAfter.Format("2006-01-02"), ca.Status)
		}
		return nil
	case "rotate":
		rec, err := svc.RotateCA(context.Background(), *network)
		if err != nil {
			return err
		}
		fmt.Printf("successor CA created: %s\n  fingerprint: %s\n  trust bundle now includes both CAs\n", rec.ID, rec.Fingerprint)
		return nil
	case "retire":
		if err := svc.RetireCA(context.Background(), *network); err != nil {
			return err
		}
		fmt.Println("predecessor CA retired")
		return nil
	default:
		return fmt.Errorf("unknown ca subcommand %q", args[0])
	}
}

func cmdLighthouse(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("lighthouse subcommand required")
	}
	switch args[0] {
	case "claim":
		fs := flag.NewFlagSet("lighthouse claim", flag.ContinueOnError)
		dir := fs.String("dir", defaultDir(), "")
		network := fs.String("network", "", "network name")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 1 {
			return fmt.Errorf("usage: fnd lighthouse claim --network NAME URL")
		}
		svc, err := open(*dir)
		if err != nil {
			return err
		}
		defer svc.Close()
		fmt.Println("claiming lighthouse...")
		lh, err := svc.ClaimLighthouse(context.Background(), *network, fs.Arg(0))
		if err != nil {
			return err
		}
		fmt.Printf("lighthouse claimed\n  registration id: %s\n  instance id:     %s\n  endpoint:        %s\n  underlay:        %s\n  status:          %s\n",
			lh.ID, lh.InstanceID, lh.TransferAddress, lh.UnderlayAddress, lh.Status)
		return nil
	case "ls":
		fs := flag.NewFlagSet("lighthouse ls", flag.ContinueOnError)
		dir := fs.String("dir", defaultDir(), "")
		network := fs.String("network", "", "")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		svc, err := open(*dir)
		if err != nil {
			return err
		}
		defer svc.Close()
		var networkID string
		if *network != "" {
			n, err := svc.Store().GetNetworkByName(context.Background(), *network)
			if err != nil {
				return err
			}
			networkID = n.ID
		}
		lhs, err := svc.Store().ListLighthouses(context.Background(), networkID)
		if err != nil {
			return err
		}
		for _, l := range lhs {
			fmt.Printf("%s\tinstance=%s\t%s\t%s\t%s\t%s\n", l.ID, l.InstanceID, l.NetworkID, l.TransferAddress, l.UnderlayAddress, l.Status)
		}
		return nil
	case "status":
		fs := flag.NewFlagSet("lighthouse status", flag.ContinueOnError)
		dir := fs.String("dir", defaultDir(), "")
		id := fs.String("id", "", "")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		svc, err := open(*dir)
		if err != nil {
			return err
		}
		defer svc.Close()
		l, err := svc.Store().GetLighthouse(context.Background(), *id)
		if err != nil {
			return err
		}
		b, _ := json.MarshalIndent(l, "", "  ")
		fmt.Println(string(b))
		return nil
	case "revoke":
		fs := flag.NewFlagSet("lighthouse revoke", flag.ContinueOnError)
		dir := fs.String("dir", defaultDir(), "")
		id := fs.String("id", "", "")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		svc, err := open(*dir)
		if err != nil {
			return err
		}
		defer svc.Close()
		if err := svc.RemoveLighthouse(context.Background(), *id); err != nil {
			return err
		}
		fmt.Println("lighthouse revoked and endpoint removed")
		return nil
	case "endpoint":
		fs := flag.NewFlagSet("lighthouse endpoint", flag.ContinueOnError)
		dir := fs.String("dir", defaultDir(), "")
		network := fs.String("network", "", "")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		svc, err := open(*dir)
		if err != nil {
			return err
		}
		defer svc.Close()
		n, err := svc.Store().GetNetworkByName(context.Background(), *network)
		if err != nil {
			return err
		}
		eps, err := svc.Store().TransferEndpoints(context.Background(), n.ID)
		if err != nil {
			return err
		}
		for _, ep := range eps {
			fmt.Println(ep.Address)
		}
		return nil
	default:
		return fmt.Errorf("unknown lighthouse subcommand %q", args[0])
	}
}

func cmdIdentity(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("identity subcommand required")
	}
	fs := flag.NewFlagSet("identity "+args[0], flag.ContinueOnError)
	dir := fs.String("dir", defaultDir(), "")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	svc, err := open(*dir)
	if err != nil {
		return err
	}
	defer svc.Close()
	switch args[0] {
	case "show":
		fp, _ := svc.Identity()
		fmt.Printf("%s\n", fp)
		return nil
	case "rotate":
		fp, err := svc.RotateControlPlane(context.Background())
		if err != nil {
			return err
		}
		fmt.Printf("control-plane identity rotated\nnew fingerprint: %s\nall unused invites were invalidated; re-claim lighthouses and reissue invites\n", fp)
		return nil
	default:
		return fmt.Errorf("unknown identity subcommand %q", args[0])
	}
}

func cmdAudit(args []string) error {
	fs := flag.NewFlagSet("audit", flag.ContinueOnError)
	dir := fs.String("dir", defaultDir(), "")
	if err := fs.Parse(args); err != nil {
		return err
	}
	svc, err := open(*dir)
	if err != nil {
		return err
	}
	defer svc.Close()
	entries, err := svc.Store().ListAudit(context.Background(), 200)
	if err != nil {
		return err
	}
	for _, e := range entries {
		b, _ := json.Marshal(e.Details)
		fmt.Printf("%s\t%s\t%s\t%s\t%s\n", e.At.Format(time.RFC3339), e.Actor, e.Action, e.Target, string(b))
	}
	return nil
}

func split(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func cmdBackup(args []string) error {
	fs := flag.NewFlagSet("backup", flag.ContinueOnError)
	dir := fs.String("dir", defaultDir(), "")
	out := fs.String("out", "", "output tar.gz")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *out == "" {
		return fmt.Errorf("--out is required")
	}
	svc, err := open(*dir)
	if err != nil {
		return err
	}
	// Checkpoint WAL into the main database file before archiving.
	if _, err := svc.Store().DB().Exec(`PRAGMA wal_checkpoint(FULL)`); err != nil {
		svc.Close()
		return err
	}
	paths := svc.Paths()
	svc.Close()
	return writeTarGz(*out, []string{paths.DBPath, paths.MasterKeyPath, paths.ConfigPath})
}

func writeTarGz(out string, files []string) error {
	f, err := os.Create(out)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := f.Chmod(0o600); err != nil {
		return err
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	for _, path := range files {
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		hdr := &tar.Header{Name: filepath.Base(path), Mode: int64(info.Mode().Perm()), Size: int64(len(b)), ModTime: info.ModTime()}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		if _, err := tw.Write(b); err != nil {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return gz.Close()
}

func cmdRestore(args []string) error {
	fs := flag.NewFlagSet("restore", flag.ContinueOnError)
	dir := fs.String("dir", defaultDir(), "")
	in := fs.String("in", "", "backup tar.gz")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *in == "" {
		return fmt.Errorf("--in is required")
	}
	if _, err := os.Stat(provider.Layout(*dir).DBPath); err == nil {
		return fmt.Errorf("provider already exists at %s; restore into a clean directory", *dir)
	}
	if err := os.MkdirAll(*dir, 0o700); err != nil {
		return err
	}
	f, err := os.Open(*in)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		name := filepath.Base(hdr.Name)
		target := filepath.Join(*dir, name)
		b, err := io.ReadAll(io.LimitReader(tr, 64<<20))
		if err != nil {
			return err
		}
		mode := os.FileMode(hdr.Mode)
		if mode == 0 {
			mode = 0o600
		}
		if err := os.WriteFile(target, b, mode); err != nil {
			return err
		}
	}
	svc, err := open(*dir)
	if err != nil {
		return err
	}
	defer svc.Close()
	p, err := svc.Store().GetProvider(context.Background())
	if err != nil {
		return err
	}
	fmt.Printf("restored provider %s (%s)\n", p.Name, p.ID)
	return nil
}

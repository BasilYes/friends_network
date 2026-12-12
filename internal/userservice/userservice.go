// Package userservice renders and installs systemd user units for the
// unprivileged provider and lighthouse.
package userservice

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/basilyes/friends_network/internal/localpath"
)

// Kind selects the unit shape.
type Kind string

const (
	Provider   Kind = "provider"
	Lighthouse Kind = "lighthouse"
)

// Spec describes a unit to render.
type Spec struct {
	Kind     Kind
	Instance string
	// Binary and Dir must be absolute paths.
	Binary string
	Dir    string
}

// UnitName returns the unit file name for the spec.
func (s Spec) UnitName() string {
	if s.Kind == Lighthouse {
		return "friendsnet-lighthouse-" + sanitizeInstance(s.Instance) + ".service"
	}
	return "friendsnet-provider.service"
}

// Description returns the unit Description line.
func (s Spec) Description() string {
	if s.Kind == Lighthouse {
		return "friendsnet lighthouse (fnl) " + sanitizeInstance(s.Instance)
	}
	return "friendsnet provider (fnd)"
}

// sanitizeInstance maps an arbitrary instance name onto a safe systemd unit
// name fragment. It lowercases, collapses unsupported characters into a single
// dash, and never returns an empty fragment.
func sanitizeInstance(name string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '_', r == '.':
			b.WriteRune(r)
			lastDash = false
		default:
			if !lastDash && b.Len() > 0 {
				b.WriteByte('-')
				lastDash = true
			}
		}
	}
	out := strings.Trim(b.String(), "-.")
	if out == "" {
		return "default"
	}
	return out
}

// Render returns the unit file contents. It refuses relative paths because the
// user manager does not share the initializing shell's working directory.
func Render(s Spec) (string, error) {
	if s.Binary == "" || !filepath.IsAbs(s.Binary) {
		return "", fmt.Errorf("binary path %q must be absolute", s.Binary)
	}
	if s.Dir == "" || !filepath.IsAbs(s.Dir) {
		return "", fmt.Errorf("data directory %q must be absolute", s.Dir)
	}
	args := []string{s.Binary, "serve", "--dir", s.Dir}
	if s.Kind == Lighthouse {
		args = append(args, "--nebula-mode", "child")
	}
	quoted := make([]string, len(args))
	for i, a := range args {
		quoted[i] = execQuote(a)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "[Unit]\nDescription=%s\n\n", s.Description())
	b.WriteString("[Service]\n")
	b.WriteString("Type=simple\n")
	fmt.Fprintf(&b, "ExecStart=%s\n", strings.Join(quoted, " "))
	b.WriteString("Restart=on-failure\n")
	b.WriteString("RestartSec=3\n")
	b.WriteString("UMask=0077\n")
	b.WriteString("NoNewPrivileges=true\n")
	b.WriteString("PrivateTmp=true\n\n")
	b.WriteString("[Install]\n")
	b.WriteString("WantedBy=default.target\n")
	return b.String(), nil
}

// execQuote quotes a single ExecStart argument for systemd.
func execQuote(s string) string {
	if s != "" && !strings.ContainsAny(s, " \t\"'\\%") {
		return s
	}
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, `%`, `%%`)
	return `"` + r.Replace(s) + `"`
}

// ExistingDir reads the --dir value from an installed unit. The bool reports
// whether the file exists and exposed a directory.
func ExistingDir(unitPath string) (string, bool, error) {
	b, err := os.ReadFile(unitPath)
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "ExecStart=") {
			continue
		}
		fields := splitExec(strings.TrimPrefix(line, "ExecStart="))
		for i := 0; i+1 < len(fields); i++ {
			if fields[i] == "--dir" {
				return fields[i+1], true, nil
			}
		}
	}
	return "", false, nil
}

// splitExec splits an ExecStart argument list, honoring double quotes and
// backslash escapes.
func splitExec(s string) []string {
	var out []string
	var cur strings.Builder
	inQuote, escaped := false, false
	for _, r := range s {
		switch {
		case escaped:
			cur.WriteRune(r)
			escaped = false
		case r == '\\' && inQuote:
			escaped = true
		case r == '"':
			inQuote = !inQuote
		case (r == ' ' || r == '\t') && !inQuote:
			if cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteRune(r)
		}
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

// CheckCollision refuses to overwrite a unit that already serves a different
// data directory. A unit directory that cannot be resolved is not an error:
// installation reports it later.
func CheckCollision(unitName, dir string) error {
	unitDir, err := localpath.UserUnitDir()
	if err != nil {
		return nil
	}
	existing, found, err := ExistingDir(filepath.Join(unitDir, unitName))
	if err != nil {
		return err
	}
	if found && existing != dir {
		return fmt.Errorf("user unit %s already serves %s; use that directory or remove the unit file first", unitName, existing)
	}
	return nil
}

// CommandRunner executes an external command.
type CommandRunner func(ctx context.Context, name string, args ...string) error

// Installer writes a unit and manages its user service. Run and the current
// user are injectable so tests never reach the real user manager.
type Installer struct {
	Dir  string
	User string
	Run  CommandRunner
}

// Result reports what the installer managed to do.
type Result struct {
	UnitPath      string
	Started       bool
	LingerEnabled bool
	// Warning is set when the unit was written but the user manager could not
	// be reached or linger failed. It is never fatal.
	Warning error
	// Manual lists the commands the operator must run when the service was not
	// started automatically.
	Manual []string
}

// NewInstaller returns an installer for the invoking user.
func NewInstaller() (*Installer, error) {
	dir, err := localpath.UserUnitDir()
	if err != nil {
		return nil, err
	}
	user := os.Getenv("USER")
	if user == "" {
		user = os.Getenv("LOGNAME")
	}
	return &Installer{Dir: dir, User: user, Run: RunCommand}, nil
}

// RunCommand executes a command with its stderr captured into the error.
func RunCommand(ctx context.Context, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return fmt.Errorf("%s: %w: %s", name, err, msg)
		}
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

// Install writes the unit atomically, reloads the user manager, enables and
// starts the unit, and enables linger best-effort. A missing user manager is
// reported through Result.Warning rather than as an error, so identity
// initialization still succeeds.
func (in *Installer) Install(ctx context.Context, unitName, content string) (Result, error) {
	if in == nil || in.Dir == "" {
		return Result{}, errors.New("user unit directory is not configured")
	}
	path, err := writeUnit(in.Dir, unitName, content)
	if err != nil {
		return Result{}, err
	}
	res := Result{UnitPath: path, Manual: in.Manual(unitName)}
	run := in.Run
	if run == nil {
		run = RunCommand
	}
	if err := run(ctx, "systemctl", "--user", "daemon-reload"); err != nil {
		res.Warning = fmt.Errorf("systemctl --user daemon-reload: %w", err)
		return res, nil
	}
	if err := run(ctx, "systemctl", "--user", "enable", "--now", unitName); err != nil {
		res.Warning = fmt.Errorf("systemctl --user enable --now %s: %w", unitName, err)
		return res, nil
	}
	res.Started = true
	if in.User == "" {
		return res, nil
	}
	if err := run(ctx, "loginctl", "enable-linger", in.User); err != nil {
		res.Warning = fmt.Errorf("loginctl enable-linger %s: %w", in.User, err)
		return res, nil
	}
	res.LingerEnabled = true
	return res, nil
}

// Manual returns the commands needed to install the unit by hand.
func (in *Installer) Manual(unitName string) []string {
	cmds := []string{
		"systemctl --user daemon-reload",
		"systemctl --user enable --now " + unitName,
	}
	if in != nil && in.User != "" {
		cmds = append(cmds, "loginctl enable-linger "+in.User)
	}
	return cmds
}

func writeUnit(dir, name, content string) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return "", err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if err := f.Chmod(0o644); err != nil {
		f.Close()
		return "", err
	}
	if _, err := f.WriteString(content); err != nil {
		f.Close()
		return "", err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return "", err
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	path := filepath.Join(dir, name)
	if err := os.Rename(tmp, path); err != nil {
		return "", err
	}
	return path, nil
}

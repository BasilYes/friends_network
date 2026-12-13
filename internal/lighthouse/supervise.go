package lighthouse

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

// supervisionMode selects who owns the Nebula process for an instance.
type supervisionMode int

const (
	// supervisionCommands delegates to the configured nebula_*_command values.
	supervisionCommands supervisionMode = iota
	// supervisionSystemd leaves Nebula to the deployment unit because a systemd
	// init is running and no commands are configured.
	supervisionSystemd
	// supervisionChild runs Nebula as a supervised child process.
	supervisionChild
)

// childStopTimeout bounds a graceful child shutdown before SIGKILL.
const childStopTimeout = 10 * time.Second

// systemdAvailable reports whether a running systemd init owns the host. It is a
// package-level variable so tests can select the supervision branch without
// depending on the machine running the test.
var systemdAvailable = func() bool {
	if _, err := exec.LookPath("systemctl"); err != nil {
		return false
	}
	st, err := os.Stat("/run/systemd/system")
	return err == nil && st.IsDir()
}

func logToStderr(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "fnl: "+format+"\n", args...)
}

// hasNebulaCommands reports whether the operator configured an external
// process owner for Nebula.
func (i *Instance) hasNebulaCommands() bool {
	return i.cfg.NebulaStartCommand != "" || i.cfg.NebulaReloadCommand != "" || i.cfg.NebulaStopCommand != ""
}

// supervisionMode resolves the precedence: an explicit nebula_mode, then
// configured commands, then a systemd deployment unit, then child supervision.
func (i *Instance) supervisionMode() supervisionMode {
	switch i.nebulaMode {
	case NebulaModeChild:
		return supervisionChild
	case NebulaModeSystemd:
		return supervisionSystemd
	}
	if i.hasNebulaCommands() {
		return supervisionCommands
	}
	if i.systemd {
		return supervisionSystemd
	}
	return supervisionChild
}

// childSupervisor owns a Nebula child process, reloading it on configuration
// updates and restarting it with capped exponential backoff after an unexpected
// exit.
type childSupervisor struct {
	bin        string
	configPath string
	dir        string
	instanceID string
	bindingID  string
	networkID  string
	logf       func(string, ...any)

	restartMin  time.Duration
	restartMax  time.Duration
	stableAfter time.Duration

	mu      sync.Mutex
	cmd     *exec.Cmd
	done    chan struct{}
	desired bool
	closing bool
	delay   time.Duration
	restart *time.Timer
}

func newChildSupervisor(bin, configPath, dir, instanceID, bindingID, networkID string, logf func(string, ...any)) *childSupervisor {
	if bin == "" {
		bin = "nebula"
	}
	if logf == nil {
		logf = logToStderr
	}
	return &childSupervisor{
		bin: bin, configPath: configPath, dir: dir, instanceID: instanceID,
		bindingID: bindingID, networkID: networkID, logf: logf,
		restartMin: time.Second, restartMax: 30 * time.Second, stableAfter: 10 * time.Second,
	}
}

// Start launches the child if it is not already running.
func (s *childSupervisor) Start() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.desired = true
	if s.closing || s.cmd != nil || s.restart != nil {
		return
	}
	s.launchLocked()
}

// Reload asks a running child to reload, or starts it when it is not running.
func (s *childSupervisor) Reload() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.desired = true
	if s.closing {
		return
	}
	if s.cmd == nil {
		if s.restart == nil {
			s.launchLocked()
		}
		return
	}
	if err := s.cmd.Process.Signal(syscall.SIGHUP); err != nil && !errors.Is(err, os.ErrProcessDone) {
		s.logf("reload nebula child: %v", err)
	}
}

// Stop terminates the child with SIGTERM, escalating to SIGKILL when ctx
// expires, and suppresses restarts. It is safe to call when no child is
// running.
func (s *childSupervisor) Stop(ctx context.Context) error {
	s.mu.Lock()
	s.desired = false
	if s.restart != nil {
		s.restart.Stop()
		s.restart = nil
	}
	cmd, done := s.cmd, s.done
	s.mu.Unlock()
	if cmd == nil || done == nil {
		return nil
	}
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil && !errors.Is(err, os.ErrProcessDone) {
		s.logf("stop nebula child: %v", err)
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
	}
	if err := cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
		s.logf("kill nebula child: %v", err)
	}
	<-done
	return nil
}

// Close stops the child permanently.
func (s *childSupervisor) Close(ctx context.Context) error {
	s.mu.Lock()
	s.closing = true
	s.mu.Unlock()
	return s.Stop(ctx)
}

func (s *childSupervisor) launchLocked() {
	cmd := exec.Command(s.bin, "-config", s.configPath)
	cmd.Dir = s.dir
	cmd.Env = append(os.Environ(), "FNL_INSTANCE="+s.instanceID, "FNL_DIR="+s.dir, "FNL_CONFIG="+s.configPath,
		"FNL_BINDING="+s.bindingID, "FNL_NETWORK="+s.networkID)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		s.logf("start nebula child: %v", err)
		s.scheduleRestartLocked()
		return
	}
	done := make(chan struct{})
	s.cmd = cmd
	s.done = done
	s.logf("started nebula child pid %d", cmd.Process.Pid)
	go s.monitor(cmd, done)
	// Reset the backoff after a run that stayed up.
	time.AfterFunc(s.stableAfter, func() {
		s.mu.Lock()
		if s.cmd == cmd {
			s.delay = 0
		}
		s.mu.Unlock()
	})
}

func (s *childSupervisor) monitor(cmd *exec.Cmd, done chan struct{}) {
	err := cmd.Wait()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cmd != cmd {
		close(done)
		return
	}
	s.cmd = nil
	s.done = nil
	close(done)
	if s.closing || !s.desired {
		return
	}
	if err != nil {
		s.logf("nebula child exited: %v", err)
	} else {
		s.logf("nebula child exited")
	}
	s.scheduleRestartLocked()
}

func (s *childSupervisor) scheduleRestartLocked() {
	if s.closing || !s.desired || s.restart != nil {
		return
	}
	s.delay = nextRestartDelay(s.delay, s.restartMin, s.restartMax)
	delay := s.delay
	s.logf("restarting nebula in %s", delay)
	s.restart = time.AfterFunc(delay, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.restart = nil
		if s.closing || !s.desired || s.cmd != nil {
			return
		}
		s.launchLocked()
	})
}

// nextRestartDelay doubles the previous delay within [min, max].
func nextRestartDelay(prev, min, max time.Duration) time.Duration {
	if prev < min {
		return min
	}
	next := prev * 2
	if next > max {
		return max
	}
	return next
}

// ensureChild lazily creates the child supervisor for one binding.
func (i *Instance) ensureChild(binding *ProviderBinding) *childSupervisor {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.children == nil {
		i.children = map[string]*childSupervisor{}
	}
	if i.children[binding.ID] == nil {
		i.children[binding.ID] = newChildSupervisor(i.cfg.NebulaBin,
			filepath.Join(i.bindingDir(binding.ID), "config.yml"), i.paths.Dir,
			i.state.InstanceID, binding.ID, binding.NetworkID, i.logf)
	}
	return i.children[binding.ID]
}

// warnSystemd reports once that the deployment unit owns Nebula.
func (i *Instance) warnSystemd() {
	i.mu.Lock()
	warn := !i.warnedSystemd
	i.warnedSystemd = true
	i.mu.Unlock()
	if warn {
		i.logf("no nebula_*_command configured and systemd is running; the deployment unit owns the Nebula process")
	}
}

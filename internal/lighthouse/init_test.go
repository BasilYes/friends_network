package lighthouse

import (
	"time"
)

// testInitOptions mirrors the removed option-heavy initialization API so
// existing unit tests can describe a config compactly. It only writes
// config.json and lets OpenOrInitialize create state through the serve path.
type testInitOptions struct {
	Dir               string
	Name              string
	PublicHost        string
	ClaimAddr         string
	AdminAddr         string
	ClaimPort         int
	TransferPortStart int
	TransferPortEnd   int
	UDPPortStart      int
	UDPPortEnd        int
	UDPPort           int
	NebulaMode        string
	Now               time.Time
}

type testInitResult struct {
	InstanceID string
	TLSPin     string
	Dir        string
}

func initTestState(opts testInitOptions) (*testInitResult, error) {
	if opts.Name == "" {
		opts.Name = "lighthouse"
	}
	cfg := DefaultConfig(opts.Name, opts.PublicHost)
	if opts.ClaimAddr != "" {
		cfg.ClaimAddr = opts.ClaimAddr
	}
	if opts.AdminAddr != "" {
		cfg.AdminAddr = opts.AdminAddr
	}
	if opts.ClaimPort != 0 {
		cfg.ClaimPort = opts.ClaimPort
	}
	if opts.TransferPortStart != 0 {
		cfg.TransferPortStart = opts.TransferPortStart
	}
	if opts.TransferPortEnd != 0 {
		cfg.TransferPortEnd = opts.TransferPortEnd
	}
	if opts.UDPPortStart != 0 {
		cfg.UDPPortStart = opts.UDPPortStart
		cfg.UDPPortEnd = opts.UDPPortEnd
	}
	if opts.UDPPortEnd != 0 {
		cfg.UDPPortEnd = opts.UDPPortEnd
	}
	if opts.UDPPortStart == 0 && opts.UDPPortEnd == 0 && opts.UDPPort != 0 {
		cfg.UDPPortStart = opts.UDPPort
		cfg.UDPPortEnd = opts.UDPPort
	}
	if opts.NebulaMode != "" {
		cfg.NebulaMode = opts.NebulaMode
	}
	cfg.ApplyDefaults()
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	paths := Layout(opts.Dir)
	if err := cfg.Save(paths.ConfigPath); err != nil {
		return nil, err
	}
	inst, err := OpenOrInitialize(opts.Dir)
	if err != nil {
		return nil, err
	}
	st := inst.State()
	inst.Close()
	return &testInitResult{InstanceID: st.InstanceID, TLSPin: st.TLSPin, Dir: opts.Dir}, nil
}

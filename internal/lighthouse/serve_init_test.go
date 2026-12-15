package lighthouse

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeRawConfig(t *testing.T, dir, content string) string {
	t.Helper()
	path := Layout(dir).ConfigPath
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestServeMissingConfigIsActionableAndCreatesNoState(t *testing.T) {
	dir := t.TempDir()
	_, err := OpenOrInitialize(dir)
	if err == nil {
		t.Fatal("serve succeeded without config.json")
	}
	configPath := Layout(dir).ConfigPath
	for _, want := range []string{configPath, MinimalConfigExample, "public_host"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("missing-config error %q does not mention %q", err, want)
		}
	}
	if _, err := os.Stat(Layout(dir).StatePath); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("missing config created state: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("missing config created files: %v", entries)
	}
}

func TestServeInvalidConfigIsActionableAndCreatesNoState(t *testing.T) {
	cases := map[string]string{
		"bad json":       `{not json`,
		"missing host":   `{}`,
		"inverted range": `{"public_host":"lh.example","udp_port_start":7000,"udp_port_end":6000}`,
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			configPath := writeRawConfig(t, dir, raw)
			_, err := OpenOrInitialize(dir)
			if err == nil {
				t.Fatal("serve accepted an invalid config")
			}
			for _, want := range []string{configPath, MinimalConfigExample} {
				if !strings.Contains(err.Error(), want) {
					t.Fatalf("invalid-config error %q does not mention %q", err, want)
				}
			}
			if _, err := os.Stat(Layout(dir).StatePath); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("invalid config created state: %v", err)
			}
		})
	}
}

func TestServeFirstRunInitializesStateAtomicallyWithoutClaimCode(t *testing.T) {
	dir := t.TempDir()
	raw := MinimalConfigExample + "\n"
	configPath := writeRawConfig(t, dir, raw)

	inst, err := OpenOrInitialize(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer inst.Close()

	if inst.Config().PublicHost != "lh.example.net" {
		t.Fatalf("public_host = %q", inst.Config().PublicHost)
	}
	if inst.Config().Name != "lighthouse" {
		t.Fatalf("default name = %q", inst.Config().Name)
	}

	paths := Layout(dir)
	info, err := os.Stat(paths.StatePath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("state.json mode = %o, want 600", info.Mode().Perm())
	}
	stateBytes, err := os.ReadFile(paths.StatePath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(stateBytes), "claim_code_hash") {
		t.Fatalf("first serve stored a claim code:\n%s", stateBytes)
	}
	st, err := LoadState(paths.StatePath)
	if err != nil {
		t.Fatal(err)
	}
	if st.InstanceID == "" || st.IdentityPubKey == "" || st.IdentityPrivPEM == "" ||
		st.NebulaPubKey == "" || st.NebulaPrivPEM == "" ||
		st.TLSCertPEM == "" || st.TLSKeyPEM == "" || st.TLSPin == "" {
		t.Fatalf("incomplete state: %+v", st)
	}
	if st.Name != "lighthouse" {
		t.Fatalf("state name = %q", st.Name)
	}
	if st.ClaimCodeHash != "" || !st.ClaimCodeExpiry.IsZero() {
		t.Fatal("first serve generated a claim code")
	}

	// Hand-written config is preserved byte-for-byte.
	gotConfig, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(gotConfig) != raw {
		t.Fatalf("serve rewrote config.json:\n%s", gotConfig)
	}
}

func TestServeReusesExistingState(t *testing.T) {
	dir := t.TempDir()
	writeRawConfig(t, dir, MinimalConfigExample)

	first, err := OpenOrInitialize(dir)
	if err != nil {
		t.Fatal(err)
	}
	statePath := Layout(dir).StatePath
	before, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatal(err)
	}
	firstID := first.State().InstanceID
	firstPin := first.State().TLSPin
	first.Close()

	second, err := OpenOrInitialize(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	after, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("repeat serve rewrote state.json")
	}
	if second.State().InstanceID != firstID || second.State().TLSPin != firstPin {
		t.Fatal("repeat serve replaced the instance identity")
	}
}

func TestOpenDoesNotCreateState(t *testing.T) {
	dir := t.TempDir()
	writeRawConfig(t, dir, MinimalConfigExample)

	_, err := Open(dir)
	if err == nil {
		t.Fatal("Open succeeded without state.json")
	}
	for _, want := range []string{"not initialized", "fnl serve"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("not-initialized error %q does not mention %q", err, want)
		}
	}
	if _, err := os.Stat(Layout(dir).StatePath); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("Open created state: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != filepath.Base(Layout(dir).ConfigPath) {
		t.Fatalf("Open created unexpected files: %v", entries)
	}
}

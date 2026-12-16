package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/basilyes/friends_network/internal/agentconfig"
)

func TestRemoveExposureMatchesPortOrService(t *testing.T) {
	entries := []agentconfig.ExposeEntry{
		{Network: "family", Service: "ssh", Port: 22, Proto: "tcp", Allow: []string{"admin"}},
		{Network: "family", Service: "ssh", Port: 2222, Proto: "tcp", Allow: []string{"admin"}},
		{Network: "family", Service: "web", Port: 80, Proto: "tcp", Allow: []string{"friends"}},
		{Network: "lab", Service: "ssh", Port: 22, Proto: "tcp", Allow: []string{"friends"}},
	}
	cases := []struct {
		name        string
		network     string
		service     string
		port        int
		wantRemoved int
		wantLeft    int
	}{
		{name: "by service removes every port", network: "family", service: "ssh", wantRemoved: 2, wantLeft: 2},
		{name: "by port removes one entry", network: "family", port: 22, wantRemoved: 1, wantLeft: 3},
		{name: "service match is scoped to the network", network: "lab", service: "ssh", wantRemoved: 1, wantLeft: 3},
		{name: "no match removes nothing", network: "family", port: 9999, wantRemoved: 0, wantLeft: 4},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "expose.yaml")
			for _, e := range entries {
				if err := AddExposure(path, e); err != nil {
					t.Fatal(err)
				}
			}
			removed, err := RemoveExposure(path, tc.network, tc.service, tc.port)
			if err != nil {
				t.Fatal(err)
			}
			if removed != tc.wantRemoved {
				t.Fatalf("removed = %d, want %d", removed, tc.wantRemoved)
			}
			e, err := LoadExposure(path)
			if err != nil {
				t.Fatal(err)
			}
			if len(e.Expose) != tc.wantLeft {
				t.Fatalf("%d entries left, want %d: %+v", len(e.Expose), tc.wantLeft, e.Expose)
			}
		})
	}
}

func TestAddExposureConcurrentPreservesBoth(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "expose.yaml")
	entries := []agentconfig.ExposeEntry{
		{Network: "family", Service: "ssh", Port: 22, Proto: "tcp", Allow: []string{"friends"}},
		{Network: "lab", Service: "web", Port: 80, Proto: "tcp", Allow: []string{"friends"}},
	}
	var wg sync.WaitGroup
	start := make(chan struct{})
	errs := make(chan error, len(entries))
	for _, entry := range entries {
		wg.Add(1)
		go func(entry agentconfig.ExposeEntry) {
			defer wg.Done()
			<-start
			errs <- AddExposure(path, entry)
		}(entry)
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent exposure add failed: %v", err)
		}
	}
	e, err := LoadExposure(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(e.Expose) != 2 {
		t.Fatalf("exposure entries = %+v, want both additions", e.Expose)
	}
	seen := map[string]bool{}
	for _, x := range e.Expose {
		seen[x.Network+"/"+x.Service] = true
	}
	for _, want := range []string{"family/ssh", "lab/web"} {
		if !seen[want] {
			t.Fatalf("concurrent addition %s was lost: %+v", want, e.Expose)
		}
	}
	info, err := os.Stat(filepath.Join(dir, "expose.lock"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("expose.lock mode = %o", info.Mode().Perm())
	}
}

func TestMarshalExposureAndSortHosts(t *testing.T) {
	e := &agentconfig.Exposure{Expose: []agentconfig.ExposeEntry{
		{Network: "family", Service: "ssh", Port: 22, Proto: "tcp", Allow: []string{"admin"}},
	}}
	b := MarshalExposure(e)
	if !strings.Contains(string(b), `"expose"`) {
		t.Fatalf("marshaled document lost its key: %s", b)
	}
	var back agentconfig.Exposure
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if len(back.Expose) != 1 || back.Expose[0].Service != "ssh" || back.Expose[0].Port != 22 {
		t.Fatalf("round trip failed: %+v", back)
	}

	hosts := []string{"zeta", "alpha", "mid"}
	sorted := SortHosts(hosts)
	want := []string{"alpha", "mid", "zeta"}
	for i := range want {
		if sorted[i] != want[i] {
			t.Fatalf("sorted = %v", sorted)
		}
	}
	// The input slice is not reordered in place.
	if hosts[0] != "zeta" || hosts[1] != "alpha" || hosts[2] != "mid" {
		t.Fatalf("SortHosts mutated its input: %v", hosts)
	}
}

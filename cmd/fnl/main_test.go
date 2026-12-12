package main

import (
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/basilyes/friends_network/internal/lighthouse"
)

// writeLighthouseConfig creates a minimal instance directory whose admin
// endpoint points at addr.
func writeLighthouseConfig(t *testing.T, addr string) string {
	t.Helper()
	dir := t.TempDir()
	cfg := lighthouse.DefaultConfig("lh-test", "127.0.0.1")
	cfg.AdminAddr = addr
	cfg.ClaimAddr = "127.0.0.1:1"
	if err := cfg.Save(filepath.Join(dir, "config.json")); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestHealthHealthy(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/status" {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"instance_id":"lh"}`))
	})}
	go srv.Serve(ln)
	defer srv.Close()

	dir := writeLighthouseConfig(t, ln.Addr().String())
	if err := cmdHealth([]string{"--dir", dir}); err != nil {
		t.Fatalf("healthy admin failed: %v", err)
	}
}

func TestHealthUnreachable(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()

	dir := writeLighthouseConfig(t, addr)
	// An initialized state file exists, but health must still fail instead of
	// falling back to local state.
	if err := lighthouse.SaveState(lighthouse.Layout(dir).StatePath, &lighthouse.State{InstanceID: "lh"}); err != nil {
		t.Fatal(err)
	}
	if err := cmdHealth([]string{"--dir", dir}); err == nil {
		t.Fatal("health succeeded with no admin endpoint")
	}
}

func TestHealthNon200(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "unhealthy", http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	dir := writeLighthouseConfig(t, srv.Listener.Addr().String())
	if err := cmdHealth([]string{"--dir", dir}); err == nil {
		t.Fatal("health succeeded on a non-200 status")
	}
}

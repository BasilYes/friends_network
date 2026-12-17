package provider

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func boolRef(v bool) *bool { return &v }

func TestConfigAdminTLSDefaults(t *testing.T) {
	t.Run("default config enables HTTPS", func(t *testing.T) {
		cfg := DefaultConfig("Alice")
		if cfg.AdminTLS == nil || !*cfg.AdminTLS {
			t.Fatalf("default AdminTLS = %v, want true", cfg.AdminTLS)
		}
		if !cfg.AdminHTTPS() {
			t.Fatal("default config does not enable admin HTTPS")
		}
		if len(cfg.AdminTLSHosts) != 0 || cfg.AdminPublicURL != "" {
			t.Fatalf("unexpected default admin transport fields: %+v", cfg)
		}
	})

	t.Run("legacy config without admin_tls enables HTTPS", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "config.json")
		legacy := `{"provider_name":"Alice","admin_addr":"127.0.0.1:8444"}`
		if err := os.WriteFile(path, []byte(legacy), 0o600); err != nil {
			t.Fatal(err)
		}
		cfg, err := LoadConfig(path)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.AdminTLS != nil {
			t.Fatalf("legacy admin_tls = %v, want nil", *cfg.AdminTLS)
		}
		if !cfg.AdminHTTPS() {
			t.Fatal("legacy config without admin_tls did not default to HTTPS")
		}
	})

	t.Run("explicit false disables HTTPS", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "config.json")
		explicit := `{"provider_name":"Alice","admin_addr":"127.0.0.1:8444","admin_tls":false}`
		if err := os.WriteFile(path, []byte(explicit), 0o600); err != nil {
			t.Fatal(err)
		}
		cfg, err := LoadConfig(path)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.AdminHTTPS() {
			t.Fatal("explicit admin_tls=false still enabled HTTPS")
		}
	})

	t.Run("saved JSON preserves transport fields", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "config.json")
		cfg := DefaultConfig("Alice")
		cfg.AdminTLS = boolRef(false)
		cfg.AdminTLSHosts = []string{"console.example.test", "192.0.2.10"}
		cfg.AdminPublicURL = "https://console.example.test"
		if err := cfg.Save(path); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var stored map[string]any
		if err := json.Unmarshal(raw, &stored); err != nil {
			t.Fatal(err)
		}
		if v, ok := stored["admin_tls"].(bool); !ok || v {
			t.Fatalf("stored admin_tls = %#v, want false", stored["admin_tls"])
		}
		if stored["admin_public_url"] != "https://console.example.test" {
			t.Fatalf("stored admin_public_url = %#v", stored["admin_public_url"])
		}
		loaded, err := LoadConfig(path)
		if err != nil {
			t.Fatal(err)
		}
		if loaded.AdminHTTPS() {
			t.Fatal("saved admin_tls=false loaded as HTTPS")
		}
		if !reflect.DeepEqual(loaded.AdminTLSHosts, cfg.AdminTLSHosts) {
			t.Fatalf("loaded admin_tls_hosts = %v, want %v", loaded.AdminTLSHosts, cfg.AdminTLSHosts)
		}
		if loaded.AdminPublicURL != cfg.AdminPublicURL {
			t.Fatalf("loaded admin_public_url = %q, want %q", loaded.AdminPublicURL, cfg.AdminPublicURL)
		}
	})

	t.Run("init writes admin_tls true", func(t *testing.T) {
		dir := t.TempDir()
		if _, err := Init(context.Background(), InitOptions{
			Dir: dir, ProviderName: "Alice", AdminPassword: "password123",
		}); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(Layout(dir).ConfigPath)
		if err != nil {
			t.Fatal(err)
		}
		var stored map[string]any
		if err := json.Unmarshal(raw, &stored); err != nil {
			t.Fatal(err)
		}
		if v, ok := stored["admin_tls"].(bool); !ok || !v {
			t.Fatalf("init admin_tls = %#v, want true", stored["admin_tls"])
		}
		cfg, err := LoadConfig(Layout(dir).ConfigPath)
		if err != nil {
			t.Fatal(err)
		}
		if !cfg.AdminHTTPS() {
			t.Fatal("initialized config does not enable admin HTTPS")
		}
	})
}

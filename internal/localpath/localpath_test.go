package localpath

import (
	"path/filepath"
	"testing"
)

func TestDefaultDir(t *testing.T) {
	tests := []struct {
		name        string
		component   string
		overrideEnv string
		env         map[string]string
		want        string
	}{
		{
			name:      "XDG_DATA_HOME is honored",
			component: "provider",
			env:       map[string]string{"XDG_DATA_HOME": "/xdg/data", "HOME": "/home/alice"},
			want:      "/xdg/data/friendsnet/provider",
		},
		{
			name:      "fallback to HOME when XDG is unset",
			component: "lighthouse",
			env:       map[string]string{"XDG_DATA_HOME": "", "HOME": "/home/alice"},
			want:      "/home/alice/.local/share/friendsnet/lighthouse",
		},
		{
			name:      "missing HOME falls back to the relative default",
			component: "provider",
			env:       map[string]string{"XDG_DATA_HOME": "", "HOME": ""},
			want:      filepath.Join(".", "data", "provider"),
		},
		{
			name:        "explicit override wins over XDG",
			component:   "provider",
			overrideEnv: "FND_DIR",
			env:         map[string]string{"FND_DIR": "/srv/provider", "XDG_DATA_HOME": "/xdg/data", "HOME": "/home/alice"},
			want:        "/srv/provider",
		},
		{
			name:        "empty override falls through",
			component:   "lighthouse",
			overrideEnv: "FNL_DIR",
			env:         map[string]string{"FNL_DIR": "", "XDG_DATA_HOME": "/xdg/data"},
			want:        "/xdg/data/friendsnet/lighthouse",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for k, v := range tt.env {
				t.Setenv(k, v)
			}
			if got := DefaultDir(tt.component, tt.overrideEnv); got != tt.want {
				t.Fatalf("DefaultDir(%q, %q) = %q, want %q", tt.component, tt.overrideEnv, got, tt.want)
			}
		})
	}
}

func TestUserUnitDir(t *testing.T) {
	tests := []struct {
		name    string
		env     map[string]string
		want    string
		wantErr bool
	}{
		{
			name: "XDG_CONFIG_HOME wins",
			env:  map[string]string{"XDG_CONFIG_HOME": "/xdg/config", "HOME": "/home/alice"},
			want: "/xdg/config/systemd/user",
		},
		{
			name: "falls back to HOME",
			env:  map[string]string{"XDG_CONFIG_HOME": "", "HOME": "/home/alice"},
			want: "/home/alice/.config/systemd/user",
		},
		{
			name:    "missing HOME errors",
			env:     map[string]string{"XDG_CONFIG_HOME": "", "HOME": ""},
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for k, v := range tt.env {
				t.Setenv(k, v)
			}
			got, err := UserUnitDir()
			if tt.wantErr {
				if err == nil {
					t.Fatalf("UserUnitDir() = %q, want error", got)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Fatalf("UserUnitDir() = %q, want %q", got, tt.want)
			}
		})
	}
}

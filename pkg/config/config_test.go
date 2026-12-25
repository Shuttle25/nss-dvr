package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadDefaultsAndOverrides(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c.yaml")
	os.WriteFile(p, []byte("host: 10.0.0.5\ncameras:\n  0: Front\n  2: Back yard\n"), 0o600)
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if c.Host != "10.0.0.5" || c.Port != 7000 || c.Username != "admin" || c.Password != "000000" || c.Listen != "127.0.0.1:8090" {
		t.Errorf("unexpected config: %+v", c)
	}
	if c.Cameras[0] != "Front" || c.Cameras[2] != "Back yard" || c.Cameras[1] != "" {
		t.Errorf("cameras: %v", c.Cameras)
	}
}

func TestLoadExplicitMissingFileFails(t *testing.T) {
	if _, err := Load(filepath.Join(t.TempDir(), "nope.yaml")); err == nil {
		t.Fatal("expected error for missing explicit config")
	}
}

func TestRemoteDefaults(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c.yaml")
	os.WriteFile(p, []byte("host: 10.0.0.5\n"), 0o600)
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	home, _ := os.UserHomeDir()
	if c.RemoteListen != "127.0.0.1:8091" || c.RemotePasswordHash != "" || c.BackupsKeep != 50 ||
		c.DataDir != filepath.Join(home, ".local/share/nssdvr") {
		t.Errorf("unexpected defaults: %+v", c)
	}
	os.WriteFile(p, []byte("host: h\nremote_listen: 0.0.0.0:9\nremote_password_hash: abc\ndata_dir: /d\nbackups_keep: 3\n"), 0o600)
	c, _ = Load(p)
	if c.RemoteListen != "0.0.0.0:9" || c.RemotePasswordHash != "abc" || c.DataDir != "/d" || c.BackupsKeep != 3 {
		t.Errorf("overrides: %+v", c)
	}
}

func TestNoHomeNoDataDirFails(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c.yaml")
	os.WriteFile(p, []byte("host: 10.0.0.5\n"), 0o600)
	t.Setenv("HOME", "")
	t.Setenv("USERPROFILE", "")
	t.Setenv("home", "")
	if _, err := os.UserHomeDir(); err == nil {
		t.Skip("home directory still resolvable on this platform")
	}
	if c, err := Load(p); err == nil {
		t.Fatalf("expected error, got DataDir %q", c.DataDir)
	}
	os.WriteFile(p, []byte("host: 10.0.0.5\ndata_dir: /srv/nssdvr\n"), 0o600)
	if c, err := Load(p); err != nil || c.DataDir != "/srv/nssdvr" {
		t.Fatalf("explicit data_dir: %+v %v", c, err)
	}
}

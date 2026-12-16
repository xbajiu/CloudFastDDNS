package config

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestSaveAndLoadRoundTrip(t *testing.T) {
	dir := t.TempDir()
	cfgPath := ConfigPath(dir)

	cfg := Default()
	cfg.PROXY = ""
	cfg.Hostname = []string{"cdn.example.com", "sub.example.org"}
	cfg.XEmail = "user@example.com"
	cfg.APIKey = `key$with"quote\and` + "`tick"
	cfg.IP_TO_HOSTS = "true"
	cfg.SMART_SWITCH = "1"
	cfg.SWITCH_THRESHOLD = "25"
	cfg.KEEP_SPEED_MIN = "12.5"
	cfg.TIMING = "30 3 * * *"

	saved, err := Save(cfgPath, cfg)
	if err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	if saved.TIMING != "30 3 * * *" {
		t.Fatalf("saved.TIMING = %q", saved.TIMING)
	}

	loaded, err := Load(cfgPath)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if loaded.PROXY != "" {
		t.Errorf("PROXY = %q, want empty", loaded.PROXY)
	}
	if loaded.APIKey != cfg.APIKey {
		t.Errorf("APIKey = %q, want %q", loaded.APIKey, cfg.APIKey)
	}
	if loaded.IP_TO_HOSTS != "true" {
		t.Errorf("IP_TO_HOSTS = %q, want true", loaded.IP_TO_HOSTS)
	}
	if loaded.SMART_SWITCH != "recheck" || loaded.SWITCH_THRESHOLD != "25" || loaded.KEEP_SPEED_MIN != "12.5" {
		t.Errorf("smart switch roundtrip mismatch: mode=%q thresh=%q keep=%q", loaded.SMART_SWITCH, loaded.SWITCH_THRESHOLD, loaded.KEEP_SPEED_MIN)
	}
	if len(loaded.Hostname) != 2 || loaded.Hostname[0] != "cdn.example.com" || loaded.Hostname[1] != "sub.example.org" {
		t.Errorf("Hostname = %v", loaded.Hostname)
	}
}

func TestLoadInlineCommentsAndEnsureFiles(t *testing.T) {
	dir := t.TempDir()
	if err := EnsureFiles(dir); err != nil {
		t.Fatalf("EnsureFiles() error = %v", err)
	}
	for _, p := range []string{
		ConfigPath(dir),
		filepath.Join(dir, "cf_ddns", "ip.txt"),
		filepath.Join(dir, "cf_ddns", "ipv6.txt"),
	} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("expected file %s to exist: %v", p, err)
		}
	}

	raw := `
hostname=(a.test.com b.test.com)
api_key="mykey" # inline comment
IP_TO_HOSTS=true # enable hosts
`
	if err := os.WriteFile(ConfigPath(dir), []byte(raw), 0644); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(ConfigPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	if loaded.APIKey != "mykey" {
		t.Errorf("APIKey = %q, want mykey", loaded.APIKey)
	}
	if loaded.IP_TO_HOSTS != "true" {
		t.Errorf("IP_TO_HOSTS = %q, want true", loaded.IP_TO_HOSTS)
	}
	if loaded.SMART_SWITCH != "0" || loaded.SWITCH_THRESHOLD != "20" || loaded.KEEP_SPEED_MIN != "0" {
		t.Errorf("expected smart switch defaults on legacy config, got mode=%q thresh=%q keep=%q", loaded.SMART_SWITCH, loaded.SWITCH_THRESHOLD, loaded.KEEP_SPEED_MIN)
	}
}

func TestApplyMapAndInvalidCron(t *testing.T) {
	cfg := Default()
	payload := `{"AUTO_RUN":false,"CFST_N":500,"hostname":"a.com, b.com","TIMING":"invalid cron"}`
	dec := json.NewDecoder(bytes.NewBufferString(payload))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		t.Fatal(err)
	}
	ApplyMap(&cfg, m)
	if cfg.AUTO_RUN != "false" || cfg.CFST_N != "500" || len(cfg.Hostname) != 2 {
		t.Fatalf("unexpected ApplyMap result: %+v", cfg)
	}
	if _, err := Save(filepath.Join(t.TempDir(), "config.conf"), cfg); err == nil {
		t.Fatal("expected Save() to fail for invalid TIMING")
	}
}

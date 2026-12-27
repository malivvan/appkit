package android

import (
	"strings"
	"testing"
)

func TestUpdateConfigRoundTrip(t *testing.T) {
	pub := strings.Repeat("ab", 32)
	src := "app_id: com.example.app\nname: Test\nversion: 1.0.0\nversion_code: 1\nupdate:\n  public_key: " + pub + "\n  repo: owner/repo\n  channel: beta\n  asset: \"{{.Name}}_{{.OS}}_{{.Arch}}\"\n"
	cfg, err := Parse([]byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if cfg.Update.PublicKey != pub {
		t.Fatalf("public_key = %q, want %q", cfg.Update.PublicKey, pub)
	}
	if cfg.Update.Repo != "owner/repo" || cfg.Update.Channel != "beta" {
		t.Fatalf("unexpected update config: %+v", cfg.Update)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("validate: %v", err)
	}
	out := cfg.Marshal()
	for _, want := range []string{"update:", "public_key: " + pub, "repo: owner/repo", "channel: beta", "asset:"} {
		if !strings.Contains(out, want) {
			t.Errorf("marshal missing %q:\n%s", want, out)
		}
	}

	def := Default()
	if def.Update.PublicKey != "" {
		t.Fatal("update config must default to empty")
	}
	if strings.Contains(def.Marshal(), "update:") {
		t.Fatal("default config must not emit an update section")
	}
}

func TestUpdateConfigValidation(t *testing.T) {
	cases := []struct {
		name string
		cfg  func(*Config)
		ok   bool
	}{
		{"empty key ok", func(c *Config) {}, true},
		{"valid key ok", func(c *Config) { c.Update.PublicKey = strings.Repeat("0f", 32) }, true},
		{"non-hex key rejected", func(c *Config) { c.Update.PublicKey = "zz" + strings.Repeat("00", 31) }, false},
		{"short key rejected", func(c *Config) { c.Update.PublicKey = "abcd" }, false},
		{"bad channel rejected", func(c *Config) { c.Update.Channel = "nightly" }, false},
		{"stable channel ok", func(c *Config) { c.Update.Channel = "stable" }, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := Default()
			tc.cfg(cfg)
			err := cfg.Validate()
			if tc.ok && err != nil {
				t.Fatalf("expected nil error, got %v", err)
			}
			if !tc.ok && err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

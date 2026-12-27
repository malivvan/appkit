package android

import "testing"

func TestConfigValidateRejectsUnsafePackNames(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*Config)
	}{
		{"package.name traversal", func(c *Config) { c.Package.Name = "../evil" }},
		{"package.binary separator", func(c *Config) { c.Package.Binary = "a/b" }},
		{"package.name dotdot", func(c *Config) { c.Package.Name = ".." }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := Default()
			tc.mutate(cfg)
			if err := cfg.Validate(); err == nil {
				t.Fatalf("expected validation error for %s", tc.name)
			}
		})
	}
	ok := Default()
	ok.Package.Name = "my-app"
	ok.Package.Binary = "my-app"
	if err := ok.Validate(); err != nil {
		t.Fatalf("valid package names rejected: %v", err)
	}
}

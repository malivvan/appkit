package android

import (
	"strings"
	"testing"
)

func TestDefaultValid(t *testing.T) {
	if err := Default().Validate(); err != nil {
		t.Fatalf("default config invalid: %v", err)
	}
}

func TestRoundTrip(t *testing.T) {
	c := Default()
	c.Name = "My: App"
	c.Permissions = []string{"camera", "location"}
	c.Keystore = "/home/u/.android/release.jks"
	text := c.Marshal()

	back, err := Parse([]byte(text))
	if err != nil {
		t.Fatalf("parse: %v\n%s", err, text)
	}
	if back.AppID != c.AppID || back.Name != c.Name || back.VersionCode != c.VersionCode {
		t.Errorf("scalar mismatch: %+v vs %+v", back, c)
	}
	if back.MinSDK != c.MinSDK || back.TargetSDK != c.TargetSDK || back.CompileSDK != c.CompileSDK {
		t.Errorf("sdk mismatch: %+v", back)
	}
	if len(back.Permissions) != 2 || back.Permissions[0] != "camera" || back.Permissions[1] != "location" {
		t.Errorf("permissions mismatch: %v", back.Permissions)
	}
	if back.Keystore != c.Keystore {
		t.Errorf("keystore mismatch: %q", back.Keystore)
	}
	if back.Go.Dir != "." || back.Build.OutputDir != "bin" {
		t.Errorf("nested mismatch: %+v %+v", back.Go, back.Build)
	}
}

func TestParseBlockListAndComments(t *testing.T) {
	src := `
# leading comment
app_id: com.example.demo   # trailing comment
name: Demo
permissions:
  - camera
  - microphone
abis: [arm64-v8a, x86_64]
go:
  tags:
    - android
    - production
`
	c, err := Parse([]byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if c.AppID != "com.example.demo" || c.Name != "Demo" {
		t.Errorf("scalars wrong: %+v", c)
	}
	if len(c.Permissions) != 2 || c.Permissions[1] != "microphone" {
		t.Errorf("block list wrong: %v", c.Permissions)
	}
	if len(c.ABIs) != 2 || c.ABIs[1] != "x86_64" {
		t.Errorf("inline list wrong: %v", c.ABIs)
	}
	if len(c.Go.Tags) != 2 || c.Go.Tags[1] != "production" {
		t.Errorf("nested block list wrong: %v", c.Go.Tags)
	}
}

func TestValidationErrors(t *testing.T) {
	cases := map[string]func(*Config){
		"bad app_id":       func(c *Config) { c.AppID = "nope" },
		"empty name":       func(c *Config) { c.Name = "  " },
		"bad version code": func(c *Config) { c.VersionCode = 0 },
		"sdk order":        func(c *Config) { c.MinSDK = 40 },
		"target > compile": func(c *Config) { c.TargetSDK = 99 },
		"empty abis":       func(c *Config) { c.ABIs = nil },
		"bad abi":          func(c *Config) { c.ABIs = []string{"mips"} },
		"bad permission":   func(c *Config) { c.Permissions = []string{"root"} },
	}
	for name, mutate := range cases {
		c := Default()
		mutate(c)
		if err := c.Validate(); err == nil {
			t.Errorf("%s: expected validation error", name)
		}
	}
}

func TestKebabName(t *testing.T) {
	c := Default()
	c.Name = "My Cool App!"
	if got := c.KebabName(); got != "my-cool-app" {
		t.Errorf("KebabName = %q", got)
	}
	if !strings.Contains(c.Marshal(), "app_id: com.example.myapp") {
		t.Error("marshal missing app_id")
	}
}

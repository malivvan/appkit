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

func TestPackageSectionParseAndMarshal(t *testing.T) {
	src := `
app_id: com.example.app
name: Demo
package:
  name: demo-pkg
  maintainer: "Demo <demo@example.com>"
  description: "A demo app"
  homepage: "https://example.com"
  license: "MIT"
  binary: demo
  backend: gtk3
  formats: [deb, rpm]
  architectures: [amd64, arm64]
  depends: [libfoo]
  icon: assets/icon.png
  desktop: false
`
	c, err := Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	p := c.Package
	if p.Name != "demo-pkg" || p.Maintainer != "Demo <demo@example.com>" ||
		p.Description != "A demo app" || p.Homepage != "https://example.com" ||
		p.License != "MIT" || p.Binary != "demo" || p.Backend != "gtk3" ||
		p.Desktop {
		t.Fatalf("package fields wrong: %+v", p)
	}
	if len(p.Formats) != 2 || p.Formats[0] != "deb" || p.Formats[1] != "rpm" {
		t.Errorf("formats = %v", p.Formats)
	}
	if len(p.Architectures) != 2 || p.Architectures[1] != "arm64" {
		t.Errorf("architectures = %v", p.Architectures)
	}
	if len(p.Depends) != 1 || p.Depends[0] != "libfoo" {
		t.Errorf("depends = %v", p.Depends)
	}
	if p.Icon != "assets/icon.png" {
		t.Errorf("icon = %q", p.Icon)
	}
	if err := c.Validate(); err != nil {
		t.Fatalf("valid package config rejected: %v", err)
	}
	out := c.Marshal()
	for _, want := range []string{"package:\n", "  name: demo-pkg\n", "  backend: gtk3\n", "  desktop: false\n", "  formats: [deb, rpm]\n", "  icon: assets/icon.png\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("marshal missing %q:\n%s", want, out)
		}
	}
	back, err := Parse([]byte(out))
	if err != nil {
		t.Fatal(err)
	}
	bp := back.Package
	if bp.Name != p.Name || bp.Backend != p.Backend || bp.Desktop != p.Desktop ||
		len(bp.Formats) != 2 || len(bp.Architectures) != 2 || len(bp.Depends) != 1 ||
		bp.Maintainer != p.Maintainer || bp.Homepage != p.Homepage || bp.Icon != p.Icon {
		t.Errorf("package round-trip mismatch: %+v vs %+v", bp, p)
	}
}

func TestPackageDefaultsAndValidation(t *testing.T) {
	c := Default()
	if c.Package.Backend != "gtk4" || !c.Package.Desktop {
		t.Errorf("defaults: backend=%q desktop=%v", c.Package.Backend, c.Package.Desktop)
	}
	if strings.Contains(c.Marshal(), "package:") {
		t.Errorf("default config should not emit a package section:\n%s", c.Marshal())
	}

	bad := Default()
	bad.Package.Backend = "gtk2"
	if err := bad.Validate(); err == nil {
		t.Error("expected invalid backend error")
	}

	bad = Default()
	bad.Package.Backend = ""
	bad.Package.Formats = []string{"exe"}
	if err := bad.Validate(); err == nil {
		t.Error("expected invalid package format error")
	}

	ok := Default()
	ok.Package.Backend = ""
	ok.Package.Formats = []string{"android", "deb", "msi", "macos", "archlinux"}
	if err := ok.Validate(); err != nil {
		t.Errorf("expected valid formats to pass: %v", err)
	}
	if got, ok := CanonicalPackageFormat("android"); !ok || got != "android" {
		t.Errorf("CanonicalPackageFormat(android) = %q, %v", got, ok)
	}

	bad = Default()
	bad.Package.Backend = ""
	bad.Package.Architectures = []string{"mips"}
	if err := bad.Validate(); err == nil {
		t.Error("expected invalid package architecture error")
	}
}

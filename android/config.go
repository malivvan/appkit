// Package android contains the Android build tool: appkit.yml configuration,
// Gradle project generation, NDK compilation, toolchain doctor/install, and the
// embedded Gradle/Java host template (package com.malivvan.appkit).
package android

import (
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/malivvan/appkit"
)

// GoConfig controls the Go-side build.
type GoConfig struct {
	Tags    []string
	Ldflags string
	Dir     string
}

// BuildConfig controls output placement.
type BuildConfig struct {
	OutputDir string
}

// PackageConfig controls desktop package generation (deb, rpm, apk, ipk,
// archlinux) via nFPM. The package: section in appkit.yml is optional.
type PackageConfig struct {
	Name          string   // package name (default: KebabName)
	Maintainer    string   // maintainer, e.g. "Name <email>"
	Description   string   // one-line description (default: app Name)
	Homepage      string   // project URL
	License       string   // SPDX license identifier
	Binary        string   // installed binary name (default: package name)
	Backend       string   // "gtk3" or "gtk4" (default "gtk4")
	Formats       []string // default formats for `pack` when --format is omitted
	Architectures []string // default GOARCH list for `pack`
	Depends       []string // extra runtime dependencies appended to the built-in set
	Icon          string   // path to a PNG app icon (default: appkit's built-in icon)
	Desktop       bool     // generate .desktop/shortcuts/.app bundle (default true)
}

// PushConfig controls the opt-in push module. Enabling FCM adds the Firebase
// Messaging dependency and AppkitPushService to the scaffold; the app must
// supply google-services.json in its module directory.
type PushConfig struct {
	FCM bool
}

// UpdateConfig controls the opt-in auto-update surface. PublicKey authenticates
// ed25519-signed release binaries; the matching private key lives in the GitHub
// repository secret APPKIT_UPDATE_PRIVATE_KEY and never ships.
type UpdateConfig struct {
	PublicKey string // hex-encoded ed25519 public key (from `appkit update keygen`)
	Repo      string // "owner/repo" for GitHub Releases
	Channel   string // "stable" (default) or "beta" (include prereleases)
	Asset     string // optional asset-name Go template; default derives from name/goos/goarch
}

// Config is the full appkit.yml model.
type Config struct {
	AppID       string
	Name        string
	Version     string
	VersionCode int
	MinSDK      int
	TargetSDK   int
	CompileSDK  int
	ABIs        []string
	// Permissions lists canonical permission keys (see appkit.Permissions).
	Permissions []string
	Go          GoConfig
	Build       BuildConfig
	Package     PackageConfig
	Push        PushConfig
	Update      UpdateConfig
	Keystore    string // optional path to a release keystore (env overrides)

	hasPackage bool // whether the package: section was present in the file
	hasPush    bool // whether the push: section was present in the file
	hasUpdate  bool // whether the update: section was present in the file
}

// Default returns the defaults tailored for this machine and the Galaxy A16.
func Default() *Config {
	return &Config{
		AppID:       "com.example.myapp",
		Name:        "My App",
		Version:     "1.0.0",
		VersionCode: 1,
		MinSDK:      24,
		TargetSDK:   34,
		CompileSDK:  35,
		ABIs:        []string{"arm64-v8a"},
		Permissions: []string{},
		Go:          GoConfig{Tags: []string{"android"}, Dir: "."},
		Build:       BuildConfig{OutputDir: "bin"},
		Package:     PackageConfig{Backend: "gtk4", Desktop: true},
	}
}

var appIDRe = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_]*(\.[a-zA-Z][a-zA-Z0-9_]*)+$`)

var validABIs = map[string]bool{
	"arm64-v8a":   true,
	"armeabi-v7a": true,
	"x86_64":      true,
	"x86":         true,
}

// Parse decodes appkit.yml bytes into a Config, applying defaults for any
// absent fields.
func Parse(data []byte) (*Config, error) {
	tree, err := parseYAML(string(data))
	if err != nil {
		return nil, err
	}
	c := Default()
	if v, ok := tree["app_id"]; ok {
		c.AppID = asString(v)
	}
	if v, ok := tree["name"]; ok {
		c.Name = asString(v)
	}
	if v, ok := tree["version"]; ok {
		c.Version = asString(v)
	}
	if v, ok := tree["version_code"]; ok {
		if n, ok := asInt(v); ok {
			c.VersionCode = n
		}
	}
	if v, ok := tree["min_sdk"]; ok {
		if n, ok := asInt(v); ok {
			c.MinSDK = n
		}
	}
	if v, ok := tree["target_sdk"]; ok {
		if n, ok := asInt(v); ok {
			c.TargetSDK = n
		}
	}
	if v, ok := tree["compile_sdk"]; ok {
		if n, ok := asInt(v); ok {
			c.CompileSDK = n
		}
	}
	if v, ok := tree["abis"]; ok {
		c.ABIs = asStringSlice(v)
	}
	if v, ok := tree["permissions"]; ok {
		c.Permissions = asStringSlice(v)
	}
	if g := asMap(tree["go"]); g != nil {
		if v, ok := g["tags"]; ok {
			c.Go.Tags = asStringSlice(v)
		}
		if v, ok := g["ldflags"]; ok {
			c.Go.Ldflags = asString(v)
		}
		if v, ok := g["dir"]; ok {
			c.Go.Dir = asString(v)
		}
	}
	if b := asMap(tree["build"]); b != nil {
		if v, ok := b["output_dir"]; ok {
			c.Build.OutputDir = asString(v)
		}
	}
	if k := asMap(tree["keystore"]); k != nil {
		if v, ok := k["file"]; ok {
			c.Keystore = asString(v)
		}
	}
	if p := asMap(tree["package"]); p != nil {
		c.hasPackage = true
		if v, ok := p["name"]; ok {
			c.Package.Name = asString(v)
		}
		if v, ok := p["maintainer"]; ok {
			c.Package.Maintainer = asString(v)
		}
		if v, ok := p["description"]; ok {
			c.Package.Description = asString(v)
		}
		if v, ok := p["homepage"]; ok {
			c.Package.Homepage = asString(v)
		}
		if v, ok := p["license"]; ok {
			c.Package.License = asString(v)
		}
		if v, ok := p["binary"]; ok {
			c.Package.Binary = asString(v)
		}
		if v, ok := p["backend"]; ok {
			c.Package.Backend = asString(v)
		}
		if v, ok := p["formats"]; ok {
			c.Package.Formats = asStringSlice(v)
		}
		if v, ok := p["architectures"]; ok {
			c.Package.Architectures = asStringSlice(v)
		}
		if v, ok := p["depends"]; ok {
			c.Package.Depends = asStringSlice(v)
		}
		if v, ok := p["icon"]; ok {
			c.Package.Icon = asString(v)
		}
		if v, ok := p["desktop"]; ok {
			c.Package.Desktop = asBool(v)
		}
	}
	if p := asMap(tree["push"]); p != nil {
		c.hasPush = true
		if v, ok := p["fcm"]; ok {
			c.Push.FCM = asBool(v)
		}
	}
	if p := asMap(tree["update"]); p != nil {
		c.hasUpdate = true
		if v, ok := p["public_key"]; ok {
			c.Update.PublicKey = asString(v)
		}
		if v, ok := p["repo"]; ok {
			c.Update.Repo = asString(v)
		}
		if v, ok := p["channel"]; ok {
			c.Update.Channel = asString(v)
		}
		if v, ok := p["asset"]; ok {
			c.Update.Asset = asString(v)
		}
	}
	if c.Go.Dir == "" {
		c.Go.Dir = "."
	}
	if c.Build.OutputDir == "" {
		c.Build.OutputDir = "bin"
	}
	if c.Package.Backend == "" {
		c.Package.Backend = "gtk4"
	}
	return c, nil
}

// Load reads and parses a appkit.yml file.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Parse(data)
}

// Validate checks the config invariants.
func (c *Config) Validate() error {
	if !appIDRe.MatchString(c.AppID) {
		return fmt.Errorf("invalid app_id %q: expected reverse-DNS like com.example.app", c.AppID)
	}
	if strings.TrimSpace(c.Name) == "" {
		return errors.New("name must not be empty")
	}
	if c.VersionCode <= 0 {
		return fmt.Errorf("version_code must be a positive integer, got %d", c.VersionCode)
	}
	if c.MinSDK < 21 {
		return fmt.Errorf("min_sdk must be >= 21, got %d", c.MinSDK)
	}
	if c.MinSDK > c.TargetSDK {
		return fmt.Errorf("min_sdk (%d) must be <= target_sdk (%d)", c.MinSDK, c.TargetSDK)
	}
	if c.TargetSDK > c.CompileSDK {
		return fmt.Errorf("target_sdk (%d) must be <= compile_sdk (%d)", c.TargetSDK, c.CompileSDK)
	}
	if len(c.ABIs) == 0 {
		return errors.New("abis must not be empty (use arm64-v8a for the Galaxy A16)")
	}
	for _, abi := range c.ABIs {
		if !validABIs[abi] {
			return fmt.Errorf("unknown ABI %q (valid: arm64-v8a, armeabi-v7a, x86_64, x86)", abi)
		}
	}
	if _, err := appkit.Permissions(c.Permissions).Normalize(); err != nil {
		return err
	}
	switch c.Package.Backend {
	case "", "gtk3", "gtk4":
	default:
		return fmt.Errorf("invalid package backend %q (want gtk3 or gtk4)", c.Package.Backend)
	}
	for _, f := range c.Package.Formats {
		if _, ok := CanonicalPackageFormat(f); !ok {
			return fmt.Errorf("unknown package format %q (valid: android, deb, rpm, apk, ipk, arch, msi, darwin)", f)
		}
	}
	for _, a := range c.Package.Architectures {
		if !validPackageArches[a] {
			return fmt.Errorf("unknown package architecture %q (valid: amd64, arm64, 386, riscv64, ppc64le, s390x, loong64)", a)
		}
	}
	if c.Package.Name != "" {
		if err := ValidatePackName("package.name", c.Package.Name); err != nil {
			return err
		}
	}
	if c.Package.Binary != "" {
		if err := ValidatePackName("package.binary", c.Package.Binary); err != nil {
			return err
		}
	}
	if err := ValidateUpdatePublicKey(c.Update.PublicKey); err != nil {
		return err
	}
	switch c.Update.Channel {
	case "", "stable", "beta":
	default:
		return fmt.Errorf("invalid update channel %q (want stable or beta)", c.Update.Channel)
	}
	return nil
}

// ValidatePackName validates a packaging name component (package.name,
// package.binary) that is used as a directory/file component and in generated
// metadata. It rejects path separators, control characters, and ".." so a
// misconfigured value cannot write outside the output directory. Empty is
// rejected here; callers that allow an unset value check that first.
func ValidatePackName(field, value string) error {
	if value == "" || strings.TrimSpace(value) != value {
		return fmt.Errorf("%s must not be empty or have surrounding whitespace", field)
	}
	if strings.ContainsAny(value, "/\\\x00\r\n") || strings.Contains(value, "..") || value == "." {
		return fmt.Errorf("%s %q must not contain path separators, control characters, or '..'", field, value)
	}
	return nil
}

// ValidateUpdatePublicKey checks that key is empty or a hex-encoded ed25519
// public key (64 hex chars / 32 bytes).
func ValidateUpdatePublicKey(key string) error {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil
	}
	raw, err := hex.DecodeString(key)
	if err != nil {
		return fmt.Errorf("invalid update.public_key: %w", err)
	}
	if len(raw) != 32 {
		return fmt.Errorf("invalid update.public_key: expected a 32-byte ed25519 key (64 hex chars), got %d bytes", len(raw))
	}
	return nil
}

// CanonicalPackageFormat maps a package format token or alias to its canonical
// name: android, deb, rpm, apk, ipk, arch, msi, or darwin.
func CanonicalPackageFormat(tok string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(tok)) {
	case "android":
		return "android", true
	case "deb":
		return "deb", true
	case "rpm":
		return "rpm", true
	case "apk":
		return "apk", true
	case "ipk":
		return "ipk", true
	case "arch", "archlinux", "pacman":
		return "arch", true
	case "msi", "windows":
		return "msi", true
	case "darwin", "macos", "osx":
		return "darwin", true
	}
	return "", false
}

var validPackageArches = map[string]bool{
	"amd64":   true,
	"arm64":   true,
	"386":     true,
	"riscv64": true,
	"ppc64le": true,
	"s390x":   true,
	"loong64": true,
}

// Marshal renders the config as canonical appkit.yml text (with comments).
func (c *Config) Marshal() string {
	var b strings.Builder
	b.WriteString("# appkit.yml — generated by `appkit init`\n")
	fmt.Fprintf(&b, "app_id: %s\n", c.AppID)
	fmt.Fprintf(&b, "name: %s\n", quoteIfNeeded(c.Name))
	fmt.Fprintf(&b, "version: %s\n", quoteIfNeeded(c.Version))
	fmt.Fprintf(&b, "version_code: %d\n", c.VersionCode)
	b.WriteString("\n")
	fmt.Fprintf(&b, "min_sdk: %d\n", c.MinSDK)
	fmt.Fprintf(&b, "target_sdk: %d\n", c.TargetSDK)
	fmt.Fprintf(&b, "compile_sdk: %d\n", c.CompileSDK)
	b.WriteString("\n")
	fmt.Fprintf(&b, "abis: %s\n", inlineList(c.ABIs))
	b.WriteString("\n")
	fmt.Fprintf(&b, "permissions: %s\n", inlineList(c.Permissions))
	b.WriteString("\n")
	b.WriteString("go:\n")
	fmt.Fprintf(&b, "  tags: %s\n", inlineList(c.Go.Tags))
	fmt.Fprintf(&b, "  ldflags: %s\n", quoteIfNeeded(c.Go.Ldflags))
	fmt.Fprintf(&b, "  dir: %s\n", quoteIfNeeded(c.Go.Dir))
	b.WriteString("\n")
	b.WriteString("build:\n")
	fmt.Fprintf(&b, "  output_dir: %s\n", quoteIfNeeded(c.Build.OutputDir))
	if c.emitPackage() {
		b.WriteString("\n")
		b.WriteString("package:\n")
		if c.Package.Name != "" {
			fmt.Fprintf(&b, "  name: %s\n", quoteIfNeeded(c.Package.Name))
		}
		if c.Package.Maintainer != "" {
			fmt.Fprintf(&b, "  maintainer: %s\n", quoteIfNeeded(c.Package.Maintainer))
		}
		if c.Package.Description != "" {
			fmt.Fprintf(&b, "  description: %s\n", quoteIfNeeded(c.Package.Description))
		}
		if c.Package.Homepage != "" {
			fmt.Fprintf(&b, "  homepage: %s\n", quoteIfNeeded(c.Package.Homepage))
		}
		if c.Package.License != "" {
			fmt.Fprintf(&b, "  license: %s\n", quoteIfNeeded(c.Package.License))
		}
		if c.Package.Binary != "" {
			fmt.Fprintf(&b, "  binary: %s\n", quoteIfNeeded(c.Package.Binary))
		}
		backend := c.Package.Backend
		if backend == "" {
			backend = "gtk4"
		}
		fmt.Fprintf(&b, "  backend: %s\n", backend)
		if len(c.Package.Formats) > 0 {
			fmt.Fprintf(&b, "  formats: %s\n", inlineList(c.Package.Formats))
		}
		if len(c.Package.Architectures) > 0 {
			fmt.Fprintf(&b, "  architectures: %s\n", inlineList(c.Package.Architectures))
		}
		if len(c.Package.Depends) > 0 {
			fmt.Fprintf(&b, "  depends: %s\n", inlineList(c.Package.Depends))
		}
		if c.Package.Icon != "" {
			fmt.Fprintf(&b, "  icon: %s\n", quoteIfNeeded(c.Package.Icon))
		}
		fmt.Fprintf(&b, "  desktop: %t\n", c.Package.Desktop)
	}
	if c.Keystore != "" {
		b.WriteString("\n")
		b.WriteString("keystore:\n")
		fmt.Fprintf(&b, "  file: %s\n", quoteIfNeeded(c.Keystore))
	}
	if c.Push.FCM || c.hasPush {
		b.WriteString("\n")
		b.WriteString("push:\n")
		fmt.Fprintf(&b, "  fcm: %t\n", c.Push.FCM)
	}
	if c.Update.PublicKey != "" || c.Update.Repo != "" || c.Update.Channel != "" || c.Update.Asset != "" || c.hasUpdate {
		b.WriteString("\n")
		b.WriteString("update:\n")
		if c.Update.PublicKey != "" {
			fmt.Fprintf(&b, "  public_key: %s\n", quoteIfNeeded(c.Update.PublicKey))
		}
		if c.Update.Repo != "" {
			fmt.Fprintf(&b, "  repo: %s\n", quoteIfNeeded(c.Update.Repo))
		}
		channel := c.Update.Channel
		if channel == "" {
			channel = "stable"
		}
		fmt.Fprintf(&b, "  channel: %s\n", channel)
		if c.Update.Asset != "" {
			fmt.Fprintf(&b, "  asset: %s\n", quoteIfNeeded(c.Update.Asset))
		}
	}
	return b.String()
}

// Save writes the config back to path.
func (c *Config) Save(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(c.Marshal()), 0o644)
}

func quoteIfNeeded(s string) string {
	if s == "" {
		return `""`
	}
	if strings.ContainsAny(s, ":#[]{},") || strings.HasPrefix(s, " ") || strings.HasSuffix(s, " ") {
		return `"` + strings.ReplaceAll(s, `"`, `\"`) + `"`
	}
	return s
}

func inlineList(items []string) string {
	if len(items) == 0 {
		return "[]"
	}
	return "[" + strings.Join(items, ", ") + "]"
}

// emitPackage reports whether Marshal should write a package: section.
func (c *Config) emitPackage() bool {
	if c.hasPackage {
		return true
	}
	p := c.Package
	return p.Name != "" || p.Maintainer != "" || p.Description != "" ||
		p.Homepage != "" || p.License != "" || p.Binary != "" ||
		(p.Backend != "" && p.Backend != "gtk4") ||
		len(p.Formats) > 0 || len(p.Architectures) > 0 || len(p.Depends) > 0 ||
		p.Icon != "" || !p.Desktop
}

// EnablePermission adds a permission key if absent.
func (c *Config) EnablePermission(key string) error {
	next, err := appkit.Permissions(c.Permissions).Add(key)
	if err != nil {
		return err
	}
	c.Permissions = []string(next)
	return nil
}

// DisablePermission removes a permission key.
func (c *Config) DisablePermission(key string) {
	c.Permissions = []string(appkit.Permissions(c.Permissions).Remove(key))
}

// KebabName returns the app name lower-cased with spaces as hyphens, used for
// the output APK filename.
func (c *Config) KebabName() string {
	name := strings.ToLower(strings.TrimSpace(c.Name))
	name = strings.ReplaceAll(name, " ", "-")
	name = strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '_':
			return r
		default:
			return -1
		}
	}, name)
	if name == "" {
		return "app"
	}
	return name
}

// This file implements a tiny YAML subset reader/writer: exactly the shapes
// appkit.yml uses (scalars, inline/block lists, one level of nested maps).
// Keeping it in-tree avoids pulling a YAML dependency into the module.

type yline struct {
	num    int
	indent int
	text   string
}

// stripComment removes a trailing `# ...` comment that is not inside quotes.
func stripComment(s string) string {
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '#':
			if i == 0 || s[i-1] == ' ' || s[i-1] == '\t' {
				return s[:i]
			}
		}
	}
	return s
}

func preprocess(src string) []yline {
	var out []yline
	for i, raw := range strings.Split(src, "\n") {
		raw = strings.TrimRight(raw, "\r")
		line := stripComment(raw)
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		indent := 0
		for indent < len(line) && line[indent] == ' ' {
			indent++
		}
		out = append(out, yline{num: i + 1, indent: indent, text: trimmed})
	}
	return out
}

type yparser struct {
	lines []yline
	pos   int
}

func parseYAML(src string) (map[string]any, error) {
	p := &yparser{lines: preprocess(src)}
	if len(p.lines) == 0 {
		return map[string]any{}, nil
	}
	return p.parseMap(0)
}

func (p *yparser) peek() (yline, bool) {
	if p.pos >= len(p.lines) {
		return yline{}, false
	}
	return p.lines[p.pos], true
}

func (p *yparser) parseMap(minIndent int) (map[string]any, error) {
	out := map[string]any{}
	for {
		ln, ok := p.peek()
		if !ok || ln.indent < minIndent {
			break
		}
		if ln.indent > minIndent && len(out) > 0 {
			// Unexpected deeper indentation without a parent key.
			break
		}
		if strings.HasPrefix(ln.text, "- ") {
			break
		}
		idx := strings.Index(ln.text, ":")
		if idx < 0 {
			return nil, fmt.Errorf("appkit.yml:%d: expected \"key: value\"", ln.num)
		}
		key := strings.TrimSpace(ln.text[:idx])
		val := strings.TrimSpace(ln.text[idx+1:])
		p.pos++
		if val != "" {
			v, err := parseScalarOrList(val)
			if err != nil {
				return nil, fmt.Errorf("appkit.yml:%d: %w", ln.num, err)
			}
			out[key] = v
			continue
		}
		// Empty value: maybe a nested block follows.
		next, ok := p.peek()
		if ok && next.indent > ln.indent {
			if strings.HasPrefix(next.text, "- ") {
				list, err := p.parseList(next.indent)
				if err != nil {
					return nil, err
				}
				out[key] = list
			} else {
				sub, err := p.parseMap(next.indent)
				if err != nil {
					return nil, err
				}
				out[key] = sub
			}
		} else {
			out[key] = ""
		}
	}
	return out, nil
}

func (p *yparser) parseList(indent int) ([]any, error) {
	var out []any
	for {
		ln, ok := p.peek()
		if !ok || ln.indent != indent || !strings.HasPrefix(ln.text, "- ") {
			break
		}
		item := strings.TrimSpace(strings.TrimPrefix(ln.text, "- "))
		p.pos++
		v, err := parseScalarOrList(item)
		if err != nil {
			return nil, fmt.Errorf("appkit.yml:%d: %w", ln.num, err)
		}
		out = append(out, v)
	}
	return out, nil
}

func parseScalarOrList(s string) (any, error) {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "[") {
		if !strings.HasSuffix(s, "]") {
			return nil, fmt.Errorf("unterminated inline list %q", s)
		}
		inner := strings.TrimSpace(s[1 : len(s)-1])
		if inner == "" {
			return []any{}, nil
		}
		parts := splitInline(inner)
		out := make([]any, 0, len(parts))
		for _, part := range parts {
			out = append(out, unquote(strings.TrimSpace(part)))
		}
		return out, nil
	}
	return parseScalar(s), nil
}

func splitInline(s string) []string {
	var parts []string
	var quote byte
	start := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == ',':
			parts = append(parts, s[start:i])
			start = i + 1
		}
	}
	parts = append(parts, s[start:])
	return parts
}

func parseScalar(s string) any {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && ((s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'')) {
		return unquote(s)
	}
	if s == "true" {
		return true
	}
	if s == "false" {
		return false
	}
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}
	return s
}

func unquote(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && ((s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'')) {
		return s[1 : len(s)-1]
	}
	return s
}

// typed accessors over the parsed tree.

func asString(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case int:
		return strconv.Itoa(t)
	case bool:
		return strconv.FormatBool(t)
	case nil:
		return ""
	default:
		return fmt.Sprint(t)
	}
}

func asInt(v any) (int, bool) {
	switch t := v.(type) {
	case int:
		return t, true
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(t))
		return n, err == nil
	default:
		return 0, false
	}
}

func asStringSlice(v any) []string {
	switch t := v.(type) {
	case []any:
		out := make([]string, 0, len(t))
		for _, e := range t {
			out = append(out, asString(e))
		}
		return out
	case string:
		if t == "" {
			return nil
		}
		return []string{t}
	default:
		return nil
	}
}

func asMap(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return nil
}

func asBool(v any) bool {
	switch t := v.(type) {
	case bool:
		return t
	case string:
		switch strings.ToLower(strings.TrimSpace(t)) {
		case "true", "yes", "1":
			return true
		}
	}
	return false
}

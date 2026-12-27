//go:build !android

package main

import (
	"bytes"
	"debug/macho"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/malivvan/appkit"
	android "github.com/malivvan/appkit/android"
)

// darwinPackOptions configures packDarwin.
type darwinPackOptions struct {
	cfg       *android.Config
	rootDir   string
	outputDir string
	noDesktop bool
}

// packDarwin builds darwin/amd64 and darwin/arm64 binaries, combines them into
// a single universal Mach-O executable, and (when desktop is enabled) writes a
// macOS .app bundle with Info.plist and the .icns icon.
func packDarwin(opts darwinPackOptions) ([]string, error) {
	cfg := opts.cfg
	name := cfg.Package.Name
	if name == "" {
		name = cfg.KebabName()
	}
	binary := cfg.Package.Binary
	if binary == "" {
		binary = name
	}
	if err := android.ValidatePackName("package.name", name); err != nil {
		return nil, err
	}
	if err := android.ValidatePackName("package.binary", binary); err != nil {
		return nil, err
	}
	displayName := cfg.Name
	if displayName == "" {
		displayName = name
	}
	desc := cfg.Package.Description
	if desc == "" {
		desc = displayName
	}
	if strings.TrimSpace(cfg.Version) == "" {
		return nil, errors.New("package version is required")
	}
	if err := os.MkdirAll(opts.outputDir, 0o755); err != nil {
		return nil, err
	}

	icon, err := loadPackIcon(cfg, opts.rootDir)
	if err != nil {
		return nil, err
	}

	tmp, err := os.MkdirTemp("", "appkit-pack-mac-*")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(tmp) }()

	Section("Packing " + Bold(displayName) + " (macOS)")
	var slices []string
	for _, arch := range []string{"amd64", "arm64"} {
		out := filepath.Join(tmp, "bin", arch, binary)
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			return nil, err
		}
		Step(fmt.Sprintf("compiling %s (darwin/%s)", Cyan(binary), arch))
		if err := buildDesktopBinary(cfg, opts.rootDir, "darwin", arch, out, ""); err != nil {
			return nil, err
		}
		slices = append(slices, out)
	}

	uniPath := filepath.Join(opts.outputDir, fmt.Sprintf("%s_%s_darwin_universal", name, cfg.Version))
	Step("combining amd64 + arm64 into a universal Mach-O")
	if err := createUniversalMachO(uniPath, slices); err != nil {
		return nil, err
	}
	Step(fmt.Sprintf("wrote %s", Cyan(uniPath)))
	produced := []string{uniPath}

	if !opts.noDesktop && cfg.Package.Desktop {
		appDir := filepath.Join(opts.outputDir, safeBundleName(displayName)+".app")
		Step("creating " + Cyan(displayName+".app") + " bundle")
		if err := writeMacAppBundle(appDir, displayName, desc, binary, cfg.AppID, cfg.Version, uniPath, icon); err != nil {
			return produced, err
		}
		produced = append(produced, appDir)
	}
	return produced, nil
}

// safeBundleName turns a display name into a single safe path component for the
// .app bundle directory (no separators, no traversal, no control characters).
func safeBundleName(s string) string {
	s = strings.TrimSpace(s)
	s = strings.Map(func(r rune) rune {
		switch r {
		case '/', '\\', ':', 0, '\n', '\r':
			return '-'
		}
		return r
	}, s)
	s = strings.ReplaceAll(s, "..", ".")
	s = strings.Trim(s, ". ")
	if s == "" {
		return "app"
	}
	return s
}

// createUniversalMachO writes a Mach-O universal ("fat") binary combining the
// given single-architecture Mach-O files (e.g. amd64 + arm64). It is a pure-Go
// equivalent of `lipo -create`.
func createUniversalMachO(outPath string, slicePaths []string) error {
	type slice struct {
		cpu, sub uint32
		data     []byte
	}
	slices := make([]slice, 0, len(slicePaths))
	for _, p := range slicePaths {
		f, err := macho.Open(p)
		if err != nil {
			return fmt.Errorf("open Mach-O %s: %w", p, err)
		}
		fh := f.FileHeader
		_ = f.Close()
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		slices = append(slices, slice{cpu: uint32(fh.Cpu), sub: fh.SubCpu, data: data})
	}
	if len(slices) == 0 {
		return errors.New("no Mach-O slices to combine")
	}

	const alignment = 1 << 12 // 4 KiB pages, matching lipo
	headerSize := 8 + 20*len(slices)
	offsets := make([]int, len(slices))
	cur := alignUp(headerSize, alignment)
	for i, s := range slices {
		offsets[i] = cur
		cur = alignUp(cur+len(s.data), alignment)
	}

	buf := make([]byte, cur)
	be := binary.BigEndian
	be.PutUint32(buf[0:4], uint32(macho.MagicFat))
	be.PutUint32(buf[4:8], uint32(len(slices)))
	for i, s := range slices {
		off := 8 + i*20
		be.PutUint32(buf[off:], s.cpu)
		be.PutUint32(buf[off+4:], s.sub)
		be.PutUint32(buf[off+8:], uint32(offsets[i]))
		be.PutUint32(buf[off+12:], uint32(len(s.data)))
		be.PutUint32(buf[off+16:], 12) // 2^12 = 4096-byte alignment
		copy(buf[offsets[i]:], s.data)
	}
	return os.WriteFile(outPath, buf, 0o755)
}

func alignUp(n, align int) int {
	return (n + align - 1) &^ (align - 1)
}

// writeMacAppBundle creates a minimal macOS .app bundle with the universal
// executable, Info.plist and (when an icon is available) an .icns icon.
func writeMacAppBundle(appDir, displayName, description, binary, bundleID, ver, universalPath string, icon []byte) error {
	contents := filepath.Join(appDir, "Contents")
	macOSDir := filepath.Join(contents, "MacOS")
	resDir := filepath.Join(contents, "Resources")
	if err := os.MkdirAll(macOSDir, 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(resDir, 0o755); err != nil {
		return err
	}
	exeData, err := os.ReadFile(universalPath)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(macOSDir, binary), exeData, 0o755); err != nil {
		return err
	}
	iconName := ""
	if len(icon) > 0 {
		icns, err := encodeICNS(icon)
		if err != nil {
			return err
		}
		iconName = binary
		if err := os.WriteFile(filepath.Join(resDir, iconName+".icns"), icns, 0o644); err != nil {
			return err
		}
	}
	if bundleID == "" {
		bundleID = "com.example." + binary
	}
	plist := renderInfoPlist(displayName, description, binary, bundleID, ver, iconName)
	return os.WriteFile(filepath.Join(contents, "Info.plist"), []byte(plist), 0o644)
}

// renderInfoPlist returns a macOS Info.plist for the bundle.
func renderInfoPlist(displayName, description, binary, bundleID, ver, iconName string) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">` + "\n")
	b.WriteString(`<plist version="1.0">` + "\n<dict>\n")
	add := func(k, v string) {
		if v == "" {
			return
		}
		esc := xmlEscape(v)
		fmt.Fprintf(&b, "\t<key>%s</key>\n\t<string>%s</string>\n", k, esc)
	}
	add("CFBundleName", displayName)
	add("CFBundleDisplayName", displayName)
	add("CFBundleIdentifier", bundleID)
	add("CFBundleExecutable", binary)
	add("CFBundleVersion", ver)
	add("CFBundleShortVersionString", ver)
	add("CFBundlePackageType", "APPL")
	add("CFBundleInfoDictionaryVersion", "6.0")
	add("LSMinimumSystemVersion", "10.13")
	add("NSPrincipalClass", "NSApplication")
	if iconName != "" {
		add("CFBundleIconFile", iconName)
	}
	if description != "" {
		add("CFBundleGetInfoString", description)
	}
	b.WriteString("\t<key>NSHighResolutionCapable</key>\n\t<true/>\n")
	b.WriteString("</dict>\n</plist>\n")
	return b.String()
}

// encodeICNS builds an .icns container from a source PNG icon. Modern macOS
// accepts PNG payloads for all of these chunk types.
func encodeICNS(pngData []byte) ([]byte, error) {
	chunks := []struct {
		typ  string
		size int
	}{
		{"icp4", 16}, {"icp5", 32}, {"icp6", 64},
		{"ic07", 128}, {"ic08", 256}, {"ic09", 512}, {"ic10", 1024},
		{"ic11", 32}, {"ic12", 64}, {"ic13", 256}, {"ic14", 512},
	}
	var entries [][]byte
	total := 8
	for _, c := range chunks {
		scaled := appkit.ScaleIconPNG(pngData, c.size)
		if len(scaled) == 0 {
			return nil, fmt.Errorf("icns: scale icon to %dpx failed", c.size)
		}
		entry := make([]byte, 8+len(scaled))
		copy(entry[0:4], c.typ)
		binary.BigEndian.PutUint32(entry[4:8], uint32(len(entry)))
		copy(entry[8:], scaled)
		entries = append(entries, entry)
		total += len(entry)
	}
	out := make([]byte, 0, total)
	out = append(out, 'i', 'c', 'n', 's')
	var lenBuf [4]byte
	binary.BigEndian.PutUint32(lenBuf[:], uint32(total))
	out = append(out, lenBuf[:]...)
	for _, e := range entries {
		out = append(out, e...)
	}
	return out, nil
}

// xmlEscape returns s escaped for use in an XML text node.
func xmlEscape(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

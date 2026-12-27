//go:build !android

package main

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"

	"github.com/goreleaser/nfpm/v2"
	"github.com/goreleaser/nfpm/v2/files"
	_ "github.com/goreleaser/nfpm/v2/msi"
	"github.com/tc-hib/winres"
	winversion "github.com/tc-hib/winres/version"

	android "github.com/malivvan/appkit/android"
)

// windowsPackOptions configures packWindows.
type windowsPackOptions struct {
	cfg       *android.Config
	rootDir   string
	archs     []string
	outputDir string
	noDesktop bool
}

// validWindowsArch reports whether arch can be built and packaged for Windows.
func validWindowsArch(arch string) bool {
	switch arch {
	case "amd64", "arm64", "386":
		return true
	}
	return false
}

// maintainerName extracts the display name from a "Name <email>" maintainer
// string (falling back to the whole trimmed string).
func maintainerName(maintainer string) string {
	m := strings.TrimSpace(maintainer)
	if i := strings.Index(m, "<"); i >= 0 {
		m = strings.TrimSpace(m[:i])
	}
	return m
}

// packWindows compiles the app for Windows and writes MSI installers (one per
// architecture) with the icon, manifest and version info embedded into the
// executable and Start Menu / Desktop shortcuts (when desktop is enabled).
func packWindows(opts windowsPackOptions) ([]string, error) {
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
	maintainer := cfg.Package.Maintainer
	if maintainer == "" {
		maintainer = displayName + " <" + name + "@localhost>"
	}
	manufacturer := maintainerName(maintainer)
	if manufacturer == "" {
		manufacturer = displayName
	}
	if strings.TrimSpace(cfg.Version) == "" {
		return nil, errors.New("package version is required")
	}

	var archs []string
	for _, a := range opts.archs {
		if validWindowsArch(a) {
			archs = append(archs, a)
		}
	}
	if len(archs) == 0 {
		return nil, fmt.Errorf("no Windows-compatible architecture in %v (supported: amd64, arm64, 386)", opts.archs)
	}
	if err := os.MkdirAll(opts.outputDir, 0o755); err != nil {
		return nil, err
	}

	icon, err := loadPackIcon(cfg, opts.rootDir)
	if err != nil {
		return nil, err
	}
	iconImg, err := png.Decode(bytes.NewReader(icon))
	if err != nil {
		return nil, fmt.Errorf("decode icon: %w", err)
	}

	tmp, err := os.MkdirTemp("", "appkit-pack-win-*")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(tmp) }()

	installDir := name
	exeName := binary + ".exe"
	desktop := !opts.noDesktop && cfg.Package.Desktop
	exes := make(map[string]string, len(archs))

	for _, arch := range archs {
		out := filepath.Join(tmp, "bin", arch, exeName)
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			return nil, err
		}
		Section("Packing " + Bold(displayName) + " (Windows)")
		Step(fmt.Sprintf("compiling %s (windows/%s)", Cyan(exeName), arch))
		if err := buildDesktopBinary(cfg, opts.rootDir, "windows", arch, out, "-s -w -H windowsgui"); err != nil {
			return nil, err
		}
		Step("embedding icon, manifest and version info")
		if err := applyWindowsResources(out, iconImg, displayName, desc, manufacturer, exeName, cfg.Version); err != nil {
			return nil, err
		}
		exes[arch] = out
	}

	pkg, err := nfpm.Get("msi")
	if err != nil {
		return nil, err
	}
	var produced []string
	for _, arch := range archs {
		exe := exes[arch]
		dest := "/Program Files/" + installDir + "/" + exeName
		info := &nfpm.Info{
			Name:        name,
			Arch:        arch,
			Version:     cfg.Version,
			Maintainer:  maintainer,
			Description: desc,
			Homepage:    cfg.Package.Homepage,
			License:     cfg.Package.License,
			Contents: files.Contents{
				{
					Source:      exe,
					Destination: dest,
					FileInfo:    &files.ContentFileInfo{Mode: 0o755},
				},
			},
			MSI: nfpm.MSI{
				ProductName:  displayName,
				Manufacturer: manufacturer,
				InstallDir:   installDir,
			},
		}
		if desktop {
			info.MSI.Shortcuts = []nfpm.MSIShortcut{
				{Name: displayName, Target: dest, Directory: "ProgramMenuFolder", Description: desc, Icon: exe},
				{Name: displayName, Target: dest, Directory: "DesktopFolder", Description: desc, Icon: exe},
			}
		}
		info = nfpm.WithDefaults(info)
		if err := nfpm.Validate(info); err != nil {
			return produced, fmt.Errorf("pack msi/%s: %w", arch, err)
		}
		outPath := filepath.Join(opts.outputDir, pkg.ConventionalFileName(info))
		f, err := os.Create(outPath)
		if err != nil {
			return produced, err
		}
		if err := pkg.Package(info, f); err != nil {
			_ = f.Close()
			return produced, fmt.Errorf("pack msi/%s: %w", arch, err)
		}
		if err := f.Close(); err != nil {
			return produced, err
		}
		Step(fmt.Sprintf("wrote %s", Cyan(outPath)))
		produced = append(produced, outPath)
	}
	if len(produced) == 0 {
		return nil, errors.New("no packages were produced")
	}
	return produced, nil
}

// applyWindowsResources adds the icon, version info and an application manifest
// to a Go-built Windows PE executable.
func applyWindowsResources(exePath string, icon image.Image, productName, description, company, originalFilename, ver string) error {
	iconRes, err := winres.NewIconFromResizedImage(icon, nil)
	if err != nil {
		return fmt.Errorf("windows icon: %w", err)
	}
	var rs winres.ResourceSet
	if err := rs.SetIcon(winres.ID(1), iconRes); err != nil {
		return fmt.Errorf("windows icon resource: %w", err)
	}

	var vi winversion.Info
	vi.SetFileVersion(ver)
	vi.SetProductVersion(ver)
	for k, v := range map[string]string{
		winversion.ProductName:      productName,
		winversion.FileDescription:  description,
		winversion.CompanyName:      company,
		winversion.OriginalFilename: originalFilename,
	} {
		if v == "" {
			continue
		}
		if err := vi.Set(winversion.LangNeutral, k, v); err != nil {
			return fmt.Errorf("windows version info %s: %w", k, err)
		}
	}
	rs.SetVersionInfo(vi)
	rs.SetManifest(winres.AppManifest{
		DPIAwareness:        winres.DPIPerMonitorV2,
		UseCommonControlsV6: true,
	})

	src, err := os.Open(exePath)
	if err != nil {
		return err
	}
	defer func() { _ = src.Close() }()
	var buf bytes.Buffer
	if err := rs.WriteToEXE(&buf, src); err != nil {
		return fmt.Errorf("embed Windows resources: %w", err)
	}
	return os.WriteFile(exePath, buf.Bytes(), 0o755)
}

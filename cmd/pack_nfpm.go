//go:build !android

package main

import (
	"bytes"
	"errors"
	"fmt"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/spf13/cobra"

	"github.com/goreleaser/nfpm/v2"
	_ "github.com/goreleaser/nfpm/v2/apk"
	_ "github.com/goreleaser/nfpm/v2/arch"
	_ "github.com/goreleaser/nfpm/v2/deb"
	"github.com/goreleaser/nfpm/v2/files"
	_ "github.com/goreleaser/nfpm/v2/ipk"
	_ "github.com/goreleaser/nfpm/v2/rpm"

	"github.com/malivvan/appkit"
	android "github.com/malivvan/appkit/android"
)

// linuxFormats are the Linux package formats nFPM can produce for appkit.
var linuxFormats = []string{"deb", "rpm", "apk", "ipk", "arch"}

// nfpmFormat maps a canonical appkit format name to the nFPM packager name.
func nfpmFormat(format string) string {
	if format == "arch" {
		return "archlinux"
	}
	return format
}

// runtimeDependencies returns the distribution package names that provide the
// GTK + WebKitGTK libraries appkit loads at runtime (via purego dlopen) for the
// requested package format and backend.
//
// The libraries appkit actually loads are libglib-2.0/libgobject-2.0 plus:
//   - GTK3: libgtk-3.so.0, libwebkit2gtk-4.1.so.0 (fallback 4.0), libjavascriptcoregtk-4.1.so.0
//   - GTK4: libwebkitgtk-6.0.so.4, libgtk-4.so.1, libjavascriptcoregtk-6.0.so.1
//
// Optional icon/dialog libs (libX11, libgdk_pixbuf-2.0, libgio-2.0) are
// transitive dependencies of the GTK packages on every supported distribution.
func runtimeDependencies(format, backend string) []string {
	switch format {
	case "deb":
		if backend == "gtk3" {
			// Debian trixie / Ubuntu 24.04+ renamed GTK3 to libgtk-3-0t64 (time64);
			// older releases use libgtk-3-0. WebKitGTK 4.1 is the current GTK3 ABI,
			// with legacy 4.0 covered as an alternative.
			return []string{
				"libgtk-3-0t64 | libgtk-3-0",
				"libwebkit2gtk-4.1-0 | libwebkit2gtk-4.0-37",
			}
		}
		return []string{"libgtk-4-1", "libwebkitgtk-6.0-4"}
	case "rpm":
		// Fedora/RHEL names. openSUSE differs (libgtk-3-0/libwebkit2gtk-4_1-0,
		// libgtk-4-1/libwebkitgtk-6_0-4): override via package.depends/--depends.
		if backend == "gtk3" {
			return []string{"gtk3", "webkit2gtk4.1"}
		}
		return []string{"gtk4", "webkitgtk6.0"}
	case "apk":
		// Alpine: GTK packages are gtk+3.0 / gtk4.0; the GTK4 WebKit package is
		// named webkit2gtk-6.0 (it provides libwebkitgtk-6.0.so.4).
		if backend == "gtk3" {
			return []string{"gtk+3.0", "webkit2gtk-4.1"}
		}
		return []string{"gtk4.0", "webkit2gtk-6.0"}
	case "arch":
		if backend == "gtk3" {
			return []string{"gtk3", "webkit2gtk-4.1"}
		}
		return []string{"gtk4", "webkitgtk-6.0"}
	case "ipk":
		// opkg-based targets vary widely and OpenWrt does not ship WebKitGTK/GTK;
		// declare no built-in dependencies and let the user add them via
		// appkit.yml's package.depends or --depends.
		return nil
	}
	return nil
}

// parsePackFormats resolves the --format list. When empty it falls back to the
// config's package.formats, and finally to "android" for backwards
// compatibility with earlier appkit pack behaviour.
func parsePackFormats(flagVal string, cfg *android.Config) ([]string, error) {
	var tokens []string
	if strings.TrimSpace(flagVal) != "" {
		tokens = splitList(flagVal)
	} else if len(cfg.Package.Formats) > 0 {
		tokens = append([]string{}, cfg.Package.Formats...)
	} else {
		tokens = []string{"android"}
	}
	var out []string
	seen := map[string]bool{}
	add := func(f string) {
		if !seen[f] {
			seen[f] = true
			out = append(out, f)
		}
	}
	for _, tok := range tokens {
		switch strings.ToLower(strings.TrimSpace(tok)) {
		case "all":
			add("android")
			for _, f := range linuxFormats {
				add(f)
			}
			add("msi")
			add("darwin")
		case "linux":
			for _, f := range linuxFormats {
				add(f)
			}
		case "android":
			add("android")
		default:
			f, ok := android.CanonicalPackageFormat(tok)
			if !ok {
				return nil, fmt.Errorf("unknown format %q (valid: android, deb, rpm, apk, ipk, arch, msi, darwin, linux, all)", tok)
			}
			add(f)
		}
	}
	return out, nil
}

// loadPackIcon returns the PNG icon bytes for packaging: package.icon (resolved
// against the repository root) or appkit's built-in icon when unset.
func loadPackIcon(cfg *android.Config, rootDir string) ([]byte, error) {
	if p := cfg.Package.Icon; p != "" {
		path := p
		if !filepath.IsAbs(path) {
			path = filepath.Join(rootDir, p)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("package.icon %q: %w", p, err)
		}
		if _, err := png.DecodeConfig(bytes.NewReader(data)); err != nil {
			return nil, fmt.Errorf("package.icon %q: %w", p, err)
		}
		return data, nil
	}
	icon := appkit.EmbeddedIcon()
	if _, err := png.DecodeConfig(bytes.NewReader(icon)); err != nil {
		return nil, fmt.Errorf("built-in app icon: %w", err)
	}
	return icon, nil
}

// linuxIconSizes are the hicolor theme sizes installed for Linux packages.
var linuxIconSizes = []int{16, 32, 48, 64, 128, 256}

// prepareLinuxIcons scales icon into the hicolor theme PNG sizes and returns
// the nFPM contents entries that install them under /usr/share/icons.
func prepareLinuxIcons(icon []byte, name, tmpDir string) (files.Contents, error) {
	dir := filepath.Join(tmpDir, "icons")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	var contents files.Contents
	for _, size := range linuxIconSizes {
		data := appkit.ScaleIconPNG(icon, size)
		if len(data) == 0 {
			return nil, fmt.Errorf("scale icon to %dpx failed", size)
		}
		p := filepath.Join(dir, fmt.Sprintf("%d.png", size))
		if err := os.WriteFile(p, data, 0o644); err != nil {
			return nil, err
		}
		contents = append(contents, &files.Content{
			Source:      p,
			Destination: fmt.Sprintf("/usr/share/icons/hicolor/%dx%d/apps/%s.png", size, size, name),
			FileInfo:    &files.ContentFileInfo{Mode: 0o644},
		})
	}
	return contents, nil
}

// linuxPackOptions configures packLinux.
type linuxPackOptions struct {
	cfg          *android.Config
	rootDir      string // directory containing appkit.yml
	formats      []string
	backend      string // "gtk3" or "gtk4"
	archs        []string
	outputDir    string
	extraDepends []string
	noDesktop    bool
}

func validPackArch(arch string) bool {
	switch arch {
	case "amd64", "arm64", "386", "riscv64", "ppc64le", "s390x", "loong64", "all":
		return true
	}
	return false
}

// packLinux compiles the desktop app for each architecture and writes nFPM
// packages for each requested format. It returns the produced file paths.
func packLinux(opts linuxPackOptions) ([]string, error) {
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
	if strings.TrimSpace(cfg.Version) == "" {
		return nil, errors.New("package version is required")
	}
	if opts.backend != "gtk3" && opts.backend != "gtk4" {
		return nil, fmt.Errorf("invalid backend %q (want gtk3 or gtk4)", opts.backend)
	}
	if len(opts.archs) == 0 {
		return nil, errors.New("at least one architecture is required")
	}
	for _, a := range opts.archs {
		if !validPackArch(a) {
			return nil, fmt.Errorf("unsupported architecture %q", a)
		}
	}
	if len(opts.formats) == 0 {
		return nil, errors.New("at least one package format is required")
	}
	if err := os.MkdirAll(opts.outputDir, 0o755); err != nil {
		return nil, err
	}

	icon, err := loadPackIcon(cfg, opts.rootDir)
	if err != nil {
		return nil, err
	}

	tmp, err := os.MkdirTemp("", "appkit-pack-*")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(tmp) }()

	iconContents, err := prepareLinuxIcons(icon, name, tmp)
	if err != nil {
		return nil, err
	}

	// Compile one binary per architecture (the desktop appkit build is pure Go,
	// so CGO_ENABLED=0 cross-compiles cleanly).
	bins := make(map[string]string, len(opts.archs))
	for _, arch := range opts.archs {
		out := filepath.Join(tmp, "bin", arch, binary)
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			return nil, err
		}
		Section("Packing " + Bold(displayName) + " (Linux)")
		Step(fmt.Sprintf("compiling %s (linux/%s)", Cyan(binary), arch))
		if err := buildDesktopBinary(cfg, opts.rootDir, "linux", arch, out, ""); err != nil {
			return nil, err
		}
		bins[arch] = out
	}

	desktopFile := ""
	if !opts.noDesktop && cfg.Package.Desktop {
		desktopFile = filepath.Join(tmp, name+".desktop")
		if err := os.WriteFile(desktopFile, []byte(desktopEntry(displayName, desc, binary, name)), 0o644); err != nil {
			return nil, err
		}
	}

	extra := append([]string{}, cfg.Package.Depends...)
	extra = append(extra, opts.extraDepends...)

	var produced []string
	for _, format := range opts.formats {
		deps := mergeUnique(runtimeDependencies(format, opts.backend), extra)
		pkg, err := nfpm.Get(nfpmFormat(format))
		if err != nil {
			return produced, err
		}
		for _, arch := range opts.archs {
			contents := files.Contents{
				{
					Source:      bins[arch],
					Destination: "/usr/bin/" + binary,
					FileInfo:    &files.ContentFileInfo{Mode: 0o755},
				},
			}
			contents = append(contents, iconContents...)
			if desktopFile != "" {
				contents = append(contents, &files.Content{
					Source:      desktopFile,
					Destination: "/usr/share/applications/" + name + ".desktop",
					FileInfo:    &files.ContentFileInfo{Mode: 0o644},
				})
			}
			info := &nfpm.Info{
				Name:        name,
				Arch:        arch,
				Version:     cfg.Version,
				Maintainer:  maintainer,
				Description: desc,
				Homepage:    cfg.Package.Homepage,
				License:     cfg.Package.License,
				Depends:     deps,
				Contents:    contents,
			}
			info = nfpm.WithDefaults(info)
			if err := nfpm.Validate(info); err != nil {
				return produced, fmt.Errorf("pack %s/%s: %w", format, arch, err)
			}
			outPath := filepath.Join(opts.outputDir, pkg.ConventionalFileName(info))
			f, err := os.Create(outPath)
			if err != nil {
				return produced, err
			}
			if err := pkg.Package(info, f); err != nil {
				_ = f.Close()
				return produced, fmt.Errorf("pack %s/%s: %w", format, arch, err)
			}
			if err := f.Close(); err != nil {
				return produced, err
			}
			Step(fmt.Sprintf("wrote %s", Cyan(outPath)))
			produced = append(produced, outPath)
		}
	}
	if len(produced) == 0 {
		return nil, errors.New("no packages were produced")
	}
	return produced, nil
}

// buildDesktopBinary cross-compiles the app's main package for goos/goarch with
// the desktop settings (pure Go, CGO_ENABLED=0).
func buildDesktopBinary(cfg *android.Config, rootDir, goos, goarch, outPath, ldflags string) error {
	goDir := cfg.Go.Dir
	if goDir == "" {
		goDir = "."
	}
	dir := goDir
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(rootDir, goDir)
	}
	if ldflags == "" {
		ldflags = "-s -w"
	}
	cmd := exec.Command("go", "build", "-trimpath", "-ldflags", ldflags, "-o", outPath, ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GOOS="+goos,
		"GOARCH="+goarch,
		"CGO_ENABLED=0",
	)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("go build for %s/%s failed: %w", goos, goarch, err)
	}
	return nil
}

// desktopEntry renders a minimal freedesktop .desktop entry for the app.
func desktopEntry(displayName, comment, binary, iconName string) string {
	var b strings.Builder
	b.WriteString("[Desktop Entry]\n")
	b.WriteString("Type=Application\n")
	fmt.Fprintf(&b, "Name=%s\n", desktopText(displayName))
	if comment != "" {
		fmt.Fprintf(&b, "Comment=%s\n", desktopText(comment))
	}
	fmt.Fprintf(&b, "Exec=%s\n", desktopExecQuote(binary))
	if iconName != "" {
		fmt.Fprintf(&b, "Icon=%s\n", desktopText(iconName))
	}
	b.WriteString("Terminal=false\n")
	b.WriteString("Categories=Utility;\n")
	return b.String()
}

// desktopText strips characters that would break a single-line .desktop entry
// field (CR/LF/NUL).
func desktopText(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == 0 {
			return ' '
		}
		return r
	}, s)
}

// desktopExecQuote quotes an Exec= argument per the freedesktop desktop-entry
// spec: wrap in double quotes and escape '\', '"', '`' and '$'.
func desktopExecQuote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\\', '"', '`', '$':
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	b.WriteByte('"')
	return b.String()
}

// packOptions holds the flags for the pack command.
type packOptions struct {
	formats   string
	backend   string
	arch      string
	output    string
	depends   string
	noDesktop bool
	// Android-specific flags (kept for backwards compatibility with `pack --abi ...`).
	production   bool
	abi          string
	fat          bool
	generateOnly bool
	compileOnly  bool
}

func newPackCmd() *cobra.Command {
	var o packOptions
	cmd := &cobra.Command{
		Use:   "pack",
		Short: "Build release packages (Android APK, Linux, Windows MSI, macOS universal)",
		Long: `Build release packages configured by appkit.yml's package: section.

Formats (--format, comma-separated):
  android                  release APK (default; needs the NDK and Gradle)
  deb, rpm, apk, ipk, arch Linux packages via nFPM
                           (Debian/Ubuntu, Fedora, Alpine, opkg, Arch)
  msi                      Windows installer (nFPM + embedded icon/manifest)
  darwin                   macOS universal (amd64+arm64) Mach-O + .app bundle
  linux                    all five Linux formats
  all                      android + all Linux + msi + darwin

When --format is omitted the package.formats list from appkit.yml is used,
falling back to android. --backend selects the Linux GTK runtime dependencies
(gtk3 or gtk4; default from config or gtk4).`,
		Example: `  appkit pack
  appkit pack --format linux --backend gtk4
  appkit pack --format deb,rpm,msi,darwin
  appkit pack --format all --arch amd64,arm64
  appkit pack --format msi --arch amd64`,
		Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error { return runPack(o) },
	}
	f := cmd.Flags()
	f.StringVar(&o.formats, "format", "", "comma-separated formats: android, deb, rpm, apk, ipk, arch, msi, darwin (or linux / all)")
	f.StringVar(&o.backend, "backend", "", "GTK backend for Linux packages: gtk3 or gtk4 (default from config or gtk4)")
	f.StringVar(&o.arch, "arch", "", "comma-separated GOARCH targets for Linux/Windows packages (default from config or host)")
	f.StringVar(&o.output, "output", "", "output directory (default from config build.output_dir)")
	f.StringVar(&o.depends, "depends", "", "extra runtime package dependencies (appended)")
	f.BoolVar(&o.noDesktop, "no-desktop", false, "do not generate .desktop entries, Windows shortcuts or the macOS .app bundle")
	// Android-specific flags.
	f.BoolVar(&o.production, "production", true, "build a release APK (Android)")
	f.StringVar(&o.abi, "abi", "", "comma-separated Android ABIs (default from config)")
	f.BoolVar(&o.fat, "fat", false, "build arm64-v8a and x86_64 (fat APK)")
	f.BoolVar(&o.generateOnly, "generate-only", false, "only sync the Android scaffold in ~/.appkit")
	f.BoolVar(&o.compileOnly, "compile-only", false, "sync the scaffold and compile the Android libappkit.so")
	return cmd
}

func runPack(o packOptions) error {
	lc, err := loadConfig(configPathFlag)
	if err != nil {
		return err
	}
	cfg := lc.cfg

	formats, err := parsePackFormats(o.formats, cfg)
	if err != nil {
		return err
	}
	androidWanted := containsString(formats, "android")
	var linux []string
	msiWanted, darwinWanted := false, false
	for _, f := range formats {
		switch f {
		case "android":
		case "msi":
			msiWanted = true
		case "darwin":
			darwinWanted = true
		default:
			linux = append(linux, f)
		}
	}
	if !androidWanted && len(linux) == 0 && !msiWanted && !darwinWanted {
		return errors.New("pack: no formats selected")
	}

	if androidWanted {
		if o.abi != "" {
			cfg.ABIs = splitList(o.abi)
		}
		if o.fat {
			cfg.ABIs = mergeUnique(cfg.ABIs, []string{"arm64-v8a", "x86_64"})
		}
		if err := cfg.Validate(); err != nil {
			return err
		}
		if o.generateOnly {
			Section("appkit pack — " + Bold(cfg.Name))
			Step("syncing Android scaffold")
			proj, err := android.GenerateOnly(cfg, lc.root)
			if err != nil {
				return err
			}
			Success("synced " + Cyan(proj.Dir))
			return nil
		}
		if o.compileOnly {
			Section("appkit pack — " + Bold(cfg.Name))
			Step("syncing Android scaffold")
			proj, err := android.GenerateOnly(cfg, lc.root)
			if err != nil {
				return err
			}
			Step(fmt.Sprintf("compiling %s (%s)", Cyan("libappkit.so"), strings.Join(cfg.ABIs, ", ")))
			if err := android.Compile(cfg, lc.root); err != nil {
				return err
			}
			Success("compiled " + Cyan("libappkit.so") + " in " + Cyan(proj.Dir))
			return nil
		}
		apk, err := buildWithUI(cfg, o.production, lc.root)
		if err != nil {
			return err
		}
		Box("APK ready", apk, "abis: "+strings.Join(cfg.ABIs, ", "))
	}

	if len(linux) > 0 || msiWanted || darwinWanted {
		backend := o.backend
		if backend == "" {
			backend = cfg.Package.Backend
		}
		if backend == "" {
			backend = "gtk4"
		}
		archs := splitList(o.arch)
		if len(archs) == 0 {
			archs = cfg.Package.Architectures
		}
		if len(archs) == 0 {
			archs = []string{runtime.GOARCH}
		}
		outputDir := o.output
		if outputDir == "" {
			outputDir = cfg.Build.OutputDir
		}
		if outputDir == "" {
			outputDir = "bin"
		}
		if !filepath.IsAbs(outputDir) {
			outputDir = filepath.Join(lc.root, outputDir)
		}
		extra := splitList(o.depends)

		var all []string
		if len(linux) > 0 {
			pkgs, err := packLinux(linuxPackOptions{
				cfg:          cfg,
				rootDir:      lc.root,
				formats:      linux,
				backend:      backend,
				archs:        archs,
				outputDir:    outputDir,
				extraDepends: extra,
				noDesktop:    o.noDesktop,
			})
			if err != nil {
				return err
			}
			all = append(all, pkgs...)
		}
		if msiWanted {
			pkgs, err := packWindows(windowsPackOptions{
				cfg:       cfg,
				rootDir:   lc.root,
				archs:     archs,
				outputDir: outputDir,
				noDesktop: o.noDesktop,
			})
			if err != nil {
				return err
			}
			all = append(all, pkgs...)
		}
		if darwinWanted {
			pkgs, err := packDarwin(darwinPackOptions{
				cfg:       cfg,
				rootDir:   lc.root,
				outputDir: outputDir,
				noDesktop: o.noDesktop,
			})
			if err != nil {
				return err
			}
			all = append(all, pkgs...)
		}
		Box("Packages ready", all...)
	}
	return nil
}

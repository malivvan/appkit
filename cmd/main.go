//go:build !android

// Command appkit configures and builds WebView apps for Android and packages
// desktop releases for Linux (deb/rpm/apk/ipk/arch), Windows (MSI) and macOS
// (universal Mach-O). It reads a
// appkit.yml at the repository root, manages Android permissions, builds
// APKs for the Galaxy A16 (and other arm64 devices), and diagnoses/fixes the
// Android toolchain on CachyOS, Arch, Ubuntu and Debian.

package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	appkit "github.com/malivvan/appkit"
	android "github.com/malivvan/appkit/android"
)

const configFile = "appkit.yml"

// version is the CLI version; release builds override it with -ldflags.
var version = "0.1.0"

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(1)
	}
	cmd := os.Args[1]
	args := os.Args[2:]
	var err error
	switch cmd {
	case "init":
		err = cmdInit(args)
	case "perm":
		err = cmdPerm(args)
	case "build":
		err = cmdBuild(args, false)
	case "pack":
		err = cmdPack(args)
	case "run":
		err = cmdRun(args)
	case "dev":
		err = cmdDev(args)
	case "device":
		err = cmdDevice(args)
	case "logs":
		err = cmdLogs(args)
	case "clean":
		err = cmdClean(args)
	case "doctor":
		err = cmdDoctor(args)
	case "version", "-v", "--version":
		Banner(version)
		return
	case "help", "-h", "--help":
		usage()
		return
	default:
		Errorf("unknown command %q", cmd)
		fmt.Fprintln(os.Stderr)
		usage()
		os.Exit(1)
	}
	if err != nil {
		Errorf("%v", err)
		os.Exit(1)
	}
}

func usage() {
	Banner(version + " — build & package WebView apps")
	fmt.Println()
	fmt.Println(Bold("Usage"))
	fmt.Println("  appkit <command> [flags]")
	fmt.Println()
	fmt.Println(Bold("Commands"))
	rows := [][2]string{
		{"init", "write appkit.yml (optionally scaffold main.go + frontend/)"},
		{"perm", "manage permissions: list | add | remove | preset"},
		{"build", "build a debug or release APK"},
		{"pack", "build release packages: Android APK, deb/rpm/apk/ipk/arch, Windows MSI, macOS universal"},
		{"run", "build, install and launch on a connected device"},
		{"dev", "fast loop: build → install → launch → logs → watch"},
		{"device", "list connected Android devices"},
		{"logs", "stream filtered logcat"},
		{"clean", "remove build artifacts"},
		{"doctor", "check / fix the Android toolchain (CachyOS, Arch, Ubuntu, Debian)"},
		{"version", "print the version"},
	}
	for _, r := range rows {
		fmt.Printf("  %s %s\n", Cyan(fmt.Sprintf("%-8s", r[0])), Dim(r[1]))
	}
	fmt.Println()
	fmt.Println(Bold("Common flags"))
	fmt.Printf("  %s %s\n", Cyan("-h"), Dim("print flags for a command, e.g. `appkit doctor -h`"))
	fmt.Println()
	fmt.Printf("  %s %s\n", Gray("presets:"),
		Cyan("keepalive")+Gray(", ")+Cyan("remote_control")+Gray(" — see `appkit perm list`"))
}

// loadedConfig is a parsed appkit.yml plus where it came from.
type loadedConfig struct {
	cfg  *android.Config
	path string // path to appkit.yml
	root string // directory containing appkit.yml (the repository root)
}

// findConfigPath returns the explicit config path, or walks up from the current
// directory looking for appkit.yml so the CLI can be run from a subdirectory
// (for example the cmd module directory).
func findConfigPath(flagPath string) (string, error) {
	if flagPath != "" {
		if _, err := os.Stat(flagPath); err != nil {
			return "", fmt.Errorf("no %s found (run `appkit init` first)", flagPath)
		}
		return filepath.Abs(flagPath)
	}
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		p := filepath.Join(dir, configFile)
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return "", fmt.Errorf("no %s found (run `appkit init` first)", configFile)
}

func loadConfig(flagPath string) (*loadedConfig, error) {
	path, err := findConfigPath(flagPath)
	if err != nil {
		return nil, err
	}
	cfg, err := android.Load(path)
	if err != nil {
		return nil, err
	}
	root, err := filepath.Abs(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	return &loadedConfig{cfg: cfg, path: path, root: root}, nil
}

func saveConfig(path string, cfg *android.Config) error {
	if path == "" {
		path = configFile
	}
	return cfg.Save(path)
}

// --- init -------------------------------------------------------------------

func cmdInit(args []string) error {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	name := fs.String("name", "", "app name")
	appID := fs.String("app-id", "", "application id (reverse-DNS)")
	scaffold := fs.Bool("scaffold", false, "also scaffold main.go and frontend/index.html")
	force := fs.Bool("force", false, "overwrite an existing appkit.yml")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if _, err := os.Stat(configFile); err == nil && !*force {
		return fmt.Errorf("%s already exists (use --force to overwrite)", configFile)
	}
	cfg := android.Default()
	if *name != "" {
		cfg.Name = *name
	}
	if *appID != "" {
		cfg.AppID = *appID
	}
	if err := cfg.Validate(); err != nil {
		return err
	}
	if err := cfg.Save(configFile); err != nil {
		return err
	}
	Section("appkit init")
	Success(fmt.Sprintf("wrote %s %s", Cyan(configFile),
		Dim(fmt.Sprintf("(app_id=%s, %s, minSdk=%d targetSdk=%d compileSdk=%d)",
			cfg.AppID, strings.Join(cfg.ABIs, ","), cfg.MinSDK, cfg.TargetSDK, cfg.CompileSDK))))

	if *scaffold {
		if err := writeScaffold(cfg); err != nil {
			return err
		}
		Success("scaffolded " + Cyan("main.go") + " and " + Cyan("frontend/index.html"))
	}
	Section("Next steps")
	Step(Cyan("appkit doctor --fix --yes") + Dim("  ensure the toolchain"))
	Step(Cyan("appkit perm add camera location") + Dim("  pick permissions"))
	Step(Cyan("appkit build") + Dim("  build the APK (arm64-v8a)"))
	Step(Cyan("appkit run") + Dim("  install and launch on a device"))
	return nil
}

func writeScaffold(cfg *android.Config) error {
	if _, err := os.Stat("main.go"); err == nil {
		return errors.New("main.go already exists; refusing to overwrite")
	}
	mainGo := fmt.Sprintf(`package main

import (
	"embed"
	"io/fs"
	"log"

	"github.com/malivvan/appkit"
)

//go:embed frontend
var frontend embed.FS

func main() {
	sub, err := fs.Sub(frontend, "frontend")
	if err != nil {
		log.Fatal(err)
	}
	app := &appkit.App{Name: %q, FS: sub, Exit: true}
	view := &appkit.View{URL: "app://app/index.html"}
	if err := app.Show(view); err != nil {
		log.Fatal(err)
	}
	if err := app.Wait(); err != nil {
		log.Fatal(err)
	}
}
`, cfg.Name)
	if err := os.WriteFile("main.go", []byte(mainGo), 0o644); err != nil {
		return err
	}
	if err := os.MkdirAll("frontend", 0o755); err != nil {
		return err
	}
	html := `<!doctype html>
<html>
<head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>` + cfg.Name + `</title></head>
<body>
<h1>` + cfg.Name + `</h1>
<p id="status">Loading…</p>
<script>
if (window.__appkitbridge__ && window.__appkitbridge__.platform) {
  document.getElementById('status').textContent = 'Running on ' + window.__appkitbridge__.platform();
} else {
  document.getElementById('status').textContent = 'Running on desktop';
}
</script>
</body>
</html>
`
	return os.WriteFile(filepath.Join("frontend", "index.html"), []byte(html), 0o644)
}

// --- perm -------------------------------------------------------------------

func cmdPerm(args []string) error {
	if len(args) == 0 {
		return errors.New("perm: expected list|add|remove|preset")
	}
	sub := args[0]
	rest := args[1:]
	switch sub {
	case "list":
		lc, err := loadConfig("")
		if err != nil {
			return err
		}
		printPermissions(lc.cfg)
		return nil
	case "add":
		fs := flag.NewFlagSet("perm add", flag.ContinueOnError)
		preset := fs.String("preset", "", "add a named preset")
		configPath := fs.String("config", "", "config path")
		if err := fs.Parse(rest); err != nil {
			return err
		}
		lc, err := loadConfig(*configPath)
		if err != nil {
			return err
		}
		cfg := lc.cfg
		var keys []string
		if *preset != "" {
			expanded, err := appkit.AndroidPermissionExpandPreset(*preset)
			if err != nil {
				return err
			}
			keys = append(keys, expanded...)
		}
		keys = append(keys, fs.Args()...)
		if len(keys) == 0 {
			return errors.New("perm add: give permission keys or --preset NAME")
		}
		for _, k := range keys {
			if err := cfg.EnablePermission(k); err != nil {
				return err
			}
		}
		if err := saveConfig(lc.path, cfg); err != nil {
			return err
		}
		Success("enabled: " + Cyan(strings.Join(keys, ", ")))
		if appkit.AndroidPermissionHas(keys, "accessibility") {
			Warning("enable the accessibility service in Settings > Accessibility > Appkit remote control service")
		}
		return nil
	case "remove":
		fs := flag.NewFlagSet("perm remove", flag.ContinueOnError)
		configPath := fs.String("config", "", "config path")
		if err := fs.Parse(rest); err != nil {
			return err
		}
		lc, err := loadConfig(*configPath)
		if err != nil {
			return err
		}
		cfg := lc.cfg
		keys := fs.Args()
		if len(keys) == 0 {
			return errors.New("perm remove: give permission keys")
		}
		for _, k := range keys {
			if !appkit.AndroidPermissionKnown(k) {
				return fmt.Errorf("unknown permission %q", k)
			}
			cfg.DisablePermission(k)
		}
		if err := saveConfig(lc.path, cfg); err != nil {
			return err
		}
		Success("disabled: " + Cyan(strings.Join(keys, ", ")))
		return nil
	case "preset":
		if len(rest) < 1 {
			return errors.New("perm preset: give a preset name")
		}
		lc, err := loadConfig("")
		if err != nil {
			return err
		}
		cfg := lc.cfg
		keys, err := appkit.AndroidPermissionExpandPreset(rest[0])
		if err != nil {
			return err
		}
		for _, k := range keys {
			if err := cfg.EnablePermission(k); err != nil {
				return err
			}
		}
		if err := saveConfig(lc.path, cfg); err != nil {
			return err
		}
		Success(fmt.Sprintf("enabled preset %s (%d permissions)", Cyan(rest[0]), len(keys)))
		return nil
	default:
		return fmt.Errorf("perm: unknown subcommand %q", sub)
	}
}

func printPermissions(cfg *android.Config) {
	enabled := map[string]bool{}
	for _, k := range cfg.Permissions {
		enabled[k] = true
	}
	Section("Enabled permissions")
	if len(cfg.Permissions) == 0 {
		Info(Dim("none yet — defaults are always included"))
	}
	for _, k := range cfg.Permissions {
		Success(Cyan(k))
	}
	Section("Defaults (always included)")
	for _, k := range appkit.AndroidPermissionDefaultKeys() {
		Info(Gray(k))
	}
	Section("Catalog")
	Info(Gray("● enabled   ○ available"))
	for _, p := range appkit.AndroidPermissionCatalog() {
		mark := Gray("○")
		if enabled[p.Key] {
			mark = Green("●")
		}
		req := Dim("install")
		if p.Runtime {
			req = Yellow("runtime")
		}
		Printf("  %s %s %s %s\n", mark,
			Cyan(fmt.Sprintf("%-20s", p.Key)),
			Dim(fmt.Sprintf("%-9s", p.Protection)),
			req)
	}
	Section("Presets")
	for _, pr := range appkit.AndroidPermissionPresets() {
		Printf("  %s %s\n", Cyan(fmt.Sprintf("%-14s", pr.Name)), Dim(pr.Description))
	}
}

// --- build / package --------------------------------------------------------

func cmdBuild(args []string, productionDefault bool) error {
	fs := flag.NewFlagSet("build", flag.ContinueOnError)
	production := fs.Bool("production", productionDefault, "build a release APK")
	abis := fs.String("abi", "", "comma-separated ABIs (default from config)")
	fat := fs.Bool("fat", false, "build arm64-v8a and x86_64 (fat APK)")
	generateOnly := fs.Bool("generate-only", false, "only render the Gradle project")
	compileOnly := fs.Bool("compile-only", false, "render and compile Go to libappkit.so, skip Gradle")
	configPath := fs.String("config", "", "config path")
	if err := fs.Parse(args); err != nil {
		return err
	}
	lc, err := loadConfig(*configPath)
	if err != nil {
		return err
	}
	cfg := lc.cfg
	if *abis != "" {
		cfg.ABIs = splitList(*abis)
	}
	if *fat {
		cfg.ABIs = mergeUnique(cfg.ABIs, []string{"arm64-v8a", "x86_64"})
	}
	if err := cfg.Validate(); err != nil {
		return err
	}
	if *generateOnly {
		Section("appkit build — " + Bold(cfg.Name))
		Step("generating Android project")
		proj, err := android.GenerateOnly(cfg, lc.root)
		if err != nil {
			return err
		}
		Success("generated " + Cyan(proj.Dir))
		return nil
	}
	if *compileOnly {
		Section("appkit build — " + Bold(cfg.Name))
		Step("generating Android project")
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
	apk, err := buildWithUI(cfg, *production, lc.root)
	if err != nil {
		return err
	}
	Box("APK ready", apk, "abis: "+strings.Join(cfg.ABIs, ", "))
	return nil
}

// buildWithUI runs the full generate → compile → assemble pipeline with styled
// step output and returns the APK path.
func buildWithUI(cfg *android.Config, production bool, rootDir string) (string, error) {
	mode := Cyan("debug")
	if production {
		mode = Magenta("release")
	}
	Section("Building " + Bold(cfg.Name))
	Printf("  %s %s   %s %s   %s %s\n",
		Dim("app"), Cyan(cfg.AppID),
		Dim("abis"), Cyan(strings.Join(cfg.ABIs, ", ")),
		Dim("mode"), mode)
	Step("generating Android project")
	if _, err := android.GenerateOnly(cfg, rootDir); err != nil {
		return "", err
	}
	Step(fmt.Sprintf("compiling %s (%s)", Cyan("libappkit.so"), strings.Join(cfg.ABIs, ", ")))
	if err := android.Compile(cfg, rootDir); err != nil {
		return "", err
	}
	Step("assembling APK with Gradle")
	return android.Assemble(cfg, rootDir, production)
}

// --- run / device / logs / clean -------------------------------------------

func cmdRun(args []string) error {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	device := fs.String("device", "", "device serial")
	configPath := fs.String("config", "", "config path")
	if err := fs.Parse(args); err != nil {
		return err
	}
	lc, err := loadConfig(*configPath)
	if err != nil {
		return err
	}
	cfg := lc.cfg
	if err := cfg.Validate(); err != nil {
		return err
	}
	apk, err := buildWithUI(cfg, false, lc.root)
	if err != nil {
		return err
	}
	adb, err := android.AdbPath()
	if err != nil {
		return fmt.Errorf("adb not found: %w", err)
	}
	serial := *device
	if serial == "" {
		serial = firstDevice(adb)
	}
	if serial == "" {
		return errors.New("no device connected (connect the A16, enable USB debugging, and run `appkit doctor --fix --yes` for udev rules)")
	}
	Section("Deploying to " + Cyan(serial))
	_ = adbRunQuiet(adb, serial, "uninstall", cfg.AppID)
	Step("installing " + Dim(apk))
	if err := adbRunQuiet(adb, serial, "install", "-r", apk); err != nil {
		return fmt.Errorf("adb install failed: %w", err)
	}
	Step("launching " + Cyan(cfg.AppID))
	if err := adbRunQuiet(adb, serial, "shell", "am", "start", "-n", cfg.AppID+"/com.malivvan.appkit.MainActivity"); err != nil {
		return fmt.Errorf("launch failed: %w", err)
	}
	Success("launched " + Cyan(cfg.AppID))
	return nil
}

func cmdDevice(args []string) error {
	if len(args) > 0 && args[0] != "list" {
		return fmt.Errorf("device: unknown subcommand %q", args[0])
	}
	adb, err := android.AdbPath()
	if err != nil {
		return fmt.Errorf("adb not found: %w", err)
	}
	Section("Connected devices")
	c := exec.Command(adb, "devices", "-l")
	c.Stdout = os.Stdout
	c.Stderr = os.Stderr
	return c.Run()
}

func cmdLogs(args []string) error {
	fs := flag.NewFlagSet("logs", flag.ContinueOnError)
	all := fs.Bool("all", false, "all logcat lines")
	if err := fs.Parse(args); err != nil {
		return err
	}
	adb, err := android.AdbPath()
	if err != nil {
		return fmt.Errorf("adb not found: %w", err)
	}
	var c *exec.Cmd
	if *all {
		c = exec.Command(adb, "logcat", "-v", "time")
		c.Stdout = os.Stdout
		c.Stderr = os.Stderr
		Info(Dim("streaming full logcat (Ctrl-C to stop)…"))
		return c.Run()
	}
	c = exec.Command(adb, "logcat", "-v", "time")
	Info(Dim("streaming logcat (Ctrl-C to stop)…"))
	return filterLogcat(c)
}

func cmdClean(args []string) error {
	fs := flag.NewFlagSet("clean", flag.ContinueOnError)
	configPath := fs.String("config", "", "config path")
	if err := fs.Parse(args); err != nil {
		return err
	}
	lc, err := loadConfig(*configPath)
	if err != nil {
		return err
	}
	if err := android.Clean(lc.root); err != nil {
		return err
	}
	Success("cleaned " + Cyan("build/android") + " and " + Cyan("bin"))
	return nil
}

// --- doctor -----------------------------------------------------------------

func cmdDoctor(args []string) error {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	fix := fs.Bool("fix", false, "install missing toolchain components")
	yes := fs.Bool("yes", false, "non-interactive (allow sudo)")
	asJSON := fs.Bool("json", false, "machine-readable output")
	udev := fs.Bool("udev", false, "install Android USB udev rules")
	compileSDK := fs.Int("compile-sdk", 0, "override compile SDK")
	ndkVersion := fs.String("ndk-version", "", "override NDK version")
	if err := fs.Parse(args); err != nil {
		return err
	}
	sdk := *compileSDK
	if sdk == 0 {
		if lc, err := loadConfig(""); err == nil {
			sdk = lc.cfg.CompileSDK
		}
	}
	if sdk == 0 {
		sdk = 35
	}
	ndk := *ndkVersion
	if ndk == "" {
		ndk = android.DefaultNDKVersion
	}

	if *fix {
		Section("Installing toolchain (" + Cyan(android.Distro()) + ")")
		if err := android.Install(android.Distro(), sdk, ndk, *yes); err != nil {
			return err
		}
	}
	if *udev {
		Section("Installing USB udev rules")
		if err := android.WriteUdev(*yes); err != nil {
			return err
		}
	}

	report := android.Detect(sdk, ndk)
	if *asJSON {
		b, _ := json.MarshalIndent(report, "", "  ")
		fmt.Println(string(b))
	} else {
		Section("appkit doctor — " + Cyan(report.Distro))
		fmt.Println()
		for _, c := range report.Checks {
			mark := Fail()
			if c.OK {
				mark = OK()
			} else if c.Optional {
				mark = WarnSym()
			}
			Printf("  %s %s %s\n", mark, Bold(fmt.Sprintf("%-14s", c.Name)), c.Detail)
			if !c.OK && c.Fix != "" {
				Detail(c.Fix)
			}
		}
		fmt.Println()
		if report.AllOK() {
			Success(Green("toolchain complete"))
		} else {
			Warning("toolchain incomplete — run " + Cyan("appkit doctor --fix --yes"))
		}
	}
	if !report.AllOK() {
		if !*fix {
			return errors.New("toolchain incomplete — run `appkit doctor --fix --yes`")
		}
		return errors.New("toolchain still incomplete after --fix")
	}
	return nil
}

// --- helpers ----------------------------------------------------------------

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func mergeUnique(a, b []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range append(append([]string{}, a...), b...) {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

func firstDevice(adb string) string {
	out, err := exec.Command(adb, "devices").Output()
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[1] == "device" {
			return fields[0]
		}
	}
	return ""
}

func filterLogcat(c *exec.Cmd) error {
	stdout, err := c.StdoutPipe()
	if err != nil {
		return err
	}
	c.Stderr = os.Stderr
	if err := c.Start(); err != nil {
		return err
	}
	buf := make([]byte, 4096)
	for {
		n, err := stdout.Read(buf)
		if n > 0 {
			for _, line := range strings.Split(string(buf[:n]), "\n") {
				if line == "" {
					continue
				}
				low := strings.ToLower(line)
				if strings.Contains(low, "appkit") || strings.Contains(low, "androidruntime") {
					fmt.Println(line)
				}
			}
		}
		if err != nil {
			break
		}
	}
	return c.Wait()
}

// cmdDev is the fast iteration loop: build a debug APK, install and launch it
// on a connected device or a local emulator, stream logs, and (with --watch,
// the default) rebuild + reinstall + relaunch when source files change.
func cmdDev(args []string) error {
	fset := flag.NewFlagSet("dev", flag.ContinueOnError)
	device := fset.String("device", "", "device serial (default: connected device, else emulator)")
	watch := fset.Bool("watch", true, "rebuild and reinstall on file changes")
	logs := fset.Bool("logs", true, "stream filtered logcat after launch")
	interval := fset.Duration("interval", 2*time.Second, "watch poll interval")
	abi := fset.String("abi", "", "override ABIs")
	configPath := fset.String("config", "", "config path")
	if err := fset.Parse(args); err != nil {
		return err
	}

	lc, err := loadConfig(*configPath)
	if err != nil {
		return err
	}
	cfg := lc.cfg
	if *abi != "" {
		cfg.ABIs = splitList(*abi)
	}
	if err := cfg.Validate(); err != nil {
		return err
	}

	adb, err := android.AdbPath()
	if err != nil {
		return fmt.Errorf("adb not found (run `appkit doctor --fix --yes`): %w", err)
	}

	serial := *device
	if serial == "" {
		serial = pickDevDevice(adb)
	}
	if serial == "" {
		Info(Dim("no device connected — starting a local emulator…"))
		serial, err = startEmulator(adb)
		if err != nil {
			return fmt.Errorf("no development device or emulator available: %w", err)
		}
	}

	// Emulators run the host ABI; make sure it is in the ABI list.
	if strings.HasPrefix(serial, "emulator-") {
		host := hostEmulatorABI()
		if !containsString(cfg.ABIs, host) {
			cfg.ABIs = append(cfg.ABIs, host)
		}
	}
	// Re-validate in case ABIs changed.
	if err := cfg.Validate(); err != nil {
		return err
	}

	Section("Development")
	Printf("  %s %s   %s %s\n",
		Dim("target"), Cyan(serial),
		Dim("abis"), Cyan(strings.Join(cfg.ABIs, ", ")))

	// Initial build + install + launch.
	if err := devCycle(cfg, adb, serial, lc.root); err != nil {
		return err
	}

	if *logs {
		go streamLogs(adb, serial)
	}
	if !*watch {
		// Keep logs streaming if enabled.
		if *logs {
			select {}
		}
		return nil
	}

	Info(Dim("watching for changes (Ctrl-C to stop)…"))
	fingerprint := watchFingerprint(lc.root)
	for {
		time.Sleep(*interval)
		next := watchFingerprint(lc.root)
		if next == fingerprint {
			continue
		}
		fingerprint = next
		// Reload the config in case appkit.yml changed.
		if reloaded, err := android.Load(lc.path); err == nil {
			if *abi != "" {
				reloaded.ABIs = splitList(*abi)
			}
			if strings.HasPrefix(serial, "emulator-") {
				host := hostEmulatorABI()
				if !containsString(reloaded.ABIs, host) {
					reloaded.ABIs = append(reloaded.ABIs, host)
				}
			}
			if err := reloaded.Validate(); err == nil {
				cfg = reloaded
			} else {
				Warning("appkit.yml invalid: " + err.Error())
			}
		}
		Section("Change detected — rebuilding")
		if err := devCycle(cfg, adb, serial, lc.root); err != nil {
			Failure("dev rebuild failed: " + err.Error())
			Info(Dim("still watching for changes…"))
		}
	}
}

// devCycle builds a debug APK, installs it and launches the main activity.
func devCycle(cfg *android.Config, adb, serial, rootDir string) error {
	apk, err := buildWithUI(cfg, false, rootDir)
	if err != nil {
		return err
	}
	Step("installing on " + Cyan(serial))
	if err := adbRunQuiet(adb, serial, "install", "-r", apk); err != nil {
		return fmt.Errorf("adb install failed: %w", err)
	}
	component := cfg.AppID + "/com.malivvan.appkit.MainActivity"
	Step("launching " + Cyan(cfg.AppID))
	if err := adbRunQuiet(adb, serial, "shell", "am", "start", "-n", component); err != nil {
		return fmt.Errorf("launch failed: %w", err)
	}
	Success("installed and launched " + Cyan(cfg.AppID))
	return nil
}

// adbRunQuiet runs an adb command for a device, returning its output only when
// the command fails (keeps the tool's own output clean).
func adbRunQuiet(adb, serial string, args ...string) error {
	all := append([]string{"-s", serial}, args...)
	out, err := exec.Command(adb, all...).CombinedOutput()
	if err != nil {
		if msg := strings.TrimSpace(string(out)); msg != "" {
			return fmt.Errorf("%w: %s", err, msg)
		}
		return err
	}
	return nil
}

func streamLogs(adb, serial string) {
	c := exec.Command(adb, "-s", serial, "logcat", "-v", "time")
	_ = filterLogcat(c)
}

type adbDevice struct {
	serial   string
	emulator bool
	state    string
}

func listADBDevices(adb string) []adbDevice {
	out, err := exec.Command(adb, "devices").Output()
	if err != nil {
		return nil
	}
	var devs []adbDevice
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		serial, state := fields[0], fields[1]
		if serial == "List" || strings.HasPrefix(serial, "*") {
			continue
		}
		if state == "device" {
			devs = append(devs, adbDevice{serial: serial, emulator: strings.HasPrefix(serial, "emulator-"), state: state})
		}
	}
	return devs
}

// pickDevDevice prefers a physical device, then an emulator.
func pickDevDevice(adb string) string {
	devs := listADBDevices(adb)
	for _, d := range devs {
		if !d.emulator {
			return d.serial
		}
	}
	for _, d := range devs {
		if d.emulator {
			return d.serial
		}
	}
	return ""
}

func hostEmulatorABI() string {
	if runtime.GOARCH == "arm64" {
		return "arm64-v8a"
	}
	return "x86_64"
}

// startEmulator launches the first available AVD and waits for it to boot.
func startEmulator(adb string) (string, error) {
	sdk, err := android.FindSDK()
	if err != nil {
		return "", err
	}
	emu := filepath.Join(sdk, "emulator", "emulator")
	if !pathExists(emu) {
		if p, err := exec.LookPath("emulator"); err == nil {
			emu = p
		} else {
			return "", fmt.Errorf("emulator binary not found (install it with `sdkmanager emulator`)")
		}
	}
	out, err := exec.Command(emu, "-list-avds").Output()
	if err != nil {
		return "", fmt.Errorf("emulator -list-avds failed: %w", err)
	}
	var avds []string
	for _, line := range strings.Split(string(out), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			avds = append(avds, line)
		}
	}
	if len(avds) == 0 {
		return "", fmt.Errorf("no AVD found; create one:\n  avdmanager create avd --name appkit --package 'system-images;android-35;google_apis;%s' --device pixel_7", hostEmulatorABI())
	}

	name := avds[0]
	Step(fmt.Sprintf("starting emulator %s…", Cyan(name)))
	cmd := exec.Command(emu, "-avd", name, "-no-snapshot-load")
	if err := cmd.Start(); err != nil {
		return "", fmt.Errorf("failed to start emulator: %w", err)
	}

	// Wait for an emulator to appear and finish booting (up to 180s).
	for i := 0; i < 180; i++ {
		serial := ""
		for _, d := range listADBDevices(adb) {
			if d.emulator {
				serial = d.serial
				break
			}
		}
		if serial != "" {
			out, err := exec.Command(adb, "-s", serial, "shell", "getprop", "sys.boot_completed").Output()
			if err == nil && strings.TrimSpace(string(out)) == "1" {
				return serial, nil
			}
		}
		time.Sleep(time.Second)
	}
	return "", fmt.Errorf("emulator did not boot within 180s")
}

// watchFingerprint hashes the mtime+size of every source file under root,
// skipping build outputs and VCS/dependency dirs.
func watchFingerprint(root string) uint64 {
	var h uint64 = 1469598103934665603
	const prime = 1099511628211
	mix := func(s string) {
		for i := 0; i < len(s); i++ {
			h ^= uint64(s[i])
			h *= prime
		}
	}
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if p != root {
				switch d.Name() {
				case ".git", "build", "bin", "tmp", "node_modules", ".idea", ".gradle", "vendor":
					return filepath.SkipDir
				}
			}
			return nil
		}
		switch strings.ToLower(filepath.Ext(p)) {
		case ".go", ".html", ".htm", ".js", ".mjs", ".css", ".json", ".yml", ".yaml",
			".svg", ".png", ".wasm", ".ts", ".tsx", ".jsx":
		default:
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		mix(p)
		mix(info.ModTime().UTC().String())
		mix(fmt.Sprintf("%d", info.Size()))
		return nil
	})
	return h
}

func pathExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func containsString(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

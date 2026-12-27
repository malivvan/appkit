//go:build !android

// Command appkit builds and packages WebView applications with the appkit Go
// library: it manages Android permissions and the NDK/Gradle toolchain, builds
// Android APKs, and packages desktop releases for Linux (deb/rpm/apk/ipk/arch),
// Windows (MSI) and macOS (universal Mach-O + .app).
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	android "github.com/malivvan/appkit/android"
)

const configFile = "appkit.yml"

// version is the CLI version; release builds override it with -ldflags.
var version = "0.1.0"

// configPathFlag backs the global --config flag; newRootCmd resets it to "".
var configPathFlag string

func main() {
	if err := newRootCmd().Execute(); err != nil {
		Errorf("%v", err)
		os.Exit(1)
	}
}

func newRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   "appkit",
		Short: "Build & package cross-platform WebView apps",
		Long: `appkit configures, builds and packages web-rendered applications that use the
appkit Go library.

It reads appkit.yml, searching upward from the current directory. Commands cover
the Android toolchain (CachyOS/Arch and Ubuntu/Debian), Android permissions,
APK builds with the NDK and Gradle, and release packaging for Linux
(deb/rpm/apk/ipk/arch via nFPM), Windows (MSI) and macOS (universal Mach-O and
.app bundle).

Typical flow:
  appkit doctor --fix --yes    ensure the Android toolchain (~/.appkit)
  appkit init --scaffold       write appkit.yml + main.go + frontend/
  appkit perm add camera       choose Android permissions
  appkit build                 build a debug APK
  appkit run                   build, install and launch on a device
  appkit pack --format all     release APK + Linux/Windows/macOS packages

The managed SDK/NDK and per-project Gradle/Java scaffolds live in ~/.appkit, so
projects only carry appkit.yml, Go sources and frontend assets.

Shell completion: run "appkit completion bash|zsh|fish|powershell".`,
		Version:       version,
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.SetVersionTemplate("appkit {{.Version}}\n")
	root.PersistentFlags().StringVar(&configPathFlag, "config", "", "path to appkit.yml (default: search upward)")
	root.AddCommand(
		newInitCmd(),
		newPermCmd(),
		newBuildCmd(),
		newPackCmd(),
		newRunCmd(),
		newDevCmd(),
		newDeviceCmd(),
		newLogsCmd(),
		newCleanCmd(),
		newDoctorCmd(),
		newUpdateCmd(),
		newVersionCmd(),
	)
	return root
}

func newVersionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the version",
		Args:  cobra.NoArgs,
		Run:   func(*cobra.Command, []string) { Banner(version) },
	}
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

func containsString(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

func pathExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

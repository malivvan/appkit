//go:build !android

package main

import (
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	android "github.com/malivvan/appkit/android"
)

type buildOptions struct {
	production   bool
	abi          string
	fat          bool
	generateOnly bool
	compileOnly  bool
}

func newBuildCmd() *cobra.Command {
	var o buildOptions
	cmd := &cobra.Command{
		Use:   "build",
		Short: "Build a debug or release Android APK",
		Long: `Sync the per-project Gradle/Java scaffold in ~/.appkit with the current
appkit.yml, compile the Go app to libappkit.so with the NDK, and assemble an APK.

The debug build is the default; pass --production for a release APK (signed with
APPKIT_KEYSTORE_* if set, otherwise the debug keystore).`,
		Example: `  appkit build
  appkit build --production
  appkit build --fat
  appkit build --generate-only
  appkit build --compile-only --abi arm64-v8a`,
		Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error { return runBuild(o) },
	}
	f := cmd.Flags()
	f.BoolVar(&o.production, "production", false, "build a release APK")
	f.StringVar(&o.abi, "abi", "", "comma-separated ABIs (default from config)")
	f.BoolVar(&o.fat, "fat", false, "build arm64-v8a and x86_64 (fat APK)")
	f.BoolVar(&o.generateOnly, "generate-only", false, "only sync the Android scaffold in ~/.appkit")
	f.BoolVar(&o.compileOnly, "compile-only", false, "sync the scaffold and compile Go to libappkit.so, skip Gradle")
	return cmd
}

func runBuild(o buildOptions) error {
	lc, err := loadConfig(configPathFlag)
	if err != nil {
		return err
	}
	cfg := lc.cfg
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
		Section("appkit build — " + Bold(cfg.Name))
		Step("syncing Android scaffold")
		proj, err := android.GenerateOnly(cfg, lc.root)
		if err != nil {
			return err
		}
		Success("synced " + Cyan(proj.Dir))
		return nil
	}
	if o.compileOnly {
		Section("appkit build — " + Bold(cfg.Name))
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
	Step("syncing Android scaffold")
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

func newRunCmd() *cobra.Command {
	var device string
	cmd := &cobra.Command{
		Use:   "run",
		Short: "Build, install and launch on a connected device",
		Long: `Build a debug APK, install it on a connected Android device (or the first
device reported by adb) and launch the main activity.`,
		Example: `  appkit run
  appkit run --device R58M12ABCDE`,
		Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error { return runRun(device) },
	}
	cmd.Flags().StringVar(&device, "device", "", "device serial (default: first connected device)")
	return cmd
}

func runRun(device string) error {
	lc, err := loadConfig(configPathFlag)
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
	serial := device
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

//go:build !android

package main

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	android "github.com/malivvan/appkit/android"
)

type doctorOptions struct {
	fix        bool
	yes        bool
	asJSON     bool
	udev       bool
	compileSDK int
	ndkVersion string
}

func newDoctorCmd() *cobra.Command {
	var o doctorOptions
	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Check / fix the Android toolchain (CachyOS, Arch, Ubuntu, Debian)",
		Long: `Detect the Android build toolchain (Go, JDK 17+, SDK, platform, build-tools,
NDK, cmdline-tools, adb, emulator, connected devices) and report what is
missing.

With --fix, install missing packages and SDK components (CachyOS/Arch via
pacman, Ubuntu/Debian via apt, plus the Android SDK/NDK) and write
~/.appkit/env (the SDK/NDK live in ~/.appkit/sdk). --yes allows non-interactive
sudo operations. Use --udev to
install the Samsung/Google USB udev rules.`,
		Example: `  appkit doctor
  appkit doctor --json
  appkit doctor --fix --yes
  appkit doctor --udev --yes`,
		Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error { return runDoctor(o) },
	}
	f := cmd.Flags()
	f.BoolVar(&o.fix, "fix", false, "install missing toolchain components")
	f.BoolVar(&o.yes, "yes", false, "non-interactive (allow sudo)")
	f.BoolVar(&o.asJSON, "json", false, "machine-readable JSON output")
	f.BoolVar(&o.udev, "udev", false, "install Android USB udev rules")
	f.IntVar(&o.compileSDK, "compile-sdk", 0, "override compile SDK")
	f.StringVar(&o.ndkVersion, "ndk-version", "", "override NDK version")
	return cmd
}

func runDoctor(o doctorOptions) error {
	sdk := o.compileSDK
	if sdk == 0 {
		if lc, err := loadConfig(configPathFlag); err == nil {
			sdk = lc.cfg.CompileSDK
		}
	}
	if sdk == 0 {
		sdk = 35
	}
	ndk := o.ndkVersion
	if ndk == "" {
		ndk = android.DefaultNDKVersion
	}

	if o.fix {
		Section("Installing toolchain (" + Cyan(android.Distro()) + ")")
		if err := android.Install(android.Distro(), sdk, ndk, o.yes); err != nil {
			return err
		}
	}
	if o.udev {
		Section("Installing USB udev rules")
		if err := android.WriteUdev(o.yes); err != nil {
			return err
		}
	}

	report := android.Detect(sdk, ndk)
	if o.asJSON {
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
		if !o.fix {
			return errors.New("toolchain incomplete — run `appkit doctor --fix --yes`")
		}
		return errors.New("toolchain still incomplete after --fix")
	}
	return nil
}

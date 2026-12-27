//go:build !android

package main

import (
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/malivvan/appkit"
	android "github.com/malivvan/appkit/android"
)

func newPermCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "perm",
		Short: "Manage Android permissions in appkit.yml",
		Long: `List, add, remove and apply permission presets in appkit.yml.

The AndroidManifest is generated from this list at build time. The default
permissions (internet, network_state, wifi_state, vibrate, wake_lock) are
always included.`,
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return fmt.Errorf("perm: unknown subcommand %q (run `appkit perm --help`)", args[0])
			}
			return cmd.Help()
		},
	}
	cmd.AddCommand(
		&cobra.Command{
			Use:   "list",
			Short: "Show enabled, default and available permissions",
			Args:  cobra.NoArgs,
			RunE: func(*cobra.Command, []string) error {
				lc, err := loadConfig(configPathFlag)
				if err != nil {
					return err
				}
				printPermissions(lc.cfg)
				return nil
			},
		},
		newPermAddCmd(),
		newPermRemoveCmd(),
		newPermPresetCmd(),
	)
	return cmd
}

func newPermAddCmd() *cobra.Command {
	var preset string
	cmd := &cobra.Command{
		Use:   "add [key...]",
		Short: "Enable permission keys or a preset",
		Long: `Enable one or more permission keys in appkit.yml, optionally together with a
named preset. Run "appkit perm list" for the catalog and presets.`,
		Example: `  appkit perm add camera location
  appkit perm add --preset remote_control`,
		Args: cobra.ArbitraryArgs,
		RunE: func(_ *cobra.Command, args []string) error {
			lc, err := loadConfig(configPathFlag)
			if err != nil {
				return err
			}
			cfg := lc.cfg
			perms := appkit.Permissions(cfg.Permissions)
			var keys appkit.Permissions
			if preset != "" {
				expanded, err := perms.ExpandPreset(preset)
				if err != nil {
					return err
				}
				keys = append(keys, expanded...)
			}
			keys = append(keys, args...)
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
			for _, k := range keys {
				if hint := permissionSettingsHint(k); hint != "" {
					Warning(k + ": " + hint)
				}
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&preset, "preset", "", "add a named preset (see `appkit perm list`)")
	return cmd
}

func newPermRemoveCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "remove <key> [key...]",
		Short:   "Disable permission keys",
		Args:    cobra.MinimumNArgs(1),
		Example: "  appkit perm remove camera microphone",
		RunE: func(_ *cobra.Command, args []string) error {
			lc, err := loadConfig(configPathFlag)
			if err != nil {
				return err
			}
			cfg := lc.cfg
			perms := appkit.Permissions(cfg.Permissions)
			for _, k := range args {
				if !perms.Known(k) {
					return fmt.Errorf("unknown permission %q", k)
				}
				cfg.DisablePermission(k)
			}
			if err := saveConfig(lc.path, cfg); err != nil {
				return err
			}
			Success("disabled: " + Cyan(strings.Join(args, ", ")))
			return nil
		},
	}
}

func newPermPresetCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "preset <name>",
		Short:   "Enable a named permission preset",
		Args:    cobra.ExactArgs(1),
		Example: "  appkit perm preset keepalive",
		RunE: func(_ *cobra.Command, args []string) error {
			lc, err := loadConfig(configPathFlag)
			if err != nil {
				return err
			}
			cfg := lc.cfg
			keys, err := appkit.Permissions(cfg.Permissions).ExpandPreset(args[0])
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
			Success(fmt.Sprintf("enabled preset %s (%d permissions)", Cyan(args[0]), len(keys)))
			return nil
		},
	}
}

func printPermissions(cfg *android.Config) {
	perms := appkit.Permissions(cfg.Permissions)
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
	for _, k := range perms.Defaults() {
		Info(Gray(k))
	}
	Section("Catalog")
	Info(Gray("● enabled   ○ available"))
	for _, p := range perms.Catalog() {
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
	for _, pr := range perms.Presets() {
		Printf("  %s %s\n", Cyan(fmt.Sprintf("%-14s", pr.Name)), Dim(pr.Description))
	}
}

// permissionSettingsHint returns the Settings path the user must visit to grant
// a special-access, role or binding permission key ("" when none is needed).
func permissionSettingsHint(key string) string {
	switch key {
	case "accessibility":
		return "enable the accessibility service in Settings > Accessibility > Appkit remote control service"
	case "vpn":
		return "grant VPN consent when prompted (Settings > Network & internet > VPN)"
	case "notification_access":
		return "grant Notification access in Settings > Notifications > Device & app notifications"
	case "usage_stats":
		return "grant Usage access in Settings > Apps > Special app access > Usage access"
	case "storage_all_files":
		return "grant All files access in Settings > Apps > Special app access > All files access"
	case "install_unknown_apps":
		return "grant Install unknown apps in Settings > Apps > Special app access > Install unknown apps"
	case "system_settings":
		return "grant Modify system settings in Settings > Apps > Special app access > Modify system settings"
	case "notification_policy":
		return "grant Do Not Disturb access in Settings > Apps > Special app access > Do Not Disturb access"
	case "exact_alarm", "exact_alarm_install":
		return "grant Alarms & reminders in Settings > Apps > Special app access > Alarms & reminders"
	case "device_admin":
		return "activate device admin in Settings > Security > Device admin apps"
	case "call_screening":
		return "grant the call screening role when prompted (Settings > Apps > Default apps > Call screening)"
	case "full_screen_intent":
		return "full-screen intents are limited to calling/alarm apps on Android 14+"
	case "background_location":
		return "grant background location after foreground location (Settings > Apps > Permissions > Location > Allow all the time)"
	case "battery_optimization":
		return "allow the battery optimization exemption in Settings > Apps > Special app access > Battery optimization"
	}
	return ""
}

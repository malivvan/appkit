// Package toolchain detects and installs the Android build toolchain (JDK, SDK
// components, NDK, adb, udev rules) with first-class support for CachyOS/Arch
// and Ubuntu/Debian, plus a generic report everywhere else.

package android

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
)

// Status is one doctor check.
type Status struct {
	Name     string `json:"name"`
	OK       bool   `json:"ok"`
	Optional bool   `json:"optional,omitempty"`
	Detail   string `json:"detail"`
	Fix      string `json:"fix"`
}

// Report is the full doctor result.
type Report struct {
	Distro string   `json:"distro"`
	Checks []Status `json:"checks"`
}

// AllOK reports whether every required check passed.
func (r Report) AllOK() bool {
	for _, c := range r.Checks {
		if !c.OK && !c.Optional {
			return false
		}
	}
	return true
}

// Distro identifies the host distribution family.
func Distro() string {
	data, err := os.ReadFile("/etc/os-release")
	if err != nil {
		return "unknown"
	}
	s := strings.ToLower(string(data))
	switch {
	case strings.Contains(s, "cachyos"):
		return "cachyos"
	case strings.Contains(s, "id=arch"), strings.Contains(s, "arch linux"):
		return "arch"
	case strings.Contains(s, "ubuntu"):
		return "ubuntu"
	case strings.Contains(s, "debian"):
		return "debian"
	default:
		return "unknown"
	}
}

// Detect runs every toolchain check.
func Detect(compileSDK int, ndkVersion string) Report {
	if compileSDK == 0 {
		compileSDK = 35
	}
	if ndkVersion == "" {
		ndkVersion = DefaultNDKVersion
	}
	r := Report{Distro: Distro()}

	// Go
	if out, err := runCmd("go", "version"); err == nil {
		r.Checks = append(r.Checks, Status{Name: "go", OK: true, Detail: strings.TrimSpace(out)})
	} else {
		r.Checks = append(r.Checks, Status{Name: "go", Detail: "not found", Fix: "install Go 1.27+ from https://go.dev/dl/"})
	}

	// JDK
	if major, detail := javaMajorVersion(); major >= 17 {
		r.Checks = append(r.Checks, Status{Name: "jdk", OK: true, Detail: detail})
	} else if major > 0 {
		r.Checks = append(r.Checks, Status{Name: "jdk", Detail: fmt.Sprintf("Java %d is too old (need 17+)", major), Fix: "install OpenJDK 17+ (`jdk-openjdk` on CachyOS, `openjdk-21-jdk` on Ubuntu)"})
	} else {
		r.Checks = append(r.Checks, Status{Name: "jdk", Detail: "not found", Fix: "install OpenJDK 17+ (`jdk-openjdk` on CachyOS, `openjdk-21-jdk` on Ubuntu)"})
	}

	// SDK
	sdk, sdkErr := FindSDK()
	if sdkErr == nil {
		r.Checks = append(r.Checks, Status{Name: "sdk", OK: true, Detail: sdk})
	} else {
		r.Checks = append(r.Checks, Status{Name: "sdk", Detail: "Android SDK not found", Fix: "set ANDROID_HOME or run `appkit doctor --fix`"})
	}

	if sdkErr == nil {
		// platform
		plat := filepath.Join(sdk, "platforms", fmt.Sprintf("android-%d", compileSDK))
		checkDir(&r.Checks, "platform", plat, fmt.Sprintf("platforms;android-%d", compileSDK))
		// build-tools
		bt := filepath.Join(sdk, "build-tools", fmt.Sprintf("%d.0.0", compileSDK))
		checkDir(&r.Checks, "build-tools", bt, fmt.Sprintf("build-tools;%d.0.0", compileSDK))
		// ndk
		if ndk, err := FindNDK(); err == nil {
			r.Checks = append(r.Checks, Status{Name: "ndk", OK: true, Detail: ndk})
		} else {
			r.Checks = append(r.Checks, Status{Name: "ndk", Detail: "NDK not found", Fix: "sdkmanager \"ndk;" + ndkVersion + "\""})
		}
		// cmdline-tools
		sdkmanager := filepath.Join(sdk, "cmdline-tools", "latest", "bin", "sdkmanager")
		if exists(sdkmanager) {
			r.Checks = append(r.Checks, Status{Name: "cmdline-tools", OK: true, Detail: sdkmanager})
		} else {
			r.Checks = append(r.Checks, Status{Name: "cmdline-tools", Detail: "sdkmanager not found", Fix: "appkit doctor --fix"})
		}
		// adb
		adb := filepath.Join(sdk, "platform-tools", "adb")
		if exists(adb) {
			r.Checks = append(r.Checks, Status{Name: "adb", OK: true, Detail: adb})
		} else if p, err := exec.LookPath("adb"); err == nil {
			r.Checks = append(r.Checks, Status{Name: "adb", OK: true, Detail: p})
		} else {
			r.Checks = append(r.Checks, Status{Name: "adb", Detail: "not found", Fix: "sdkmanager \"platform-tools\""})
		}
	}

	// emulator (optional)
	if sdkErr == nil && exists(filepath.Join(sdk, "emulator", "emulator")) {
		r.Checks = append(r.Checks, Status{Name: "emulator", OK: true, Optional: true, Detail: filepath.Join(sdk, "emulator", "emulator")})
	} else {
		r.Checks = append(r.Checks, Status{Name: "emulator", Optional: true, Detail: "not installed (optional; a physical device works)", Fix: "sdkmanager emulator"})
	}

	// device (optional)
	if devices := adbDevices(); len(devices) > 0 {
		r.Checks = append(r.Checks, Status{Name: "device", OK: true, Optional: true, Detail: strings.Join(devices, ", ")})
	} else {
		r.Checks = append(r.Checks, Status{Name: "device", Optional: true, Detail: "no device connected (optional)", Fix: "enable USB debugging and connect the phone"})
	}

	return r
}

func checkDir(list *[]Status, name, path, component string) {
	if dirExists(path) {
		*list = append(*list, Status{Name: name, OK: true, Detail: path})
	} else {
		*list = append(*list, Status{Name: name, Detail: "missing " + path, Fix: fmt.Sprintf("sdkmanager %q", component)})
	}
}

// adbDevices returns the serials reported by `adb devices`.
func adbDevices() []string {
	adb, err := adbPath()
	if err != nil {
		return nil
	}
	out, err := runCmd(adb, "devices")
	if err != nil {
		return nil
	}
	var out2 []string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "List of devices") || strings.HasPrefix(line, "*") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[1] == "device" {
			out2 = append(out2, fields[0])
		}
	}
	return out2
}

// AdbPath returns the adb binary path.
func AdbPath() (string, error) { return adbPath() }

func adbPath() (string, error) {
	if sdk, err := FindSDK(); err == nil {
		p := filepath.Join(sdk, "platform-tools", "adb")
		if exists(p) {
			return p, nil
		}
	}
	return exec.LookPath("adb")
}

var javaVersionRe = regexp.MustCompile(`(?i)(?:java|openjdk) version "(?:1\.)?(\d+)`)

func javaMajorVersion() (int, string) {
	java := "java"
	if jh := os.Getenv("JAVA_HOME"); jh != "" {
		if exists(filepath.Join(jh, "bin", "java")) {
			java = filepath.Join(jh, "bin", "java")
		}
	}
	out, err := exec.Command(java, "-version").CombinedOutput()
	if err != nil {
		return 0, ""
	}
	m := javaVersionRe.FindStringSubmatch(string(out))
	if len(m) != 2 {
		return 0, strings.TrimSpace(string(out))
	}
	major, _ := strconv.Atoi(m[1])
	detail := strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0])
	return major, detail
}

func runCmd(name string, args ...string) (string, error) {
	out, err := exec.Command(name, args...).CombinedOutput()
	return string(out), err
}

func exists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

// DefaultNDKVersion is the NDK installed with --fix.
const DefaultNDKVersion = "29.0.14206865"

// cmdlineToolsURL is the official Android command-line tools archive for this
// host OS.
func cmdlineToolsURL() string {
	if runtime.GOOS == "darwin" {
		return "https://dl.google.com/android/repository/commandlinetools-mac-11076708_latest.zip"
	}
	return "https://dl.google.com/android/repository/commandlinetools-linux-11076708_latest.zip"
}

// InstallCachyOS installs the system packages on CachyOS/Arch via pacman.
func InstallCachyOS(yes bool) error {
	if !yes {
		return errors.New("refusing to run sudo package installs without --yes")
	}
	return runStreaming("sudo", "pacman", "-S", "--needed", "--noconfirm", "jdk-openjdk", "android-tools", "android-udev")
}

// InstallUbuntu installs the system packages on Ubuntu/Debian via apt.
func InstallUbuntu(yes bool) error {
	if !yes {
		return errors.New("refusing to run sudo package installs without --yes")
	}
	if err := runStreaming("sudo", "apt-get", "update"); err != nil {
		return err
	}
	// openjdk-21-jdk is available on modern Ubuntu; fall back to openjdk-17-jdk.
	pkg := "openjdk-21-jdk"
	if !aptHasPackage(pkg) {
		pkg = "openjdk-17-jdk"
	}
	return runStreaming("sudo", "apt-get", "install", "-y", pkg, "adb", "usbutils")
}

func aptHasPackage(pkg string) bool {
	out, err := exec.Command("apt-cache", "show", pkg).CombinedOutput()
	return err == nil && len(out) > 0
}

// InstallSDK downloads the Android command-line tools if needed, accepts the
// licenses, installs platform-tools/platform/build-tools/NDK into the managed
// ~/.appkit/sdk directory, and writes the environment file.
func InstallSDK(compileSDK int, ndkVersion string, yes bool) error {
	if compileSDK == 0 {
		compileSDK = 35
	}
	if ndkVersion == "" {
		ndkVersion = DefaultNDKVersion
	}
	sdk, err := ManagedSDKDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(sdk, 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(sdk, "cmdline-tools"), 0o755); err != nil {
		return err
	}
	sdkmanager := filepath.Join(sdk, "cmdline-tools", "latest", "bin", "sdkmanager")
	if !exists(sdkmanager) {
		if err := downloadCmdlineTools(sdk); err != nil {
			return err
		}
	}
	// Accept licenses non-interactively.
	lic := exec.Command(sdkmanager, "--licenses")
	lic.Stdin = strings.NewReader(strings.Repeat("y\n", 60))
	lic.Stdout = os.Stdout
	lic.Stderr = os.Stderr
	_ = lic.Run()

	components := []string{
		"platform-tools",
		fmt.Sprintf("platforms;android-%d", compileSDK),
		fmt.Sprintf("build-tools;%d.0.0", compileSDK),
		"ndk;" + ndkVersion,
	}
	args := append([]string{}, components...)
	if !yes {
		return fmt.Errorf("would run: sdkmanager %s (re-run with --yes)", strings.Join(args, " "))
	}
	inst := exec.Command(sdkmanager, args...)
	inst.Stdin = strings.NewReader(strings.Repeat("y\n", 60))
	inst.Stdout = os.Stdout
	inst.Stderr = os.Stderr
	if err := inst.Run(); err != nil {
		return fmt.Errorf("sdkmanager install failed: %w", err)
	}
	return WriteEnv(sdk, ndkVersion)
}

// downloadFile fetches url to a temporary file using curl or wget (keeping the
// module free of net/http and crypto/tls) and returns the bytes.
func downloadFile(url string) ([]byte, error) {
	tmp, err := os.CreateTemp("", "appkit-cmdline-tools-*.zip")
	if err != nil {
		return nil, err
	}
	tmpName := tmp.Name()
	_ = tmp.Close()
	defer func() { _ = os.Remove(tmpName) }()
	var cmd *exec.Cmd
	if curl, err := exec.LookPath("curl"); err == nil {
		cmd = exec.Command(curl, "-fL", "--retry", "3", "-o", tmpName, url)
	} else if wget, err := exec.LookPath("wget"); err == nil {
		cmd = exec.Command(wget, "-q", "-O", tmpName, url)
	} else {
		return nil, errors.New("neither curl nor wget is available to download the Android command-line tools")
	}
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("download %s: %w", url, err)
	}
	return os.ReadFile(tmpName)
}

func downloadCmdlineTools(sdk string) error {
	url := cmdlineToolsURL()
	data, err := downloadFile(url)
	if err != nil {
		return err
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}
	tmp := filepath.Join(sdk, "cmdline-tools", ".unzip")
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return err
	}
	for _, f := range zr.File {
		dest := filepath.Join(tmp, filepath.FromSlash(f.Name))
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(dest, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
		if err != nil {
			_ = rc.Close()
			return err
		}
		_, copyErr := io.Copy(out, rc)
		_ = out.Close()
		_ = rc.Close()
		if copyErr != nil {
			return copyErr
		}
	}
	// The archive extracts into cmdline-tools/cmdline-tools; move it to latest.
	extracted := filepath.Join(tmp, "cmdline-tools")
	latest := filepath.Join(sdk, "cmdline-tools", "latest")
	_ = removeAll(latest)
	if err := os.Rename(extracted, latest); err != nil {
		return err
	}
	_ = removeAll(tmp)
	return nil
}

// WriteEnv writes ~/.appkit/env (managed toolchain paths) and ensures it is
// sourced from the user's shell rc file.
func WriteEnv(sdk, ndkVersion string) error {
	if ndkVersion == "" {
		ndkVersion = DefaultNDKVersion
	}
	dir, err := AppkitHome()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	envPath := filepath.Join(dir, "env")
	content := fmt.Sprintf(`export APPKIT_HOME=%q
export ANDROID_HOME=%q
export ANDROID_SDK_ROOT=%q
export ANDROID_NDK_HOME=%q
export PATH="$ANDROID_HOME/platform-tools:$ANDROID_HOME/cmdline-tools/latest/bin:$PATH"
`, dir, sdk, sdk, filepath.Join(sdk, "ndk", ndkVersion))
	if err := os.WriteFile(envPath, []byte(content), 0o644); err != nil {
		return err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	sourceLine := fmt.Sprintf(". %q\n", envPath)
	for _, rc := range []string{".bashrc", ".zshrc"} {
		rcPath := filepath.Join(home, rc)
		if data, err := os.ReadFile(rcPath); err == nil {
			if strings.Contains(string(data), envPath) {
				continue
			}
			f, err := os.OpenFile(rcPath, os.O_APPEND|os.O_WRONLY, 0o644)
			if err != nil {
				continue
			}
			_, _ = f.WriteString("\n# appkit android toolchain\n" + sourceLine)
			_ = f.Close()
		}
	}
	return nil
}

func removeAll(p string) error { return os.RemoveAll(p) }

func runStreaming(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), err)
	}
	return nil
}

// Install runs the appropriate installer for the detected distribution.
func Install(distro string, compileSDK int, ndkVersion string, yes bool) error {
	switch distro {
	case "cachyos", "arch":
		if err := InstallCachyOS(yes); err != nil {
			return err
		}
	case "ubuntu", "debian":
		if err := InstallUbuntu(yes); err != nil {
			return err
		}
	default:
		fmt.Fprintf(os.Stderr, "no dedicated installer for %q — install Go, OpenJDK 17+, adb/unzip manually, then re-run with --fix\n", distro)
	}
	return InstallSDK(compileSDK, ndkVersion, yes)
}

const udevRules = `# appkit Android USB rules (Samsung vendor id 04e8, Google 18d1)
SUBSYSTEM=="usb", ATTR{idVendor}=="04e8", MODE="0666", GROUP="plugdev"
SUBSYSTEM=="usb", ATTR{idVendor}=="18d1", MODE="0666", GROUP="plugdev"
`

// WriteUdev installs the Android USB udev rules (needed for adb to see the
// Galaxy A16 without root) and reloads udev.
func WriteUdev(yes bool) error {
	if !yes {
		return errors.New("refusing to write /etc/udev rules without --yes")
	}
	install := exec.Command("sudo", "tee", "/etc/udev/rules.d/51-appkit-android.rules")
	install.Stdin = strings.NewReader(udevRules)
	install.Stdout = os.Stdout
	install.Stderr = os.Stderr
	if err := install.Run(); err != nil {
		return fmt.Errorf("install udev rules: %w", err)
	}
	_ = exec.Command("sudo", "udevadm", "control", "--reload-rules").Run()
	_ = exec.Command("sudo", "udevadm", "trigger").Run()
	return nil
}

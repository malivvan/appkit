// build.go turns a validated appkit.yml config into an Android Gradle project,
// compiles the Go app to a shared library with the NDK, and assembles an APK.
package android

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"github.com/malivvan/appkit"
	"html"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// templateFS is the embedded Gradle/Java template tree (template/).
//
//go:embed template
var templateFS embed.FS

// Project is the materialized Gradle scaffold locations. The scaffold lives
// persistently in ~/.appkit/projects/<project>-<hash>/, not in the app repo.
type Project struct {
	Dir        string // ~/.appkit/projects/<project>-<hash>
	Overlay    string // scaffold/overlay.json
	GenMain    string // scaffold/gen/main_android.gen.go
	Manifest   string
	AppGradle  string
	StringsXML string
	GradleHome string // scaffold/gradle-home (per-project GRADLE_USER_HOME)
}

const templateManifestName = ".appkit-template.json"

// templateManifest records the template-owned files written into a scaffold so
// re-rendering can delete files removed from the embedded template.
type templateManifest struct {
	Files []string `json:"files"`
}

// scaffoldMeta identifies which project a persistent scaffold belongs to.
type scaffoldMeta struct {
	Root  string `json:"root"`
	AppID string `json:"app_id"`
	Name  string `json:"name"`
}

// syncTemplateFiles writes the rendered template files into the scaffold. It
// avoids rewriting files whose content is unchanged (so Gradle stays
// incremental), fixes modes, and removes files that disappeared from the
// template since the previous render.
func syncTemplateFiles(projDir string, files map[string][]byte) error {
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		return err
	}
	rels := make([]string, 0, len(files))
	for rel := range files {
		rels = append(rels, rel)
	}
	sort.Strings(rels)

	current := make(map[string]bool, len(rels))
	for _, rel := range rels {
		current[rel] = true
		dest := filepath.Join(projDir, filepath.FromSlash(rel))
		mode := os.FileMode(0o644)
		if filepath.Base(dest) == "gradlew" {
			mode = 0o755
		}
		if err := writeIfChanged(dest, files[rel], mode); err != nil {
			return err
		}
		if filepath.Base(dest) == "gradlew" {
			_ = os.Chmod(dest, 0o755)
		}
	}

	manifestPath := filepath.Join(projDir, templateManifestName)
	var prev templateManifest
	if data, err := os.ReadFile(manifestPath); err == nil {
		_ = json.Unmarshal(data, &prev)
	}
	for _, rel := range prev.Files {
		if rel == "" || current[rel] {
			continue
		}
		dest := filepath.Join(projDir, filepath.FromSlash(rel))
		// Never delete anything outside the scaffold directory.
		if rp, err := filepath.Rel(projDir, dest); err != nil || rp == ".." || strings.HasPrefix(rp, ".."+string(filepath.Separator)) {
			continue
		}
		_ = os.Remove(dest)
	}

	data, err := json.MarshalIndent(templateManifest{Files: rels}, "", "  ")
	if err != nil {
		return err
	}
	return writeIfChanged(manifestPath, append(data, '\n'), 0o644)
}

// writeIfChanged writes data to path with mode only when the content differs.
func writeIfChanged(path string, data []byte, mode os.FileMode) error {
	if existing, err := os.ReadFile(path); err == nil && bytes.Equal(existing, data) {
		if info, err := os.Stat(path); err == nil && info.Mode().Perm() != mode {
			return os.Chmod(path, mode)
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, mode)
}

// generate renders the embedded Android template into the project's persistent
// scaffold under ~/.appkit, substituting the config and permission-derived
// manifest blocks. It is called before every build step so project settings
// and template updates are always applied to the existing scaffold.
func generate(cfg *Config, rootDir string) (*Project, error) {
	projDir, err := ProjectScaffoldDir(rootDir)
	if err != nil {
		return nil, err
	}
	proj := &Project{
		Dir:        projDir,
		Overlay:    filepath.Join(projDir, "overlay.json"),
		GenMain:    filepath.Join(projDir, "gen", "main_android.gen.go"),
		Manifest:   filepath.Join(projDir, "app", "src", "main", "AndroidManifest.xml"),
		AppGradle:  filepath.Join(projDir, "app", "build.gradle"),
		StringsXML: filepath.Join(projDir, "app", "src", "main", "res", "values", "strings.xml"),
		GradleHome: filepath.Join(projDir, "gradle-home"),
	}
	// Create the per-project Gradle user home eagerly (like the rest of the
	// scaffold) so wrapper distributions, dependency caches and the local build
	// cache live alongside the project scaffold and survive clean/build cycles.
	if err := os.MkdirAll(proj.GradleHome, 0o755); err != nil {
		return nil, err
	}

	permXML, err := appkit.AndroidPermissionUseXML(cfg.Permissions)
	if err != nil {
		return nil, err
	}
	featXML, err := appkit.AndroidPermissionUseFeaturesXML(cfg.Permissions)
	if err != nil {
		return nil, err
	}

	abiFilters := make([]string, 0, len(cfg.ABIs))
	for _, abi := range cfg.ABIs {
		abiFilters = append(abiFilters, "'"+abi+"'")
	}
	repl := map[string]string{
		"{{ .CompileSDK }}":  fmt.Sprintf("%d", cfg.CompileSDK),
		"{{ .AppID }}":       cfg.AppID,
		"{{ .MinSDK }}":      fmt.Sprintf("%d", cfg.MinSDK),
		"{{ .TargetSDK }}":   fmt.Sprintf("%d", cfg.TargetSDK),
		"{{ .VersionCode }}": fmt.Sprintf("%d", cfg.VersionCode),
		"{{ .Version }}":     cfg.Version,
		"{{ .ABIFilters }}":  strings.Join(abiFilters, ", "),
		"{{ .AppName }}":     html.EscapeString(cfg.Name),
		"{{PERMISSIONS}}":    strings.TrimRight(permXML, "\n"),
		"{{FEATURES}}":       strings.TrimRight(featXML, "\n"),
	}
	for k, v := range manifestConditionals(cfg) {
		repl[k] = v
	}
	repl["{{PUSH_PLUGINS}}"] = ""
	repl["{{PUSH_DEPENDENCIES}}"] = ""
	repl["{{PUSH_ROOT_PLUGIN}}"] = ""
	repl["{{FCM_BRIDGE}}"] = ""
	if cfg.Push.FCM {
		repl["{{PUSH_PLUGINS}}"] = "    id 'com.google.gms.google-services'"
		repl["{{PUSH_DEPENDENCIES}}"] = "    implementation platform('com.google.firebase:firebase-bom:33.1.0')\n" +
			"    implementation 'com.google.firebase:firebase-messaging'"
		repl["{{PUSH_ROOT_PLUGIN}}"] = "    id 'com.google.gms.google-services' version '4.4.2' apply false"
		repl["{{FCM_BRIDGE}}"] = fcmBridgeMethods
	}

	// Render every template file in memory first, then sync the scaffold once.
	files := map[string][]byte{}
	var mainTemplate []byte
	err = fs.WalkDir(templateFS, "template", func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel := strings.TrimPrefix(p, "template/")
		if rel == "template" || rel == "" || d.IsDir() {
			return nil
		}
		data, err := templateFS.ReadFile(p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == "main_android.go.tmpl" {
			mainTemplate = data
			return nil
		}
		if rel == "app/src/main/java/com/malivvan/appkit/AppkitPushService.java" && !cfg.Push.FCM {
			return nil
		}
		switch rel {
		case "build.gradle", "app/build.gradle", "app/src/main/AndroidManifest.xml", "app/src/main/res/values/strings.xml", "app/src/main/java/com/malivvan/appkit/AppkitBridge.java":
			data = substitute(string(data), repl)
		}
		files[rel] = data
		return nil
	})
	if err != nil {
		return nil, err
	}

	// Render the launcher icons (the configured PNG, or the built-in appkit
	// icon by default) in the same sync pass so they always match the config
	// and no stale/branded default icons can survive.
	iconFiles, err := androidIconFiles(cfg, rootDir)
	if err != nil {
		return nil, err
	}
	for rel, data := range iconFiles {
		files[rel] = data
	}

	if err := syncTemplateFiles(projDir, files); err != nil {
		return nil, err
	}

	// The overlay injects appkit.RegisterAndroidMain(main) into the user's
	// main package without touching their repo.
	if len(mainTemplate) == 0 {
		mainTemplate = []byte(defaultMainTemplate)
	}
	if err := writeIfChanged(proj.GenMain, mainTemplate, 0o644); err != nil {
		return nil, err
	}
	absRoot, err := filepath.Abs(rootDir)
	if err != nil {
		return nil, err
	}
	if resolved, err := filepath.EvalSymlinks(absRoot); err == nil {
		absRoot = resolved
	}
	absGen, err := filepath.Abs(proj.GenMain)
	if err != nil {
		return nil, err
	}
	goDir := cfg.Go.Dir
	if goDir == "" {
		goDir = "."
	}
	// The overlay replaces a virtual main_android.gen.go inside the Go package
	// directory (rootDir/goDir) so the init() that registers main is compiled
	// into the user's main package without touching their repo.
	overlay := struct {
		Replace map[string]string `json:"Replace"`
	}{
		Replace: map[string]string{
			filepath.Join(absRoot, goDir, "main_android.gen.go"): absGen,
		},
	}
	ovData, err := json.MarshalIndent(overlay, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := writeIfChanged(proj.Overlay, append(ovData, '\n'), 0o644); err != nil {
		return nil, err
	}

	meta := scaffoldMeta{Root: absRoot, AppID: cfg.AppID, Name: cfg.Name}
	metaData, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := writeIfChanged(filepath.Join(projDir, "project.json"), append(metaData, '\n'), 0o644); err != nil {
		return nil, err
	}
	return proj, nil
}

const defaultMainTemplate = `//go:build android

package main

import "github.com/malivvan/appkit"

func init() {
	appkit.RegisterAndroidMain(main)
}
`

func substitute(src string, repl map[string]string) []byte {
	for k, v := range repl {
		src = strings.ReplaceAll(src, k, v)
	}
	return []byte(src)
}

// ABIInfo describes how to compile one Android ABI.
type ABIInfo struct {
	ABI         string
	GOARCH      string
	GOARM       string
	ClangPrefix string // e.g. aarch64-linux-android
}

// abiTarget maps a config ABI to its Go/NDK target.
func abiTarget(abi string) (ABIInfo, error) {
	switch abi {
	case "arm64-v8a":
		return ABIInfo{ABI: abi, GOARCH: "arm64", ClangPrefix: "aarch64-linux-android"}, nil
	case "x86_64":
		return ABIInfo{ABI: abi, GOARCH: "amd64", ClangPrefix: "x86_64-linux-android"}, nil
	case "armeabi-v7a":
		return ABIInfo{ABI: abi, GOARCH: "arm", GOARM: "7", ClangPrefix: "armv7a-linux-androideabi"}, nil
	case "x86":
		return ABIInfo{ABI: abi, GOARCH: "386", ClangPrefix: "i686-linux-android"}, nil
	default:
		return ABIInfo{}, fmt.Errorf("unsupported ABI %q", abi)
	}
}

// FindSDK locates the Android SDK: $ANDROID_HOME, $ANDROID_SDK_ROOT, the
// appkit-managed ~/.appkit/sdk, then the per-OS default location.
func FindSDK() (string, error) {
	for _, env := range []string{"ANDROID_HOME", "ANDROID_SDK_ROOT"} {
		if v := strings.TrimSpace(os.Getenv(env)); v != "" {
			if dirExists(v) {
				return v, nil
			}
		}
	}
	if managed, err := ManagedSDKDir(); err == nil && dirExists(managed) {
		return managed, nil
	}
	home, _ := os.UserHomeDir()
	candidates := []string{}
	if runtime.GOOS == "darwin" {
		candidates = append(candidates, filepath.Join(home, "Library", "Android", "sdk"))
	} else {
		candidates = append(candidates, filepath.Join(home, "Android", "Sdk"), filepath.Join(home, "Android", "sdk"))
	}
	candidates = append(candidates, "/usr/local/share/android-sdk", "/opt/android-sdk")
	for _, c := range candidates {
		if dirExists(c) {
			return c, nil
		}
	}
	return "", fmt.Errorf("android SDK not found (set ANDROID_HOME, run `appkit doctor --fix` to install into ~/.appkit/sdk, or install into ~/Android/Sdk)")
}

// FindNDK locates the Android NDK: $ANDROID_NDK_HOME, then the newest $SDK/ndk/*.
func FindNDK() (string, error) {
	if v := strings.TrimSpace(os.Getenv("ANDROID_NDK_HOME")); v != "" {
		if dirExists(v) {
			return v, nil
		}
	}
	sdk, err := FindSDK()
	if err != nil {
		return "", err
	}
	ndkDir := filepath.Join(sdk, "ndk")
	entries, err := os.ReadDir(ndkDir)
	if err != nil {
		return "", fmt.Errorf("android NDK not found under %s (set ANDROID_NDK_HOME or install one with `sdkmanager \"ndk;29.0.14206865\"`)", ndkDir)
	}
	var versions []string
	for _, e := range entries {
		if e.IsDir() {
			versions = append(versions, e.Name())
		}
	}
	if len(versions) == 0 {
		return "", fmt.Errorf("android NDK not found under %s", ndkDir)
	}
	sort.Slice(versions, func(i, j int) bool { return versionLess(versions[i], versions[j]) })
	return filepath.Join(ndkDir, versions[len(versions)-1]), nil
}

// versionLess compares dotted numeric versions numerically where possible.
func versionLess(a, b string) bool {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(as) && i < len(bs); i++ {
		an, bn := atoiSafe(as[i]), atoiSafe(bs[i])
		if an != bn {
			return an < bn
		}
	}
	return len(as) < len(bs)
}

func atoiSafe(s string) int {
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			break
		}
		n = n*10 + int(r-'0')
	}
	return n
}

func hostTag() string {
	if runtime.GOOS == "darwin" {
		return "darwin-x86_64"
	}
	return "linux-x86_64"
}

func dirExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

// Compile builds the Go app as libappkit.so for each configured ABI. It first
// re-syncs the project scaffold so the build always uses the latest project
// settings and embedded template.
func Compile(cfg *Config, rootDir string) error {
	ndk, err := FindNDK()
	if err != nil {
		return err
	}
	toolchain := filepath.Join(ndk, "toolchains", "llvm", "prebuilt", hostTag())
	bin := filepath.Join(toolchain, "bin")
	if !dirExists(bin) {
		return fmt.Errorf("NDK toolchain not found at %s (host %s)", bin, hostTag())
	}
	proj, err := generate(cfg, rootDir)
	if err != nil {
		return err
	}
	projDir := proj.Dir
	overlay := proj.Overlay
	api := fmt.Sprintf("%d", cfg.MinSDK)

	// Drop native libraries for ABIs that are no longer configured so stale
	// .so files are never packaged.
	jniRoot := filepath.Join(projDir, "app", "src", "main", "jniLibs")
	if entries, err := os.ReadDir(jniRoot); err == nil {
		keep := make(map[string]bool, len(cfg.ABIs))
		for _, abi := range cfg.ABIs {
			keep[abi] = true
		}
		for _, e := range entries {
			if e.IsDir() && !keep[e.Name()] {
				_ = os.RemoveAll(filepath.Join(jniRoot, e.Name()))
			}
		}
	}

	tags := buildTags(cfg)
	for _, abi := range cfg.ABIs {
		info, err := abiTarget(abi)
		if err != nil {
			return err
		}
		cc := filepath.Join(bin, info.ClangPrefix+api+"-clang")
		cxx := cc + "++"
		if !fileExists(cc) {
			return fmt.Errorf("NDK clang not found: %s", cc)
		}
		outDir := filepath.Join(jniRoot, abi)
		if err := os.MkdirAll(outDir, 0o755); err != nil {
			return err
		}
		out := filepath.Join(outDir, "libappkit.so")
		// Size/space-efficient native library: strip the Go symbol table and
		// debug info, drop the build id for reproducibility, and trim paths so
		// binaries stay identical across checkouts. A configured go.ldflags
		// overrides these defaults.
		ldflags := strings.TrimSpace(cfg.Go.Ldflags)
		if ldflags == "" {
			ldflags = "-s -w -buildid="
		}
		args := []string{
			"build", "-buildmode=c-shared",
			"-trimpath",
			"-overlay", overlay,
			"-tags", tags,
			"-ldflags", ldflags,
		}
		args = append(args, "-o", out, ".")

		cmd := exec.Command("go", args...)
		cmd.Dir = buildGoDir(cfg, rootDir)
		env := append(os.Environ(),
			"GOOS=android",
			"GOARCH="+info.GOARCH,
			"CGO_ENABLED=1",
			"CC="+cc,
			"CXX="+cxx,
			"CGO_CFLAGS=-O2",
			"CGO_CXXFLAGS=-O2",
		)
		if info.GOARM != "" {
			env = append(env, "GOARM="+info.GOARM)
		}
		cmd.Env = env
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("go build for %s failed: %w", abi, err)
		}
	}
	return nil
}

func buildGoDir(cfg *Config, rootDir string) string {
	if cfg.Go.Dir != "" && cfg.Go.Dir != "." {
		return filepath.Join(rootDir, cfg.Go.Dir)
	}
	return rootDir
}

func buildTags(cfg *Config) string {
	seen := map[string]bool{}
	var tags []string
	add := func(t string) {
		t = strings.TrimSpace(t)
		if t != "" && !seen[t] {
			seen[t] = true
			tags = append(tags, t)
		}
	}
	add("android")
	for _, t := range cfg.Go.Tags {
		add(t)
	}
	return strings.Join(tags, ",")
}

func fileExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

// Result reports a completed build.
type Result struct {
	Project *Project
	APK     string
	ABIs    []string
}

// Assemble runs the Gradle wrapper and returns the built APK path.
func Assemble(cfg *Config, rootDir string, production bool) (string, error) {
	return assemble(cfg, rootDir, production)
}

// Build runs the full pipeline: generate the Gradle project, compile the Go
// app to libappkit.so per ABI, and assemble the APK.
func Build(cfg *Config, rootDir string, production bool) (*Result, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	proj, err := generate(cfg, rootDir)
	if err != nil {
		return nil, err
	}
	if err := Compile(cfg, rootDir); err != nil {
		return nil, err
	}
	apk, err := assemble(cfg, rootDir, production)
	if err != nil {
		return nil, err
	}
	return &Result{Project: proj, APK: apk, ABIs: cfg.ABIs}, nil
}

// GenerateOnly materializes the Gradle project without compiling.
func GenerateOnly(cfg *Config, rootDir string) (*Project, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return generate(cfg, rootDir)
}

// assemble re-syncs the scaffold, runs the Gradle wrapper and copies the
// resulting APK into the project's output directory.
func assemble(cfg *Config, rootDir string, production bool) (string, error) {
	if err := checkJava(); err != nil {
		return "", err
	}
	proj, err := generate(cfg, rootDir)
	if err != nil {
		return "", err
	}
	projDir := proj.Dir
	gradlew := filepath.Join(projDir, "gradlew")
	if !fileExists(gradlew) {
		return "", fmt.Errorf("gradle wrapper missing at %s; run `appkit build` (generate step) first", gradlew)
	}
	_ = os.Chmod(gradlew, 0o755)

	task := "assembleDebug"
	outRel := filepath.Join("app", "build", "outputs", "apk", "debug", "app-debug.apk")
	if production {
		task = "assembleRelease"
		outRel = filepath.Join("app", "build", "outputs", "apk", "release", "app-release.apk")
	}

	env := mergeEnv(os.Environ(), cfg)
	env = gradleEnv(env, proj.GradleHome)
	if sdk, err := FindSDK(); err == nil {
		// Gradle needs the SDK location even when the shell environment does not
		// export ANDROID_HOME (for example CI uses the appkit-managed SDK).
		env = envDefault(env, "ANDROID_HOME", sdk)
		env = envDefault(env, "ANDROID_SDK_ROOT", sdk)
	}
	cmd := exec.Command("./gradlew", task)
	cmd.Dir = projDir
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Env = env
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("gradle %s failed: %w", task, err)
	}

	src := filepath.Join(projDir, outRel)
	if !fileExists(src) {
		return "", fmt.Errorf("gradle did not produce %s", src)
	}
	outDir := filepath.Join(rootDir, cfg.Build.OutputDir)
	if outDir == "" {
		outDir = filepath.Join(rootDir, "bin")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return "", err
	}
	dest := filepath.Join(outDir, cfg.KebabName()+".apk")
	if err := copyFile(src, dest); err != nil {
		return "", err
	}
	return dest, nil
}

func mergeEnv(base []string, cfg *Config) []string {
	env := append([]string(nil), base...)
	// Allow a keystore path from appkit.yml to feed the Gradle env var.
	if cfg.Keystore != "" {
		if os.Getenv("APPKIT_KEYSTORE_FILE") == "" {
			env = append(env, "APPKIT_KEYSTORE_FILE="+cfg.Keystore)
		}
	}
	return env
}

// gradleEnv returns base with GRADLE_USER_HOME pointed at the project's
// persistent Gradle home (the per-project scaffold/gradle-home directory), so
// the wrapper distribution, dependency cache and local build cache are kept
// per project. An explicit GRADLE_USER_HOME already in the environment wins.
func gradleEnv(base []string, gradleHome string) []string {
	env := append([]string(nil), base...)
	if gradleHome == "" {
		return env
	}
	for _, e := range env {
		if strings.HasPrefix(e, "GRADLE_USER_HOME=") && len(e) > len("GRADLE_USER_HOME=") {
			return env
		}
	}
	return append(env, "GRADLE_USER_HOME="+gradleHome)
}

// envDefault appends key=value when key is unset or empty in env. An existing
// non-empty value is preserved, so an explicit caller override always wins.
func envDefault(env []string, key, value string) []string {
	prefix := key + "="
	for i, e := range env {
		if strings.HasPrefix(e, prefix) {
			if strings.TrimSpace(strings.TrimPrefix(e, prefix)) != "" {
				return env
			}
			out := append([]string(nil), env...)
			out[i] = prefix + value
			return out
		}
	}
	return append(env, prefix+value)
}

func checkJava() error {
	if _, err := exec.LookPath("java"); err == nil {
		return nil
	}
	if jh := os.Getenv("JAVA_HOME"); jh != "" {
		if fileExists(filepath.Join(jh, "bin", "java")) {
			return nil
		}
	}
	return fmt.Errorf("java not found (AGP 9 requires JDK 17+); install a JDK and/or set JAVA_HOME — run `appkit doctor`")
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer func() { _ = out.Close() }()
	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Close()
}

// Clean removes build artifacts: bin/, any legacy project-local build/android
// tree, and Gradle intermediates inside the project's persistent scaffold
// (~/.appkit/projects/...). The scaffold itself stays in place for the next
// build.
func Clean(rootDir string) error {
	for _, rel := range []string{
		filepath.Join("build", "android"),
		"bin",
	} {
		if err := os.RemoveAll(filepath.Join(rootDir, rel)); err != nil {
			return err
		}
	}
	dir, err := ProjectScaffoldDir(rootDir)
	if err != nil {
		return nil
	}
	for _, rel := range []string{
		filepath.Join("app", "build"),
		".gradle",
		filepath.Join("app", "src", "main", "jniLibs"),
		"gen",
		"overlay.json",
	} {
		if err := os.RemoveAll(filepath.Join(dir, rel)); err != nil {
			return err
		}
	}
	return nil
}

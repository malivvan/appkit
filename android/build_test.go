package android

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/malivvan/appkit"
)

// testAppkitHome isolates the ~/.appkit layout (toolchain + scaffolds) in a
// temporary directory for a test.
func testAppkitHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("APPKIT_HOME", home)
	return home
}

func TestGenerateRendersTemplate(t *testing.T) {
	appkitHome := testAppkitHome(t)
	root := t.TempDir()
	cfg := Default()
	cfg.AppID = "com.example.remote"
	cfg.Name = "Remote Control"
	cfg.Permissions = []string{"camera", "location", "accessibility", "boot", "foreground_service"}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	proj, err := generate(cfg, root)
	if err != nil {
		t.Fatal(err)
	}

	gradle, err := os.ReadFile(proj.AppGradle)
	if err != nil {
		t.Fatal(err)
	}
	gs := string(gradle)
	for _, want := range []string{
		`applicationId = "com.example.remote"`,
		"compileSdk = 35",
		"minSdk = 24",
		"targetSdk = 34",
		"versionCode = 1",
		"abiFilters 'arm64-v8a'",
		"namespace = 'com.malivvan.appkit'",
	} {
		if !strings.Contains(gs, want) {
			t.Errorf("build.gradle missing %q\n%s", want, gs)
		}
	}

	manifest, err := os.ReadFile(proj.Manifest)
	if err != nil {
		t.Fatal(err)
	}
	ms := string(manifest)
	for _, want := range []string{
		`android:name="android.permission.INTERNET"`,
		`android:name="android.permission.CAMERA"`,
		`android:name="android.permission.ACCESS_FINE_LOCATION"`,
		`android:name="android.permission.BIND_ACCESSIBILITY_SERVICE"`,
		`AppkitAccessibilityService`,
		`AppkitBootReceiver`,
		`AppkitForegroundService`,
	} {
		if !strings.Contains(ms, want) {
			t.Errorf("manifest missing %q", want)
		}
	}
	if strings.Contains(ms, "{{") {
		t.Errorf("manifest still has unsubstituted placeholders:\n%s", ms)
	}

	stringsXML, err := os.ReadFile(proj.StringsXML)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(stringsXML), `<string name="app_name">Remote Control</string>`) {
		t.Errorf("strings.xml not templated: %s", stringsXML)
	}

	if _, err := os.Stat(proj.Overlay); err != nil {
		t.Errorf("overlay.json missing: %v", err)
	}
	if _, err := os.Stat(proj.GenMain); err != nil {
		t.Errorf("gen main missing: %v", err)
	}
	gen, _ := os.ReadFile(proj.GenMain)
	if !strings.Contains(string(gen), "appkit.RegisterAndroidMain(main)") {
		t.Errorf("gen main wrong: %s", gen)
	}
	// gradlew must be executable.
	if info, err := os.Stat(filepath.Join(proj.Dir, "gradlew")); err != nil {
		t.Fatal(err)
	} else if info.Mode()&0o111 == 0 {
		t.Error("gradlew is not executable")
	}
	// The scaffold belongs to the appkit home, not the project repository.
	if !strings.HasPrefix(proj.Dir, filepath.Join(appkitHome, "projects")+string(filepath.Separator)) {
		t.Errorf("scaffold dir = %q, want under %q", proj.Dir, filepath.Join(appkitHome, "projects"))
	}
	// Gradle caching is per project: GRADLE_USER_HOME lives inside the
	// persistent scaffold and Gradle's local build cache is enabled.
	if proj.GradleHome != filepath.Join(proj.Dir, "gradle-home") {
		t.Errorf("GradleHome = %q, want under scaffold", proj.GradleHome)
	}
	if info, err := os.Stat(proj.GradleHome); err != nil || !info.IsDir() {
		t.Errorf("per-project Gradle home not created: %v", err)
	}
	gradleProps, err := os.ReadFile(filepath.Join(proj.Dir, "gradle.properties"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(gradleProps), "org.gradle.caching=true") {
		t.Errorf("gradle.properties does not enable the build cache:\n%s", gradleProps)
	}
	if _, err := os.Stat(filepath.Join(root, "build", "android")); !os.IsNotExist(err) {
		t.Errorf("project should not carry a build/android tree: %v", err)
	}
	// No Java/Gradle files may be generated inside the project repository.
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && (strings.HasSuffix(p, ".java") || strings.HasSuffix(p, ".gradle")) {
			t.Errorf("project contains generated Android file %s", p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// project.json records which project owns this persistent scaffold.
	meta, err := os.ReadFile(filepath.Join(proj.Dir, "project.json"))
	if err != nil {
		t.Fatalf("project.json missing: %v", err)
	}
	if !strings.Contains(string(meta), cfg.AppID) {
		t.Errorf("project.json does not mention app id: %s", meta)
	}
}

func TestABITargetMapping(t *testing.T) {
	cases := map[string]ABIInfo{
		"arm64-v8a":   {GOARCH: "arm64", ClangPrefix: "aarch64-linux-android"},
		"x86_64":      {GOARCH: "amd64", ClangPrefix: "x86_64-linux-android"},
		"armeabi-v7a": {GOARCH: "arm", GOARM: "7", ClangPrefix: "armv7a-linux-androideabi"},
		"x86":         {GOARCH: "386", ClangPrefix: "i686-linux-android"},
	}
	for abi, want := range cases {
		got, err := abiTarget(abi)
		if err != nil {
			t.Fatalf("%s: %v", abi, err)
		}
		if got.GOARCH != want.GOARCH || got.ClangPrefix != want.ClangPrefix || got.GOARM != want.GOARM {
			t.Errorf("%s: got %+v, want %+v", abi, got, want)
		}
	}
	if _, err := abiTarget("mips"); err == nil {
		t.Error("expected error for unknown ABI")
	}
}

func TestVersionLess(t *testing.T) {
	if !versionLess("9.0", "11.0") {
		t.Error("9.0 should be less than 11.0")
	}
	if versionLess("29.0.14206865", "29.0.14206864") {
		t.Error("29.0.14206865 should not be less than 29.0.14206864")
	}
	if !versionLess("26.3.11579264", "29.0.14206865") {
		t.Error("26.x should be less than 29.x")
	}
}

func TestBuildTagsAlwaysIncludeAndroid(t *testing.T) {
	cfg := Default()
	cfg.Go.Tags = []string{"production", "android"}
	if got := buildTags(cfg); got != "android,production" {
		t.Errorf("buildTags = %q", got)
	}
	cfg.Go.Tags = nil
	if got := buildTags(cfg); got != "android" {
		t.Errorf("buildTags = %q", got)
	}
}

func TestFindSDKAndNDKEnv(t *testing.T) {
	testAppkitHome(t)
	sdk := t.TempDir()
	t.Setenv("ANDROID_HOME", sdk)
	t.Setenv("ANDROID_SDK_ROOT", "")
	t.Setenv("ANDROID_NDK_HOME", "")
	got, err := FindSDK()
	if err != nil || got != sdk {
		t.Fatalf("FindSDK = %q, %v; want %q", got, err, sdk)
	}
	if _, err := FindNDK(); err == nil {
		t.Fatal("expected FindNDK error with no NDK directory")
	}
	ndkDir := filepath.Join(sdk, "ndk")
	for _, v := range []string{"26.3.11579264", "29.0.14206865"} {
		if err := os.MkdirAll(filepath.Join(ndkDir, v), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	got, err = FindNDK()
	if err != nil || got != filepath.Join(ndkDir, "29.0.14206865") {
		t.Fatalf("FindNDK = %q, %v", got, err)
	}
	override := filepath.Join(sdk, "custom-ndk")
	if err := os.MkdirAll(override, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ANDROID_NDK_HOME", override)
	if got, _ := FindNDK(); got != override {
		t.Fatalf("FindNDK override = %q", got)
	}
}

func TestBuildGoDirAndMergeEnv(t *testing.T) {
	cfg := Default()
	if got := buildGoDir(cfg, "/repo"); got != "/repo" {
		t.Errorf("buildGoDir(default) = %q", got)
	}
	cfg.Go.Dir = "app"
	if got := buildGoDir(cfg, "/repo"); got != filepath.Join("/repo", "app") {
		t.Errorf("buildGoDir(app) = %q", got)
	}
	cfg.Keystore = "/keys/release.jks"
	t.Setenv("APPKIT_KEYSTORE_FILE", "")
	env := mergeEnv([]string{"PATH=/bin"}, cfg)
	found := false
	for _, e := range env {
		if e == "APPKIT_KEYSTORE_FILE=/keys/release.jks" {
			found = true
		}
	}
	if !found {
		t.Errorf("mergeEnv missing keystore env: %v", env)
	}
}

func TestGradleEnvUsesPerProjectHome(t *testing.T) {
	home := filepath.Join(t.TempDir(), "gradle-home")
	env := gradleEnv([]string{"PATH=/bin"}, home)
	want := "GRADLE_USER_HOME=" + home
	found := false
	for _, e := range env {
		if e == want {
			found = true
		}
	}
	if !found {
		t.Errorf("gradleEnv missing %q: %v", want, env)
	}
	// An explicit GRADLE_USER_HOME from the caller/environment wins.
	custom := []string{"PATH=/bin", "GRADLE_USER_HOME=/custom/gradle"}
	got := gradleEnv(custom, home)
	for _, e := range got {
		if strings.HasPrefix(e, "GRADLE_USER_HOME=") && e != "GRADLE_USER_HOME=/custom/gradle" {
			t.Errorf("gradleEnv overrode explicit GRADLE_USER_HOME: %v", got)
		}
	}
	if len(got) != len(custom) {
		t.Errorf("gradleEnv appended to explicit env: %v", got)
	}
}

func TestEnvDefaultFillsOnlyUnsetOrEmpty(t *testing.T) {
	env := envDefault([]string{"PATH=/bin"}, "ANDROID_HOME", "/managed/sdk")
	found := false
	for _, e := range env {
		if e == "ANDROID_HOME=/managed/sdk" {
			found = true
		}
	}
	if !found {
		t.Errorf("envDefault missing value: %v", env)
	}
	// An existing empty entry (CI job env) is replaced.
	env = envDefault([]string{"PATH=/bin", "ANDROID_HOME="}, "ANDROID_HOME", "/managed/sdk")
	if got := env[len(env)-1]; got != "ANDROID_HOME=/managed/sdk" {
		t.Errorf("envDefault did not replace empty value: %v", env)
	}
	// A caller-provided value wins and is not duplicated.
	env = envDefault([]string{"ANDROID_HOME=/custom/sdk"}, "ANDROID_HOME", "/managed/sdk")
	if len(env) != 1 || env[0] != "ANDROID_HOME=/custom/sdk" {
		t.Errorf("envDefault overrode explicit value: %v", env)
	}
}

func TestCleanAndGenerateOnlyInvalid(t *testing.T) {
	testAppkitHome(t)
	root := t.TempDir()
	for _, p := range []string{filepath.Join("build", "android"), "bin"} {
		if err := os.MkdirAll(filepath.Join(root, p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, p, "x"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := Clean(root); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{filepath.Join("build", "android"), "bin"} {
		if _, err := os.Stat(filepath.Join(root, p)); !os.IsNotExist(err) {
			t.Errorf("Clean left %s", p)
		}
	}
	bad := Default()
	bad.AppID = "nope"
	if _, err := GenerateOnly(bad, root); err == nil {
		t.Error("expected validation error for bad app_id")
	}
}

func TestOverlayKeyRespectsGoDir(t *testing.T) {
	testAppkitHome(t)
	root := t.TempDir()
	cfg := Default()
	cfg.Go.Dir = "example"
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	proj, err := generate(cfg, root)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(proj.Overlay)
	if err != nil {
		t.Fatal(err)
	}
	var ov struct {
		Replace map[string]string `json:"Replace"`
	}
	if err := json.Unmarshal(data, &ov); err != nil {
		t.Fatal(err)
	}
	// The overlay key is rooted at the symlink-resolved project root (macOS
	// reports /var while t.TempDir may return /private/var, and vice versa).
	wantRoot := root
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		wantRoot = resolved
	}
	want := filepath.Join(wantRoot, "example", "main_android.gen.go")
	if _, ok := ov.Replace[want]; !ok {
		t.Errorf("overlay keys = %v, want key %q", ov.Replace, want)
	}
}

func TestGenerateAppliesConfiguredIcon(t *testing.T) {
	testAppkitHome(t)
	root := t.TempDir()
	img := image.NewNRGBA(image.Rect(0, 0, 128, 128))
	for y := 0; y < 128; y++ {
		for x := 0; x < 128; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 10, G: 20, B: 30, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "icon.png"), buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := Default()
	cfg.Package.Icon = "icon.png"
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	proj, err := generate(cfg, root)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		dir  string
		size int
	}{
		{"mipmap-mdpi", 48}, {"mipmap-hdpi", 72}, {"mipmap-xhdpi", 96},
		{"mipmap-xxhdpi", 144}, {"mipmap-xxxhdpi", 192},
	} {
		for _, name := range []string{"ic_launcher.png", "ic_launcher_round.png"} {
			p := filepath.Join(proj.Dir, "app", "src", "main", "res", tc.dir, name)
			f, err := os.Open(p)
			if err != nil {
				t.Fatalf("missing %s: %v", p, err)
			}
			ic, err := png.DecodeConfig(f)
			_ = f.Close()
			if err != nil {
				t.Fatalf("decode %s: %v", p, err)
			}
			if ic.Width != tc.size || ic.Height != tc.size {
				t.Errorf("%s size = %dx%d, want %d", p, ic.Width, ic.Height, tc.size)
			}
		}
	}
}

func TestFindSDKPrefersManagedHome(t *testing.T) {
	appkitHome := testAppkitHome(t)
	t.Setenv("ANDROID_HOME", "")
	t.Setenv("ANDROID_SDK_ROOT", "")
	t.Setenv("ANDROID_NDK_HOME", "")

	sdk := filepath.Join(appkitHome, "sdk")
	if err := os.MkdirAll(filepath.Join(sdk, "ndk", "29.0.14206865"), 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := FindSDK()
	if err != nil || got != sdk {
		t.Fatalf("FindSDK = %q, %v; want managed %q", got, err, sdk)
	}
	ndk, err := FindNDK()
	if err != nil || ndk != filepath.Join(sdk, "ndk", "29.0.14206865") {
		t.Fatalf("FindNDK = %q, %v; want managed NDK", ndk, err)
	}
}

func TestScaffoldPathStableAndPerProject(t *testing.T) {
	testAppkitHome(t)
	rootA := t.TempDir()
	rootB := t.TempDir()
	dirA1, err := ProjectScaffoldDir(rootA)
	if err != nil {
		t.Fatal(err)
	}
	dirA2, err := ProjectScaffoldDir(rootA)
	if err != nil {
		t.Fatal(err)
	}
	dirB, err := ProjectScaffoldDir(rootB)
	if err != nil {
		t.Fatal(err)
	}
	if dirA1 != dirA2 {
		t.Errorf("scaffold path not stable: %q != %q", dirA1, dirA2)
	}
	if dirA1 == dirB {
		t.Errorf("distinct projects share scaffold dir %q", dirA1)
	}
}

func TestGenerateReappliesSettings(t *testing.T) {
	testAppkitHome(t)
	root := t.TempDir()
	cfg := Default()
	cfg.AppID = "com.example.first"
	cfg.Name = "First"
	cfg.Version = "1.0.0"
	cfg.Permissions = nil
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	proj, err := generate(cfg, root)
	if err != nil {
		t.Fatal(err)
	}

	// Change every setting that feeds the scaffold, then regenerate for the
	// same project root: the existing scaffold must pick up all changes.
	cfg.AppID = "com.example.second"
	cfg.Name = "Second"
	cfg.Version = "2.3.4"
	cfg.VersionCode = 7
	cfg.ABIs = []string{"arm64-v8a", "x86_64"}
	cfg.Permissions = []string{"camera"}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	proj2, err := generate(cfg, root)
	if err != nil {
		t.Fatal(err)
	}
	if proj2.Dir != proj.Dir {
		t.Fatalf("regenerate moved scaffold: %q -> %q", proj.Dir, proj2.Dir)
	}
	gradle, err := os.ReadFile(proj2.AppGradle)
	if err != nil {
		t.Fatal(err)
	}
	gs := string(gradle)
	for _, want := range []string{
		`applicationId = "com.example.second"`,
		`versionName = "2.3.4"`,
		"versionCode = 7",
		"'arm64-v8a', 'x86_64'",
	} {
		if !strings.Contains(gs, want) {
			t.Errorf("regenerated build.gradle missing %q\n%s", want, gs)
		}
	}
	manifest, err := os.ReadFile(proj2.Manifest)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(manifest), `android:name="android.permission.CAMERA"`) {
		t.Errorf("regenerated manifest missing camera permission:\n%s", manifest)
	}
	stringsXML, err := os.ReadFile(proj2.StringsXML)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(stringsXML), `<string name="app_name">Second</string>`) {
		t.Errorf("regenerated strings.xml not updated: %s", stringsXML)
	}
	meta, err := os.ReadFile(filepath.Join(proj2.Dir, "project.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(meta), "com.example.second") {
		t.Errorf("project.json not updated: %s", meta)
	}
}

func TestScaffoldSyncRemovesStaleTemplateFiles(t *testing.T) {
	testAppkitHome(t)
	root := t.TempDir()
	cfg := Default()
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	proj, err := generate(cfg, root)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate a template file from an older appkit version that is no longer
	// part of the embedded template: it must be removed on the next sync.
	staleRel := "app/src/main/java/com/malivvan/appkit/OldHost.java"
	stalePath := filepath.Join(proj.Dir, filepath.FromSlash(staleRel))
	if err := os.WriteFile(stalePath, []byte("class OldHost {}"), 0o644); err != nil {
		t.Fatal(err)
	}
	manifestPath := filepath.Join(proj.Dir, templateManifestName)
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	var m templateManifest
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	m.Files = append(m.Files, staleRel)
	updated, _ := json.MarshalIndent(m, "", "  ")
	if err := os.WriteFile(manifestPath, updated, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := generate(cfg, root); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stalePath); !os.IsNotExist(err) {
		t.Errorf("stale template file was not removed: %v", err)
	}
	// Files outside the template manifest (compiled libs, Gradle caches) stay.
	libPath := filepath.Join(proj.Dir, "app", "src", "main", "jniLibs", "arm64-v8a", "libappkit.so")
	if err := os.MkdirAll(filepath.Dir(libPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(libPath, []byte("elf"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := generate(cfg, root); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(libPath); err != nil {
		t.Errorf("compiled native lib was removed by scaffold sync: %v", err)
	}
}

func TestCleanKeepsScaffoldSources(t *testing.T) {
	testAppkitHome(t)
	root := t.TempDir()
	cfg := Default()
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	proj, err := generate(cfg, root)
	if err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{
		filepath.Join("app", "build", "outputs", "x.apk"),
		filepath.Join(".gradle", "cache", "x"),
		filepath.Join("gradle-home", "caches", "x"),
	} {
		p := filepath.Join(proj.Dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := Clean(root); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{filepath.Join("app", "build"), ".gradle"} {
		if _, err := os.Stat(filepath.Join(proj.Dir, rel)); !os.IsNotExist(err) {
			t.Errorf("Clean left scaffold intermediate %s", rel)
		}
	}
	for _, p := range []string{proj.AppGradle, proj.Manifest, filepath.Join(proj.Dir, "gradlew")} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("Clean removed scaffold source %s: %v", p, err)
		}
	}
	// The per-project Gradle cache is kept across clean/build cycles.
	if _, err := os.Stat(filepath.Join(proj.GradleHome, "caches", "x")); err != nil {
		t.Errorf("Clean removed the per-project Gradle cache: %v", err)
	}
}

func TestManifestConditionalSensitiveComponents(t *testing.T) {
	testAppkitHome(t)

	manifestFor := func(t *testing.T, perms []string) string {
		t.Helper()
		cfg := Default()
		cfg.Permissions = perms
		if err := cfg.Validate(); err != nil {
			t.Fatal(err)
		}
		proj, err := generate(cfg, t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(proj.Manifest)
		if err != nil {
			t.Fatal(err)
		}
		ms := string(data)
		if strings.Contains(ms, "{{") {
			t.Fatalf("manifest still has placeholders:\n%s", ms)
		}
		return ms
	}

	// A minimal app (appkit init + appkit build) must declare no sensitive
	// components that would make Play Protect block sideloaded APKs.
	minimal := manifestFor(t, nil)
	for _, unwanted := range []string{
		"AppkitAccessibilityService",
		"AppkitForegroundService",
		"AppkitBootReceiver",
		"AppkitVpnService",
		"AppkitNotificationListenerService",
		"AppkitDeviceAdminReceiver",
		"AppkitCallScreeningService",
		"AppkitLocationService",
		"BIND_ACCESSIBILITY_SERVICE\"",
		"BIND_VPN_SERVICE\"",
		"BIND_NOTIFICATION_LISTENER_SERVICE\"",
		"BIND_DEVICE_ADMIN\"",
		"BIND_SCREENING_SERVICE\"",
		"FOREGROUND_SERVICE",
		"RECEIVE_BOOT_COMPLETED",
	} {
		if strings.Contains(minimal, unwanted) {
			t.Errorf("minimal manifest should not contain %q:\n%s", unwanted, minimal)
		}
	}
	for _, want := range []string{
		`tools:node="remove" />`,
		`android:name="android.permission.USE_BIOMETRIC" tools:node="remove"`,
		`android:name="android.permission.USE_FINGERPRINT" tools:node="remove"`,
	} {
		if !strings.Contains(minimal, want) {
			t.Errorf("minimal manifest missing %q:\n%s", want, minimal)
		}
	}

	// Enabling a permission key opts the matching component back in.
	acc := manifestFor(t, []string{"accessibility"})
	if !strings.Contains(acc, "AppkitAccessibilityService") {
		t.Error("accessibility permission should declare AppkitAccessibilityService")
	}
	if strings.Contains(acc, "AppkitBootReceiver") || strings.Contains(acc, "AppkitForegroundService") {
		t.Error("unrelated components should stay undeclared")
	}
	boot := manifestFor(t, []string{"boot"})
	if !strings.Contains(boot, "AppkitBootReceiver") || !strings.Contains(boot, "RECEIVE_BOOT_COMPLETED") {
		t.Error("boot permission should declare the boot receiver and permission")
	}
	fgs := manifestFor(t, []string{"foreground_service"})
	if !strings.Contains(fgs, "AppkitForegroundService") || !strings.Contains(fgs, `android:name="android.permission.FOREGROUND_SERVICE"`) {
		t.Error("foreground_service permission should declare the service and permissions")
	}
	for _, tc := range []struct {
		key       string
		component string
	}{
		{"vpn", "AppkitVpnService"},
		{"notification_access", "AppkitNotificationListenerService"},
		{"device_admin", "AppkitDeviceAdminReceiver"},
		{"call_screening", "AppkitCallScreeningService"},
		{"background_location", "AppkitLocationService"},
	} {
		ms := manifestFor(t, []string{tc.key})
		if !strings.Contains(ms, tc.component) {
			t.Errorf("%s permission should declare %s:\n%s", tc.key, tc.component, ms)
		}
	}
	bio := manifestFor(t, []string{"biometric"})
	if strings.Contains(bio, `tools:node="remove"`) {
		t.Errorf("biometric permission should keep the library permission:\n%s", bio)
	}
	if !strings.Contains(bio, `android:name="android.permission.USE_BIOMETRIC"`) {
		t.Errorf("biometric permission missing USE_BIOMETRIC:\n%s", bio)
	}
}

func TestGenerateUsesDefaultAppkitIcon(t *testing.T) {
	testAppkitHome(t)
	root := t.TempDir()
	cfg := Default()
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	proj, err := generate(cfg, root)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		dir  string
		size int
	}{
		{"mipmap-mdpi", 48}, {"mipmap-hdpi", 72}, {"mipmap-xhdpi", 96},
		{"mipmap-xxhdpi", 144}, {"mipmap-xxxhdpi", 192},
	} {
		want := appkit.ScaleIconPNG(appkit.EmbeddedIcon(), tc.size)
		if len(want) == 0 {
			t.Fatalf("built-in icon did not scale to %d", tc.size)
		}
		for _, name := range []string{"ic_launcher.png", "ic_launcher_round.png"} {
			p := filepath.Join(proj.Dir, "app", "src", "main", "res", tc.dir, name)
			got, err := os.ReadFile(p)
			if err != nil {
				t.Fatalf("missing %s: %v", p, err)
			}
			if !bytes.Equal(got, want) {
				t.Errorf("%s does not match the built-in appkit icon", p)
			}
		}
	}
}

func TestTemplateHasNoBakedLauncherIcons(t *testing.T) {
	err := fs.WalkDir(templateFS, "template", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasSuffix(strings.ToLower(p), ".png") {
			t.Errorf("template embeds %s; launcher icons must come from EmbeddedIcon or package.icon", p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestGenerateIncludesSecurityHooks(t *testing.T) {
	testAppkitHome(t)
	root := t.TempDir()
	cfg := Default()
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	proj, err := generate(cfg, root)
	if err != nil {
		t.Fatal(err)
	}
	checks := map[string][]string{
		filepath.Join("app", "src", "main", "AndroidManifest.xml"): {
			`android:hardwareAccelerated="true"`,
		},
		filepath.Join("app", "src", "main", "java", "com", "malivvan", "appkit", "MainActivity.java"): {
			"shouldOverrideUrlLoading",
			"removeJavascriptInterface",
			"setAllowFileAccessFromFileURLs",
			"setAllowUniversalAccessFromFileURLs",
			"setRenderPriority",
			"setRendererPriorityPolicy",
			"onRenderProcessGone",
		},
		filepath.Join("app", "src", "main", "java", "com", "malivvan", "appkit", "AppkitPathHandler.java"): {
			"Content-Security-Policy",
			"bridge.getCSP()",
			"BASE_HEADERS",
		},
		filepath.Join("app", "src", "main", "java", "com", "malivvan", "appkit", "AppkitBridge.java"): {
			"getCSP",
			"handleNavigation",
			"isOriginAllowed",
			"getWebViewVersion",
		},
		filepath.Join("app", "src", "main", "java", "com", "malivvan", "appkit", "AppkitJSBridge.java"): {
			"isOriginAllowed",
		},
	}
	for rel, wants := range checks {
		data, err := os.ReadFile(filepath.Join(proj.Dir, rel))
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}
		src := string(data)
		for _, want := range wants {
			if !strings.Contains(src, want) {
				t.Errorf("%s missing %q", rel, want)
			}
		}
	}
}

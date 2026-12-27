package android

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGenerateRendersTemplate(t *testing.T) {
	root := t.TempDir()
	cfg := Default()
	cfg.AppID = "com.example.remote"
	cfg.Name = "Remote Control"
	cfg.Permissions = []string{"camera", "location", "accessibility"}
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

func TestCleanAndGenerateOnlyInvalid(t *testing.T) {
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
	want := filepath.Join(root, "example", "main_android.gen.go")
	if _, ok := ov.Replace[want]; !ok {
		t.Errorf("overlay keys = %v, want key %q", ov.Replace, want)
	}
}

func TestGenerateAppliesConfiguredIcon(t *testing.T) {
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

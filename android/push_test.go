package android

import (
	"strings"
	"testing"
)

func TestPushConfigRoundTrip(t *testing.T) {
	cfg, err := Parse([]byte("app_id: com.example.app\nname: Test\nversion: 1.0.0\nversion_code: 1\npush:\n  fcm: true\n"))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if !cfg.Push.FCM {
		t.Fatal("push.fcm was not parsed")
	}
	out := cfg.Marshal()
	if !strings.Contains(out, "push:") || !strings.Contains(out, "fcm: true") {
		t.Fatalf("marshal missing push section:\n%s", out)
	}
	def := Default()
	if def.Push.FCM {
		t.Fatal("push.fcm must default to false")
	}
	if strings.Contains(def.Marshal(), "push:") {
		t.Fatal("default config must not emit a push section")
	}
}

func TestPushManifestConditional(t *testing.T) {
	cfg := Default()
	cfg.Push.FCM = true
	if manifestConditionals(cfg)["{{PUSH_SERVICE}}"] == "" {
		t.Fatal("push service must be declared when push.fcm is true")
	}
	cfg.Push.FCM = false
	if manifestConditionals(cfg)["{{PUSH_SERVICE}}"] != "" {
		t.Fatal("push service must be omitted when push.fcm is false")
	}
	if _, err := templateFS.ReadFile("template/app/src/main/java/com/malivvan/appkit/AppkitPushService.java"); err != nil {
		t.Fatalf("push template missing: %v", err)
	}
}
